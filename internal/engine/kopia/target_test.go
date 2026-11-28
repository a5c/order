package kopia

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTargetIsRestorable(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "new")
	if err := TargetIsRestorable(missing); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(root, "empty")
	if err := os.Mkdir(empty, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := TargetIsRestorable(empty); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(empty, "x"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := TargetIsRestorable(empty); !errors.Is(err, ErrTargetNotEmpty) {
		t.Fatal(err)
	}
}
