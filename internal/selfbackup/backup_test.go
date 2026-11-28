package selfbackup

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/a5c/order/internal/config"
	"github.com/a5c/order/internal/registry"
	"github.com/a5c/order/internal/secrets"
	"github.com/a5c/order/internal/storage"
)

func TestRoundTrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := config.Ensure(dir); err != nil {
		t.Fatal(err)
	}
	st, err := storage.Open(ctx, config.DBPath(dir), "primary")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := st.CreateDevice(ctx, registry.Device{Name: "Desk", Type: "pc", SerialNumber: "ROUND1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, "admin", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	vault, err := secrets.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := vault.Set("home-policy", "POL-9"); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "controller.age")
	pass := "test-passphrase-ok"
	if _, err := Create(ctx, st, dir, out, pass, "0.1.0", 14); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	man, err := Verify(out, pass)
	if err != nil {
		t.Fatal(err)
	}
	if man.Format != Format || len(man.Files) < 2 {
		t.Fatalf("manifest %+v", man)
	}
	if _, err := Verify(out, "wrong-passphrase-xx"); err == nil {
		t.Fatal("expected bad passphrase to fail")
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)-1] ^= 0xff
	bad := filepath.Join(t.TempDir(), "bad.age")
	if err := os.WriteFile(bad, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(bad, pass); err == nil {
		t.Fatal("expected tampered bundle to fail")
	}
	target := filepath.Join(t.TempDir(), "restored")
	if _, err := Restore(out, pass, target); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(out, pass, target); !errors.Is(err, ErrTargetNotEmpty) {
		t.Fatalf("second restore: %v", err)
	}
	st2, err := storage.Open(ctx, config.DBPath(target), "primary")
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	got, err := st2.GetDevice(ctx, dev.ID)
	if err != nil || got.Name != "Desk" {
		t.Fatalf("restored device %+v %v", got, err)
	}
	name, err := func() (string, error) {
		tok, _, err := st2.Login(ctx, "admin", "correct horse battery")
		if err != nil {
			return "", err
		}
		return st2.UserForSession(ctx, tok)
	}()
	if err != nil || name != "admin" {
		t.Fatalf("login %s %v", name, err)
	}
	v2, err := secrets.Open(target)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := v2.Resolve("secret://home-policy")
	if err != nil || sec != "POL-9" {
		t.Fatalf("secret %q %v", sec, err)
	}
	cfg, _, err := config.Load(target)
	if err != nil || cfg.DataDir != target {
		t.Fatalf("config %+v %v", cfg, err)
	}
}

func TestRejectsZipSlip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("../evil.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("nope")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "slip.age")
	if err := encryptFile(out, buf.Bytes(), "test-passphrase-ok", 14); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(out, "test-passphrase-ok"); err == nil {
		t.Fatal("expected zip slip to fail")
	}
}

func TestEmptyDirIsRestorable(t *testing.T) {
	if err := ensureEmpty(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureEmpty(dir); !errors.Is(err, ErrTargetNotEmpty) {
		t.Fatal(err)
	}
}
