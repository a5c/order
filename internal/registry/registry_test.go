package registry

import (
	"errors"
	"testing"
	"time"
)

func TestValidateDevice(t *testing.T) {
	d := Device{
		Name:         "  Desk PC ",
		Type:         "PC",
		IMEI:         "35-123456-789012-3",
		MACAddresses: []string{"AA-BB-CC-DD-EE-FF", "aa:bb:cc:dd:ee:ff"},
		Price:        "1299.5",
		WarrantyEnd:  "2026-12-01",
		PolicyNumber: "secret://home-policy",
		SerialNumber: "To Be Filled By O.E.M.",
	}
	if err := ValidateDevice(&d); err != nil {
		t.Fatal(err)
	}
	if d.Type != "pc" || d.Currency != "USD" || d.Price != "1299.5" {
		t.Fatalf("normalized: %+v", d)
	}
	if len(d.MACAddresses) != 1 || d.MACAddresses[0] != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("macs: %#v", d.MACAddresses)
	}
	if d.SerialNumber != "" {
		t.Fatalf("placeholder serial kept: %q", d.SerialNumber)
	}
	if d.IMEI != "351234567890123" {
		t.Fatalf("imei %q", d.IMEI)
	}
	d.Name = ""
	if err := ValidateDevice(&d); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid, got %v", err)
	}
}

func TestWarningsWindow(t *testing.T) {
	now := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	w := Warnings("2026-12-20", "2026-11-01", now)
	if len(w) != 2 {
		t.Fatalf("warnings: %+v", w)
	}
	if w[0].Kind != "warranty" || w[0].Status != "ending" || w[0].Days != 22 {
		t.Fatalf("warranty: %+v", w[0])
	}
	if w[1].Kind != "insurance" || w[1].Status != "expired" || w[1].Days != -27 {
		t.Fatalf("insurance: %+v", w[1])
	}
	if got := Warnings("2027-01-15", "", now); len(got) != 0 {
		t.Fatalf("outside window: %+v", got)
	}
	edge := Warnings("2026-12-28", "", now)
	if len(edge) != 1 || edge[0].Days != 30 || edge[0].Status != "ending" {
		t.Fatalf("day 30: %+v", edge)
	}
}

func TestValidateDatasetAndCopy(t *testing.T) {
	d := Dataset{Name: "Photos", DeviceID: "01ARZ3NDEKTSV4RRFFQ69G5FAV", Path: `D:\Photos`, Importance: "HIGH"}
	if err := ValidateDataset(&d); err != nil {
		t.Fatal(err)
	}
	if d.Importance != "high" {
		t.Fatal(d.Importance)
	}
	c := Copy{Kind: "Cloud", Location: "b2://bucket/photos", LastVerified: "2026-11-01"}
	if err := ValidateCopy(&c); err != nil {
		t.Fatal(err)
	}
	if c.Kind != "cloud" {
		t.Fatal(c.Kind)
	}
	c.Kind = "tape"
	if err := ValidateCopy(&c); err == nil {
		t.Fatal("expected bad kind")
	}
}
