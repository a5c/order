# Order

Order is a self-hosted manager for one homelab administrator's devices and data. Backup is one feature. v0.1 is the first version you can copy to a Windows 10 PC and run: a controller, a device agent, a registry, a 3-2-1 coverage grade, and a cold restore of the controller itself.

The product, data model, and the primary/secondary plan are in [SPEC.md](SPEC.md). A click-by-click Windows guide is in [QUICKSTART-WINDOWS.txt](QUICKSTART-WINDOWS.txt).

## What v0.1 does

- `orderd` serves a loopback dashboard and `/api/v1`. The default is HTTPS on `127.0.0.1:7443` with a self-signed certificate created on first run. `--http` is plain HTTP and only binds a loopback address.
- First run creates an admin, either on the setup page or with `orderd init-admin`. Passwords are bcrypt. Sessions are cookies. There is no login bypass.
- The registry stores a device's name, type, manufacturer, model, serial, IMEI, MAC addresses, other identifiers, purchase, warranty, and insurance. Warranty or insurance ending within 30 days is flagged. Dates already past are flagged too.
- `order-agent enroll` takes a one-time token. `order-agent run` reports hostname, OS, uptime, interfaces, disks, battery, temperatures, and BIOS serial. Missing sensors are shown as unavailable. The agent links to a device with the same serial, or creates one.
- Datasets have a path, an importance, and recorded copies (`backup`, `cloud`, `cold-drive`, `archive`). Each dataset gets a 3-2-1 grade.
- Kopia 0.23.1 filesystem repositories: save a folder and a password (age vault), point a dataset at it, and click Back up now. The agent claims the job, runs `kopia`, and streams progress. Verify and Restore are on the same card. Restore into a non-empty folder is refused. A successful backup records a `backup` copy; a successful verify sets its last-verified date. An optional daily time queues one backup per day.
- `orderd self-backup` writes an age-encrypted bundle: SQLite online backup, config, vault, and a SHA-256 manifest. `order-recover verify` checks it. `order-recover restore --target` restores into an empty directory and refuses any other target.
- Deletes are off until an admin enables them. The OpenAPI document is `GET /api/v1/openapi.yaml`.

Rows use ULID ids and an `origin_controller_id`. An append-only `change_log` table is ready for a future secondary controller. Sync itself is not built.

## Windows

Copy `orderd.exe`, `order-agent.exe`, and `order-recover.exe` to a folder and start `orderd.exe`. The steps, including the certificate warning and SmartScreen, are in [QUICKSTART-WINDOWS.txt](QUICKSTART-WINDOWS.txt).

```
orderd.exe
order-agent.exe enroll --server https://127.0.0.1:7443 --token TOKEN
order-agent.exe run
orderd.exe self-backup --output C:\Order\order-backup.age --passphrase-file C:\Order\backup-pass.txt
order-recover.exe verify --bundle C:\Order\order-backup.age --passphrase-file C:\Order\backup-pass.txt
order-recover.exe restore --bundle C:\Order\order-backup.age --passphrase-file C:\Order\backup-pass.txt --target C:\Order\restored
```

The data directory is `%ProgramData%\Order` when that folder is writable, otherwise `order-data` next to the executable.

## Develop

Go 1.27 and Node 22. `CGO_ENABLED=0`.

```
make check
```

`make check` builds the dashboard, then runs `gofmt -l`, `go vet`, `go test ./...`, and builds the three binaries. Any failure stops the run. `make build-windows` cross-compiles `windows/amd64`.

The dashboard source is `web/`. `make web` writes `internal/webui/dist`, which `orderd` embeds. That directory is gitignored.

## Layout

```
cmd/orderd          controller
cmd/order-agent     device agent
cmd/order-recover   cold restore
internal/storage    SQLite, migrations, change log
internal/registry   device and dataset validation
internal/coverage   3-2-1 grade
internal/telemetry  collectors and Windows PowerShell parsers
internal/secrets    age vault (secret://name)
internal/selfbackup age bundle
internal/engine     Kopia interface (not implemented)
internal/api        /api/v1 and OpenAPI
web/                React dashboard
```

## Not in this version

Kopia snapshots, MCP, secondary sync, cold-drive scheduling, Linux/macOS/QNAP packages, and a Windows service wrapper. Those are the next milestones in [SPEC.md](SPEC.md).
