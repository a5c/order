# Order specification (v0.1)

Order is a self-hosted manager for one homelab administrator's devices and data. Backup is one feature of that manager, not the whole product. For every device and dataset the controller should be able to answer: what is it, where does it live, how many copies exist, and would the admin survive losing this disk.

v0.1 is the first runnable cut. It is a single controller plus a device agent, a registry, a coverage grade, and a cold restore of the controller itself. It does not run backups, replicate to a second controller, or speak MCP.

Order is a new program. It is informed by the earlier Preserve controller (WAL SQLite, numbered migrations, an age vault, SQLite's online backup API, enrollment tokens, and destructive actions off by default) and it does not carry Preserve's temporary login bypass.

## Binaries

| Binary | Role |
|---|---|
| `cmd/orderd` | Controller, REST API, and embedded dashboard |
| `cmd/order-agent` | Enrolls with a one-time token and reports telemetry |
| `cmd/order-recover` | Verifies and restores an age-encrypted self-backup with no controller running |

Shared code lives in `internal/`. The dashboard source lives in `web/` and is embedded into `orderd` from `internal/webui/dist` at build time. Build output is not committed. `make web` produces it.

All three binaries are pure Go (`CGO_ENABLED=0`). SQLite is `modernc.org/sqlite` in WAL mode, with plain SQL and no loadable extensions.

## Processes in v0.1

```
browser  --cookie-->  orderd  --SQLite-->  order.db
order-agent --bearer--> orderd
order-recover --age file--> empty data directory
```

`orderd` with no arguments serves. The default listen address is `127.0.0.1:7443` with a self-signed ECDSA P-256 certificate generated on first run (`cert.pem`, `key.pem`). `--http` serves plain HTTP and is rejected unless the address is loopback. `--tls` forces HTTPS.

The data directory is chosen in this order:

1. `--data-dir` or `ORDER_DATA_DIR`
2. On Windows, `%ProgramData%\Order` when that path can be created and written
3. For root on Unix, `/var/lib/order` when writable
4. Otherwise `$XDG_DATA_HOME/order` or `~/.local/share/order`
5. `order-data` next to the executable

The agent uses `%ProgramData%\Order\agent` on Windows, `~/.local/share/order-agent` elsewhere, or `agent-data` next to the executable.

## Identity and authority

There is one human role in v0.1: the admin. The first account is created by the setup page or by `orderd init-admin`. The password is bcrypt (`golang.org/x/crypto/bcrypt`, default cost) and must be at least 10 characters. Sessions are random tokens stored as SHA-256 hashes, sent in an `HttpOnly` `SameSite=Lax` cookie named `order_session`. The cookie is `Secure` when the listener is HTTPS. Cookie-authenticated mutations must send `X-Order-Client: dashboard`, which a cross-site form cannot set.

There is no configuration flag that skips authentication.

Enrollment tokens (`oe_…`) are single-use, stored as SHA-256 hashes, and expire. `order-agent enroll` exchanges one for an agent credential (`oa_…`). Reports use `Authorization: Bearer`. Loopback HTTPS skips certificate verification unless `--strict-tls` is set, because the certificate is self-signed. Any other host requires a trusted certificate or an explicit `--insecure`.

Destructive operations (deleting a device, dataset, or copy) return 403 until `destructive_operations_enabled` is set true by an authenticated admin. The controller also refuses them unless its role is `primary`. v0.1 always bootstraps as primary. The column exists so a future secondary can run the same binary and refuse deletes.

## Data model

SQLite file: `order.db` in the data directory. Journal mode WAL, `synchronous=FULL`, foreign keys on, one connection per process. Schema is applied from numbered files in `internal/storage/migrations`. Each file's SHA-256 is stored in `schema_migrations`. A changed file for an already-applied version refuses to open.

Every authored row carries `origin_controller_id`, the ULID of the controller that wrote it. Identifiers are ULIDs so two controllers can later merge without a shared integer sequence.

### change_log

Append-only. `BEFORE UPDATE` and `BEFORE DELETE` triggers abort. Columns: `seq` (monotonic per database), `id` (ULID), `origin_controller_id`, `entity_type`, `entity_id`, `op` (`insert`, `update`, `delete`), `payload` (JSON, never a password hash, token, or vault value), `created_at`.

High-frequency telemetry updates the agent row and does **not** append a change-log entry on every sample. Registry writes, enrollment, settings, and link changes do. A later sync design can add a compacted liveness record. v0.1 does not ship that replication.

### Tables

- `controllers` — `id`, `role` (`primary` or `secondary`), `name`, `created_at`
- `settings` — `controller_id`, `destructive_operations_enabled` (`false` by default)
- `users`, `sessions`
- `enrollment_tokens` — hash, label, expiry, `used_at`
- `devices` — name, type, manufacturer, model, serial, IMEI, MAC addresses (JSON), other identifiers (JSON), purchase date, price, currency, vendor, warranty end, insurance provider, policy number, insurance end, notes. Non-empty serial numbers are unique case-insensitively.
- `agents` — credential hash, optional `device_id`, hostname, OS, serial, last seen, latest telemetry JSON
- `datasets` — name, device, path, importance (`critical`, `high`, `normal`, `low`)
- `dataset_copies` — kind (`backup`, `cloud`, `cold-drive`, `archive`), location, last verified date, notes

Policy numbers may be plain text or a `secret://name` reference. The value lives in the age vault, not in SQLite.

Dates are `YYYY-MM-DD`. A warranty or insurance date that is today through 30 days ahead is `ending`. A date before today is `expired`. Later dates produce no warning.

## Coverage grade

The live dataset counts as one copy on the `live` medium.

| Kind | Extra copy | Extra medium | Offsite / offline |
|---|---|---|---|
| `backup` | yes | yes | no (treated as onsite) |
| `cloud` | yes | yes | yes |
| `cold-drive` | yes | yes | yes |
| `archive` | yes | yes | yes |

The grade needs 3 copies, 2 media, and at least one offsite copy.

| Criteria met | Code |
|---|---|
| 3 | `3-2-1` |
| 2 | `partial` |
| 1 | `at-risk` |
| 0 | `unprotected` |

## Backups (v0.2)

The controller queues jobs. The agent that is linked to the dataset's device claims a job with a 60-second lease, runs Kopia 0.23.1 locally, and posts progress and a terminal status. Heartbeats extend the lease. If the lease expires, the job is queued again until three attempts, then failed. Progress is not written to the change log; enqueue and completion are.

A repository is a Kopia filesystem path the agent can write (local folder, external drive, or UNC share) plus a password stored as `secret://kopia-<id>` in the age vault. The password is included only in the claim response. SFTP is not implemented. The agent looks for `kopia` / `kopia.exe` next to itself, then on `PATH`, then at `--kopia`. The version string must be `0.23.1`.

`Back up now` creates a snapshot. `Verify` runs `kopia snapshot verify` (5% of files downloaded, plus the structural check). `Restore` restores into a missing or empty directory and refuses any other target, including when destructive operations are enabled. A successful backup inserts a `backup` copy at `kopia://<name> <path>`. A successful verify sets that copy's last-verified date. The 3-2-1 grade is computed from the copy list, so it updates on the next read.

`backup_time` on a dataset (`HH:MM`, controller local time) queues at most one successful backup per local day while the controller is running. The agent still has to be running to claim it.

## Agent telemetry

`order-agent run` collects on an interval (default 60s) and POSTs `/api/v1/agent/report`. `run --once` sends a single report.

Collected fields:

- hostname, OS, platform, kernel, uptime
- every interface: name, MAC, MTU, up/down, all IPv4 and IPv6 addresses, gateway and DNS where the platform exposes them
- every non-pseudo volume: total, used, free; a volume whose usage cannot be read is listed with `available: false`
- battery percent and charging state when a battery exists
- temperatures in Celsius when a sensor answers
- BIOS / SMBIOS serial number

Collection uses `gopsutil` (pure Go). On Linux, serial comes from DMI sysfs, battery from `/sys/class/power_supply`, routes from `/proc/net/route` and `/proc/net/ipv6_route`, DNS from `/etc/resolv.conf`, temperatures from hwmon via gopsutil. On Windows, serial, battery, temperatures, default routes, and DNS come from one PowerShell CIM/Net query (WMI), and the parsers for that JSON are unit-tested. A missing sensor sets `available: false` or an empty temperature list. It is not an error and it does not fail the report.

On ingest, an agent with no device is linked to an existing device with the same serial, or a device is created (name = hostname, type = `laptop` when a battery is present, otherwise `pc`). MAC addresses from the report are merged into the device. An admin-set serial is not overwritten.

## Secrets

`internal/secrets` keeps an X25519 age identity (`identity.txt`) and an encrypted JSON map (`vault.age`) in the data directory. `orderd vault-set` and `vault-list` manage names. The API can store and resolve values for a signed-in admin. Values are not written to the change log.

## Self-backup

`orderd self-backup --output FILE --passphrase-file FILE` (or `ORDER_BACKUP_PASSPHRASE`):

1. SQLite online backup API (`sqlite3_backup_init/step/finish`), not a copy of the live file
2. `PRAGMA integrity_check` and `foreign_key_check` on the snapshot
3. ZIP of `sqlite.db`, `config.json`, `identity.txt`, `vault.age`, and `manifest.json`
4. SHA-256 and size of each payload file recorded in the manifest
5. age passphrase encryption (scrypt, library default work factor) of the ZIP

The passphrase must be at least 12 characters. The output file must not already exist. The passphrase is not stored in the bundle. The age identity is inside the bundle so the restored vault still opens. Someone who has only the bundle still needs the passphrase.

`order-recover verify` decrypts, checks paths (no `..`, no absolute names, allow-list of file names, size cap), checks the manifest hashes, and runs the SQLite integrity checks.

`order-recover restore --target DIR` does the same and then writes `order.db`, `config.json` (with `data_dir` rewritten to the target), `identity.txt`, and `vault.age`. The target must be missing or an empty directory. A non-empty target is refused and nothing is written. TLS certificates are not restored; the next `orderd` start generates a new pair.

## HTTP API

Base path `/api/v1`. The OpenAPI 3.0 document is served at `GET /api/v1/openapi.yaml` with no authentication, so a later assistant can read the contract. Everything else except `health`, `meta`, `setup`, `login`, and `agent/enroll` requires a session or an agent bearer token.

The dashboard is a React 19 + Vite hash router served from `/`. It is styled in the spirit of the old Semantic UI dashboard (inverted menu, segments, celled tables, colored labels) without taking a runtime dependency on that library.

## Primary and secondary, designed but not built

A later secondary controller runs this same binary on a small VPS, reachable over Tailscale or WireGuard. It is a hot copy of the catalog for the case where the homelab is down. It is not a second writer.

Planned rules, already reflected in the schema:

- Each controller has a ULID and a role.
- Mutations record `origin_controller_id` and a change-log row with its own ULID.
- Sync is pull of `change_log` where `seq` is past a watermark, applied idempotently by change id. The log cannot be updated or deleted, so a replica can detect a rewritten history.
- Only the primary may perform destructive actions. A secondary that receives a delete forwards it or refuses it. v0.1 has no forwarder; the role check is already in the delete path.
- The primary is the leader. There is no multi-leader mode. Conflicts are not merged in v0.1 because there is only one writer.
- Telemetry stays local until a compacted liveness record is defined. Shipping every sample through the change log would dominate the replica.

No network sync, lease, or witness is implemented.

## Roadmap

1. **Kopia backups and verification.** Done in v0.2 for filesystem repositories, manual backup, verify, and restore to an empty folder. Still open: SFTP and other storage backends, retention editing, and pruning.
2. **MCP server and scoped tokens.** An MCP server beside the REST API, with tokens that can read the catalog without being allowed to enable destructive operations or read vault values.
3. **Secondary controller sync.** Tailscale/WireGuard transport, watermark pull of `change_log`, and a primary-only gate for deletes that already exists in the schema.
4. **Cold and archive planning.** Turn the hand-entered `cold-drive` and `archive` copies into a schedule: where the drive is, when it was written, when it should be read back.
5. **Packages.** Linux, macOS, and QNAP builds of the same `CGO_ENABLED=0` binaries. v0.1 is verified as a Linux build plus a Windows amd64 cross-compile.

Explicitly out of scope for v0.1: backup execution, prune, notifications, multi-user roles, non-loopback exposure by default, Windows service installation, and replication.
