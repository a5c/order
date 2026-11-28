package kopia

import (
	"context"
	"errors"
	"testing"

	"github.com/a5c/order/internal/engine"
)

func TestSnapshotNotImplemented(t *testing.T) {
	var e Engine
	_, err := e.Snapshot(context.Background(), engine.DatasetRef{Name: "photos", Path: "/data"})
	if !errors.Is(err, engine.ErrNotImplemented) {
		t.Fatal(err)
	}
	if e.Name() != "kopia" {
		t.Fatal(e.Name())
	}
}
