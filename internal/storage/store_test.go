package storage

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/a5c/order/internal/registry"
	"github.com/a5c/order/internal/telemetry"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "order.db"), "primary")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestOpenWALAndChangelogImmutable(t *testing.T) {
	s := openTest(t)
	h, err := s.Health(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h.JournalMode != "wal" || !h.ForeignKeys || h.SchemaVersion != 1 || h.Role != "primary" || h.ControllerID == "" {
		t.Fatalf("health %+v", h)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM change_log`).Scan(&n); err != nil || n < 1 {
		t.Fatalf("change_log count %d err %v", n, err)
	}
	if _, err := s.db.Exec(`UPDATE change_log SET op = 'insert'`); err == nil {
		t.Fatal("change_log update should abort")
	}
	if _, err := s.db.Exec(`DELETE FROM change_log`); err == nil {
		t.Fatal("change_log delete should abort")
	}
	path := s.Path()
	_ = s.Close()
	again, err := Open(context.Background(), path, "ignored")
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.ControllerID() != h.ControllerID || again.Role() != "primary" {
		t.Fatalf("reopen id %s role %s", again.ControllerID(), again.Role())
	}
}

func TestDeviceDatasetRoundTrip(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	d, err := s.CreateDevice(ctx, registry.Device{
		Name: "NAS", Type: "nas", SerialNumber: "ABC123", Manufacturer: "QNAP",
		WarrantyEnd: "2026-12-01", Price: "500",
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Currency != "USD" || d.SerialNumber != "ABC123" {
		t.Fatalf("%+v", d)
	}
	_, err = s.CreateDevice(ctx, registry.Device{Name: "dup", SerialNumber: "abc123"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate serial: %v", err)
	}
	if err := s.DeleteDevice(ctx, d.ID); !errors.Is(err, ErrDestructiveDisabled) {
		t.Fatalf("delete: %v", err)
	}
	ds, err := s.CreateDataset(ctx, registry.Dataset{Name: "photos", DeviceID: d.ID, Path: "/share/photos", Importance: "high"})
	if err != nil {
		t.Fatal(err)
	}
	cp, err := s.CreateCopy(ctx, registry.Copy{DatasetID: ds.ID, Kind: "cloud", Location: "b2://lab/photos", LastVerified: "2026-11-01"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListCopies(ctx, ds.ID)
	if err != nil || len(list) != 1 || list[0].ID != cp.ID {
		t.Fatalf("copies %+v %v", list, err)
	}
	if err := s.SetSetting(ctx, "destructive_operations_enabled", "true"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDataset(ctx, ds.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetDataset(ctx, ds.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestEnrollAndIngestLinksSerial(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	existing, err := s.CreateDevice(ctx, registry.Device{Name: "Laptop", Type: "laptop", SerialNumber: "SN-9"})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.CreateEnrollmentToken(ctx, "desk", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	agentID, secret, err := s.EnrollAgent(ctx, tok.Token, "host1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.EnrollAgent(ctx, tok.Token, "host1"); !errors.Is(err, ErrEnrollment) {
		t.Fatalf("reuse: %v", err)
	}
	gotID, err := s.AgentIDForToken(ctx, secret)
	if err != nil || gotID != agentID {
		t.Fatalf("auth %s %v", gotID, err)
	}
	err = s.IngestTelemetry(ctx, agentID, telemetry.Report{
		Hostname: "host1", OS: "linux", SerialNumber: "SN-9", SerialAvailable: true,
		CollectedAt: time.Now().UTC(),
		Interfaces:  []telemetry.NetIF{{Name: "eth0", MAC: "aa:bb:cc:dd:ee:01", Up: true, IPv4: []string{"10.0.0.5"}}},
		Battery:     telemetry.Battery{Available: false, State: "unavailable"},
	})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.GetDevice(ctx, existing.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.AgentID != agentID || d.LastSeenAt == nil {
		t.Fatalf("link %+v", d)
	}
	if len(d.MACAddresses) != 1 {
		t.Fatalf("macs %#v", d.MACAddresses)
	}
	ag, raw, err := s.GetAgent(ctx, agentID)
	if err != nil || ag.DeviceID != existing.ID || len(raw) == 0 {
		t.Fatalf("agent %+v raw %d err %v", ag, len(raw), err)
	}
}

func TestLogin(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if err := s.CreateUser(ctx, "Ada", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateUser(ctx, "other", "correct horse battery"); !errors.Is(err, ErrSetupExists) {
		t.Fatal(err)
	}
	tok, exp, err := s.Login(ctx, "ada", "correct horse battery")
	if err != nil || tok == "" || exp.Before(time.Now()) {
		t.Fatal(err)
	}
	name, err := s.UserForSession(ctx, tok)
	if err != nil || name != "Ada" {
		t.Fatalf("session %s %v", name, err)
	}
	if _, _, err := s.Login(ctx, "ada", "wrong-password-1"); !errors.Is(err, ErrBadCredentials) {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "missing", "wrong-password-1"); !errors.Is(err, ErrBadCredentials) {
		t.Fatal(err)
	}
	if err := s.Logout(ctx, tok); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserForSession(ctx, tok); !errors.Is(err, ErrBadCredentials) {
		t.Fatal(err)
	}
}

func TestOnlineBackup(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	if _, err := s.CreateDevice(ctx, registry.Device{Name: "pc", SerialNumber: "ZZ"}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "snap.db")
	if err := s.OnlineBackup(ctx, dest); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", sqliteFileURI(dest, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM devices`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("snapshot devices %d %v", n, err)
	}
}
