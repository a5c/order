package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/a5c/order/internal/auth"
	"github.com/a5c/order/internal/id"
	"github.com/a5c/order/internal/registry"
	"github.com/a5c/order/internal/telemetry"
)

const sessionTTL = 14 * 24 * time.Hour

// CreateUser inserts the first admin. A second call returns ErrSetupExists.
func (s *Store) CreateUser(ctx context.Context, username, password string) error {
	username, err := registry.ValidateUsername(username)
	if err != nil {
		return err
	}
	n, err := s.UserCount(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return ErrSetupExists
	}
	hash, err := auth.HashPassword(password, auth.DefaultCost)
	if err != nil {
		return err
	}
	uid := id.New()
	return s.tx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrSetupExists
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, origin_controller_id, username, password_hash, created_at) VALUES (?,?,?,?,?)`,
			uid, s.controllerID, username, hash, now()); err != nil {
			return err
		}
		return s.log(ctx, tx, "user", uid, "insert", map[string]string{"id": uid, "username": username})
	})
}

// Login checks the password and returns a new session token.
func (s *Store) Login(ctx context.Context, username, password string) (token string, expires time.Time, err error) {
	username = strings.TrimSpace(username)
	var uid, hash string
	qerr := s.db.QueryRowContext(ctx, `SELECT id, password_hash FROM users WHERE username = ? COLLATE NOCASE`, username).Scan(&uid, &hash)
	missing := errors.Is(qerr, sql.ErrNoRows)
	if qerr != nil && !missing {
		return "", time.Time{}, qerr
	}
	if err := auth.CheckPassword(hash, password, missing); err != nil {
		return "", time.Time{}, ErrBadCredentials
	}
	token, err = auth.NewSessionToken()
	if err != nil {
		return "", time.Time{}, err
	}
	expires = time.Now().UTC().Add(sessionTTL)
	sid := id.New()
	_, err = s.db.ExecContext(ctx, `INSERT INTO sessions (id, user_id, token_hash, expires_at, created_at) VALUES (?,?,?,?,?)`,
		sid, uid, auth.HashToken(token), expires.Format(timeLayout), now())
	if err != nil {
		return "", time.Time{}, err
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now())
	return token, expires, nil
}

// UserForSession returns the username for a raw session token.
func (s *Store) UserForSession(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", ErrBadCredentials
	}
	var username, exp string
	err := s.db.QueryRowContext(ctx, `SELECT u.username, s.expires_at FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token_hash = ?`,
		auth.HashToken(token)).Scan(&username, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrBadCredentials
	}
	if err != nil {
		return "", err
	}
	t, err := parseTime(exp)
	if err != nil || time.Now().After(t) {
		return "", ErrBadCredentials
	}
	return username, nil
}

// Logout deletes the session for a raw token.
func (s *Store) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, auth.HashToken(token))
	return err
}

// IssuedToken is a one-time credential shown to the admin.
type IssuedToken struct {
	ID        string    `json:"id"`
	Token     string    `json:"token"`
	Label     string    `json:"label"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CreateEnrollmentToken stores only the hash and returns the plaintext once.
func (s *Store) CreateEnrollmentToken(ctx context.Context, label string, ttl time.Duration) (IssuedToken, error) {
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	if ttl > 90*24*time.Hour {
		ttl = 90 * 24 * time.Hour
	}
	plain, err := auth.NewEnrollmentToken()
	if err != nil {
		return IssuedToken{}, err
	}
	tok := IssuedToken{
		ID:        id.New(),
		Token:     plain,
		Label:     strings.TrimSpace(label),
		ExpiresAt: time.Now().UTC().Add(ttl),
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO enrollment_tokens (id, origin_controller_id, token_hash, label, expires_at, created_at) VALUES (?,?,?,?,?,?)`,
			tok.ID, s.controllerID, auth.HashToken(plain), tok.Label, tok.ExpiresAt.Format(timeLayout), now())
		if err != nil {
			return err
		}
		return s.log(ctx, tx, "enrollment_token", tok.ID, "insert", map[string]string{"id": tok.ID, "label": tok.Label})
	})
	return tok, err
}

// EnrollAgent consumes an enrollment token and returns an agent credential.
func (s *Store) EnrollAgent(ctx context.Context, enrollmentToken, hostname string) (agentID, agentToken string, err error) {
	hostname = strings.TrimSpace(hostname)
	if hostname == "" {
		hostname = "unknown"
	}
	agentToken, err = auth.NewAgentToken()
	if err != nil {
		return "", "", err
	}
	agentID = id.New()
	err = s.tx(ctx, func(tx *sql.Tx) error {
		var tid, exp string
		var used sql.NullString
		qerr := tx.QueryRowContext(ctx, `SELECT id, expires_at, used_at FROM enrollment_tokens WHERE token_hash = ?`, auth.HashToken(enrollmentToken)).Scan(&tid, &exp, &used)
		if errors.Is(qerr, sql.ErrNoRows) {
			return ErrEnrollment
		}
		if qerr != nil {
			return qerr
		}
		if used.Valid {
			return ErrEnrollment
		}
		expires, perr := parseTime(exp)
		if perr != nil || time.Now().After(expires) {
			return ErrEnrollment
		}
		ts := now()
		if _, err := tx.ExecContext(ctx, `UPDATE enrollment_tokens SET used_at = ? WHERE id = ? AND used_at IS NULL`, ts, tid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO agents (id, origin_controller_id, token_hash, hostname, enrolled_at) VALUES (?,?,?,?,?)`,
			agentID, s.controllerID, auth.HashToken(agentToken), hostname, ts); err != nil {
			return err
		}
		if err := s.log(ctx, tx, "enrollment_token", tid, "update", map[string]string{"id": tid, "used": "true"}); err != nil {
			return err
		}
		return s.log(ctx, tx, "agent", agentID, "insert", map[string]string{"id": agentID, "hostname": hostname})
	})
	if err != nil {
		return "", "", err
	}
	return agentID, agentToken, nil
}

// AgentIDForToken resolves an agent bearer token.
func (s *Store) AgentIDForToken(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", ErrEnrollment
	}
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM agents WHERE token_hash = ?`, auth.HashToken(token)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrEnrollment
	}
	return id, err
}

// ListAgents returns enrolled agents without credentials.
func (s *Store) ListAgents(ctx context.Context) ([]registry.Agent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, device_id, hostname, os, serial_number, last_seen_at, enrolled_at FROM agents ORDER BY enrolled_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []registry.Agent{}
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetAgent returns one agent and its latest telemetry JSON.
func (s *Store) GetAgent(ctx context.Context, id string) (registry.Agent, []byte, error) {
	var raw string
	row := s.db.QueryRowContext(ctx, `SELECT id, device_id, hostname, os, serial_number, last_seen_at, enrolled_at, telemetry_json FROM agents WHERE id=?`, id)
	var a registry.Agent
	var deviceID, seen sql.NullString
	var enrolled string
	err := row.Scan(&a.ID, &deviceID, &a.Hostname, &a.OS, &a.SerialNumber, &seen, &enrolled, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return registry.Agent{}, nil, ErrNotFound
	}
	if err != nil {
		return registry.Agent{}, nil, err
	}
	if deviceID.Valid {
		a.DeviceID = deviceID.String
	}
	if seen.Valid {
		if t, err := parseTime(seen.String); err == nil {
			a.LastSeenAt = &t
		}
	}
	a.EnrolledAt, err = parseTime(enrolled)
	if raw == "" {
		return a, nil, err
	}
	return a, []byte(raw), err
}

// IngestTelemetry stores a report and links or creates a registry device by serial.
func (s *Store) IngestTelemetry(ctx context.Context, agentID string, report telemetry.Report) error {
	raw, err := json.Marshal(report)
	if err != nil {
		return err
	}
	serial := ""
	if report.SerialAvailable {
		serial = registry.NormalizeSerial(report.SerialNumber)
	}
	return s.tx(ctx, func(tx *sql.Tx) error {
		var deviceID sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT device_id FROM agents WHERE id = ?`, agentID).Scan(&deviceID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		linked := ""
		if deviceID.Valid {
			linked = deviceID.String
		}
		if linked == "" {
			devID, created, err := s.ensureDeviceForReport(ctx, tx, serial, report)
			if err != nil {
				return err
			}
			linked = devID
			if created {
				if err := s.log(ctx, tx, "device", devID, "insert", map[string]string{"id": devID, "serial_number": serial, "source": "agent"}); err != nil {
					return err
				}
			}
			if err := s.log(ctx, tx, "agent", agentID, "update", map[string]string{"id": agentID, "device_id": linked}); err != nil {
				return err
			}
		} else if serial != "" {
			if err := s.fillSerialAndMACs(ctx, tx, linked, serial, report); err != nil {
				return err
			}
		} else {
			_ = s.mergeMACs(ctx, tx, linked, report)
		}
		seen := report.CollectedAt
		if seen.IsZero() {
			seen = time.Now().UTC()
		}
		_, err = tx.ExecContext(ctx, `UPDATE agents SET device_id=?, hostname=?, os=?, serial_number=?, last_seen_at=?, telemetry_json=? WHERE id=?`,
			linked, report.Hostname, report.OS, serial, seen.UTC().Format(timeLayout), string(raw), agentID)
		return err
	})
}

func (s *Store) ensureDeviceForReport(ctx context.Context, tx *sql.Tx, serial string, report telemetry.Report) (string, bool, error) {
	if serial != "" {
		d, err := findDeviceBySerialTx(ctx, tx, serial)
		if err == nil {
			_ = s.mergeMACs(ctx, tx, d.ID, report)
			return d.ID, false, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return "", false, err
		}
	}
	name := strings.TrimSpace(report.Hostname)
	if name == "" {
		name = "unnamed device"
	}
	d := registry.Device{
		Name:         name,
		Type:         inferType(report),
		SerialNumber: serial,
		MACAddresses: macsFromReport(report),
	}
	if err := registry.ValidateDevice(&d); err != nil {
		d.Name = "unnamed device"
		d.MACAddresses = nil
		if err := registry.ValidateDevice(&d); err != nil {
			return "", false, err
		}
	}
	d.ID = id.New()
	d.OriginControllerID = s.controllerID
	if err := insertDevice(ctx, tx, d); err != nil {
		return "", false, err
	}
	return d.ID, true, nil
}

func (s *Store) fillSerialAndMACs(ctx context.Context, tx *sql.Tx, deviceID, serial string, report telemetry.Report) error {
	d, err := getDeviceTx(ctx, tx, deviceID)
	if err != nil {
		return err
	}
	changed := false
	if d.SerialNumber == "" && serial != "" {
		other, err := findDeviceBySerialTx(ctx, tx, serial)
		if err == nil && other.ID != deviceID {
			// Keep the existing link. Do not steal another device's serial.
		} else if errors.Is(err, ErrNotFound) || (err == nil && other.ID == deviceID) {
			d.SerialNumber = serial
			changed = true
		} else {
			return err
		}
	}
	before := len(d.MACAddresses)
	d.MACAddresses = unionMAC(d.MACAddresses, macsFromReport(report))
	if len(d.MACAddresses) != before {
		changed = true
	}
	if !changed {
		return nil
	}
	if err := registry.ValidateDevice(&d); err != nil {
		return nil
	}
	_, err = tx.ExecContext(ctx, `UPDATE devices SET serial_number=?, mac_addresses=?, updated_at=? WHERE id=?`,
		d.SerialNumber, registry.MustJSON(d.MACAddresses), now(), deviceID)
	if err != nil {
		return err
	}
	return s.log(ctx, tx, "device", deviceID, "update", deviceLog(d))
}

func (s *Store) mergeMACs(ctx context.Context, tx *sql.Tx, deviceID string, report telemetry.Report) error {
	return s.fillSerialAndMACs(ctx, tx, deviceID, "", report)
}

func inferType(report telemetry.Report) string {
	if report.Battery.Available {
		return "laptop"
	}
	switch strings.ToLower(report.OS) {
	case "windows", "linux", "darwin":
		return "pc"
	default:
		return "other"
	}
}

func macsFromReport(report telemetry.Report) []string {
	var out []string
	for _, ifc := range report.Interfaces {
		if strings.TrimSpace(ifc.MAC) == "" {
			continue
		}
		out = append(out, ifc.MAC)
	}
	return out
}

func unionMAC(existing, extra []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range append(append([]string{}, existing...), extra...) {
		norm, err := registry.NormalizeMAC(m)
		if err != nil || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	return out
}

func scanAgent(row scanner) (registry.Agent, error) {
	var a registry.Agent
	var deviceID, seen sql.NullString
	var enrolled string
	err := row.Scan(&a.ID, &deviceID, &a.Hostname, &a.OS, &a.SerialNumber, &seen, &enrolled)
	if err != nil {
		return registry.Agent{}, err
	}
	if deviceID.Valid {
		a.DeviceID = deviceID.String
	}
	if seen.Valid {
		if t, err := parseTime(seen.String); err == nil {
			a.LastSeenAt = &t
		}
	}
	a.EnrolledAt, err = parseTime(enrolled)
	return a, err
}
