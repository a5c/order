package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"modernc.org/sqlite"
)

type sqliteBackuper interface {
	NewBackup(dstURI string) (*sqlite.Backup, error)
}

// OnlineBackup copies the live database with the SQLite online backup API.
func (s *Store) OnlineBackup(ctx context.Context, destPath string) error {
	if !filepath.IsAbs(destPath) {
		return errors.New("backup destination must be an absolute path")
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o700); err != nil {
		return err
	}
	_ = os.Remove(destPath)
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	uri := sqliteFileURI(destPath, nil)
	err = conn.Raw(func(driverConn any) error {
		bk, ok := driverConn.(sqliteBackuper)
		if !ok {
			return errors.New("sqlite driver does not expose the online backup API")
		}
		backup, err := bk.NewBackup(uri)
		if err != nil {
			return fmt.Errorf("sqlite backup init: %w", err)
		}
		finished := false
		defer func() {
			if !finished {
				_ = backup.Finish()
			}
		}()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			more, err := backup.Step(-1)
			if err != nil {
				return fmt.Errorf("sqlite backup step: %w", err)
			}
			if !more {
				break
			}
		}
		finished = true
		return backup.Finish()
	})
	if err != nil {
		_ = os.Remove(destPath)
		return err
	}
	if err := os.Chmod(destPath, 0o600); err != nil {
		return err
	}
	return VerifySnapshotFile(ctx, destPath)
}

// VerifySnapshotFile opens a SQLite file read-only and checks integrity.
func VerifySnapshotFile(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", sqliteFileURI(path, url.Values{"mode": {"ro"}}))
	if err != nil {
		return err
	}
	defer db.Close()
	var integ string
	if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integ); err != nil || integ != "ok" {
		return fmt.Errorf("integrity_check: %q (%v)", integ, err)
	}
	var fk int
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	for rows.Next() {
		fk++
	}
	_ = rows.Close()
	if fk > 0 {
		return fmt.Errorf("foreign_key_check found %d violations", fk)
	}
	for _, table := range []string{"schema_migrations", "controllers", "change_log", "devices", "users", "datasets"} {
		var name string
		if err := db.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&name); err != nil {
			return fmt.Errorf("snapshot missing table %s", table)
		}
	}
	return nil
}
