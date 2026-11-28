package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/a5c/order/internal/coverage"
	"github.com/a5c/order/internal/id"
	"github.com/a5c/order/internal/registry"
)

const (
	JobBackup  = "backup"
	JobVerify  = "verify"
	JobRestore = "restore"

	JobQueued    = "queued"
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"

	// MaxJobAttempts is how many times a lease expiry requeues a job before it fails.
	MaxJobAttempts = 3
	// JobLease is how long an agent may hold a job between heartbeats.
	JobLease  = 60 * time.Second
	maxJobLog = 48000
)

// Job is one unit of work the agent claims and runs.
type Job struct {
	ID                 string `json:"id"`
	OriginControllerID string `json:"origin_controller_id,omitempty"`
	Kind               string `json:"kind"`
	Status             string `json:"status"`
	DatasetID          string `json:"dataset_id"`
	RepositoryID       string `json:"repository_id"`
	DeviceID           string `json:"device_id"`
	SnapshotID         string `json:"snapshot_id,omitempty"`
	RestorePath        string `json:"restore_path,omitempty"`
	AgentID            string `json:"agent_id,omitempty"`
	Attempt            int    `json:"attempt"`
	ProgressFiles      int64  `json:"progress_files"`
	ProgressBytes      int64  `json:"progress_bytes"`
	Error              string `json:"error,omitempty"`
	Log                string `json:"log,omitempty"`
	ResultSnapshotID   string `json:"result_snapshot_id,omitempty"`
	CreatedAt          string `json:"created_at"`
	UpdatedAt          string `json:"updated_at"`
	StartedAt          string `json:"started_at,omitempty"`
	FinishedAt         string `json:"finished_at,omitempty"`
	LeaseUntilMS       int64  `json:"-"`
}

// SnapshotRecord is a recovery point produced by a successful backup.
type SnapshotRecord struct {
	ID               string `json:"id"`
	DatasetID        string `json:"dataset_id"`
	RepositoryID     string `json:"repository_id"`
	JobID            string `json:"job_id"`
	EngineSnapshotID string `json:"engine_snapshot_id"`
	SourcePath       string `json:"source_path"`
	FileCount        int64  `json:"file_count"`
	SizeBytes        int64  `json:"size_bytes"`
	VerifiedAt       string `json:"verified_at,omitempty"`
	CreatedAt        string `json:"created_at"`
}

// CompleteInput is the agent's terminal report for a job.
type CompleteInput struct {
	JobID      string
	Status     string
	Error      string
	SnapshotID string
	FileCount  int64
	SizeBytes  int64
}

// EnqueueJob queues a backup, verify, or restore. An already active job of the same kind is returned instead of a second one.
func (s *Store) EnqueueJob(ctx context.Context, kind, datasetID, snapshotID, restorePath string) (Job, error) {
	if kind != JobBackup && kind != JobVerify && kind != JobRestore {
		return Job{}, fmt.Errorf("%w: job kind must be backup, verify, or restore", registry.ErrInvalid)
	}
	ds, err := s.GetDataset(ctx, datasetID)
	if err != nil {
		return Job{}, err
	}
	if ds.RepositoryID == "" {
		return Job{}, fmt.Errorf("%w: dataset has no backup repository", registry.ErrInvalid)
	}
	if _, err := s.GetRepository(ctx, ds.RepositoryID); err != nil {
		return Job{}, err
	}
	restorePath = strings.TrimSpace(restorePath)
	snapshotID = strings.TrimSpace(snapshotID)
	if kind == JobRestore {
		if snapshotID == "" {
			return Job{}, fmt.Errorf("%w: restore requires a snapshot", registry.ErrInvalid)
		}
		if restorePath == "" {
			return Job{}, fmt.Errorf("%w: restore requires a target folder", registry.ErrInvalid)
		}
	}
	if kind != JobBackup && snapshotID == "" {
		latest, err := s.LatestSnapshot(ctx, datasetID)
		if err != nil {
			return Job{}, fmt.Errorf("%w: dataset has no snapshot to %s", registry.ErrInvalid, kind)
		}
		snapshotID = latest.EngineSnapshotID
	}
	if snapshotID != "" && kind != JobBackup {
		if _, err := s.snapshotByEngineID(ctx, datasetID, snapshotID); err != nil {
			return Job{}, err
		}
	}
	var existing Job
	var found bool
	err = s.tx(ctx, func(tx *sql.Tx) error {
		row := tx.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE dataset_id=? AND kind=? AND status IN ('queued','running') ORDER BY created_at LIMIT 1`, datasetID, kind)
		job, err := scanJob(row)
		if err == nil {
			existing = job
			found = true
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		existing = Job{
			ID:                 id.New(),
			OriginControllerID: s.controllerID,
			Kind:               kind,
			Status:             JobQueued,
			DatasetID:          datasetID,
			RepositoryID:       ds.RepositoryID,
			DeviceID:           ds.DeviceID,
			SnapshotID:         snapshotID,
			RestorePath:        restorePath,
		}
		ts := now()
		_, err = tx.ExecContext(ctx, `INSERT INTO jobs (id, origin_controller_id, kind, status, dataset_id, repository_id, device_id, snapshot_id, restore_path, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`, existing.ID, existing.OriginControllerID, existing.Kind, existing.Status, existing.DatasetID, existing.RepositoryID, existing.DeviceID, existing.SnapshotID, existing.RestorePath, ts, ts)
		if err != nil {
			return err
		}
		existing.CreatedAt = ts
		existing.UpdatedAt = ts
		return s.log(ctx, tx, "job", existing.ID, "insert", map[string]string{"id": existing.ID, "kind": kind, "dataset_id": datasetID, "status": JobQueued})
	})
	if err != nil {
		return Job{}, err
	}
	if found {
		return existing, nil
	}
	return existing, nil
}

// ClaimNextJob moves the oldest queued job for the agent's device to running.
func (s *Store) ClaimNextJob(ctx context.Context, agentID string, now time.Time) (Job, bool, error) {
	var job Job
	var claimed bool
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var deviceID sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT device_id FROM agents WHERE id=?`, agentID).Scan(&deviceID)
		if errors.Is(err, sql.ErrNoRows) || !deviceID.Valid || deviceID.String == "" {
			return nil
		}
		if err != nil {
			return err
		}
		row := tx.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE status=? AND device_id=? ORDER BY created_at LIMIT 1`, JobQueued, deviceID.String)
		j, err := scanJob(row)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		lease := now.Add(JobLease).UnixMilli()
		ts := now.UTC().Format(timeLayout)
		started := j.StartedAt
		if started == "" {
			started = ts
		}
		res, err := tx.ExecContext(ctx, `UPDATE jobs SET status=?, agent_id=?, lease_until_ms=?, attempt=attempt+1, started_at=?, updated_at=? WHERE id=? AND status=?`,
			JobRunning, agentID, lease, started, ts, j.ID, JobQueued)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return nil
		}
		j.Status = JobRunning
		j.AgentID = agentID
		j.Attempt++
		j.LeaseUntilMS = lease
		j.StartedAt = started
		j.UpdatedAt = ts
		job = j
		claimed = true
		return s.log(ctx, tx, "job", j.ID, "update", map[string]string{"id": j.ID, "status": JobRunning, "agent_id": agentID})
	})
	return job, claimed, err
}

// Heartbeat extends the lease and records progress. logChunk is appended.
func (s *Store) Heartbeat(ctx context.Context, agentID, jobID string, files, nbytes int64, logChunk string, now time.Time) error {
	return s.tx(ctx, func(tx *sql.Tx) error {
		j, err := lockRunning(ctx, tx, agentID, jobID)
		if err != nil {
			return err
		}
		logText := appendLog(j.Log, logChunk)
		lease := now.Add(JobLease).UnixMilli()
		_, err = tx.ExecContext(ctx, `UPDATE jobs SET progress_files=?, progress_bytes=?, log=?, lease_until_ms=?, updated_at=? WHERE id=?`,
			files, nbytes, logText, lease, now.UTC().Format(timeLayout), jobID)
		return err
	})
}

// CompleteJob finishes a running job and, on success, records the snapshot and copy.
func (s *Store) CompleteJob(ctx context.Context, agentID string, in CompleteInput, now time.Time) (Job, error) {
	if in.Status != JobSucceeded && in.Status != JobFailed {
		return Job{}, fmt.Errorf("%w: completion status must be succeeded or failed", registry.ErrInvalid)
	}
	var out Job
	err := s.tx(ctx, func(tx *sql.Tx) error {
		j, err := lockRunning(ctx, tx, agentID, in.JobID)
		if err != nil {
			return err
		}
		ts := now.UTC().Format(timeLayout)
		errMsg := strings.TrimSpace(in.Error)
		if in.Status == JobFailed && errMsg == "" {
			errMsg = "job failed"
		}
		logText := j.Log
		if errMsg != "" {
			logText = appendLog(logText, errMsg)
		}
		_, err = tx.ExecContext(ctx, `UPDATE jobs SET status=?, error=?, log=?, result_snapshot_id=?, progress_files=?, progress_bytes=?, lease_until_ms=0, finished_at=?, updated_at=? WHERE id=?`,
			in.Status, errMsg, logText, in.SnapshotID, nonNeg(in.FileCount, j.ProgressFiles), nonNeg(in.SizeBytes, j.ProgressBytes), ts, ts, j.ID)
		if err != nil {
			return err
		}
		if in.Status == JobSucceeded {
			if err := s.onJobSuccess(ctx, tx, j, in, ts); err != nil {
				return err
			}
		}
		if err := s.log(ctx, tx, "job", j.ID, "update", map[string]string{"id": j.ID, "status": in.Status}); err != nil {
			return err
		}
		updated, err := scanJob(tx.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id=?`, j.ID))
		if err != nil {
			return err
		}
		out = updated
		return nil
	})
	return out, err
}

// ExpireLeases requeues or fails running jobs whose lease has passed.
func (s *Store) ExpireLeases(ctx context.Context, now time.Time) (requeued, failed int, err error) {
	err = s.tx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT id, attempt, log FROM jobs WHERE status=? AND lease_until_ms>0 AND lease_until_ms<?`, JobRunning, now.UnixMilli())
		if err != nil {
			return err
		}
		type item struct {
			id      string
			attempt int
			log     string
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.attempt, &it.log); err != nil {
				_ = rows.Close()
				return err
			}
			items = append(items, it)
		}
		_ = rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ts := now.UTC().Format(timeLayout)
		for _, it := range items {
			if it.attempt < MaxJobAttempts {
				_, err = tx.ExecContext(ctx, `UPDATE jobs SET status=?, agent_id='', lease_until_ms=0, updated_at=?, log=? WHERE id=?`,
					JobQueued, ts, appendLog(it.log, "lease expired; queued for retry"), it.id)
				if err != nil {
					return err
				}
				requeued++
				continue
			}
			msg := "lease expired and retry limit reached"
			_, err = tx.ExecContext(ctx, `UPDATE jobs SET status=?, error=?, lease_until_ms=0, finished_at=?, updated_at=? WHERE id=?`,
				JobFailed, msg, ts, ts, it.id)
			if err != nil {
				return err
			}
			failed++
		}
		return nil
	})
	return requeued, failed, err
}

// EnqueueDueBackups queues one daily backup for datasets whose backup_time matches now's minute.
func (s *Store) EnqueueDueBackups(ctx context.Context, now time.Time) (int, error) {
	hhmm := now.Format("15:04")
	list, err := s.ListDatasets(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		if d.BackupTime != hhmm || d.RepositoryID == "" {
			continue
		}
		skip, err := s.backupAlreadyCovered(ctx, d.ID, now)
		if err != nil {
			return n, err
		}
		if skip {
			continue
		}
		before, err := s.countJobs(ctx, d.ID, JobBackup)
		if err != nil {
			return n, err
		}
		if _, err := s.EnqueueJob(ctx, JobBackup, d.ID, "", ""); err != nil {
			return n, err
		}
		after, err := s.countJobs(ctx, d.ID, JobBackup)
		if err != nil {
			return n, err
		}
		if after > before {
			n++
		}
	}
	return n, nil
}

func (s *Store) backupAlreadyCovered(ctx context.Context, datasetID string, now time.Time) (bool, error) {
	day := now.Format("2006-01-02")
	rows, err := s.db.QueryContext(ctx, `SELECT status, created_at FROM jobs WHERE dataset_id=? AND kind=?`, datasetID, JobBackup)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var status, created string
		if err := rows.Scan(&status, &created); err != nil {
			return false, err
		}
		if status == JobQueued || status == JobRunning {
			return true, nil
		}
		if status == JobSucceeded {
			t, err := parseTime(created)
			if err == nil && t.In(now.Location()).Format("2006-01-02") == day {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

func (s *Store) countJobs(ctx context.Context, datasetID, kind string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE dataset_id=? AND kind=?`, datasetID, kind).Scan(&n)
	return n, err
}

func (s *Store) ListJobs(ctx context.Context, datasetID string) ([]Job, error) {
	q := `SELECT ` + jobCols + ` FROM jobs`
	var args []any
	if datasetID != "" {
		q += ` WHERE dataset_id=?`
		args = append(args, datasetID)
	}
	q += ` ORDER BY created_at DESC, id DESC LIMIT 20`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) GetJob(ctx context.Context, id string) (Job, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	return j, err
}

func (s *Store) ListSnapshots(ctx context.Context, datasetID string) ([]SnapshotRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, dataset_id, repository_id, job_id, engine_snapshot_id, source_path, file_count, size_bytes, verified_at, created_at
		FROM snapshots WHERE dataset_id=? ORDER BY created_at DESC, id DESC`, datasetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SnapshotRecord{}
	for rows.Next() {
		var sn SnapshotRecord
		if err := rows.Scan(&sn.ID, &sn.DatasetID, &sn.RepositoryID, &sn.JobID, &sn.EngineSnapshotID, &sn.SourcePath, &sn.FileCount, &sn.SizeBytes, &sn.VerifiedAt, &sn.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sn)
	}
	return out, rows.Err()
}

func (s *Store) LatestSnapshot(ctx context.Context, datasetID string) (SnapshotRecord, error) {
	list, err := s.ListSnapshots(ctx, datasetID)
	if err != nil {
		return SnapshotRecord{}, err
	}
	if len(list) == 0 {
		return SnapshotRecord{}, ErrNotFound
	}
	return list[0], nil
}

func (s *Store) onJobSuccess(ctx context.Context, tx *sql.Tx, j Job, in CompleteInput, ts string) error {
	ds, err := scanDataset(tx.QueryRowContext(ctx, datasetSelect+` WHERE id=?`, j.DatasetID))
	if err != nil {
		return err
	}
	repo, err := scanRepo(tx.QueryRowContext(ctx, `SELECT id, origin_controller_id, name, engine, kind, path, password_ref, created_at, updated_at FROM repositories WHERE id=?`, j.RepositoryID))
	if err != nil {
		return err
	}
	loc := kopiaLocation(repo.Name, repo.Path)
	switch j.Kind {
	case JobBackup:
		if in.SnapshotID == "" {
			return fmt.Errorf("%w: backup succeeded without a snapshot id", registry.ErrInvalid)
		}
		snID := id.New()
		_, err = tx.ExecContext(ctx, `INSERT INTO snapshots (id, origin_controller_id, dataset_id, repository_id, job_id, engine_snapshot_id, source_path, file_count, size_bytes, created_at)
			VALUES (?,?,?,?,?,?,?,?,?,?)`, snID, s.controllerID, j.DatasetID, j.RepositoryID, j.ID, in.SnapshotID, ds.Path, in.FileCount, in.SizeBytes, ts)
		if err != nil {
			return err
		}
		if err := s.log(ctx, tx, "snapshot", snID, "insert", map[string]string{"id": snID, "dataset_id": j.DatasetID, "engine_snapshot_id": in.SnapshotID}); err != nil {
			return err
		}
		return s.upsertBackupCopy(ctx, tx, j.DatasetID, loc, "", "Recorded by Kopia backup "+in.SnapshotID)
	case JobVerify:
		day := ts
		if len(ts) >= 10 {
			day = ts[:10]
		}
		if _, err := tx.ExecContext(ctx, `UPDATE snapshots SET verified_at=? WHERE dataset_id=? AND engine_snapshot_id=?`, ts, j.DatasetID, j.SnapshotID); err != nil {
			return err
		}
		return s.upsertBackupCopy(ctx, tx, j.DatasetID, loc, day, "Verified by Kopia")
	default:
		return nil
	}
}

func kopiaLocation(name, path string) string {
	return "kopia://" + name + " " + path
}

func (s *Store) upsertBackupCopy(ctx context.Context, tx *sql.Tx, datasetID, location, verified, notes string) error {
	var copyID string
	err := tx.QueryRowContext(ctx, `SELECT id FROM dataset_copies WHERE dataset_id=? AND kind=? AND location=?`, datasetID, coverage.KindBackup, location).Scan(&copyID)
	ts := now()
	if errors.Is(err, sql.ErrNoRows) {
		copyID = id.New()
		_, err = tx.ExecContext(ctx, `INSERT INTO dataset_copies (id, origin_controller_id, dataset_id, kind, location, last_verified, notes, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, copyID, s.controllerID, datasetID, coverage.KindBackup, location, verified, notes, ts, ts)
		if err != nil {
			return err
		}
		return s.log(ctx, tx, "dataset_copy", copyID, "insert", map[string]string{"id": copyID, "dataset_id": datasetID, "kind": coverage.KindBackup, "location": location})
	}
	if err != nil {
		return err
	}
	if verified == "" {
		_, err = tx.ExecContext(ctx, `UPDATE dataset_copies SET notes=?, updated_at=? WHERE id=?`, notes, ts, copyID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE dataset_copies SET last_verified=?, notes=?, updated_at=? WHERE id=?`, verified, notes, ts, copyID)
	}
	if err != nil {
		return err
	}
	return s.log(ctx, tx, "dataset_copy", copyID, "update", map[string]string{"id": copyID, "dataset_id": datasetID, "last_verified": verified})
}

func (s *Store) snapshotByEngineID(ctx context.Context, datasetID, engineID string) (SnapshotRecord, error) {
	var sn SnapshotRecord
	err := s.db.QueryRowContext(ctx, `SELECT id, dataset_id, repository_id, job_id, engine_snapshot_id, source_path, file_count, size_bytes, verified_at, created_at
		FROM snapshots WHERE dataset_id=? AND engine_snapshot_id=?`, datasetID, engineID).Scan(
		&sn.ID, &sn.DatasetID, &sn.RepositoryID, &sn.JobID, &sn.EngineSnapshotID, &sn.SourcePath, &sn.FileCount, &sn.SizeBytes, &sn.VerifiedAt, &sn.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return SnapshotRecord{}, fmt.Errorf("%w: snapshot not found", registry.ErrInvalid)
	}
	return sn, err
}

func lockRunning(ctx context.Context, tx *sql.Tx, agentID, jobID string) (Job, error) {
	j, err := scanJob(tx.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id=?`, jobID))
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	if j.Status != JobRunning || j.AgentID != agentID {
		return Job{}, fmt.Errorf("%w: job is not running for this agent", ErrConflict)
	}
	return j, nil
}

func appendLog(existing, chunk string) string {
	chunk = strings.TrimSpace(chunk)
	if chunk == "" {
		return existing
	}
	if existing == "" {
		existing = chunk
	} else {
		existing = existing + "\n" + chunk
	}
	if len(existing) > maxJobLog {
		existing = existing[len(existing)-maxJobLog:]
	}
	return existing
}

func nonNeg(v, fallback int64) int64 {
	if v > 0 {
		return v
	}
	if fallback > 0 {
		return fallback
	}
	return 0
}

const jobCols = `id, origin_controller_id, kind, status, dataset_id, repository_id, device_id, snapshot_id, restore_path, agent_id, lease_until_ms, attempt, progress_files, progress_bytes, error, log, result_snapshot_id, created_at, updated_at, started_at, finished_at`

func scanJob(row scanner) (Job, error) {
	var j Job
	err := row.Scan(&j.ID, &j.OriginControllerID, &j.Kind, &j.Status, &j.DatasetID, &j.RepositoryID, &j.DeviceID, &j.SnapshotID, &j.RestorePath, &j.AgentID, &j.LeaseUntilMS, &j.Attempt, &j.ProgressFiles, &j.ProgressBytes, &j.Error, &j.Log, &j.ResultSnapshotID, &j.CreatedAt, &j.UpdatedAt, &j.StartedAt, &j.FinishedAt)
	return j, err
}
