# Security fix plan, December 2026

This plan comes from the security audit of 2026-12-17 (`main` at v14.23.1 plus the work in progress at that date). The older review (WRM-SEC-001..065) is closed except for the items listed under P3. Work through the items **in order, one small version each**. The repository rules in [CLAUDE.md](../CLAUDE.md) apply to every item.

Status legend: `todo`, `wip`, `done` (give the PR number and version).

| ID | Severity | Item | Status |
|----|----------|------|--------|
| P0 | Decision | RDP/VNC clipboard switch in the connection sandbox (follow-up to v14.24.0) | done (v14.50.0) |
| P1 | Critical | Service data directory: ACLs, migration, key location | done (v14.45.0) |
| P2 | High | WinRM: no NTLM over plain HTTP or unverified TLS for domain accounts | done (v14.42.0) |
| P3 | Medium | Zabbix egress and token, trusted proxy list, share auto-run, self-update fail-closed | done (v14.41.0) |
| P4 | Medium | HTTPS posture and enforcement | done (v14.44.0) |
| P5 | Decision | Access model: personal installs local-only with sharing, server installs with a chosen access mode | done (v14.46.0) |
| B1-B4 | High | Gates for the unmerged branches (addon server access, network scanner, passkeys, chains) | todo |
| L1-L3 | Low | Proxy error text, Dependabot, unverified older findings | done (v14.58.0) |

## How to work on an item

1. Start from the latest `main` on a branch `claude/vX.Y.Z`.
2. **Version number:** read the top `## [X.Y.Z]` of `CHANGELOG.md` on `main` and take the next free number. A security fix that changes no defaults is a patch (`x.y.Z+1`). A new setting, a changed default or a migration is a minor (`x.Y+1.0`).
3. Write the code and its test first, then the docs commit ("vX.Y.Z: version, changelog, release notes and docs"). The version lives in `main.go` (`AppVersion`), `.github/workflows/build.yml` (`APP_VERSION`), `docker-compose.yml`, `remote-manager/build-all.sh`, the README, and the root `server.json` `"version"` (checked by `TestV135PluginManifests`).
4. Docs for every version: a new top section in CHANGELOG.md, RELEASE_NOTES.md (the previous top becomes "Included from"), README "What's new" (keep only five, move the oldest to `docs/WHATS-NEW.md`), docs/UPGRADING.md, SECURITY.md and ARCHITECTURE.md where touched, and help articles in `remote-manager/help/en` **and** `help/hr` for any UI or behaviour change.
5. Before every push, from `remote-manager/`: `gofmt -l .` (empty), `go vet ./...`, `go test -race -count=1 -timeout 45m ./...`, `node ../tools/check-ui.js`, and the `wrm-security-review` skill (gosec against its baseline, staticcheck, govulncheck, gitleaks, zizmor). Cross-build `GOOS=windows`, `GOOS=darwin GOARCH=arm64`, `GOOS=freebsd` and `GOARCH=arm` for OS-specific code. UI changes are tested in Chromium (Playwright): no console errors, Croatian texts, 390 px phone width, top bar at 1100-1920 px.
6. Open the PR against `main` following `.github/pull_request_template.md`. Leave the contributor-terms box unchecked with the note "The project owner decides on the contributor terms checkbox."
7. When every check is green and the PR is mergeable, merge it (method `merge`, expected head SHA = full 40-character SHA). The release is automatic once `APP_VERSION`, `AppVersion` and the top CHANGELOG version match. Check the release run on the tag and report the release link. If the tag's release ran on `main` instead of the tag, re-dispatch `build.yml` with `ref refs/tags/vX.Y.Z`.
8. Set the item's status in this file in the same PR. When every item is `done`, delete this file and its ROADMAP pointer in the last PR.

Never commit organisation names, internal host names or private addresses. Test fixtures use invented names (`demo-api`, `example.com`) and fake servers.

---

## P0. Clipboard switch in the connection sandbox (decision 2026-12-17)

**Decision (owner):** in the sandbox, RDP clipboard must be a switch that can be turned on or off. Existing installations that use the clipboard must keep working after the upgrade.

PR #243 was merged as v14.24.0 with `desktop_clipboard=0` as a global default, and the connection's `clipboard` option now defaults to off (`guac.go` `desktopClientOpAllowed`, `guacParams`: `settingBool("desktop_clipboard") && on("clipboard", false)`). Upgraded installations therefore lost the RDP clipboard. Fix it in the next version:

- **Setting:** keep `desktop_clipboard` (bool), but an upgraded database keeps the old behaviour. In `initDB`, if the database predates v14.24.0 (it has connections and no stored `desktop_clipboard` row), store `desktop_clipboard=1` once, as an additive migration. Installations already upgraded to v14.24.0/v14.25.0 get the same one-time fix only if the setting row was never written by an administrator (record the migration in a marker setting so it runs once). New installations start with `0`.
- **Per connection:** the connection's `clipboard` option (desktop options) is the user's switch. It is shown in the desktop connection dialog and in the desktop toolbar (on/off, takes effect on the next connect; the toolbar says so). Effective value = `desktop_clipboard` AND the connection option. The connection option default is on, so the global setting alone decides on upgraded installs.
- **Levels:** Personal leaves both free. Business and Enterprise force `desktop_clipboard=0` through `levelRules` (already in #243). An administrator can still enable it as a recorded deviation.
- **Policy visibility:** `mePayload` already sends `desktop_clipboard`. The UI greys out the toolbar switch with the reason when the administrator turned it off.
- **Same rule for `desktop_file_transfer`**, and make sure the guacd parameters `enable-drive`, `enable-printing` and `enable-sftp` follow it, not only the browser-side `file`/`put` filtering.
- **Tests:** Go test that an upgraded database (fixture with a connection and no setting row) reads `desktop_clipboard=1` and a new one `0`, and that `guacParams` sets `disable-copy`/`disable-paste` from setting AND option. `tools/test-clipboard.js` covers the toolbar switch.
- **Docs:** UPGRADING (who keeps the clipboard), help `remote-desktop.md` en/hr, SECURITY.md sandbox section.

## P1. Service data directory (Critical)

**Problem.** `-install-service` copies the binary to `%ProgramFiles%\WRM` (v14.21.0), but the database, the generated key `<db>.key` and the service `.env` stay in the folder WRM was started from (`service.go` `collectServiceSpec`: `DataDir = filepath.Dir(dbPath)`, `EnvFile`, `LogFile`). On Windows the service runs as LocalSystem, and `os.WriteFile(..., 0o600)` sets no ACL. If that folder is in a user profile (for example `Downloads`), any process of that user can:
- read the database **and** the key, which gives every stored server password and SSH key;
- change the `.env` (every `WRM_*` variable is forced into settings) or the settings table (for example `update_repo` with `update_signing_keys`), or add an administrator, which the SYSTEM service then trusts.

The same applies on Linux and BSD when a system service keeps its data in a user's home directory.

**Change.**
- `service.go`, `service_windows.go`, `service_linux.go` (and the BSD/darwin variants where present):
  - The default data directory of a system service is `%ProgramData%\WRM` on Windows, `/var/lib/wrm` on Linux/BSD and `/Library/Application Support/WRM` on macOS. A user service (`-service-scope user`) keeps the current behaviour.
  - New flag `-data-dir DIR` (default as above). `-install-service` **copies** the database (online, with `VACUUM INTO` to a temporary file, then rename), the key file and any `ENCRYPTION_KEY_FILE` into it, writes the `.env` there, and leaves the old files in place with a `MOVED-TO-<dir>.txt` note. It refuses if WRM is running on the old database (check with `BEGIN IMMEDIATE`) and asks the operator to stop it first.
  - Windows ACL (`golang.org/x/sys/windows`, `SetNamedSecurityInfo` with a protected DACL): `SYSTEM` and `BUILTIN\Administrators` full control, nothing inherited, nobody else. The key file gets the same ACL. Linux: directory `0700`, files `0600`, owned by the service user (`-service-user`, default a dedicated `wrm` user).
  - Startup check for a system service (Windows: `isWindowsService()`; Linux: running as root or as the service user from a unit): when the data directory, the database, the key or the `.env` can be written by anyone other than the service account and administrators (Windows: a DACL entry granting write to `Users`, `Authenticated Users`, `Everyone` or `INTERACTIVE`; Unix: group/other write bit or a foreign owner), WRM logs the problem, shows it on the security posture page (`security_posture.go`) as critical, and on Business/Enterprise level refuses to start. Personal level starts with the warning, so an existing installation is never locked out.
- `security.go` `initEncryptionKey`: keep the key next to the database only for interactive runs. For the system service, store the generated key in `<data-dir>\keys\wrm.key` (same ACL). On Windows add an option `ENCRYPTION_KEY_DPAPI=1` that protects the key with DPAPI in machine scope, so a copied database and key file from a backup cannot be decrypted on another machine. Keep reading existing keys (additive).
- `-uninstall-service` never deletes the data directory.
- **Tests:** `service_test.go`: the system scope default data dir per OS; spec writes the env file into the data dir; migration copies database and key and leaves the note; it refuses while the old database is locked. Windows-only test file (`//go:build windows`) for the DACL builder (parse the resulting SDDL: only SY and BA). Linux test for the permission check (0o640 and 0o660 flagged, 0o600 passes). The CI Windows job runs the Windows tests.
- **Docs:** README install section, docs/UPGRADING.md ("the service now keeps its data in ..., run `-install-service` again to move it"), SECURITY.md, help `updates-backup.md` and `security.md` en/hr, ARCHITECTURE service section.

## P2. WinRM transport for domain accounts (High) - done in v14.42.0

**Problem.** `ai_winrm.go` builds `winrmTarget{HTTPS: mode == "https", Verify: opts["winrm_verify"] == "true"}`. With `winrm=http`, or `https` without verification, WRM sends the NTLMv2 answer of the (often domain) account to whatever answers on host:5985/5986. In a LAN with ARP or DNS spoofing this hash can be cracked offline or relayed to other servers.

**Change.**
- New per-connection option `winrm_pin` (SHA-256 of the server certificate's SPKI, like other TLS pins in WRM). `winrm.go` `winrmOpen`: with HTTPS, accept the certificate if it chains to the system roots (`winrm_verify`) **or** matches the pin; otherwise refuse. A "Fetch certificate" button in the RDP connection dialog shows the fingerprint and stores the pin on confirmation (trust on first use, audited as `winrm.pin_set` with `conn_id`).
- `http` stays possible for local accounts and labs, but when the account is a domain account (a domain option, `DOMAIN\user` or `user@domain`) the dialog shows a red warning, and the security posture lists connections using it.
- New setting `winrm_require_tls` (bool, default `0` on Personal). Business and Enterprise force `1` through `levelRules`: plain HTTP and unverified, unpinned HTTPS are refused there.
- **Tests:** fake WS-Management server over TLS with a self-signed certificate (existing `winrmTestNoAuth` path): refused without verify/pin, accepted with the right pin, refused with a wrong pin; `winrm_require_tls=1` refuses `http`.
- **Docs:** help `ai-windows.md` en/hr (how to enable HTTPS on WinRM and pin it), SECURITY.md.

## P3. Small hardening bundle (Medium)

One version with four independent fixes, each with its own test.

1. **Zabbix monitoring egress and token** (`monitoring_zabbix.go`, `monitoring.go`).
   - The direct agent dial (`(&net.Dialer{...}).DialContext(qctx, "tcp", cfg.Address)`) and the API client (`monitorAPI`) go through the egress guard: `egressDialContext` / `dialEgressContext` and a transport based on `egressHTTPTransport()` with `guardEgressRedirect`. Cloud metadata and link-local are always refused; private targets follow the existing egress policy. Dials through the connection's SSH client or route stay as they are (they run on the target side).
   - In the config PUT handler, `cfg.APIToken = old.APIToken` applies only when the API URL host (and scheme) did not change. Otherwise the token must be entered again (same rule as notification channels in v14.22.0). Changing mode/URL/token requires step-up (`requireStepUp(w, r, "monitor.configure")`).
   - Tests: direct mode to `169.254.169.254:10050` refused; API URL change without a token returns 400; same host keeps the token.
2. **Trusted proxy list** (`security.go` `clientIP`, `isHTTPS`; setup check in `setupcode.go` is already strict).
   - New environment variable `WRM_TRUSTED_PROXIES` (comma-separated CIDRs). `X-Real-IP`, `X-Forwarded-For` and `X-Forwarded-Proto` are used only when `r.RemoteAddr` is inside one of them. For compatibility, `WRM_TRUST_PROXY=1` without a list keeps the old behaviour but logs a startup warning and shows a posture warning. Business/Enterprise level refuses `WRM_TRUST_PROXY=1` without a list.
   - With a list, take the right-most address of `X-Forwarded-For` that is not itself a trusted proxy.
   - Tests: spoofed `X-Real-IP` from an untrusted address is ignored; from a trusted proxy it is used; chain handling.
3. **Share sessions do not run the owner's auto-run snippets or start bookmark** (old 043/051; `ssh_ws.go`, the block "Run on connect").
   - Add `acc.Share == nil` to the condition before `startBookmark(c)` and `autoRunSnippets(c)`. A share member's own snippets are not run either.
   - Test: open a terminal as share member (existing share test helpers) and assert that no `autorun` control message is sent and nothing is typed.
4. **Self-update fails closed without a signing key** (old 054; `update.go` `checkReleaseSignature`, `releasesign.go` `releaseTrustedKeys`).
   - When `releaseTrustedKeys()` is empty, refuse the update unless the administrator set the new setting `update_allow_unsigned=1` (default `0`, forced `0` on Business/Enterprise, audited when used). Compare `update_repo` with the default repository case-insensitively.
   - Tests: custom repo without keys refused; with `update_allow_unsigned=1` allowed and audited; default repo with mixed case gets the built-in key.

Docs: UPGRADING (new variables and setting), SECURITY.md, help `monitoring.md`, `sharing.md`, `updates-backup.md` en/hr.

## P4. HTTPS posture and enforcement (Medium)

**Problem.** Over plain HTTP the session cookie is `wrm_session` without the `__Host-` prefix (`main.go` `sessionCookieFor`). Passwords, 2FA codes and the cookie travel in clear text on the LAN, and a page on another port of the same host (an addon app in port mode) can overwrite WRM's cookie.

**Change.**
- Security posture: plain HTTP on a non-loopback listener is a critical item, with a one-click fix: "Use a self-signed certificate" (sets `HTTPS_SELF_SIGNED=1` and `HTTPS_SELF_SIGNED_HOSTS` from the current host name and address in the service `.env`, then asks for a restart).
- The first-run wizard offers HTTPS when the listener is not loopback.
- New setting `require_https` (forced `1` on Business/Enterprise): plain HTTP requests from non-loopback addresses get a redirect page that explains the fix, and the API refuses them (except `/api/health`).
- Addon apps in port mode on plain HTTP show a warning in the addon dialog; the app domain mode is recommended.
- Tests: posture item present for `LISTEN_ADDR=0.0.0.0:…` without TLS; `require_https=1` refuses a non-loopback HTTP API request and allows loopback.
- Docs: README install, help `security.md` en/hr, UPGRADING.

## P5. Access model: personal and server installations (decision 2026-12-17)

**Decision (owner):** a personal installation (WRM on someone's own computer) listens on that computer only, but sharing remote access with other users keeps working as before. A server installation offers a choice of how it is reached: from anywhere, only from chosen networks or hosts, or only through an access proxy such as Cloudflare Zero Trust.

Today WRM has one listener (`LISTEN_ADDR`, default `127.0.0.1` since v14.21.0). Share links (`shares.go`: `/s/<token>`, guest sign-in, the share terminal/desktop/file WebSockets) live on the same listener, so a local-only install cannot be shared.

**Change.**
- New setting `install_profile` = `personal` | `server` (the first-run wizard asks; existing installations: `server` when `LISTEN_ADDR` is not loopback, otherwise `personal`). Shown on the security posture page.
- **Personal:** the main listener stays on loopback. New optional **share listener** `share_listen_addr` (empty = off): it serves only the share routes (share page, guest sign-in, share WebSockets, the static assets they need) and answers 404 for everything else (`/api/admin/…`, settings, the full UI, MCP, OAuth). It always uses HTTPS (self-signed or the configured certificate). The share dialog shows the share URL with that listener's address, and offers to turn the listener on when it is off. The share listener can also be put behind a tunnel or access proxy (below). Tests: every non-share route on the share listener returns 404; a share link works; a signed-in admin cookie sent to the share listener grants nothing beyond the share.
- **Server:** setting `access_mode` = `any` | `allowlist` | `proxy`.
  - `any`: as today (`LISTEN_ADDR` on the chosen interface), HTTPS strongly recommended (P4).
  - `allowlist`: new setting `access_allow_cidrs` (comma-separated CIDRs and addresses). Connections from other addresses are closed before TLS/HTTP (check in the listener's `Accept`), loopback is always allowed for recovery. Changing the list requires step-up and refuses a list that would lock out the current administrator's address.
  - `proxy`: WRM accepts requests only from `WRM_TRUSTED_PROXIES` (P3), and optionally verifies the proxy's identity assertion: for Cloudflare Access, setting `cf_access_team_domain` and `cf_access_aud`; WRM validates the `Cf-Access-Jwt-Assertion` JWT (signature from the team's JWKS, `aud`, `exp`, `iss`) on every request, reusing the JWT code in `oidc_jwt.go`. Optionally map the asserted e-mail to a WRM user (same rules as OIDC: by linked identity, never by unverified e-mail). Generic reverse proxies (Tailscale Funnel, an nginx with mTLS, other zero-trust gateways) use `proxy` without the JWT check.
  - Business/Enterprise levels require `allowlist` or `proxy`.
- Docs: README install section (personal vs server), help `security.md`, `sharing.md`, `getting-started.md` en/hr, UPGRADING, SECURITY.md (threat model per mode).

## B1-B4. Gates for unmerged branches

None of these branches may be merged as it is. Each is 180+ commits behind `main` and misses v14.19-v14.23. For every branch: merge `main` first (take `main`'s `main.go`/`settings.go` and re-add the branch's own lines; never `git checkout --ours` a whole file), add tests, run the `wrm-security-review` skill, then the fixes below.

- **B1. `claude/project-thread-b6ugu8` (addon studio, publishing, addon access to servers).**
  `addons_wrm.go`: for an addon the administrator marked as trusted, `servers.exec` runs any command without approval and `files.write` writes without the protected-path checks. Route exec through the same central destructive guard and blast-radius counter as AI commands (`aiDestructive` rules from v14.21.0, `ai.destructive_blocked`, kill switch). The core destructive class is never automatic. `files.write` uses the AI write path checks (protected paths, real path, no symlink). `addon_server_access` defaults to `admins` (Business/Enterprise `off` unless a deviation). The publishing token stays encrypted and is only sent to `api.github.com` (already so); keep it that way. Tests for each refusal.
- **B2. `claude/project-thread-v8rsej` (network scanner, browser tunnels).**
  `network_scan` and `tunnel_browser_access` default to `admins` (Business/Enterprise `off`). Scans from the WRM server never include `169.254.0.0/16`, `fe80::/10` or cloud metadata addresses. Replace the browser tunnel that listens on `0.0.0.0` and filters only by client IP (`tunnels.go` `browserTunnelBind`) with access through WRM's own authenticated proxy (the same model as addon apps: one-time ticket, signed cookie, session checks). If a raw port stays, it must also require a per-tunnel random token and never bind a wildcard when WRM itself listens on loopback.
- **B3. `claude/project-thread-8reejj` (passkeys, smart lock).**
  `webauthn_core.go` `originAllowed` accepts any `https` subdomain of the RP ID, which includes addon app origins (`app-N.<addon_app_domain>`). Accept only exact origins: WRM's configured public origin(s) from `passkey_origins`, and refuse any origin under `addon_app_domain`. `passkeys.go` `passkeyRP`: do not derive the RP ID from `Host`/`X-Forwarded-Host`; require `passkey_rp_id` (the setup wizard fills it in). Add WebAuthn test vectors (packed/none attestation, ES256/RS256/EdDSA), a fuzz test for the CBOR/COSE parser, and register the WebAuthn public paths as reserved (old finding 012).
- **B4. `claude/project-thread-39d5jg` (Chains operations, draft PR #194).**
  Actions are owner-only with step-up and a rate limit, and the action catalogue is fixed, so the risk is low. After merging `main`, make sure MCP/AI chain tools keep the v14.20.0 `conn_ids` checks for any new action or discovery endpoint.

## L1-L3. Low

- **L1.** Fixed in v14.58.0: when an addon app cannot be reached, the browser gets a general text; the cause is in the log, and administrators and the owner of the connection see it.
- **L2.** `.github/dependabot.yml` is in place (Go modules, GitHub Actions, Docker, weekly). Dependabot **alerts** are a setting of the repository, so turning them on and merging the open Dependabot PRs stays with the owner.
- **L3.** The older findings, checked against the code:
  - **039/049** (test notifications to any address): limited and documented as a limit in SECURITY.md. Own recipients are off unless an administrator allows them, a test is possible once in 10 seconds and is audited (v14.15.2), and channels of the administrator need a confirmation (v14.22.0).
  - **052** (lockout through step-up and reveal): fixed in v14.54.0. Wrong confirmations count per session and end that session; the account is not locked.
  - **060** (webhook replay): fixed. Signatures with a time stamp were already covered; since v14.58.0 WRM also remembers GitHub deliveries.
  - **061** (OAuth consent bound to the browser): fixed in v14.58.0. The consent page counts only in the browser that opened the request.
  - **062** (short `ENCRYPTION_KEY`): WRM warns in the start log, in `wrm -doctor` and on the security page since v14.54.0; documented in SECURITY.md.
  - **012** (reserved public paths): fixed in v14.58.0. Paths without a handler are no longer public, and an entry without a final slash matches only itself.
  - **021** (addon theme CSS): fixed by design in v13.7 and v14.15.2. Theme values are filtered, and the content security policy stops loads from outside.
- **Found on the way** (final audit): four metadata addresses of cloud providers were missing from the block list for outgoing requests; added in v14.58.0.

---

## Runbook: clean, hardened Windows installation

For an existing Windows installation that runs from a user folder. Run in an **elevated** PowerShell. Replace the version and paths.

1. **Back up first.** Stop WRM (close the console or `wrm-pro.exe -uninstall-service` if a service exists). Copy the whole old folder (database, `*.db-wal`, `*.db-shm`, `*.key`, `*.env`, `recordings`, `addons`) to an encrypted backup (for example a BitLocker drive or a password-protected 7-Zip archive). The key file and the database must never sit unencrypted in the same backup.
2. **Get the release** from the GitHub release page: `wrm-pro-vX.Y.Z-windows-amd64.exe`, `SHA256SUMS.txt` and `SHA256SUMS.txt.sig`. Check the hash: `(Get-FileHash .\wrm-pro-vX.Y.Z-windows-amd64.exe -Algorithm SHA256).Hash` must match the line in `SHA256SUMS.txt`.
3. **Create the folders with ACLs:**
   ```powershell
   New-Item -ItemType Directory -Force "$env:ProgramFiles\WRM", "$env:ProgramData\WRM" | Out-Null
   icacls "$env:ProgramData\WRM" /inheritance:r /grant:r "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F"
   icacls "$env:ProgramFiles\WRM" /inheritance:r /grant:r "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F" "*S-1-5-32-545:(OI)(CI)RX"
   ```
   (S-1-5-18 = SYSTEM, S-1-5-32-544 = Administrators, S-1-5-32-545 = Users read and execute only.)
4. **Move the data:** copy the database file, the key file (`<db>.key`) and, if present, `-wal`/`-shm` (only while WRM is stopped) into `%ProgramData%\WRM`. Copy `wrm-pro-vX.Y.Z-windows-amd64.exe` to `%ProgramFiles%\WRM\wrm-pro.exe`. Delete the old copies only after step 7 works.
5. **Choose the listener and HTTPS.**
   - Personal computer (recommended): `LISTEN_ADDR=127.0.0.1:8780`. For sharing with other people, keep the personal profile and turn on the HTTPS share listener (`share_listen_addr`, for example `0.0.0.0:8443`) instead of exposing the main listener.
   - Reach it from the LAN: `LISTEN_ADDR=<this PC's LAN address>:8780` (one interface, never `0.0.0.0`), plus `HTTPS_SELF_SIGNED=1` and `HTTPS_SELF_SIGNED_HOSTS=<host name>,<LAN address>`, or `HTTPS_CERT_FILE`/`HTTPS_KEY_FILE` from the internal CA. Allow the port in Windows Firewall only for the LAN profile and the needed subnet:
     `New-NetFirewallRule -DisplayName "WRM" -Direction Inbound -Protocol TCP -LocalPort 8780 -RemoteAddress <subnet> -Profile Domain,Private -Action Allow`.
   - TURN stays on `127.0.0.1` unless remote desktop must work from other computers.
6. **Install the service** from `%ProgramData%\WRM` so the service files land there:
   ```powershell
   Set-Location "$env:ProgramData\WRM"
   $env:DB_PATH = "$env:ProgramData\WRM\remote_manager.db"
   $env:LISTEN_ADDR = "127.0.0.1:8780"   # or the LAN choice from step 5
   & "$env:ProgramFiles\WRM\wrm-pro.exe" -install-service
   icacls "$env:ProgramData\WRM" /inheritance:r /grant:r "*S-1-5-18:(OI)(CI)F" "*S-1-5-32-544:(OI)(CI)F"
   ```
   Re-applying the ACL after installation also covers the `.env` and log files that the installer wrote.
7. **Verify:** open WRM, sign in, open one SSH and one RDP connection, check Admin → Security posture (no critical items), and check as a normal user that `Get-Content "$env:ProgramData\WRM\remote_manager.db.key"` is refused. Then delete the old folder and empty the recycle bin.
8. **After P1 ships**, steps 3, 4 and 6 are done by `-install-service` itself; this runbook then becomes the manual fallback.
