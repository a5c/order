package kopia

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/a5c/order/internal/engine"
)

func TestVersionOK(t *testing.T) {
	if !VersionOK("0.23.1 build: abc from: kopia/kopia\n") {
		t.Fatal("pinned version")
	}
	if VersionOK("0.22.3 build: x") {
		t.Fatal("older version should not match")
	}
}

func TestKopiaRoundTrip(t *testing.T) {
	bin := os.Getenv("KOPIA_BIN")
	if bin == "" {
		if os.Getenv("ORDER_REQUIRE_KOPIA") == "1" {
			t.Fatal("KOPIA_BIN is required")
		}
		t.Skip("KOPIA_BIN not set")
	}
	root := t.TempDir()
	src := filepath.Join(root, "src")
	if err := os.Mkdir(src, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "hello.txt"), []byte("hello order"), 0o600); err != nil {
		t.Fatal(err)
	}
	ds := engine.DatasetRef{
		ID:             "ds1",
		Path:           src,
		RepositoryPath: filepath.Join(root, "repo"),
		Password:       "test-password-ok",
		ConfigFile:     filepath.Join(root, "repository.config"),
		CacheDir:       filepath.Join(root, "cache"),
	}
	r := Runner{Bin: bin, VerifyPercent: 100}
	snap, err := r.Snapshot(context.Background(), ds)
	if err != nil {
		t.Fatal(err)
	}
	if snap.ID == "" || snap.Files < 1 || snap.Engine != "kopia" {
		t.Fatalf("%+v", snap)
	}
	if err := r.Verify(context.Background(), ds, snap.ID); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "restored")
	if err := r.Restore(context.Background(), ds, snap.ID, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "hello.txt"))
	if err != nil || string(got) != "hello order" {
		t.Fatalf("restored %q %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(target, "extra.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.Restore(context.Background(), ds, snap.ID, target); !errors.Is(err, ErrTargetNotEmpty) {
		t.Fatalf("non-empty restore: %v", err)
	}
}
