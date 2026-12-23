---
id: security
title: Security levels and posture
section: Administration
order: 155
summary: Choose Home, Business or Enterprise security, see deviations and fix weak settings with one click.
keywords: security, level, home, business, enterprise, posture, https, hardening, deviation, warnings, 2fa required, password policy, host keys, csp, access model, install profile, personal, server, share listener, allowlist, access proxy, cloudflare access, oidc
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
The page lists every setting that is weaker than the level asks (a **deviation**) with *Fix*. A deviation you keep on purpose needs a note, which is audited. It also counts the **RDP connections that accept any certificate**: turn the option off in each of them, connect once and trust the certificate. The Overview tab shows security warnings too (no HTTPS, open registration, administrators without 2FA…). On Business and Enterprise the page also includes **JIT coverage of production connections** (`jit_production`), which counts connections tagged `env:prod` or `env:production` that no just-in-time access rule covers — see **Just-in-time access**.

## HTTPS and plain HTTP
- When WRM listens on a non-loopback address without TLS, the posture page shows a **critical** item with **Use a self-signed certificate**: it writes `HTTPS_SELF_SIGNED=1` and `HTTPS_SELF_SIGNED_HOSTS` to the service environment file and asks for a restart. Configure `HTTPS_CERT_FILE` and `HTTPS_KEY_FILE`, or put WRM behind an HTTPS reverse proxy with `WRM_TRUSTED_PROXIES`.
- With `require_https` on (Business and Enterprise force it), plain HTTP requests from other computers get a redirect page to `https://`, and API, MCP, OAuth and WebSocket calls get a JSON 403; `/api/health` and `/healthz` stay reachable for health checks, and localhost stays available.
- On first start over plain HTTP on a non-loopback listener, the first-run screen offers self-signed HTTPS (restart WRM once after setup). App instances on their own port over plain HTTP show a warning in the app dialog: enable HTTPS or use **App domain** behind an HTTPS reverse proxy.


## Installation profile and access model
The first-run screen asks where WRM runs: **personal** (your own computer) or **server** (multi-user). Existing installations infer the profile from `LISTEN_ADDR`: **server** when it is not loopback, otherwise **personal**. The profile is shown on the security posture page and can be changed in **Admin panel → Security policies → Access model**.

- **Personal:** the main interface stays on localhost. To share connections with other people, set `share_listen_addr` (the **share listener**). It always serves HTTPS (your configured certificate or a self-signed one) and only share routes: the share page, guest sign-in, share WebSockets, the share file routes and the static assets they need; every other path, including the full UI, APIs, settings, MCP, OAuth and `/.well-known`, answers 404. Even an administrator session cookie grants nothing there beyond the share. The share dialog shows links with the share listener address and offers to turn it on when it is off (restart WRM after saving).
- **Server access modes** (`access_mode`):
  - **any:** as before; HTTPS is strongly recommended (and required on Business and Enterprise).
  - **allowlist** (`access_allow_cidrs`): connections from addresses outside the comma-separated CIDRs/addresses are closed in the listener before TLS/HTTP. Loopback is always allowed for recovery. Changing the list requires step-up and a list that would lock out the current administrator's address is refused.
  - **proxy:** WRM accepts requests only from `WRM_TRUSTED_PROXIES` (an empty list, an invalid list or `WRM_TRUST_PROXY=1` trust-any mode is refused). When `cf_access_team_domain` and `cf_access_aud` are set, every request must also carry a valid `Cf-Access-Jwt-Assertion` JWT signed by Cloudflare Access (keys from `https://<team>/cdn-cgi/access/certs`, matching `aud`, `iss`, `exp` and `nbf`). Local loopback `/healthz` and `/api/health` stay reachable for diagnostics and are exempt from the assertion. Optionally, a verified assertion e-mail can sign in a user, but only through an explicitly verified linked OIDC identity of an enabled provider; unverified e-mail addresses never match.
- **Business and Enterprise** require `allowlist` or `proxy`. Without a configured path the level records a deviation instead of locking administrators out.
- The posture page shows **Installation profile**, **Share listener**, **Address allowlist**, **Access proxy sources** and **Cloudflare Access verification** checks and flags missing or unsafe configurations.

## Service data directory
A system service keeps its database, encryption key, environment file and logs in a private directory: `%ProgramData%\WRM` on Windows, `/var/lib/wrm` on Linux/BSD and `/Library/Application Support/WRM` on macOS (`-data-dir DIR` overrides it). Windows applies a protected DACL for SYSTEM and Administrators only; Unix uses `0700`/`0600` owned by the service account. If other accounts can read or change the data, the posture shows the critical item **Service data directory**; Business and Enterprise refuse to start. Run `-install-service` again with WRM stopped to move an older installation; the old folder gets a `MOVED-TO-<dir>.txt` note. New keys of a system service are stored in `keys/wrm.key`; Windows `ENCRYPTION_KEY_DPAPI=1` protects the key file with machine-scope DPAPI.

## SSH certificate authority
**Admin panel → SSH CA** lets WRM sign short-lived SSH user certificates for logins that choose **WRM SSH certificate (WRM CA)** (see the help article *SSH certificate authority (WRM CA)*). The CA private key is generated on the server, encrypted at rest, never sent to the browser or written to the audit log. Rotation keeps the old key trusted until an administrator retires it: a login offers a certificate of the active key first and one of a trusted old key only when the server refuses the first, and after *Retire* nothing is signed with the old key. Trusted public keys and the OpenSSH KRL are served to administrators; the KRL revokes a retired CA key itself, so it also covers certificates that WRM did not issue. The install helper writes `TrustedUserCAKeys`, checks with `sshd -T` that the setting holds, never replaces another CA that the server trusts, and restores the previous files on failure. Every create, rotate, retire, install and issued certificate is audited. When `ssh_ca_enabled` is on, the posture check **SSH connections with static logins** counts SSH connections that still log in with a stored password or key (a finding on Business and Enterprise).

## Good practice
- Run WRM behind HTTPS (built-in certificate or a reverse proxy).
- Back up the database **and** `remote_manager.db.key` separately, or keep the key in a key store: see *Key store and encryption key*.
- Keep host-key checking on and use credentials with allowed hosts.
- Use roles, teams and shares instead of sharing passwords.
