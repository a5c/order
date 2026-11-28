CREATE TABLE controllers (
  id TEXT PRIMARY KEY,
  role TEXT NOT NULL CHECK (role IN ('primary', 'secondary')),
  name TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE change_log (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  id TEXT NOT NULL UNIQUE,
  origin_controller_id TEXT NOT NULL,
  entity_type TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  op TEXT NOT NULL CHECK (op IN ('insert', 'update', 'delete')),
  payload TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX idx_change_log_origin_seq ON change_log(origin_controller_id, seq);

CREATE TRIGGER change_log_no_update
BEFORE UPDATE ON change_log
BEGIN
  SELECT RAISE(ABORT, 'change_log is append-only');
END;

CREATE TRIGGER change_log_no_delete
BEFORE DELETE ON change_log
BEGIN
  SELECT RAISE(ABORT, 'change_log is append-only');
END;

CREATE TABLE users (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  username TEXT NOT NULL COLLATE NOCASE UNIQUE,
  password_hash TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE enrollment_tokens (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  label TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL,
  used_at TEXT,
  created_at TEXT NOT NULL
);

CREATE TABLE devices (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  name TEXT NOT NULL,
  type TEXT NOT NULL,
  manufacturer TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  serial_number TEXT NOT NULL DEFAULT '',
  imei TEXT NOT NULL DEFAULT '',
  mac_addresses TEXT NOT NULL DEFAULT '[]',
  other_identifiers TEXT NOT NULL DEFAULT '[]',
  purchase_date TEXT NOT NULL DEFAULT '',
  price TEXT NOT NULL DEFAULT '',
  currency TEXT NOT NULL DEFAULT '',
  vendor TEXT NOT NULL DEFAULT '',
  warranty_end TEXT NOT NULL DEFAULT '',
  insurance_provider TEXT NOT NULL DEFAULT '',
  policy_number TEXT NOT NULL DEFAULT '',
  insurance_end TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_devices_serial_unique
  ON devices(lower(serial_number))
  WHERE serial_number <> '';

CREATE TABLE agents (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  device_id TEXT REFERENCES devices(id) ON DELETE SET NULL,
  token_hash TEXT NOT NULL UNIQUE,
  hostname TEXT NOT NULL DEFAULT '',
  os TEXT NOT NULL DEFAULT '',
  serial_number TEXT NOT NULL DEFAULT '',
  last_seen_at TEXT,
  telemetry_json TEXT NOT NULL DEFAULT '',
  enrolled_at TEXT NOT NULL
);

CREATE INDEX idx_agents_device ON agents(device_id);

CREATE TABLE datasets (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  device_id TEXT NOT NULL REFERENCES devices(id),
  name TEXT NOT NULL,
  path TEXT NOT NULL,
  importance TEXT NOT NULL CHECK (importance IN ('critical', 'high', 'normal', 'low')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE dataset_copies (
  id TEXT PRIMARY KEY,
  origin_controller_id TEXT NOT NULL,
  dataset_id TEXT NOT NULL REFERENCES datasets(id),
  kind TEXT NOT NULL CHECK (kind IN ('backup', 'cloud', 'cold-drive', 'archive')),
  location TEXT NOT NULL,
  last_verified TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX idx_copies_dataset ON dataset_copies(dataset_id);
