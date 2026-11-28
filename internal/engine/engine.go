// Package engine is the backup-engine boundary. The Kopia implementation
// shells out to a pinned kopia binary.
package engine

import (
	"context"
	"errors"
	"time"
)

// ErrNotImplemented is returned for engines that are named but not built.
var ErrNotImplemented = errors.New("backup engine is not implemented")

// DatasetRef is the catalog information an engine needs to snapshot a path.
type DatasetRef struct {
	ID             string
	Name           string
	DeviceID       string
	Path           string
	RepositoryPath string
	Password       string
	ConfigFile     string
	CacheDir       string
}

// Snapshot is an engine result. It is not a catalog copy until the caller records one.
type Snapshot struct {
	ID        string
	Engine    string
	CreatedAt time.Time
	Files     int64
	Bytes     int64
}

// Interface snapshots, verifies, and restores a dataset.
type Interface interface {
	Name() string
	Snapshot(ctx context.Context, ds DatasetRef) (Snapshot, error)
	Verify(ctx context.Context, ds DatasetRef, snapshotID string) error
	Restore(ctx context.Context, ds DatasetRef, snapshotID, target string) error
}
