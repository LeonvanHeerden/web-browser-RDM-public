---
id: updates-backup
title: Updates, backups and installation
section: Administration
order: 170
summary: One-click signed updates, what to back up, running WRM as a service, in Docker and behind a reverse proxy.
keywords: update, upgrade, version, release, self-update, signature, backup, restore, database, key, service, systemd, windows service, docker, reverse proxy, nginx, https, certificate, port, install
ui: #modal-update, .app-ver
open: updates
admin: true
---
## Update
Click the version in the top bar. WRM shows what is new; administrators press **Update**: the release is downloaded, its **signature** checked, and WRM restarts with it. Without a trusted release key (for example your own fork in *Release repository* without *Release signing keys*) the update is refused, unless an administrator turns on **Allow unsigned updates** (Home level only; each such update is audited). A Docker install is updated by pulling the new image.

## Back up
Keep copies of both files next to each other:
- `remote_manager.db` (everything: connections, users, settings, history),
- `remote_manager.db.key` (the key that decrypts stored passwords and keys). **Without it stored secrets are lost.**
Copy them while WRM is stopped, or use the SQLite backup of your choice. A previous version still starts on a newer database.

## Run it
- **As a service:** `wrm -install-service` (systemd, launchd, rc.d or a Windows service).
- **Docker:** `docker compose up -d` with the file from the repository (includes guacd).
- **Reverse proxy:** pass WebSockets through; set `WRM_TRUSTED_PROXIES` to the proxy's address (for example `127.0.0.1`) so WRM sees the real client address and HTTPS; set `ai_mcp_public_url` when the outside address differs.
The README on GitHub has every option (`PORT`, `DB_PATH`, TLS, environment variables).

## Diagnose with wrm doctor
Run `wrm doctor` (or `wrm -doctor`; add `-doctor-json` for scripts) next to the installation or the service. It is read-only and safe while WRM runs: it checks the data directory, SQLite file and quick_check, the encryption key source and permissions, the web server `/healthz`, HTTPS settings and guacd reachability, and gives one fix per problem. It never prints key or password values. Exit code 1 means at least one failing check.

Administrators can run the same checks inside WRM: **Admin panel → Diagnostics** shows version, data directory, database quick_check, encryption key, web server, HTTPS and guacd with status, details and a **Fix** for every warning or failure, plus runtime information (uptime, database size, Go version, goroutines). **Run checks again** refreshes them; **Copy JSON** copies the report (never secrets). `/healthz` also reports readiness: `{"status":"ok","ready":true,"checks":{"database":"ok","encryption_key":"ok","data_dir":"ok"}}`; a missing key or data directory makes it answer 503 with `"ready":false`.
