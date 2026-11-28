package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/a5c/order/internal/id"
	"github.com/a5c/order/internal/registry"
)

func (s *Store) CreateDataset(ctx context.Context, d registry.Dataset) (registry.Dataset, error) {
	if err := registry.ValidateDataset(&d); err != nil {
		return registry.Dataset{}, err
	}
	if _, err := s.GetDevice(ctx, d.DeviceID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return registry.Dataset{}, fmt.Errorf("%w: device does not exist", registry.ErrInvalid)
		}
		return registry.Dataset{}, err
	}
	d.ID = id.New()
	d.OriginControllerID = s.controllerID
	err := s.tx(ctx, func(tx *sql.Tx) error {
		ts := now()
		_, err := tx.ExecContext(ctx, `INSERT INTO datasets (id, origin_controller_id, device_id, name, path, importance, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?)`, d.ID, d.OriginControllerID, d.DeviceID, d.Name, d.Path, d.Importance, ts, ts)
		if err != nil {
			return err
		}
		return s.log(ctx, tx, "dataset", d.ID, "insert", map[string]string{"id": d.ID, "name": d.Name, "device_id": d.DeviceID, "path": d.Path})
	})
	if err != nil {
		return registry.Dataset{}, err
	}
	return s.GetDataset(ctx, d.ID)
}

func (s *Store) UpdateDataset(ctx context.Context, d registry.Dataset) (registry.Dataset, error) {
	if d.ID == "" {
		return registry.Dataset{}, fmt.Errorf("%w: dataset id is required", registry.ErrInvalid)
	}
	if err := registry.ValidateDataset(&d); err != nil {
		return registry.Dataset{}, err
	}
	if _, err := s.GetDevice(ctx, d.DeviceID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return registry.Dataset{}, fmt.Errorf("%w: device does not exist", registry.ErrInvalid)
		}
		return registry.Dataset{}, err
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE datasets SET device_id=?, name=?, path=?, importance=?, updated_at=? WHERE id=?`,
			d.DeviceID, d.Name, d.Path, d.Importance, now(), d.ID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return ErrNotFound
		}
		return s.log(ctx, tx, "dataset", d.ID, "update", map[string]string{"id": d.ID, "name": d.Name, "device_id": d.DeviceID, "path": d.Path})
	})
	if err != nil {
		return registry.Dataset{}, err
	}
	return s.GetDataset(ctx, d.ID)
}

func (s *Store) GetDataset(ctx context.Context, id string) (registry.Dataset, error) {
	d, err := scanDataset(s.db.QueryRowContext(ctx, `SELECT id, origin_controller_id, device_id, name, path, importance, created_at, updated_at FROM datasets WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return registry.Dataset{}, ErrNotFound
	}
	return d, err
}

func (s *Store) ListDatasets(ctx context.Context) ([]registry.Dataset, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, origin_controller_id, device_id, name, path, importance, created_at, updated_at FROM datasets ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []registry.Dataset{}
	for rows.Next() {
		d, err := scanDataset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) DeleteDataset(ctx context.Context, id string) error {
	if err := s.DestructiveAllowed(ctx); err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		d, err := scanDataset(tx.QueryRowContext(ctx, `SELECT id, origin_controller_id, device_id, name, path, importance, created_at, updated_at FROM datasets WHERE id=?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		copies, err := listCopiesTx(ctx, tx, id)
		if err != nil {
			return err
		}
		for _, c := range copies {
			if _, err := tx.ExecContext(ctx, `DELETE FROM dataset_copies WHERE id=?`, c.ID); err != nil {
				return err
			}
			if err := s.log(ctx, tx, "dataset_copy", c.ID, "delete", map[string]string{"id": c.ID, "dataset_id": c.DatasetID, "kind": c.Kind}); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM datasets WHERE id=?`, id); err != nil {
			return err
		}
		return s.log(ctx, tx, "dataset", id, "delete", map[string]string{"id": d.ID, "name": d.Name})
	})
}

func (s *Store) CreateCopy(ctx context.Context, c registry.Copy) (registry.Copy, error) {
	if err := registry.ValidateCopy(&c); err != nil {
		return registry.Copy{}, err
	}
	if _, err := s.GetDataset(ctx, c.DatasetID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return registry.Copy{}, fmt.Errorf("%w: dataset does not exist", registry.ErrInvalid)
		}
		return registry.Copy{}, err
	}
	c.ID = id.New()
	c.OriginControllerID = s.controllerID
	err := s.tx(ctx, func(tx *sql.Tx) error {
		ts := now()
		_, err := tx.ExecContext(ctx, `INSERT INTO dataset_copies (id, origin_controller_id, dataset_id, kind, location, last_verified, notes, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, c.ID, c.OriginControllerID, c.DatasetID, c.Kind, c.Location, c.LastVerified, c.Notes, ts, ts)
		if err != nil {
			return err
		}
		return s.log(ctx, tx, "dataset_copy", c.ID, "insert", map[string]string{"id": c.ID, "dataset_id": c.DatasetID, "kind": c.Kind, "location": c.Location})
	})
	if err != nil {
		return registry.Copy{}, err
	}
	return s.GetCopy(ctx, c.ID)
}

func (s *Store) UpdateCopy(ctx context.Context, c registry.Copy) (registry.Copy, error) {
	if c.ID == "" {
		return registry.Copy{}, fmt.Errorf("%w: copy id is required", registry.ErrInvalid)
	}
	if err := registry.ValidateCopy(&c); err != nil {
		return registry.Copy{}, err
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE dataset_copies SET kind=?, location=?, last_verified=?, notes=?, updated_at=? WHERE id=?`,
			c.Kind, c.Location, c.LastVerified, c.Notes, now(), c.ID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return ErrNotFound
		}
		return s.log(ctx, tx, "dataset_copy", c.ID, "update", map[string]string{"id": c.ID, "kind": c.Kind, "location": c.Location})
	})
	if err != nil {
		return registry.Copy{}, err
	}
	return s.GetCopy(ctx, c.ID)
}

func (s *Store) GetCopy(ctx context.Context, id string) (registry.Copy, error) {
	c, err := scanCopy(s.db.QueryRowContext(ctx, `SELECT id, origin_controller_id, dataset_id, kind, location, last_verified, notes, created_at, updated_at FROM dataset_copies WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return registry.Copy{}, ErrNotFound
	}
	return c, err
}

func (s *Store) ListCopies(ctx context.Context, datasetID string) ([]registry.Copy, error) {
	return listCopiesQ(ctx, s.db, datasetID)
}

func (s *Store) DeleteCopy(ctx context.Context, id string) error {
	if err := s.DestructiveAllowed(ctx); err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		c, err := scanCopy(tx.QueryRowContext(ctx, `SELECT id, origin_controller_id, dataset_id, kind, location, last_verified, notes, created_at, updated_at FROM dataset_copies WHERE id=?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM dataset_copies WHERE id=?`, id); err != nil {
			return err
		}
		return s.log(ctx, tx, "dataset_copy", id, "delete", map[string]string{"id": c.ID, "dataset_id": c.DatasetID, "kind": c.Kind})
	})
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func listCopiesQ(ctx context.Context, q queryer, datasetID string) ([]registry.Copy, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, origin_controller_id, dataset_id, kind, location, last_verified, notes, created_at, updated_at
		FROM dataset_copies WHERE dataset_id=? ORDER BY created_at, id`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []registry.Copy{}
	for rows.Next() {
		c, err := scanCopy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func listCopiesTx(ctx context.Context, tx *sql.Tx, datasetID string) ([]registry.Copy, error) {
	return listCopiesQ(ctx, tx, datasetID)
}

func scanDataset(row scanner) (registry.Dataset, error) {
	var d registry.Dataset
	var created, updated string
	err := row.Scan(&d.ID, &d.OriginControllerID, &d.DeviceID, &d.Name, &d.Path, &d.Importance, &created, &updated)
	if err != nil {
		return registry.Dataset{}, err
	}
	d.CreatedAt, err = parseTime(created)
	if err != nil {
		return registry.Dataset{}, err
	}
	d.UpdatedAt, err = parseTime(updated)
	return d, err
}

func scanCopy(row scanner) (registry.Copy, error) {
	var c registry.Copy
	var created, updated string
	err := row.Scan(&c.ID, &c.OriginControllerID, &c.DatasetID, &c.Kind, &c.Location, &c.LastVerified, &c.Notes, &created, &updated)
	if err != nil {
		return registry.Copy{}, err
	}
	c.CreatedAt, err = parseTime(created)
	if err != nil {
		return registry.Copy{}, err
	}
	c.UpdatedAt, err = parseTime(updated)
	return c, err
}
