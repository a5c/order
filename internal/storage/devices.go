package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/a5c/order/internal/id"
	"github.com/a5c/order/internal/registry"
)

const deviceCols = `id, origin_controller_id, name, type, manufacturer, model, serial_number, imei,
	mac_addresses, other_identifiers, purchase_date, price, currency, vendor, warranty_end,
	insurance_provider, policy_number, insurance_end, notes, created_at, updated_at`

func (s *Store) CreateDevice(ctx context.Context, d registry.Device) (registry.Device, error) {
	if err := registry.ValidateDevice(&d); err != nil {
		return registry.Device{}, err
	}
	d.ID = id.New()
	d.OriginControllerID = s.controllerID
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if err := insertDevice(ctx, tx, d); err != nil {
			return err
		}
		return s.log(ctx, tx, "device", d.ID, "insert", deviceLog(d))
	})
	if err != nil {
		return registry.Device{}, mapConstraint(err)
	}
	return s.GetDevice(ctx, d.ID)
}

func (s *Store) UpdateDevice(ctx context.Context, d registry.Device) (registry.Device, error) {
	if strings.TrimSpace(d.ID) == "" {
		return registry.Device{}, fmt.Errorf("%w: device id is required", registry.ErrInvalid)
	}
	if err := registry.ValidateDevice(&d); err != nil {
		return registry.Device{}, err
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		cur, err := getDeviceTx(ctx, tx, d.ID)
		if err != nil {
			return err
		}
		d.OriginControllerID = cur.OriginControllerID
		d.CreatedAt = cur.CreatedAt
		res, err := tx.ExecContext(ctx, `UPDATE devices SET name=?, type=?, manufacturer=?, model=?, serial_number=?, imei=?,
			mac_addresses=?, other_identifiers=?, purchase_date=?, price=?, currency=?, vendor=?, warranty_end=?,
			insurance_provider=?, policy_number=?, insurance_end=?, notes=?, updated_at=? WHERE id=?`,
			d.Name, d.Type, d.Manufacturer, d.Model, d.SerialNumber, d.IMEI,
			registry.MustJSON(d.MACAddresses), registry.MustJSON(d.OtherIdentifiers),
			d.PurchaseDate, d.Price, d.Currency, d.Vendor, d.WarrantyEnd,
			d.InsuranceProvider, d.PolicyNumber, d.InsuranceEnd, d.Notes, now(), d.ID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return ErrNotFound
		}
		return s.log(ctx, tx, "device", d.ID, "update", deviceLog(d))
	})
	if err != nil {
		return registry.Device{}, mapConstraint(err)
	}
	return s.GetDevice(ctx, d.ID)
}

func (s *Store) GetDevice(ctx context.Context, id string) (registry.Device, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = ?`, id)
	d, err := scanDevice(row)
	if errors.Is(err, sql.ErrNoRows) {
		return registry.Device{}, ErrNotFound
	}
	if err != nil {
		return registry.Device{}, err
	}
	s.attachAgent(ctx, &d)
	return d, nil
}

func (s *Store) ListDevices(ctx context.Context) ([]registry.Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []registry.Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []registry.Device{}
	}
	agents, err := s.ListAgents(ctx)
	if err != nil {
		return nil, err
	}
	byDevice := map[string]registry.Agent{}
	for _, a := range agents {
		if a.DeviceID == "" {
			continue
		}
		prev, ok := byDevice[a.DeviceID]
		if !ok || later(a.LastSeenAt, prev.LastSeenAt) {
			byDevice[a.DeviceID] = a
		}
	}
	for i := range out {
		if a, ok := byDevice[out[i].ID]; ok {
			out[i].AgentID = a.ID
			out[i].LastSeenAt = a.LastSeenAt
		}
	}
	return out, nil
}

func (s *Store) DeleteDevice(ctx context.Context, id string) error {
	if err := s.DestructiveAllowed(ctx); err != nil {
		return err
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		d, err := getDeviceTx(ctx, tx, id)
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM datasets WHERE device_id = ?`, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: remove this device's datasets first", ErrConflict)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id); err != nil {
			return err
		}
		return s.log(ctx, tx, "device", id, "delete", deviceLog(d))
	})
}

func (s *Store) attachAgent(ctx context.Context, d *registry.Device) {
	var aid, seen sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, last_seen_at FROM agents WHERE device_id = ? ORDER BY last_seen_at DESC LIMIT 1`, d.ID).Scan(&aid, &seen)
	if err != nil {
		return
	}
	d.AgentID = aid.String
	if seen.Valid {
		if t, err := parseTime(seen.String); err == nil {
			d.LastSeenAt = &t
		}
	}
}

func insertDevice(ctx context.Context, tx *sql.Tx, d registry.Device) error {
	ts := now()
	_, err := tx.ExecContext(ctx, `INSERT INTO devices (`+deviceCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		d.ID, d.OriginControllerID, d.Name, d.Type, d.Manufacturer, d.Model, d.SerialNumber, d.IMEI,
		registry.MustJSON(d.MACAddresses), registry.MustJSON(d.OtherIdentifiers),
		d.PurchaseDate, d.Price, d.Currency, d.Vendor, d.WarrantyEnd,
		d.InsuranceProvider, d.PolicyNumber, d.InsuranceEnd, d.Notes, ts, ts)
	return err
}

func getDeviceTx(ctx context.Context, tx *sql.Tx, id string) (registry.Device, error) {
	d, err := scanDevice(tx.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return registry.Device{}, ErrNotFound
	}
	return d, err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanDevice(row scanner) (registry.Device, error) {
	var d registry.Device
	var macJSON, idJSON, created, updated string
	err := row.Scan(&d.ID, &d.OriginControllerID, &d.Name, &d.Type, &d.Manufacturer, &d.Model, &d.SerialNumber, &d.IMEI,
		&macJSON, &idJSON, &d.PurchaseDate, &d.Price, &d.Currency, &d.Vendor, &d.WarrantyEnd,
		&d.InsuranceProvider, &d.PolicyNumber, &d.InsuranceEnd, &d.Notes, &created, &updated)
	if err != nil {
		return registry.Device{}, err
	}
	d.MACAddresses = []string{}
	d.OtherIdentifiers = []registry.Identifier{}
	_ = json.Unmarshal([]byte(macJSON), &d.MACAddresses)
	_ = json.Unmarshal([]byte(idJSON), &d.OtherIdentifiers)
	if d.MACAddresses == nil {
		d.MACAddresses = []string{}
	}
	if d.OtherIdentifiers == nil {
		d.OtherIdentifiers = []registry.Identifier{}
	}
	d.CreatedAt, err = parseTime(created)
	if err != nil {
		return registry.Device{}, err
	}
	d.UpdatedAt, err = parseTime(updated)
	return d, err
}

func deviceLog(d registry.Device) map[string]any {
	return map[string]any{
		"id": d.ID, "name": d.Name, "type": d.Type, "serial_number": d.SerialNumber,
		"manufacturer": d.Manufacturer, "model": d.Model,
	}
}

func findDeviceBySerialTx(ctx context.Context, tx *sql.Tx, serial string) (registry.Device, error) {
	d, err := scanDevice(tx.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE serial_number <> '' AND lower(serial_number) = lower(?)`, serial))
	if errors.Is(err, sql.ErrNoRows) {
		return registry.Device{}, ErrNotFound
	}
	return d, err
}

func later(a, b *time.Time) bool {
	if a == nil {
		return false
	}
	if b == nil {
		return true
	}
	return a.After(*b)
}

func mapConstraint(err error) error {
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) || errors.Is(err, registry.ErrInvalid) {
		return err
	}
	if isConstraint(err) {
		return fmt.Errorf("%w: a device with that serial number already exists", ErrConflict)
	}
	return err
}
