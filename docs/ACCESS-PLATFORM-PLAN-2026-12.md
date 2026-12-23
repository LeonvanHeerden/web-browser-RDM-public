# Access platform plan, December 2026

Goal: WRM reaches the level of dedicated access platforms (Teleport, JumpServer, HashiCorp Boundary, StrongDM) in the areas a company's security team checks first, without giving up the single binary and the simple single-server install. The plan was accepted by the owner on 2026-12-22 and is summarised in [ROADMAP.md](../ROADMAP.md).

**Start only after P1 (service data directory) and P4 (HTTPS) of [SECURITY-PLAN-2026-12.md](SECURITY-PLAN-2026-12.md) are `done`.** Then work through the items below **in order, one small version per item or sub-step**. The repository rules in [CLAUDE.md](../CLAUDE.md) apply to every item.

Status legend: `todo`, `wip`, `done` (give the PR number and version).

| ID | Item | Status |
|----|------|--------|
| A1 | Just-in-time access for people (request, approval, expiry, revoke) | done (v14.47.0) |
| A2 | WRM as SSH certificate authority (short-lived user certificates) | done (v14.48.0) |
| A3a | Protected backups: encrypted, write-only, immutable, restore and restore test | done (v14.49.0) |
| A3b | Encryption key from an external key store (Vault Transit, Azure Key Vault, AWS KMS), key rotation | done (v14.52.0) |
| A3c | Disaster recovery: warm standby runbook and the after-compromise rotation list | done (v14.53.0) |
| A4 | Device trust through the identity provider (docs, posture) | done (v14.51.0) |
| A5a | Optional PostgreSQL backend, single node | done (v14.56.0) |
| A5b | Several WRM nodes: shared state, cross-node events, one runner for background jobs | done (v14.57.0) |
| A5c | Recordings and other files on shared storage | done (v14.55.0) |
| A6 | Later, only when the owner asks: Kubernetes and database access with per-query audit | not planned |

## How to work on an item

1. Start from the latest `main` on a branch `claude/vX.Y.Z`.
2. **Version number:** read the top `## [X.Y.Z]` of `CHANGELOG.md` on `main` and take the next free number. Every item here adds settings or tables, so it is a minor version (`x.Y+1.0`); a follow-up fix is a patch.
3. Code and tests first, then the docs commit ("vX.Y.Z: version, changelog, release notes and docs"). The version lives in `main.go` (`AppVersion`), `.github/workflows/build.yml` (`APP_VERSION`), `docker-compose.yml`, `remote-manager/build-all.sh`, the README, and the root `server.json` `"version"` (checked by `TestV135PluginManifests`).
4. Docs for every version: CHANGELOG.md, RELEASE_NOTES.md (the previous top becomes "Included from"), README "What's new" (keep five, move the oldest to `docs/WHATS-NEW.md`), docs/UPGRADING.md, SECURITY.md and ARCHITECTURE.md where touched, help articles in `remote-manager/help/en` **and** `help/hr`.
5. Before every push, from `remote-manager/`: `gofmt -l .` (empty), `go vet ./...`, `go test -race -count=1 -timeout 75m ./...`, `node ../tools/check-ui.js`, and the scanners listed in `.claude/skills/wrm-security-review/SKILL.md` (govulncheck, staticcheck, gosec against its baseline, gitleaks, zizmor). Cross-build `GOOS=windows`, `GOOS=darwin GOARCH=arm64`, `GOOS=freebsd` and `GOARCH=arm` for OS-specific code. Test UI changes in a real browser.
6. Open the PR against `main` following `.github/pull_request_template.md`; leave the contributor-terms box unchecked with the note "The project owner decides on the contributor terms checkbox." Watch CI and fix failures.
7. When every check is green and the PR is mergeable, merge it (method `merge`, expected head SHA = the full 40-character SHA). The release is automatic once `APP_VERSION`, `AppVersion` and the top CHANGELOG version match; check the release run on the tag.
8. Set the item's status in the table above in the same PR. When every item A1-A5c is `done`, delete this file and its section in ROADMAP.md in the last PR.

## Rules for every item

- **Additive migrations only** (`CREATE TABLE IF NOT EXISTS`, `ALTER TABLE ... ADD COLUMN`, `ensureTable` in `initDB`). The previous binary must still start on the new database.
- **New settings** go into `settingSpecs` (`settings.go`) with safe defaults that change nothing on upgrade; per-level requirements go into `levelRules` (`security_level.go`); every new check that SecOps should see goes into `securityPosture` (`security_posture.go`).
- **Audit** every state change with `auditLog` / `auditLogRef`, with neutral detail keys (`cred_id`, `grant_id`, `serial`), never keys containing `password`, `token`, `credential` or `private_key`. Audit rows reach the SIEM through the existing `siem.go` pipeline; add the new actions to `siemOutcome` where the outcome is not "success".
- **Secrets** (CA private keys, key-store credentials, backup storage keys) are encrypted at rest with `encryptValue` and never sent to the browser or written to logs.
- **Server-side checks:** every new endpoint checks the role (`userRole`, `isAuditorUser`, admin), `policyAllows` where a policy applies, and `requireStepUp` for approvals and security changes. The browser never decides access.
- **UI:** `static/index.html` (or a new `static/*.js` added to `tools/check-ui.js`), texts in `LANGS.en` **and** `LANGS.hr`, a help article in `help/en` **and** `help/hr`. Test in a real browser (Playwright, 390 px and 1100-1920 px, no console errors).
- **Tests:** Go tests next to the code (`vX.Y_<topic>_test.go`), fake servers only (an in-process SSH server from `golang.org/x/crypto/ssh`, an `httptest` S3 and key store). Test user names must be unique across the package.
- **No organisation names**, internal hosts or real addresses anywhere, including tests and docs.
- **Hand-over note in each PR description:** what changed in the threat model, which settings were added and their defaults, which tests cover it. The owner's review session audits every item after the whole plan is done, so keep PRs small and the notes precise.

---

## A1. Just-in-time access for people

**Goal.** A person has no standing access to protected servers. They request access for a limited time with a reason, an approver allows or denies it in WRM, access ends by itself at expiry and can be revoked early. Every step is audited and visible in the SIEM.

**Where access is decided today.** `authorizeConnection` (`shares.go`) is the gate for terminals (`ssh_ws.go`), desktops (`guac.go`), files (`files.go`) and a few API paths in `main.go`, `bookmarks.go` and `ai_api.go`. Other paths call `loadConnection` directly and check ownership themselves: tunnels (`tunnels.go`), the web proxy (`proxy.go`), the AI engine and context (`ai_engine.go`, `ai_context.go`, `ai_winrm.go`), MCP (`mcp_*.go`), addon apps (`addons_app.go`), Git deploys and provisioning (`git_runs.go`, `git_provision.go`, `git_files.go`), Medium deploys (`medium_*.go`). Run `grep -n 'loadConnection(' *.go` and decide for each call site whether it is an interactive or change action by a person or by the AI for a person (gate it) or a background read by the system (monitoring, status, chains checks: do not gate).

**Design.**
- **Rules** (who needs a request for what), table `access_rules`: `id`, `scope_kind` (`connection`, `folder`, `tag`), `scope_value` (id, or a tag such as `env:prod`), `owner_id`, `approvers` (a who-value as in `validateWhoValue`, for example a team), `max_minutes`, `default_minutes`, `require_reason`, `applies_to_owner` (0/1), `created_by`, `created_at`. A connection is protected when any rule matches it directly, through its folder subtree or through a tag.
- **Requests and grants**, table `access_requests`: `id`, `user_id`, `conn_id` (nullable), `scope_kind`, `scope_value`, `reason`, `ticket` (free text, optional), `minutes`, `status` (`pending`, `approved`, `denied`, `cancelled`, `expired`, `revoked`), `requested_at`, `decided_by`, `decided_at`, `decision_note`, `starts_at`, `expires_at`, `revoked_by`, `revoked_at`. Index on `(user_id, status, expires_at)`.
- **Gate** `jitAllows(userID, connID int, purpose string) (grantID int, err error)` in a new `jit.go`: no matching rule means allowed; a matching rule needs an `approved` grant for that user whose `expires_at` is in the future. Call it in `authorizeConnection` after ownership or share resolution, and at every gated call site found above. The error text tells the user that access must be requested and links to the request dialog.
- **No self-approval:** the requester can never approve their own request, also when they are an administrator. Approving and revoking need `requireStepUp`. An approver sees reason, ticket, duration, scope and the requester's recent grants.
- **Expiry and revoke end live sessions:** a loop (every 30 s) marks expired grants and closes the terminals, desktops, file sessions, tunnels and AI sessions that were opened under that grant. Reuse the mechanism `stopUser` / `lockdownApply` (`lockdown.go`) use to end a user's sessions; keep the `grant_id` on the session objects so only the affected ones close.
- **Break-glass:** a break-glass administrator (`userIsBreakGlass`) may open a protected connection without a grant, but WRM asks for a reason, audits `access.break_glass` and raises a security alert (`alerts.go`) and a notification.
- **Lockdown** refuses new requests and approvals.
- **Notifications:** new events `access.requested` (to approvers) and `access.decided`, `access.expiring` (10 minutes before, to the requester) in `notifyEvents` (`notify.go`).
- **Audit actions:** `access.rule_set`, `access.rule_delete`, `access.request`, `access.approve`, `access.deny`, `access.cancel`, `access.revoke`, `access.expire`, `access.use` (first use of a grant per connection), `access.break_glass`.
- **Settings:** `jit_enabled` (bool, default `0`: nothing changes on upgrade), `jit_max_minutes` (int, default `480`, 15-1440), `jit_default_minutes` (int, default `60`), `jit_require_reason` (bool, default `1`). A forced `WRM_JIT_ENABLED` works like every other setting.
- **Posture:** new check `jit_production`: on Business and Enterprise, warn when connections tagged `env:prod` or `env:production` are not covered by any rule; show the count.
- **API (suggested):** `GET/POST/DELETE /api/admin/access-rules`, `GET/POST /api/access/requests` (own requests; create), `POST /api/access/requests/{id}/approve|deny|revoke|cancel`, `GET /api/access/pending` (for approvers), `GET /api/access/grants` (own active grants with remaining time). `mePayload` gets `jit_enabled` and the user's count of pending approvals.
- **UI:** a lock badge on protected connections in the tree; opening one without a grant shows "Request access" (duration, reason, ticket); an approvals inbox for approvers, reusing the look of the AI approval cards and the one-click link pattern (`/?approval=<id>` becomes `/?access=<id>`); active grants with a countdown in the account menu; an admin page for rules with a preview of which connections a rule covers; history in the audit view.

**Tests.** Rule matching by connection, folder subtree and tag; no rule = allowed; pending/denied/expired = refused at `authorizeConnection` and at the tunnel, proxy, AI and MCP call sites; self-approval refused (also for an admin); approve needs step-up; expiry loop closes a fake session and audits `access.expire`; revoke closes immediately; break-glass bypass audits and alerts; lockdown refuses requests; settings default off leaves old behaviour; migration on an old database. `tools/test-access-requests.js` drives request, approve in a second browser context and the countdown.

**Docs.** Help `access-requests.md` (en, hr), README feature section and API reference, SECURITY.md (new control), ARCHITECTURE.md (gate location), UPGRADING (off by default).

---

## A2. WRM as SSH certificate authority

**Goal.** For each SSH login WRM signs a short-lived OpenSSH user certificate for a key that exists only in memory. Servers trust the WRM CA and need no static keys or passwords; the certificate names the WRM user, so the server's own log shows who logged in.

**Where SSH auth is built today.** `buildAuthMethods` (`main.go`) builds the auth methods for every SSH connection; `certSigners` (`ssh_cert.go`) already adds an existing certificate to a key; `dialSSH` (`jump.go`) dials through jump hosts; `sshClientConfig` (`hostkeys.go`) sets host key checks. `buildAuthMethods` receives only the `Connection`, so the acting WRM user must be passed down: add an unexported actor field (or a context value) set by the callers that know the user (`authorizeConnection` paths, AI engine, MCP), and use the connection owner for background jobs.

**Design.**
- **CA keys**, table `ssh_ca_keys`: `id`, `public_key` (authorized_keys line), `private_key` (encrypted with `encryptValue`), `state` (`active`, `trusted`, `retired`), `created_at`, `retired_at`, `next_serial`. Ed25519. Created only by an administrator with step-up (`POST /api/admin/ssh-ca`), never imported from the browser.
- **New auth method** `WRM_CA` for SSH connections (and jump hosts). At dial time: generate an ed25519 key pair in memory, sign a user certificate with the active CA key:
  - `KeyId`: `wrm:<username>:<session or job id>`; for the AI `wrm-ai:<username>:<session id>`;
  - `ValidPrincipals`: the connection's user name by default; setting `ssh_ca_principals` can add `wrm-<username>` or team names for servers that use `AuthorizedPrincipalsFile`;
  - `ValidAfter` now minus 60 s, `ValidBefore` now plus `ssh_ca_ttl_seconds` (OpenSSH checks the certificate at login only, so an open session continues after it expires);
  - extensions: `permit-pty` always, `permit-port-forwarding` only when tunnels are allowed for that user, never `permit-agent-forwarding`, `permit-X11-forwarding` or `permit-user-rc`;
  - critical option `source-address` from setting `ssh_ca_source_address` when set (the WRM egress addresses);
  - serial from `next_serial`, incremented in the same transaction.
- **Audit** `ssh_ca.issue` with `serial`, key id, principals, connection, validity; `ssh_ca.create`, `ssh_ca.rotate`, `ssh_ca.retire`, `ssh_ca.install` (helper below).
- **Rotation with overlap:** a new key becomes `active`, the old one `trusted` (still listed for servers) until an administrator retires it. `GET /api/admin/ssh-ca/trusted` returns the public keys of `active` and `trusted` keys as one `TrustedUserCAKeys` file. `GET /api/admin/ssh-ca/krl` returns an OpenSSH KRL for revoked serials and retired keys.
- **Install helper** on a connection (admin, step-up, uses the connection's current auth): shows the exact commands first, then writes `/etc/ssh/wrm_user_ca.pub`, a drop-in `/etc/ssh/sshd_config.d/50-wrm-ca.conf` with `TrustedUserCAKeys /etc/ssh/wrm_user_ca.pub` (or a marked block in `sshd_config` when there is no `Include`), runs `sshd -t` and only then reloads sshd; on failure it restores the previous file. Audit `ssh_ca.install`. A "Test login with WRM CA" button connects once with `WRM_CA` before the connection is switched.
- **Settings:** `ssh_ca_enabled` (bool, default `0`), `ssh_ca_ttl_seconds` (int, default `300`, 60-3600), `ssh_ca_principals` (default `{conn_user}`), `ssh_ca_source_address` (empty). Business and Enterprise: posture check `ssh_static_secrets` counts SSH connections that still log in with a stored password or key when the CA is enabled.
- Existing key, password, external CA and opkssh logins keep working unchanged.

**Tests.** Signing and parsing with `x/crypto/ssh`; an in-process SSH server with a `CertChecker` that trusts the CA: login succeeds with `WRM_CA`, fails with an expired certificate, a wrong principal or a retired CA key, succeeds with a `trusted` old key during overlap; key id contains the acting user (human, AI); serial increments and is audited; the private CA key never appears in any API response or log; jump hosts with `WRM_CA`. Install helper against the fake server (file written, `sshd -t` simulated failure restores).

**Docs.** Help `ssh-certificate-authority.md` (en, hr), README (SSH user certificates section), SECURITY.md, UPGRADING.

---

## A3a. Protected backups

**Goal.** Backups that an attacker with full control of the WRM server can neither read nor delete, with a tested restore.

**Design.**
- **Snapshot:** `VACUUM INTO` a temporary file (consistent while WRM runs; the database uses WAL), then gzip, then encrypt with [age](https://github.com/FiloSottile/age) (`filippo.io/age`, pure Go, BSD-3) to one or more X25519 **recipients**. WRM stores only the public recipients (`age1...`); the matching identity (private key) is kept offline by the operator. WRM can therefore write backups but cannot read old ones.
- **Contents:** the database snapshot and a manifest (WRM version, schema, time, SHA-256 of the plain database, the audit hash-chain head and row count). The WRM encryption key is **not** included unless `backup_include_key=1` (documented trade-off: one offline identity then restores everything).
- **Upload** to an S3-compatible storage from the existing storages (`storages.go`, `storage_s3.go` `s3Client`), under `backup_prefix/<install id>/<yyyy>/<mm>/<dd>/<time>.wrmbak.age`. `PutObject` with `x-amz-object-lock-mode: COMPLIANCE` and `x-amz-object-lock-retain-until-date` (`backup_lock_days`) plus the checksum header Object Lock requires. The bucket must have Object Lock and versioning enabled; deletion after retention is done by the bucket's lifecycle rule, never by WRM.
- **Write-only credentials:** the storage used for backups should only allow `s3:PutObject` (and `s3:GetBucketObjectLockConfiguration`). WRM checks this when the backup target is saved and once a day: it reads the bucket's Object Lock configuration, and it tries to delete a probe object it just wrote; a delete that succeeds turns posture check `backup_deletable` to bad. Document example bucket policies for AWS S3 and a generic S3 provider.
- **Schedule:** every `backup_interval_minutes` (default `15`, 5-1440) plus one daily snapshot; this gives a restore point at that interval within the retention window. Streaming the WAL for restore points in seconds is a later option, not part of this item. Failures notify (`backup.failed` in `notifyEvents`) and raise a security alert after two failures in a row.
- **Restore CLI** (no web endpoint): `wrm -restore FILE -age-identity FILE -data-dir DIR [-force]` decrypts, checks the SHA-256, runs `PRAGMA integrity_check`, verifies the audit hash chain, and only then writes the database; it refuses to overwrite an existing database without `-force` and never runs while WRM is using the target database. `wrm -restore-test FILE -age-identity FILE` does the same into a temporary directory, prints a JSON report and deletes the copy.
- **Restore test report:** the restore test runs on a separate, isolated host that holds the age identity (never on the WRM server). It may post its JSON report to `POST /api/admin/backups/restore-report` with a dedicated report token (stored hashed, scope limited to this endpoint). Posture check `restore_test_stale` turns bad when no successful report arrived for 35 days on Business and Enterprise.
- **Settings:** `backup_enabled` (default `0`), `backup_storage_id`, `backup_prefix` (default `wrm-backups`), `backup_interval_minutes`, `backup_lock_days` (default `30`, 1-3650), `backup_recipients` (comma-separated `age1...`, validated), `backup_include_key` (default `0`). Posture checks: `backup_missing` (no successful backup in twice the interval: warn; in 24 h: bad on Business/Enterprise), `backup_deletable`, `backup_no_lock`, `restore_test_stale`.
- **Audit:** `backup.config`, `backup.run` (ok/failed, object key, size, manifest hash), `backup.restore_report`.
- **UI:** Admin → Backups: target, recipients, interval, lock days, last runs, last restore test and the posture state. Do not add a button that generates the age identity: the private key must never touch WRM, so the help article shows `age-keygen` instead.

**Tests.** Snapshot while writes happen; age round trip with a test identity; manifest and audit-chain verification; restore refuses a tampered file, a wrong identity and an existing database without `-force`; fake S3 (`httptest`) asserts the Object Lock headers and checksum; the delete probe marks `backup_deletable`; posture checks; report endpoint accepts only its token.

**Docs.** Help `backups.md` (en, hr), new `docs/DISASTER-RECOVERY.md` (bucket setup, policies, restore and restore test), README, SECURITY.md, UPGRADING.

## A3b. External key store and key rotation

**Goal.** The key that encrypts stored secrets is not on the WRM disk. Revoking WRM's access to the key store makes the stored secrets unreadable after the next restart, and every use of the key is logged by the key store.

**Today.** `security.go` loads the key from `ENCRYPTION_KEY`, `ENCRYPTION_KEY_FILE` or `<db>.key`, then `migrateStoredSecrets`; `encryptValue` / `decryptValue` use it; `doctor.go` reports its source.

**Design (envelope encryption).**
- The existing data key stays the key that encrypts secrets, so no secret needs re-encryption when moving to a key store. The key store only **wraps** it: WRM stores the wrapped data key in `<data dir>/encryption.key.wrapped` (or `WRM_KEYSTORE_WRAPPED_FILE`) and at start asks the key store to unwrap it; the plain data key exists only in memory.
- Providers, selected with `WRM_KEYSTORE` (environment, because it is needed before settings are read): `vault-transit` (`WRM_KEYSTORE_URL`, `WRM_KEYSTORE_KEY`, token from `WRM_KEYSTORE_TOKEN_FILE` or AppRole), `azure-keyvault` (vault URL, key name, client credentials or managed identity), `aws-kms` (key ARN, region, standard AWS credential sources). Implement them with plain HTTPS and the signing code already in the tree (`storage_s3.go` has SigV4), no large SDKs. TLS is always verified.
- **Fail closed:** when a key store is configured and unwrapping fails, WRM does not start, and logs why. No local cache of the plain key.
- **Migration:** `wrm -keystore-wrap` wraps the current key, writes the wrapped file, verifies an unwrap round trip and prints the path of the plain key file for the operator to remove (WRM never deletes it on its own).
- **Data key rotation:** `wrm -rotate-encryption-key` (WRM stopped) re-encrypts every stored secret with a new data key in one transaction (reuse the walk in `migrateStoredSecrets`) and writes the new wrapped or plain key; audit `security.key_rotated` at next start.
- **Posture:** `encryption_key_source` shows file, environment or key store; on Enterprise a plain file is a warning.
- **Honest limit (document it):** a running, compromised WRM has the data key in memory; revoking the key store stops a restart, not the running process. The incident steps are lockdown, stop the process, revoke the key store access.

**Tests.** Fake Vault Transit and fake AWS KMS servers (`httptest`) for wrap/unwrap; start refuses on unwrap failure; wrap migration round trip; rotation re-encrypts every secret kind (connections, credentials, keys, notification channels, storages, SIEM, AI providers, addon secrets) and old values no longer decrypt with the old key.

## A3c. Disaster recovery and the rotation list

- `docs/DISASTER-RECOVERY.md`: warm standby (a second server kept installed and stopped, restored from the latest backup on a schedule or on demand with `wrm -restore`), recovery time, DNS or load balancer switch, and the full **after-compromise runbook**: lockdown, stop the process, revoke key-store access, build a clean server from an immutable backup with a new data key, rotate every stored credential, review the audit in the SIEM and with the hash-chain check.
- **Rotation list:** `wrm -rotation-list` and `GET /api/admin/rotation-list` (admin, step-up) list every stored secret by kind, owner, name and where it is used (connections with passwords or keys, the credential store, SSH keys, SSH CA keys, notification channels, storages, SIEM destinations, AI providers, addon secrets, OIDC client secrets, LDAP bind), **never the values**, as JSON and CSV. Credentials that support automatic rotation (`credentials.go`) are marked.
- Help article and a link from the lockdown dialog.

---

## A4. Device trust through the identity provider

WRM does not check devices itself; the identity provider does.

- **Already possible with Microsoft Entra:** a provider with `RequireMFA` and `mfa_values` set to an authentication context (for example `c1`) makes WRM ask for it through the `claims` request and refuse a token without it (`oidc.go`). A Conditional Access policy on that authentication context with "Require device to be marked as compliant" therefore limits WRM sign-in to managed devices. Write this up as a help article `device-trust.md` (en, hr) with the exact Entra steps, plus the zero-trust proxy alternative (device posture rules in front of WRM).
- **UI:** in the OIDC provider form, explain next to `mfa_values` that an Entra authentication context can also require a compliant device.
- **Posture:** check `device_trust` (info on Business, warning on Enterprise) when directory sign-in is enabled without required authentication-context values and no trusted zero-trust proxy is configured (`WRM_TRUSTED_PROXIES`).
- Tests: the posture check states; the claims request contains the configured values (extend the existing OIDC tests).

---

## A5. Several WRM nodes (high availability)

Large change: split it into the three versions below. SQLite stays the default and the only backend for single-server installs; every migration must work on both backends.

### A5a. Optional PostgreSQL backend, single node

- `DB_URL=postgres://...` selects PostgreSQL (driver `github.com/jackc/pgx/v5/stdlib`, pure Go); without it nothing changes. TLS `sslmode=verify-full` is required (refuse other modes unless `WRM_DB_INSECURE=1`, which posture reports as bad).
- A small dialect layer (`dbx.go`): placeholder rebinding (`?` to `$n`), `INSERT OR IGNORE` / upserts, `last insert id` through `RETURNING id`, `COLLATE NOCASE` (use `lower()` or `citext`), date functions, `sqlite_master` lookups (`ensureTable`, index checks), `GROUP_CONCAT`, `PRAGMA` calls skipped. Go through every query; keep SQL in one dialect-neutral form where possible.
- `initDB` creates the same schema on PostgreSQL; additive rules apply to both.
- `wrm -migrate-to-postgres -db FILE -db-url URL` copies all data table by table in one transaction and verifies row counts and the audit hash chain.
- Posture: `db_tls`, `db_superuser` (the WRM database user must not be superuser or have `CREATEROLE`/`CREATEDB`). Docs: managed databases must be in a private network and reachable only from the WRM nodes.
- Backups for PostgreSQL: the provider's point-in-time recovery plus A3a's encrypted logical export (`wrm -export-db`) to the same immutable storage.
- CI: run the Go test suite a second time against a PostgreSQL service container.

### A5b. Several nodes

- Sessions, approvals, grants, lockdown and settings already live in the database; find every in-memory state that must be shared (lockdown state cache, settings cache, rate limits and login failure counters, AI approval waiters, MCP sessions, event buses for the UI, share participants) and move it to the database or publish changes with PostgreSQL `LISTEN/NOTIFY`.
- Live terminals and desktops stay on the node that opened them: the load balancer uses sticky sessions (document HAProxy and nginx examples); a node that goes down ends its sessions, users reconnect.
- Background loops (monitoring, SIEM delivery, notifications, backups, JIT expiry, update checks) run on one node at a time: leader election with a PostgreSQL advisory lock, renewed every 15 s.
- The data key comes from A3b's key store on every node (a key file per node is refused when more than one node is registered).
- Admin → Nodes: list of nodes, version, leader, last heartbeat; refuse to start a node with a different schema version.

### A5c. Shared storage

- Session recordings, addon files, uploads and other files WRM writes to disk go to a configured S3-compatible storage (existing storages), encrypted before upload; local disk stays the default for single-node installs.

---

## A6. Later, only on request

Kubernetes (`kubectl` proxy with audit) and databases (native PostgreSQL and MySQL protocol proxy with per-query audit). Until then tunnels and terminal recording cover these cases. Do not start without the owner's decision.
