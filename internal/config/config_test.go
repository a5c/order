package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateListen(t *testing.T) {
	if err := ValidateListen("127.0.0.1:7443", false); err != nil {
		t.Fatal(err)
	}
	if err := ValidateListen("[::1]:7443", false); err != nil {
		t.Fatal(err)
	}
	if err := ValidateListen("localhost:80", false); err != nil {
		t.Fatal(err)
	}
	if err := ValidateListen("0.0.0.0:80", false); err == nil {
		t.Fatal("expected non-loopback HTTP to be rejected")
	}
	if err := ValidateListen("0.0.0.0:7443", true); err != nil {
		t.Fatal(err)
	}
	if err := ValidateListen("not-an-addr", true); err == nil {
		t.Fatal("expected invalid address to fail")
	}
}

func TestFirstWritableSkipsUnwritable(t *testing.T) {
	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(root, "good")
	got, err := FirstWritable([]string{blocked, good})
	if err != nil {
		t.Fatal(err)
	}
	if got != good {
		t.Fatalf("got %s want %s", got, good)
	}
}

func TestEnsureConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.TLS || cfg.Listen != DefaultListen {
		t.Fatalf("defaults: %+v", cfg)
	}
	cfg.TLS = false
	cfg.Listen = "127.0.0.1:8080"
	if err := Save(cfg); err != nil {
		t.Fatal(err)
	}
	again, err := Ensure(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.TLS || again.Listen != "127.0.0.1:8080" {
		t.Fatalf("reloaded: %+v", again)
	}
}

func TestReadSecretFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pass.txt")
	if err := os.WriteFile(path, []byte("\ufeffcorrect horse\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSecretFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != "correct horse" {
		t.Fatalf("got %q", got)
	}
}
