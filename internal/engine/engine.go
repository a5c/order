// Package engine is the backup-engine boundary. v0.1 records copies by hand.
// A later Kopia implementation satisfies Interface without changing the catalog.
package engine

import (
	"context"
	"errors"
	"time"
)

// ErrNotImplemented is returned until a real engine is wired up.
var ErrNotImplemented = errors.New("backup engine is not implemented in v0.1")

// DatasetRef is the catalog information an engine needs to snapshot a path.
type DatasetRef struct {
	ID       string
	Name     string
	DeviceID string
	Path     string
}

// Snapshot is an engine result. It is not a catalog copy until the caller records one.
type Snapshot struct {
	ID        string
	Engine    string
	CreatedAt time.Time
}

// Interface snapshots and, later, verifies a dataset.
type Interface interface {
	Name() string
	Snapshot(ctx context.Context, ds DatasetRef) (Snapshot, error)
}
