// Package storage is the controller's WAL-mode SQLite database.
package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/a5c/order/internal/id"
	"modernc.org/sqlite"
	_ "modernc.org/sqlite"
)

const (
	timeLayout    = time.RFC3339Nano
	busyTimeoutMS = 5000
)

var (
	ErrNotFound            = errors.New("not found")
	ErrConflict            = errors.New("conflict")
	ErrDestructiveDisabled = errors.New("destructive operations are disabled")
	ErrNotLeader           = errors.New("controller is not the leader")
	ErrBadCredentials      = errors.New("invalid username or password")
	ErrSetupExists         = errors.New("admin already exists")
	ErrEnrollment          = errors.New("invalid or expired enrollment token")
	ErrMigrationTampered   = errors.New("applied schema migration checksum mismatch")
	ErrInvalidPath         = errors.New("database path must be an absolute file path")
)

// Store is a single-connection SQLite database.
type Store struct {
	db             *sql.DB
	path           string
	controllerID   string
	controllerRole string
	controllerName string
}

// Health is a live view of SQLite durability settings.
type Health struct {
	SchemaVersion int    `json:"schema_version"`
	JournalMode   string `json:"journal_mode"`
	ForeignKeys   bool   `json:"foreign_keys"`
	Role          string `json:"role"`
	ControllerID  string `json:"controller_id"`
}

// Open opens or creates the database and applies migrations.
func Open(ctx context.Context, path, controllerName string) (*Store, error) {
	if !filepath.IsAbs(path) {
		return nil, ErrInvalidPath
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if f != nil {
			_ = f.Close()
		}
	}
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db: db, path: path}
	if err := s.configure(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if controllerName == "" {
		controllerName = "primary"
	}
	if err := s.bootstrap(ctx, controllerName); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) Path() string { return s.path }

func (s *Store) ControllerID() string { return s.controllerID }

func (s *Store) Role() string { return s.controllerRole }

func (s *Store) configure(ctx context.Context) error {
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&mode); err != nil {
		return fmt.Errorf("enable WAL: %w", err)
	}
	if !strings.EqualFold(mode, "wal") {
		return fmt.Errorf("expected journal_mode=wal, got %s", mode)
	}
	for _, stmt := range []string{
		"PRAGMA foreign_keys = ON",
		fmt.Sprintf("PRAGMA busy_timeout = %d", busyTimeoutMS),
		"PRAGMA synchronous = FULL",
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	return nil
}

func (s *Store) Health(ctx context.Context) (Health, error) {
	var h Health
	var fk int
	h.Role = s.controllerRole
	h.ControllerID = s.controllerID
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&h.JournalMode); err != nil {
		return h, err
	}
	h.JournalMode = strings.ToLower(h.JournalMode)
	if err := s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		return h, err
	}
	h.ForeignKeys = fk == 1
	if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&h.SchemaVersion); err != nil {
		return h, err
	}
	return h, nil
}

func (s *Store) tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) log(ctx context.Context, tx *sql.Tx, entity, entityID, op string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO change_log (id, origin_controller_id, entity_type, entity_id, op, payload, created_at)
		VALUES (?,?,?,?,?,?,?)`, id.New(), s.controllerID, entity, entityID, op, string(b), now())
	return err
}

func (s *Store) bootstrap(ctx context.Context, name string) error {
	var existing string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'controller_id'`).Scan(&existing)
	if err == nil {
		s.controllerID = existing
		err = s.db.QueryRowContext(ctx, `SELECT role, name FROM controllers WHERE id = ?`, existing).Scan(&s.controllerRole, &s.controllerName)
		if err != nil {
			return fmt.Errorf("controller row missing for %s: %w", existing, err)
		}
		_, _ = s.db.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ('destructive_operations_enabled', 'false', ?)
			ON CONFLICT(key) DO NOTHING`, now())
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	cid := id.New()
	s.controllerID = cid
	s.controllerRole = "primary"
	s.controllerName = name
	return s.tx(ctx, func(tx *sql.Tx) error {
		ts := now()
		if _, err := tx.ExecContext(ctx, `INSERT INTO controllers (id, role, name, created_at) VALUES (?,?,?,?)`, cid, "primary", name, ts); err != nil {
			return err
		}
		if err := s.log(ctx, tx, "controller", cid, "insert", map[string]string{"id": cid, "role": "primary", "name": name}); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ('controller_id', ?, ?)`, cid, ts); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES ('destructive_operations_enabled', 'false', ?)`, ts); err != nil {
			return err
		}
		return s.log(ctx, tx, "setting", "destructive_operations_enabled", "insert", map[string]string{"value": "false"})
	})
}

// Setting reads a settings value.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// SetSetting updates a setting and appends a change-log row.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE settings SET value = ?, updated_at = ? WHERE key = ?`, value, now(), key)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		op := "update"
		if n == 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value, updated_at) VALUES (?,?,?)`, key, value, now()); err != nil {
				return err
			}
			op = "insert"
		}
		return s.log(ctx, tx, "setting", key, op, map[string]string{"value": value})
	})
}

// DestructiveAllowed reports whether this primary controller may delete data.
func (s *Store) DestructiveAllowed(ctx context.Context) error {
	if s.controllerRole != "primary" {
		return ErrNotLeader
	}
	v, err := s.Setting(ctx, "destructive_operations_enabled")
	if err != nil {
		return err
	}
	if v != "true" {
		return ErrDestructiveDisabled
	}
	return nil
}

func (s *Store) UserCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func now() string { return time.Now().UTC().Format(timeLayout) }

func parseTime(s string) (time.Time, error) {
	return time.Parse(timeLayout, s)
}

func dsn(path string) string {
	return sqliteFileURI(path, url.Values{
		"_txlock": {"immediate"},
		"_pragma": {fmt.Sprintf("busy_timeout(%d)", busyTimeoutMS), "foreign_keys(1)", "synchronous(2)"},
	})
}

func sqliteFileURI(path string, q url.Values) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}
	return u.String()
}

func isConstraint(err error) bool {
	if err == nil {
		return false
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		return strings.Contains(strings.ToLower(se.Error()), "constraint")
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "constraint")
}
