package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/a5c/order/internal/id"
	"github.com/a5c/order/internal/registry"
)

// Repository is a Kopia filesystem repository the agent can see.
type Repository struct {
	ID                 string `json:"id"`
	OriginControllerID string `json:"origin_controller_id,omitempty"`
	Name               string `json:"name"`
	Engine             string `json:"engine"`
	Kind               string `json:"kind"`
	Path               string `json:"path"`
	PasswordRef        string `json:"password_ref"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
}

func (s *Store) CreateRepository(ctx context.Context, name, path, passwordRef string) (Repository, error) {
	name = strings.TrimSpace(name)
	path = strings.TrimSpace(path)
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return Repository{}, fmt.Errorf("%w: repository name is required", registry.ErrInvalid)
	}
	if path == "" || utf8.RuneCountInString(path) > 1000 {
		return Repository{}, fmt.Errorf("%w: repository path is required", registry.ErrInvalid)
	}
	if !strings.HasPrefix(passwordRef, "secret://") {
		return Repository{}, fmt.Errorf("%w: repository password must be a secret:// reference", registry.ErrInvalid)
	}
	repo := Repository{
		ID:                 id.New(),
		OriginControllerID: s.controllerID,
		Name:               name,
		Engine:             "kopia",
		Kind:               "filesystem",
		Path:               path,
		PasswordRef:        passwordRef,
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		ts := now()
		_, err := tx.ExecContext(ctx, `INSERT INTO repositories (id, origin_controller_id, name, engine, kind, path, password_ref, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, repo.ID, repo.OriginControllerID, repo.Name, repo.Engine, repo.Kind, repo.Path, repo.PasswordRef, ts, ts)
		if err != nil {
			return err
		}
		return s.log(ctx, tx, "repository", repo.ID, "insert", map[string]string{"id": repo.ID, "name": repo.Name, "path": repo.Path, "password_ref": repo.PasswordRef})
	})
	if err != nil {
		return Repository{}, err
	}
	return s.GetRepository(ctx, repo.ID)
}

func (s *Store) GetRepository(ctx context.Context, id string) (Repository, error) {
	repo, err := scanRepo(s.db.QueryRowContext(ctx, `SELECT id, origin_controller_id, name, engine, kind, path, password_ref, created_at, updated_at FROM repositories WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Repository{}, ErrNotFound
	}
	return repo, err
}

func (s *Store) SetRepositoryPasswordRef(ctx context.Context, id, ref string) error {
	if !strings.HasPrefix(ref, "secret://") {
		return fmt.Errorf("%w: password reference must start with secret://", registry.ErrInvalid)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE repositories SET password_ref=?, updated_at=? WHERE id=?`, ref, now(), id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return ErrNotFound
		}
		return s.log(ctx, tx, "repository", id, "update", map[string]string{"id": id, "password_ref": ref})
	})
}

func (s *Store) ListRepositories(ctx context.Context) ([]Repository, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, origin_controller_id, name, engine, kind, path, password_ref, created_at, updated_at FROM repositories ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Repository{}
	for rows.Next() {
		repo, err := scanRepo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, repo)
	}
	return out, rows.Err()
}

func scanRepo(row scanner) (Repository, error) {
	var r Repository
	err := row.Scan(&r.ID, &r.OriginControllerID, &r.Name, &r.Engine, &r.Kind, &r.Path, &r.PasswordRef, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func (s *Store) datasetRefs(ctx context.Context, d registry.Dataset) error {
	if _, err := s.GetDevice(ctx, d.DeviceID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return fmt.Errorf("%w: device does not exist", registry.ErrInvalid)
		}
		return err
	}
	if d.RepositoryID != "" {
		if _, err := s.GetRepository(ctx, d.RepositoryID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return fmt.Errorf("%w: repository does not exist", registry.ErrInvalid)
			}
			return err
		}
	}
	return nil
}
