ALTER TABLE datasets ADD COLUMN repository_id TEXT NOT NULL DEFAULT '';
ALTER TABLE datasets ADD COLUMN backup_time TEXT NOT NULL DEFAULT '';

CREATE TABLE repositories (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  name TEXT NOT NULL,
  engine TEXT NOT NULL DEFAULT 'kopia',
  kind TEXT NOT NULL DEFAULT 'filesystem',
  path TEXT NOT NULL,
  password_ref TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE jobs (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('backup', 'verify', 'restore')),
  status TEXT NOT NULL CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
  dataset_id TEXT NOT NULL,
  repository_id TEXT NOT NULL,
  device_id TEXT NOT NULL,
  snapshot_id TEXT NOT NULL DEFAULT '',
  restore_path TEXT NOT NULL DEFAULT '',
  agent_id TEXT NOT NULL DEFAULT '',
  lease_until_ms INTEGER NOT NULL DEFAULT 0,
  attempt INTEGER NOT NULL DEFAULT 0,
  progress_files INTEGER NOT NULL DEFAULT 0,
  progress_bytes INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  log TEXT NOT NULL DEFAULT '',
  result_snapshot_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  started_at TEXT NOT NULL DEFAULT '',
  finished_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_jobs_claim ON jobs(status, device_id, created_at);

CREATE TABLE snapshots (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  dataset_id TEXT NOT NULL,
  repository_id TEXT NOT NULL,
  job_id TEXT NOT NULL,
  engine_snapshot_id TEXT NOT NULL,
  source_path TEXT NOT NULL DEFAULT '',
  file_count INTEGER NOT NULL DEFAULT 0,
  size_bytes INTEGER NOT NULL DEFAULT 0,
  verified_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE INDEX idx_snapshots_dataset ON snapshots(dataset_id, created_at);
