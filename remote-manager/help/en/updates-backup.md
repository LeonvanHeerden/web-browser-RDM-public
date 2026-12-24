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
Click the version in the top bar. WRM shows what is new; administrators press **Update**: the release is downloaded, its **signature** checked, and WRM restarts with it. Without a trusted release key (for example your own fork in *Release repository* without *Release signing keys*) the update is refused, unless an administrator turns on **Allow unsigned updates** (Home level only; each such update is audited). A Docker install is updated by pulling the new image. Before the new version changes anything, WRM copies its database and key by itself.

## Windows: WRM in its own folders
When WRM runs from a folder that other programs can change, for example *Downloads*, administrators see an offer after an upgrade, in the update window and in **Admin panel → Backups**. WRM names the places first and moves only after a confirmation:
- program: `C:\Program Files\WRM`,
- database, key, addons and recordings: `C:\ProgramData\WRM`, which only Windows and administrators can open.

Open terminals are closed, the address stays the same. A WRM that was started by hand becomes a Windows service; Windows asks for permission on the screen of that computer, so open WRM there. When something fails, WRM goes on in the old place and shows the reason. When everything works, press **Delete the old copies**.

## Back up
WRM can do this for you: a recovery file with one button, or copies that are encrypted and locked in an S3 storage. See **Protected backups and restore**. By hand:

Keep copies of both files next to each other:
- `remote_manager.db` (everything: connections, users, settings, history),
- `remote_manager.db.key` for an interactive run or user service, or `<data dir>/keys/wrm.key` for a system service (the key that decrypts stored passwords and keys). **Without it stored secrets are lost.** On Windows `ENCRYPTION_KEY_DPAPI=1` protects the generated key file with machine-scope DPAPI.
- With a key store: `encryption.key.wrapped` instead of the plain key, which needs the key store to be useful (see *Key store and encryption key*). After a key rotation make a new backup: an older one needs its old key.
Copy them while WRM is stopped, or use the SQLite backup of your choice. A previous version still starts on a newer database.

## Run it
- **As a service:** `wrm -install-service` (systemd, launchd, rc.d or a Windows service). A system service keeps its data in a private directory (`%ProgramData%\WRM` on Windows, `/var/lib/wrm` on Linux/BSD, `/Library/Application Support/WRM` on macOS; `-data-dir DIR` overrides it). Running `-install-service` again copies the database with `VACUUM INTO`, moves the key to `keys/wrm.key` and `ENCRYPTION_KEY_FILE`, writes the new environment file there and leaves `MOVED-TO-<dir>.txt` in the old folder; stop WRM first. Installing it again keeps the settings, key and database of the service: what the terminal sets wins, and the earlier file stays as `wrm.env.old` (`-service-new-settings` starts with new ones). Windows restricts the directory with a protected DACL (SYSTEM and Administrators), Unix uses `0700`/`0600` owned by the service account. Insecure permissions are shown on the Security posture page; Business and Enterprise refuse to start until they are fixed.
- **Docker:** `docker compose up -d` with the file from the repository (includes guacd).
- **Reverse proxy:** pass WebSockets through; set `WRM_TRUSTED_PROXIES` to the proxy's address (for example `127.0.0.1`) so WRM sees the real client address and HTTPS; set `ai_mcp_public_url` when the outside address differs.
The README on GitHub has every option (`PORT`, `DB_PATH`, TLS, environment variables).

## Diagnose with wrm doctor
Run `wrm doctor` (or `wrm -doctor`; add `-doctor-json` for scripts) next to the installation or the service. It is read-only and safe while WRM runs: it checks the data directory, SQLite file and quick_check, the encryption key source and permissions, the web server `/healthz`, HTTPS settings and guacd reachability, and gives one fix per problem. It never prints key or password values. Exit code 1 means at least one failing check.

Administrators can run the same checks inside WRM: **Admin panel → Diagnostics** shows version, data directory, database quick_check, encryption key, web server, HTTPS and guacd with status, details and a **Fix** for every warning or failure, plus runtime information (uptime, database size, Go version, goroutines). **Run checks again** refreshes them; **Copy JSON** copies the report (never secrets). `/healthz` also reports readiness: `{"status":"ok","ready":true,"checks":{"database":"ok","encryption_key":"ok","data_dir":"ok"}}`; a missing key or data directory makes it answer 503 with `"ready":false`.
