---
id: security
title: Security levels and posture
section: Administration
order: 155
summary: Choose Home, Business or Enterprise security, see deviations and fix weak settings with one click.
keywords: security, level, home, business, enterprise, posture, https, hardening, deviation, warnings, 2fa required, password policy, host keys, csp
ui: #modal-admin
open: admin:security
admin: true
---
**Admin panel → Security**.

## Security level
- **Home:** sensible defaults for one person or a lab.
- **Business:** HTTPS for sign-in, 2FA for administrators, stricter passwords and sessions, recordings.
- **Enterprise:** 2FA for everybody, short sessions, step-up, audit to a SIEM.
Pick it at the first start, with `wrm -security-level …`, or here (WRM shows the plan before it changes anything). `WRM_SECURITY_LEVEL` forces it.

## Posture
The page lists every setting that is weaker than the level asks (a **deviation**) with *Fix*. A deviation you keep on purpose needs a note, which is audited. The Overview tab shows security warnings too (no HTTPS, open registration, administrators without 2FA…).

## HTTPS and plain HTTP
- When WRM listens on a non-loopback address without TLS, the posture page shows a **critical** item with **Use a self-signed certificate**: it writes `HTTPS_SELF_SIGNED=1` and `HTTPS_SELF_SIGNED_HOSTS` to the service environment file and asks for a restart. Configure `HTTPS_CERT_FILE` and `HTTPS_KEY_FILE`, or put WRM behind an HTTPS reverse proxy with `WRM_TRUSTED_PROXIES`.
- With `require_https` on (Business and Enterprise force it), plain HTTP requests from other computers get a redirect page to `https://`, and API, MCP, OAuth and WebSocket calls get a JSON 403; `/api/health` and `/healthz` stay reachable for health checks, and localhost stays available.
- On first start over plain HTTP on a non-loopback listener, the first-run screen offers self-signed HTTPS (restart WRM once after setup). App instances on their own port over plain HTTP show a warning in the app dialog: enable HTTPS or use **App domain** behind an HTTPS reverse proxy.


## Service data directory
A system service keeps its database, encryption key, environment file and logs in a private directory: `%ProgramData%\WRM` on Windows, `/var/lib/wrm` on Linux/BSD and `/Library/Application Support/WRM` on macOS (`-data-dir DIR` overrides it). Windows applies a protected DACL for SYSTEM and Administrators only; Unix uses `0700`/`0600` owned by the service account. If other accounts can read or change the data, the posture shows the critical item **Service data directory**; Business and Enterprise refuse to start. Run `-install-service` again with WRM stopped to move an older installation; the old folder gets a `MOVED-TO-<dir>.txt` note. New keys of a system service are stored in `keys/wrm.key`; Windows `ENCRYPTION_KEY_DPAPI=1` protects the key file with machine-scope DPAPI.

## Good practice
- Run WRM behind HTTPS (built-in certificate or a reverse proxy).
- Back up the database **and** `remote_manager.db.key` separately.
- Keep host-key checking on and use credentials with allowed hosts.
- Use roles, teams and shares instead of sharing passwords.
