# WRM PRO → Blood port: plan and status

This directory holds the start of a port of WRM PRO (`remote-manager/`, Go) to the
[Blood](https://github.com/anomalyco/blood) language. Blood is **pre-alpha (v0.0.30)**:
there is no backwards compatibility guarantee before 1.0, and its crypto and TLS
stacks are **unaudited — not for production**. This document is the working plan;
update it as phases land.

## Status today

| Piece | State |
|---|---|
| `package.blood` | Blood package `wrm`, entry `wrm.main`; deps `sql` + `sql.sqlite` (caps Clock/Fs/Stdio) |
| `main.blood` | CLI: `version`, `settings`, `settings-db` (effective settings from SQLite, env-locked marked), `settings-set` (validate + store), `serve` (stub) |
| `settings.blood` | Port of `remote-manager/settings.go`: the **full 231-entry settingSpec table** (generated from the Go source), Go-faithful `validate` (bool normalisation, int min/max, case-insensitive enums, json `"" -> "[]"`), `env_name` + alias env forcing, `resolve` (env > stored > default, invalid env falls through) |
| `store.blood` | Port of the `app_settings` storage (initDB in `main.go`): `ensure_schema` (`CREATE TABLE IF NOT EXISTS`, additive), `load_all`, `save` (upsert) |
| `audit.blood` | Port of the audit redaction rules from `remote-manager/audit.go` (`is_secret_key`, `redact_detail`) |
| Tests | 734 tests, all passing (`blood test`), incl. SQLite round-trip, additive-migration, static-UI prefix/traversal/redirect, bcrypt, the auth and register routes, the audit chain (Go-written fixture, mark, chained append) and the Workboard storage |
| Build | `blood check`, `blood lint` (0 warnings; advice lines remain), `blood test`, `blood build` all green; binary smoke-tested end to end against a real SQLite file |

Scale of what remains: `remote-manager/` is **653 Go files (~268,500 lines, 323 test
files)** plus a **4.7 MB** embedded web UI (`static/`, 40 files). The skeleton above
covers the shape of two modules; the rest is planned below.

## Toolchain

The port builds and is verified on Blood **0.0.26** (bumped from 0.0.25 on
2026-12-28). `blood update` installed the toolchain; `blood pkg update`
re-pinned every dep to the v0.0.26 commit (`5e39bf1df33b`, with `http` and
`sql` tracking `refs/tags/v0.0.26`). `blood rewrite --to 0.0.26 --from 0.0.25`
made **no source edits** — its 33 notes are advisory and none touch a path
this port uses:

- the `sql.sqlite` change where a missing schema object now fails with
  `sql.Error.Usage` (was `NotFound`): the port creates its schema before
  querying, and its `NotFound` uses are `std.NotFound` / `SessionError.NotFound`
  (API-level), never a schema open;
- `sql.Db`'s new defaulted `begin_with_foreign_keys`: only custom SQLite
  layers written without `..` need it, and the port has none.

Gates re-run green on 0.0.26: `blood check`, `blood lint` (0 findings),
`blood test` (33/33), `blood build`. Binary smoke on 0.0.26: `version`,
`settings-db` (fresh DB + re-open), `settings-set` (valid write + unknown-key
refusal), `secret-encrypt`/`secret-decrypt` round-trip, `secret-db` against a
`connections` row, `sessions-db` (additive ensure on a fresh DB) and `serve`
(binds `127.0.0.1:PORT`). The readiness assessment below still holds on
0.0.26 — the diff and upgrade guide show no material change to the packages
or to the crypto/TLS/embed caveats. (`blood/wrm` is now git-ignored.)

**Moved to Blood 0.0.27.** The manifest uses the 0.0.27 `Grant` form (`source: .Blood`),
the lock is refreshed to the v0.0.27 tags, and every `provide` that builds the SQLite layer
also provides `std.sys.Random.Live`: 0.0.27's SQL `random()` is seeded through that
capability. This adds `.Random` to the `sql.sqlite` dependency and its `bsqlite` grant, the
only capability change; it is random numbers, not host access. The gates run on the
default compiler: `blood check`, `blood test` (228/228), `blood lint` (0 warnings), `blood build`.

**Moved to Blood 0.0.30 (from 0.0.28).** `blood update` installed 0.0.30, and `blood pkg update`
moved the lock of the eight Blood packages (`bsqlite`, `html`, `http`, `schedule`, `sql`,
`sql.sqlite`, `tls`, `tls.io`) to the v0.0.30 tags. The manifest needed no change.
`blood rewrite --to 0.0.30 --from 0.0.28` reported no file to change. The 0.0.29 and 0.0.30
rules that could reach this code (`pub impl` and `priv impl` rejections, the reserved bare
`@sealed`, the `~impl:` store prefix) are compiler errors, and `blood check` passes without
any source edit. The gates on 0.0.30: `blood check`; `blood test` 671 of 671, the same count and
result as 0.0.28 on the same commit; `blood lint` 0 warnings and 7 advice lines (as before);
`blood build`. Binary smoke on 0.0.30 against a fresh database: `version`, `GET /api/health` 200,
`GET /api/auth/config` 200. The 0.0.30 upgrade guide raises the aarch64 floor to Clang 18+
(Linux and macOS arm64). The arm64 binary was not rebuilt here (this host is x86-64), so the arm64 row
below is not re-verified on 0.0.30.

## Blood readiness assessment (v0.0.26)

**Ready or close:**
- CLI, args, stdio, env, filesystem (`std.sys.Host`) — the skeleton uses these.
- HTTP server / router / SSE / WebSocket: the `http` package — **spiked and
  working** (see "P2 spike results" below): typed `service` APIs with
  `@derive(http.Api)`, `http.serve(port)`, JSON in/out, loopback tests without
  sockets, and `http.serve_file` for static files. Its TLS stack stays unaudited
  (blocker 2).
- SQLite: `sql` package with `sql.sqlite` driver — **spiked and working** (P1):
  `sql.sqlite.Open(path, .{})` layer, `@derive(sql.Row)` structs, `sql"..."` bound
  parameters, `CREATE TABLE IF NOT EXISTS` additive migrations tested.
- Config: `config` package (dotenv + TOML); `log` (with `std.Log` sinks); `cache`
  (LRU/TTL/single-flight); `schedule` (retry/backoff/cron); `ratelimit` (GCRA);
  `pool`; `regex`; `time`; `semver`.
- Concurrency: tasks, channels, `Mutex`, atomics — WRM's goroutine patterns have
  direct equivalents.

**Blockers / risks (do not port these yet):**
1. **Crypto at rest** (`encryptValue`, secrets never sent to the browser). Blood's
   `std.crypto`, `pkg/secp256k1`, `pkg/bls`, `pkg/jwt` are **unaudited**. Porting
   secret encryption now would put unaudited crypto in a security product.
   → **Owner decision (2026-12-28): use Blood's crypto.** Implemented in
   `blood/crypto.blood`, byte-compatible with the Go format
   (`ENC:` + base64Std(nonce‖ct‖tag), AES-256-GCM, random 12-byte nonce) and the
   same key loading (`ENCRYPTION_KEY`, `ENCRYPTION_KEY_FILE`, `<db>.key`,
   `_encryption_key_check`). Verified both directions against the Go binary and
   against the real live-test database (`secret-db` reads the encrypted
   connection keys). The Go binary stays the running server until `serve` is
   ported and Blood's crypto is audited.
2. **TLS / HTTPS enforcement** (`require_https`, `hsts`). `pkg/tls` is unaudited.
   → Same gate as above.
3. **Cross-platform targets.** Owner decision (2026-12-30): **Linux only for now**
   (x86-64-v3 and arm64). Every other WRM target is **`TODO(platform)`** for the Blood
   port: macOS (arm64 and amd64), Windows, FreeBSD, OpenBSD, Android, 32-bit arm and
   32-bit x86. Blood can build some of them, but they are not targets until Blood
   supports them properly and the owner adds them back. Until then the Go build is the
   supported build for those platforms (see the OS support status table below).
4. **Embedded UI.** Resolved by the P2 spike: Blood has **no `embed` mechanism**
   (no keyword, no std helper), so the 4.7 MB `static/` tree cannot be baked into
   the binary the way Go does it. **Owner decision (2026-12-29): keep the sidecar
   `static/` folder as implemented in P2 for now** (served with `http.serve_file`;
   `serve_file` has path-traversal and symlink-swap protections and a
   buffered-size cap). No embedded strategy for now; revisit at P5 only if
   one-file distribution becomes required.
5. **Passkeys / WebAuthn, SSH CA** — no equivalent packages yet; these features stay
   Go-only or wait for packages. **JIT access is not a package problem:** `jit.go`,
   `jit_manage.go` and `jit_scope.go` import only the standard library. Its real blocker
   is the internal dependencies of its gate and routes: the vault, proxies, BMC, teams,
   notification channels, live sessions and folder routes. Slice 1 is done; see the JIT
   section before the TODO list.
6. **Audit trail integrity.** WRM's audit log is a security feature; the port must
   reproduce redaction (done in skeleton), ordering and completeness before any
   production use.

## OS support status (Blood port)

Blood 0.0.30 builds and runs only on the targets below. Entries marked
`TODO(platform)` are not supported properly by Blood right now; port them once
Blood supports the target, and use the Go build for those platforms meanwhile.

| WRM target (`GOOS/GOARCH[/GOARM]`) | Blood 0.0.30 | Status |
|---|---|---|
| `linux/amd64` (x86-64-v3 CPU) | Builds and runs (checked on 0.0.30) | Supported |
| `linux/arm64` | Builds and runs on 0.0.26; not re-run on 0.0.30, and 0.0.30 needs Clang 18+ here | Supported |
| `darwin/arm64` (macOS 15+) | Builds and runs | `TODO(platform)` — not a target for now (owner decision 2026-12-30: Linux only) |
| `linux/arm` (GOARM 6, 7) | No | `TODO(platform)` — Blood has no 32-bit arm target |
| `linux/386` | No | `TODO(platform)` — Blood has no 32-bit x86 target |
| `darwin/amd64` (Intel macOS) | Cross-compile only | `TODO(platform)` — not a runnable Blood target; revisit when supported |
| `windows/amd64`, `windows/arm64` | amd64: experimental in 0.0.28 (Windows 10/11 x86-64, `~/.blood/toolchains/v0.0.28/README.md:59`); arm64: No | `TODO(platform)` — amd64 is not supported properly yet; Blood has no Windows arm64 target |
| `android/arm64` | No | `TODO(platform)` — Blood has no Android target |
| `freebsd/amd64`, `freebsd/arm64` | No | `TODO(platform)` — Blood has no FreeBSD target |
| `openbsd/amd64` | No | `TODO(platform)` — Blood has no OpenBSD target |

Blood also needs Clang 16+ to build (Clang 18+ for arm64 targets since 0.0.30) and currently requires a Linux x86-64-v3,
Linux arm64 or macOS 15+ arm64 host.

## Go → Blood module map

| Go area (in `remote-manager/`) | Blood plan | Status |
|---|---|---|
| `main.go` (4,473 ln): bootstrap, routing, embed | `main.blood` + `http` pkg | skeleton only |
| `settings.go` (1,061 ln) | `settings.blood` + `store.blood` | full table + validation + env forcing + SQLite storage ported; the "who" policy enum extension (operators / teams) and structural JSON validation remain; admin write API remains (CLI `settings-set` covers the write path) |
| `audit.go` / `audit_mark.go` / `auditor.go` | `audit.blood`, `audit_chain.blood` | redaction rules and the hash-chain primitives (chain key, `h2:` HMAC over Go's JSON bytes) ported and vector-tested; chain-keyed storage, marks, rotation, retention, verify and the API remain |
| `users.go` (1,982 ln), auth, sessions, passkeys | `users.blood` + auth | accounts/sessions/auth routes ported (P3, below); TOTP sign-in and 2FA enrollment ported (below); passkeys still blocked (no packages), LDAP/OIDC deferred |
| SQLite storage (`initDB`, migrations) | `sql.sqlite` via `sql` pkg | app_settings ported and tested (additive); the other ~40 tables follow with P2 |
| `static/` web UI (4.7 MB, vanilla JS) | sidecar `static/` dir served via `http.serve_file` | P2 spike: no Blood `embed`, so sidecar files are the shape; translations `LANGS.en`/`LANGS.hr` unchanged (JS stays) |
| `security.go` egress guard, `netguard.go` address rules | `egress.blood` | decision layer ported and matrix-tested (the egress guard section below); the dialer, transport and redirect rule are not |
| Addons (git, AI, MCP, notify, jobs, lint…) | one Blood module per addon | later phases; several need packages that don't exist yet (MCP exists: `pkg/mcp`) |
| Secrets at rest (`encryptValue`) | `crypto.blood` (owner decision 2026-12-28) | format-compatible port done; CLI `secret-encrypt`/`secret-decrypt`/`secret-db`; server use lands with P3 |
| SSH CA, device trust | — | blocked: SSH CA needs an SSH package (`ssh_ca.go` imports `golang.org/x/crypto/ssh`); JIT is not ported (`jit*.go` import only the standard library); device trust needs OIDC and LDAP, which are not ported (`security_posture.go:387-389`) |
| JIT access | `jit.go`, `jit_manage.go`, `jit_scope.go` | slices 1 to 4 done (policy, schema, requests and decisions, admin rules, the change guard); the gate on opening a connection and break-glass wait for an open route, see the JIT section |
| `tools/` (test-parts, check-ui, check-links, wiki) | keep as-is (Node/shell) | no change |

## Phases

**P0 — skeleton (done).** Package builds, tests pass, CLI prints version/settings.
Exit gate: `blood check`, `blood lint`, `blood test`, `blood build` all green.

**P1 — settings & storage parity (done).** Full `settingSpec` table (231 entries,
generated from the Go source), SQLite storage with additive migrations, env forcing
incl. aliases, CLI read/write paths. Exit gate met: 16 tests including round-trip
against real SQLite and additive-migration (old DB → new binary); binary smoke-tested
(set valid, reject out-of-range, env-locked marking). Remaining in this area: the
"who" policy enum extension, structural JSON validation, and the HTTP admin API
(which lands with P2).

**P2 — HTTP core** (API side spiked, see below). **First increment done
(2026-12-28):** `serve` is real — a typed `http.Api` service (`serve.blood`)
with `GET /api/version`, `GET /api/settings` (all 231, from the SQLite store)
and `POST /api/settings/{key}` (validated writes; 422 on a refused value,
404 on an unknown key), served with `http.serve` on `PORT` (default 8787,
loopback like the Go default). 3 loopback tests + a curl smoke test against
the live-test DB copy. Error→status mapping via `impl http.Status`
(422 validation, 500 wrapped DB errors).
**Second increment done (2026-12-28): the static UI tree is served.**
The spike's open question is answered: a wrapping layer
(`layer StaticUi: http.App needs { http.App, std.sys.Fs, std.sys.Env }`,
`static_ui.blood`) forwards the API's routes and answers everything else
from the tree via `http.serve_file` (GET/HEAD, symlinks forbidden,
traversal segments rejected, 16 MiB cap, nosniff). The tree location is
`BLOOD_STATIC_DIR` (default `static`), like `PORT`/`DB_PATH`. Verified with
curl against the real 4.7 MB UI tree (index.html 200 + title, query
strings, API untouched, missing file 404, raw and `%2e%2e`-encoded
traversal 404) and a loopback test in the package.
**Third increment done (2026-12-28): saved-sessions storage.**
`sessions.blood` ports the sessions table (Go's `initDB` shape, byte-for-byte
columns) and its storage calls: create (256 KiB layout cap, like
`maxSessionLayout`), per-user load (newest first), ownership check, update
with the locked-layout refusal, delete-by-owner, delete-for-user, plus
`count`/`list_all` for the admin probe (`sessions-db` CLI command). The
`layout` column arrives by ALTER like Go's migration list; Blood's layer
reports a duplicate-column refusal as `sql.Error.Syntax`, which the named
catch skips and lets anything else propagate — an already-migrated database
is a silent no-op, mirroring Go's warn-and-continue.
Verified: 5 tests (round-trip, layout cap, locked-layout, additive on an
old database, cross-user isolation) + **cross-binary proof** — Blood's
`sessions-db` reads a Go-written row from the live-test DB, and the Go
binary still starts on the same database. The CRUD stays `priv` until P3
wires it into the sessions API (the lint's unwired-export rule).
**Fourth increment done (2026-12-28): the browser exit gate — and the
`/static/` asset-prefix fix it found.** The gate ran the built binary against
the real UI tree in a real browser (Chromium via Playwright). The first pass
failed: every `/static/*.js` and `/static/brand/*` asset 404'd (150 console
errors, `wrmPasskeys is not defined`), because the UI's script and image tags
use Go's `/static/` prefix while the layer served the tree at its root only.
`static_ui.blood` now mirrors Go's `staticHandler` (security.go):
`/static/<rel>` serves the tree's `<rel>` — vendor files
`public, max-age=604800, immutable`, the rest `no-cache` — and `/static/` +
`/static/index.html` redirect to `/` (Go's pre-v9 bookmark compatibility).
Traversal under the prefix stays blocked; the tree root remains reachable
(the same public files, one less hop). The static-UI test covers the prefix,
the cache policy, the redirect and prefix traversal.
Re-run in the browser: **0 page errors, 0 failed requests**, en and hr texts
render on the sign-in card ("Sign In" / "Prijava", "KORISNIČKO IME",
"LOZINKA"), 390 px and 1100–1920 px with no horizontal overflow, screenshots
checked. The only remaining console 404s are the two auth probes the UI
makes at boot (`/api/auth/me`, `/api/auth/config`); the UI degrades
gracefully on them (sign-in screen, no script errors) and they land with P3.
Known gaps for the P5 parity pass: `/favicon.ico` (Go embeds the icon via
`faviconHandler`; the tree carries `brand/favicon.svg`) and the app-shell
checks (top-bar overlap), which need sign-in and are carried by P3.
**P2 is done.** The sessions API wiring and in-memory runtime state land
with P3 (above); P2's exit gate is met.

**P2 storage, next group — the Workboard state (`user_state_store.blood`).**
Ported the storage of `user_ui` (the per-user tiles, layouts and preferences,
`user_ui.go`) and `user_events` (the Workboard's in-app event list,
`workboard.go`): both tables with Go's exact columns (`CREATE TABLE IF NOT
EXISTS`, no ALTER because Go adds no later column) and the
`idx_user_events_user` index. `user_ui` has the key allow-list and the 256 KiB
cap; `user_events` has the title and body limits, the 200-event keep count, the
one-copy-a-day rule for repeated `credential.*`, `git.new_version` and
`git.job_upcoming` events, the list limit default, unread, mark read (200 ids
at most), mark all and clear. The functions stay `priv` until the API layer
wires them. Tests: the Blood tables match Go's columns (checked with
`PRAGMA table_info`); Go's CREATE statements, copied verbatim, are accepted;
and a repeated `ensure_schema` is a no-op that keeps the rows. A cross-binary
check by hand (not in the suite): the Go binary from the same branch starts on
a Blood-written database and the reverse, with no `Upgraded table` line.
**Not ported:** the `events_changed` push, the callers of `recordUserEvent` (notify,
credentials, git), and `ensureTable`'s set-aside (neither table had an earlier layout).
The `/api/me/ui` and `/api/me/events` routes are declared (`serve.blood:221-241`; the
handlers are in `user_state_routes.blood`).
**Still open** in P2: `security_deviations`, `known_hosts`, `snippets`,
`bookmarks`, the notify tables, the vault and proxy tables, sharing (the teams directory is ported, below),
SSO and provisioning, and the inventory, backup, cluster, AI and git schemas.

**P3 — accounts & access model.** Users, roles, security levels, access modes
(any/allowlist/proxy). ~~Gate: owner decision on unaudited crypto~~
**Crypto gate decided (2026-12-28): use Blood's crypto** (see blocker 1);
the caveat stands — Blood's crypto is unaudited, so the Go binary stays the
running server until P5 and a crypto audit.

**First increment done (2026-12-29): accounts & access — password auth,
sessions and the auth API.** Four new modules plus the auth routes:

- `bcrypt.blood`: a pure-Blood bcrypt in the Go format (`$2a$`, default cost
  12, 72-byte password limit) so hashes stay readable by the Go binary;
  `hash_password` / `verify`, tests passing.
- `users.blood`: the `users` + `auth_sessions` schema with Go's additive
  migration list (including `sso_only`, which the first test pass was missing
  — Blood's SQLite layer reports "no such column" as `sql.Error.Usage`, which
  made the diagnosis awkward); `UserRow`/`SessionJoin` as `@derive(sql.Row)`
  with **`AS` aliases on every `COALESCE`** — Blood matches columns to fields
  **by name**, where Go's `Scan` is positional, so an unaliased expression
  column would not decode; load by id/name, role helpers, username/password
  validation, `sha256_hex`/`token_hash`/`random_token`, cookie format/clear,
  session create/lookup/delete (the DB holds `token_hash(raw)` and the cookie
  carries the raw token, as in Go), `record_sign_in`, the account lockout
  (`failed_logins`/`locked_until`, `login_max_failures`), lockdown read, the
  transport approximation helpers and `break_glass_ip_allowed` (CIDR match).
- `auth_payload.blood`: the `me`/`auth_config` payload builders mirroring
  Go's `mePayload`/auth config — version, restrictions, recovery codes,
  policy maps, access info, screen-lock/appearance policies — with truthful
  empty stubs (`"off"`, `false`, `0`, `[]`) and TODOs for the unported
  subsystems (passkeys, TOTP, LDAP/OIDC, teams, JIT, AI, mail, audit storage).
- `serve.blood`: `POST /api/auth/login`, `GET /api/auth/config`,
  `GET /api/auth/me`, `POST /api/auth/logout` wired into the `WrmApi`
  service, mirroring Go's check order (lockdown → disabled → TOTP →
  credentials → session → me). 24 route tests mirroring the Go coverage
  (sign-in + me round-trip, unknown user, wrong password, restricted session,
  disabled account, lockout, lockdown, forced lockdown, 2FA refusal,
  cookie/session expiry, logout).

**Decisions and approximations taken (all with TODOs in the code):**

- **Transport:** Blood's `http.Request` carries no peer address or TLS state.
  `http.serve` binds 127.0.0.1, so the default client IP is loopback;
  `WRM_TRUST_PROXY=1` without `WRM_TRUSTED_PROXIES` trusts the forwarded
  headers at Home level only, and with a proxy list the headers stay
  untrusted (Go's `TrustedProxies` semantics, approximated). `is_https`
  follows `X-Forwarded-Proto` the same way.
- **Error bodies:** Go's `jsonError` is `{"error": msg}`; built with
  `std.json` object/push/finish + `http.Response.json` (not
  `http.Response.error_json`).
- **Login body decode:** `Option<str>` fields + `text_or` → `""`; malformed
  JSON → 400 `"Bad JSON"`. Edge case: a bare `null` body is 400 in Blood
  vs 401 in Go (documented, not worth contorting the decode for).
- **Method mismatch:** a route with a wrong method is 405 `{"error":"Method not allowed"}`
  after the sign-in gate, as Go's handlers answer (the catch-all item below); a handler that
  ignores the method in Go still differs (listed there). The UI falls back to
  `t('auth_failed')` either way.
- **QR encoder (`qrcode.blood`):** the matrix is rsc.io/qr v0.2.0's, module for
  module, for 23 inputs at all four levels (`testdata/qr_go_matrix.txt`, dumped
  from Go). Two differences: the PNG bytes are not Go's (Go writes its own
  fixed-Huffman deflate; this writer uses `std.compress.deflate.deflate_zlib`), and
  there is no `tEXt` "Software" chunk. The pixels are Go's: Go's `image/png` decodes
  the Blood PNG with no pixel differing from `rsc.io/qr`. The mask is 0 for every
  code, as in Go (its library has no mask choice).
- **TOTP-enabled accounts:** the password step answers a pending token instead of a
  session (`serve.blood:581-585`), and the second step finishes the sign-in
  (`two_factor_routes.blood`, `auth_mfa_route`). The passkey steps are not ported, so
  the methods list is always `totp`.
- **Rate limiting:** the DB-backed account lock (`users.blood`) and the in-memory
  sign-in limiter (`login_limit.blood`, the port of helpers.go's LOGIN RATE
  LIMITING) are wired into the login and register routes (PR #28). The limiter's
  state is the stateful layer `LoginLimit.Memory`, a `Shared<Mutex<LoginState>>`
  created once in `provide`. A sign-in guess counts for its address and, for a
  name with no account, for that name; a right password clears its own counts, a
  refused attempt is taken back, and a wrong password stays counted. Register
  refuses a locked address and counts a wrong setup code and a taken name.
  The database take-back of an unsettled right password is ported
  (`users.blood` `account_take_back`, `serve.blood` `auth_login`): a refused right
  password (disabled or unconfirmed account, break-glass network, two-factor,
  lockdown, session failure) takes its count back as Go's `guess.end` does, and the
  lock that attempt set is lifted with the count set to `login_max_failures-1`. A
  wrong password, a refusal by the account lock and an unreadable count take
  nothing back, as in Go. Differences: a non-transient database fault in the
  take-back answers 503 (the best-effort rule of the other writes); the take-back
  runs before the response rather than in a deferred call; the limit is the one
  the attempt was counted with.
  Not yet ported: the second-factor and directory guesses, the confirmation limit of a signed-in
  session, and the pending-account branch (needs mail). Register does not clear
  the address on success, unlike Go: deliberate, since registration needs no
  password (see the owner decisions).
- **`mePayload`/auth config stubs:** truthful empty values for unported
  subsystems, each with a TODO; the portable parts (version, roles, access
  mode, screen lock, appearance, proxies) are computed for real.
- **Route answers:** the four auth routes declare `fails { http.Answered }`
  and fail with the ready-made Response (`json_error(503, …)` and friends), so
  the derive sends it. The login's session-creation answer (500 "Server error")
  passes through the outer catch unchanged.
- **Best-effort writes:** Go ignores the errors of `finishLogin`'s user update
  and of the session touch/delete. Blood passes over only the transient
  `sql.Error` variants (Busy, Timeout, Connection) and re-fails the rest, so a
  real database fault is not silently dropped.
- **CSRF:** the login and logout POSTs refuse a request without the
  `X-WRM-Request: 1` header or whose Origin (or Referer) host differs from
  the Host header (`csrf_blocked`, after Go's securityMiddleware). Go's
  `originAllowed` (the configured origins) is not ported yet.
  The P2 `POST /api/settings/{key}` route has the same check now: the typed
  route takes the request (`@http.request(req)`, left out of the typed
  contract) and fails `CsrfBlocked` (403). Its tests now send the raw request
  with the header. Its 403 body is the framework's status reason, not the
  JSON error shape Go uses — a difference to close in P5 parity.
- **Body cap:** the framework refuses a body over 1 MB with 413, the same cap
  as Go's default (`bodyLimitFor`). `decode_login` also refuses a larger body
  as Bad JSON, behind that cap.
- **Security review (PR description):** gitleaks clean on the branch; zizmor
  finds nothing in the workflows; the Go-only scanners (govulncheck,
  staticcheck, gosec) were not run because no Go file changed.
- **`hash_password` is public** (`bcrypt.blood:501`). The register route uses it
  (`serve.blood:934`, as Go's `apiAuthRegisterHandler` does), and so do the password
  and shares routes. The account seeds in the route tests use two precomputed cost-4
  fixtures (`HUNTER2_HASH`, `BOSSPASS_HASH`), checked by a test.
- **Lint:** `blood lint` reports 0 warnings. One advice remains
  (`sign_in_transport_error` takes two `bool`s; left as is).

**P3, registration — `POST /api/auth/register` (`serve.blood` `auth_register`).**
Follows Go's `apiAuthRegisterHandler`: CSRF, body, transport, account count, the
`registration` setting, the directory-only rule, username and password rules,
the e-mail rule, a cost-12 bcrypt hash, the insert and then the sign-in. The
sign-in finish (`finish_sign_in`: lockdown, session cookie, sign-in record, me
answer) is shared with login. `hash_password` is `pub` now. Refused with the
reason, never silently skipped:

- **The first account needs the setup code** (`setup_code.blood`, Go's
  `setupcode.go`). While no account exists, `serve` makes one 12-character code
  (three groups, no look-alike characters), prints it to the log and writes it to
  `first-admin-setup-code.txt` next to the database. Only a SHA-256 of the
  normalised code is stored (`app_settings._setup_code_hash`); the first
  registration must carry the code (case, spaces and dashes ignored, compared in
  constant time). A wrong or missing code is 403 with Go's message. The code is
  retired at once when the first account is made (the hash is deleted in the same
  transaction), and the file is removed at the next start. Deviations: no loopback
  shortcut (this build cannot see the peer address, so the code is always
  required); a database with no account and no stored code refuses the first
  account (the fix is a restart); the file is removed at the next start, not at
  the registration (the route has no path to it).
- **The first-run choices** (`first_run.blood`) are checked before anything is
  written. The profile (`personal` from a loopback peer, or `server`) and the
  access mode `any` are stored, with the security level `home`, in the same
  transaction as the account. Refused with the reason (400, nothing created): an
  allowlist or proxy access mode, the Business or Enterprise level, a personal
  profile from a remote peer, an unknown profile or mode, and self-signed HTTPS.
  An unknown security level is ignored, as Go ignores it. The audit entries of the
  registration (`auth.register`, `access.install_profile_set`, `security.level_changed`)
  are written in the account's transaction (see the P4 first-run entry below).
- **E-mail confirmation.** When the shared `mail_settings` row says mail is
  ready, the route answers 403 instead of sending a link. A database with no
  `mail_settings` table counts as not ready, as in Go. A public URL of only
  slashes is not ready either (Go's `mailLinkBase` trims it).
- **`local_login=break_glass`.** Registration is refused (403, Go's text, no entry) while
  an enabled OIDC or LDAP provider exists, as Go's `localLoginLimited` decides it
  (`users.blood` `local_login_limited`; see the P4 note on the break-glass notice below).

The in-memory attempt limiter, as for sign-in, is wired into the register route
(`serve.blood:870,891`). Deferred: the self-signed HTTPS of the first account (refused,
see above), and the remote-peer check of the personal
profile, which uses this build's transport approximation (loopback unless a proxy
header says otherwise). `auth_config` reports `setup_code_required` from the
stored code. Tests: 11 `register` tests in `serve.blood` from the registration
increment (closed, open with a verifying cost-12 hash, duplicate, username and
password messages, CSRF, bad JSON, mail refusal, break-glass refusal, lockdown,
sign-in through login), plus the setup-code tests (no code, wrong code, no stored
code, the right code in lower case with the choices stored, a refused choice that
creates nothing and keeps the code, and the config flag). Cross-checked with
`golang.org/x/crypto/bcrypt` v0.61.0: it verifies a Blood-written hash and rejects
a wrong password.

**Setup-code smoke test (built binary, scratch database):** the file and the log
line are written at start; a missing or wrong code and a refused choice are
refused; the right code (lower case) makes the administrator with a session
cookie; the code is then refused; a restart with an account removes the file.
The Go binary (the same branch's `remote-manager`, v14.63.4) starts on a copy of
that database, with the WAL, and reads `first_run: false`, the stored
`install_profile` and `security_level`, and signs in the Blood-created
administrator (HTTP 200). Its start prints one warning: the pre-upgrade copy
fails with `no such table: audit_log`, because the Blood serve path does not
create the audit table yet; Go writes a `system.upgrade_copy_failed` entry and
starts anyway.

**P3, saved sessions — `GET`/`POST /api/sessions`, `PUT`/`DELETE /api/sessions/{id}`
(`serve.blood`, `sessions_payload.blood`).** The routes follow `main.go`'s
SESSIONS section and its check order: the CSRF rule, the sign-in (401, or 503
when the database cannot say), `Bad ID`, the owner (`Not found`), the body, then
the storage's lock, layout-size and name checks. A locked session needs
`?force=true` to delete. The sign-in also applies Go's restricted-session,
screen-lock and auditor refusals, since their stored state can come from a
shared database. The sessions table's pane columns reference `connections(id)`,
and SQLite refuses inserts while that table is missing, so the Blood database
creates the base of `connections` with Go's `initDB` statement (verbatim); the
connections storage, its later columns and its API are not ported. Deviations,
all marked in code: pane connection names are not returned; no `sessions_changed`
push (events not ported); the body cap is 1 MB (Go: 2 MB); default timestamps use
the server's zone offset, UTC without one; a failed lock read or delete is
answered as an error (Go deletes a locked session anyway and answers 200 when the
delete fails); a wrong method is answered after the sign-in gate (401 first, as Go's
authGate; the catch-all item below). These routes write no audit entries in Go. Tests: 12 route tests, 2
storage tests and 6 payload tests; a cross-check with the Go binary (it starts on
a Blood-written database and reads and writes the sessions) was done by hand.
**Scripted cross-check (`tools/blood/compare_sessions.py`, 2027-01-01).** The same 39
requests run on the Go binary and the Blood binary, each on its own database seeded
with the same users and connections (invented names only). The script compares the
status, the normalised body and the final `sessions` rows. On `origin/main` 59ae074,
built with Blood 0.0.30: 38 of 39 responses are the same, and the final rows are the
same. The one difference is the deviation above: `GET /api/sessions` omits
`pane1_conn_name` (Go returns `demo-connection`). Run it from a directory that holds
both binaries and the UI tree: `GO_BIN=… BLOOD_BIN=… STATIC_DIR=… WORK_DIR=… python3 -I
tools/blood/compare_sessions.py`.

**P4, sixth increment — the auth routes write their audit entries (`serve.blood`,
`audit_append.blood`, `audit_route_test.blood`).** The sign-in, sign-out and
registration routes write the entries Go writes for the same events:
`auth.login`, `auth.login_failed` (Go's reasons: `lockdown`, `unknown user`,
`wrong password`, `account not confirmed`, `account disabled`, break-glass
network), `auth.account_locked` (on the wrong attempt that sets the lock),
`auth.break_glass_login`, `auth.logout`, and on the first run `auth.register`,
`access.install_profile_set` and `security.level_changed`. Action names, user,
address, target and details keys are Go's; each write goes through `write_entry`
(the chained append), and each also gets Go's `AUDIT …` program-log line. The
data key is read at each write from `ENCRYPTION_KEY`, `ENCRYPTION_KEY_FILE` or
`<db>.key` (`load_key`). With no key, the unsigned row Go writes is kept and the
verifier refuses the log at it; a failed write is logged and the request goes on,
and the entry waits in the queue of the seventh increment. Written: the `local_login`
limit (`serve.blood:573`), the break-glass notice to other administrators
(`serve.blood:493`), the second-step entries of two-factor sign-in
(`two_factor_routes.blood:200-207`), `auth.account_locked` for an unknown name
(`serve.blood:536`), and the alert and SIEM hooks (`serve.blood:416-432`: the
`security.alert` rows, the break-glass one included, and the jsonl export). Not written
yet: `system.https_self_signed_failed` (self-signed HTTPS is refused, so there is no TLS),
and the off-machine alert and SIEM channels (no channel is sent in this build). Go's
verifier accepted a log that Blood wrote and extended (10 rows checked, 0 unsigned). Eleven tests cover
the entries, the chain and the refusals.

**P4, first-run entries after the account's transaction (`first_run.blood`, `serve.blood`).**
The first account is made in one write transaction with its choices and the retirement of the
setup code (`first_run.create_first_admin`), the owner's decision 0e. Its audit entries are then
written by the route, in Go's order and with Go's details, through the audit queue
(`audit_write`), as Go writes them after the insert: `auth.register` (`{"admin":true}`), then
`access.install_profile_set` and `security.level_changed` when those choices are stored. Each is
the same chained write as an ordinary registration, and the audit gates apply per entry. An
entry the database cannot take waits in the queue and is written when it takes it again (after
the queue's wait); the account stays. The program-log line is printed before each write, as in
Go. Checked against the Go binary on the same first registration: the same status, account,
settings and audit rows, in the same order (timestamps differ). Tests: the transaction writes no
audit row; with a mark that cannot be read the account is made and the entries wait; once the
mark is readable and the wait has run out, the next audit write writes them in order and the
chain verifies.

**P4, second-step and unknown-name entries (verified; the code was already on `main`, this
increment adds no code).** The two items that were listed as not written are written:
`auth.account_locked` for an unknown name (`serve.blood`, `password_step`), and the entries of
the second step (`two_factor_routes.blood`, `second_step`). Each goes through `audit_write`, so
the gate, the queue and the chain are the same as for the other auth entries. The unknown-name
lock is audited before the attempt's `auth.login_failed` (`{"reason":"unknown user"}`), under the
lower-cased name without a NetBIOS domain, with user id 0 (Go's `guess.wrong`, then
`auditLogAs(..., username, ...)` with the trimmed name). In the second step: `auth.account_locked`
(`{"minutes":"15","reason":"2fa"}`) before `auth.login_failed` (`{"reason":"wrong 2FA code"}`) on
the attempt that sets the lock; `auth.recovery_code_used` (`{"left":N}`) before the sign-in's
`auth.login` with method `recovery_code`; and `auth.login` with method `totp` for a right code.
Go's sources: `users.go` (`apiAuthLoginHandler`, `apiAuthMFAHandler`) and `helpers.go`
(`guess.wrong`).

Go comparison (`remote-manager/` built from `origin/main` de22e4c, and the Blood build of the same
tree; empty databases, one per scenario; the same requests from 127.0.0.1 with the same user
agent). Four scenarios: an unknown name `DEMO\Demo-Ghost` sent eleven times (the tenth attempt
locks it); ten right passwords each followed by a wrong code (the tenth wrong code locks the
account, the eleventh password is refused); a wrong code and then a right code; a recovery code.
The HTTP statuses agree at every step (401, 429, 200), and the audit rows agree in action,
target, details, user name, address, user id and order. The one difference is Go's
`security.alert` rows (`failed_signins`, 2 in each lock scenario): Blood wrote none at that time,
because the alert hooks were not ported; slice S2 writes them (see the S2 paragraph below). The Go
check is a scratch script outside the repository.

Tests (already in the suite): `audit_route_test.blood` (the unknown-name lock, and the second
step's wrong-code, lock and recovery entries) and `two_factor_route_test.blood` (the right code
writes `auth.login` with method `totp`; the recovery code is audited with the codes left).

**P4, break-glass notice and the `local_login` count, checked against Go (`break_glass.blood`,
`users.blood`, `serve.blood`, `audit_route_test.blood`).** The notice of `breakGlassSignedIn` is
written: after `auth.break_glass_login`, each other active administrator (not disabled, not the
account that signed in, table order, as Go's query) gets the event in the in-app list, with Go's
title and body in the recipient's language (`notify_prefs`: `hr`, otherwise English). What is not
written, and why: the channel part of `notifyUser` (`notify_subscriptions`, `notify_pending` and
the dispatcher, the notifications addon of P4, so a subscribed channel gets no message here); the
live `events_changed` push (no hub); and the `security.alert` row that Go's alerts.go writes for a
break-glass sign-in (rule `break_glass`, setting `alert_break_glass`, default on). That row goes to
the audit log and the SIEM, and tells no administrator (`notify` is false). Since slice S2 the row is
written (see the S2 paragraph below); its SIEM copy is not sent yet (the alert hooks). The `local_login` count is Go's `localLoginLimited`: the enabled rows of
`oidc_providers` plus the enabled rows of `ldap_directories`, read on each request, with a limit
only under `break_glass`. Deviation: a table that is missing counts no provider for that table, where Go
would answer 503. Go's initDB creates both tables, so a database Go made always has them; a database
only Blood made can lack them. The register, login and auth-config answers use the same count.

A side-by-side run with the Go binary (`demo-*` accounts, the same seeded rows, one database each, both
made by the Go binary's start-up so they have Go's tables) matched on the sign-in answers, the notices (title,
body, recipient, language and order), the `local_login_limited` flag, the limited sign-in and
registration answers with their texts and audit entries, and the user count. The one difference was the
Go `security.alert` rows listed above, which slice S2 writes. Tests: the notice in `audit_route_test.blood` (both languages,
the disabled administrator left out) and the count (an enabled OIDC or LDAP provider limits, a
disabled one does not, a missing table counts as none, and only `break_glass` limits).


Crypto review (standing rule): the review has not started and no reviewer is named. This
change touches the audit chain's write path, not the cipher, and keeps the chain rules.

Go comparison (2026-12-31, the first account with its choices, on empty databases): the same
status, account, settings and audit rows, in the same order, as the Go binary (timestamps differ).
Deviations: the three entries share no transaction with the account (decision 0e); each is
stamped when it is written, as in Go. A refused write waits in the queue instead of refusing the
account. Tests: `first_run.blood` (the transaction writes no audit row) and `audit_route_test.blood`
(the account is kept while a mark cannot be read; the entries wait; the next audit write, after
the wait, writes them in order and the chain verifies).

**P4, seventh increment — the audit write queue (`audit_queue.blood`).** Ported
`pending_writes.go`. An audit entry the database does not take waits in memory and is
written, in order, when the database takes it again; the chain keeps the order of the
calls, and each entry is hashed when it is written. The queue is bounded at 10000
entries. An entry gets 5 tries, counted only while the database takes other writes,
waiting 1 s doubling to 30 s; an entry refused for good is dropped. A full queue or a
drop counts a loss, and when the queue empties `security.audit_lost` records how many
were lost (Go's details). The decisions are pure; the state is the layer
`AuditQueue.Memory` (a `Shared<Mutex>`, provided with `LoginLimit.Memory`), and
`WrmApi.Sqlite` needs the service, so every `provide` with it provides the layer.
`audit_write` writes through the queue, so a failed auth-route entry waits rather than
being dropped. Deviations: retries happen on the next audit write once the wait has run
out (no background loop); the queue is in memory and is not drained at exit (no stop
hook); no alert or SIEM hook runs for a stored entry. Tests: the decisions; the queue
against the database and the chain; a sign-in whose waiting entry is stored by the next
sign-in. Smoke test: a refused sign-in's entry was stored first by the next sign-in,
and Go's verifier accepted the log.

**P2 storage, connections (`connections.blood`, namespace `wrm.connections`).** Port
of the connections table from `initDB` (`main.go:1351-1365`, the connections
ALTERs at `1905-1976`, the indexes at `2008-2013`), with Go's columns in Go's
order: the final table has Go's 25 columns. The storage rules of
`normalizeConnection` (`main.go:2286`) and the jump-host rules of `validateJump`
(`jump.go:278`) are ported. The create, update, delete, get and list calls exist,
all `priv` until the connections API lands. Passwords and private keys are stored
with `wrm.crypto.encrypt_with` under the data key the caller loads
(`load_key`, as Go's `encryptValue`); the list returns flags only, and
`secrets_of` decrypts for the server. `ensure_connections` in `sessions.blood`
calls `wrm.connections.ensure_schema()`. The folders table (Go's columns, `folders.blood`)
is created there too, by `wrm.folders.ensure_schema`, which runs first: SQLite refuses an insert
into a table whose parent is missing (see the owner decisions). Not ported: the connections API and its
handlers, the connection view, the SSH key store and the vault and their checks,
the folder ownership check (the API must make it before storing a folder id),
proxies, sync and folder links, the option normalizer, the connections' tag list
(normalizeTags: the tags of a connection are still checked in their plain form), the audit
entries and the delete cascades. Deviations: options, tags, notes and BMC text
are stored as given (the caller normalizes); a serial port keeps no password on
update (Go could keep an old one: stricter). Tests: 19 for the connections
storage (the schema against Go's final column list, the repeat-safe ALTERs, the
CRUD round trip, per-user isolation, encrypted secrets as `ENC:` values, no
secret in a list, the normalizer rules and the jump-host rules). Smoke test: the
built binary starts on the Blood schema, and Go starts on a copy of the
Blood-written database with no migration warnings.

**P4, two-factor enrollment (`two_factor_enroll_routes.blood`, `totp.blood`, `qrcode.blood`).** Ported
`POST /api/auth/2fa/setup`, `enable`, `disable` and `recovery` (Go's `apiAuth2FAHandler`), with Go's check
order, messages, status codes and audit entries (`auth.2fa_enabled`, `auth.2fa_disabled`,
`auth.recovery_codes_regenerated`). The helpers are in `totp.blood`: the pending secret (encrypted, as
Go), the enable transaction (a restricted session's first factor, as `firstFactor`), the disable write
and the recovery codes (`newRecoveryCodes`). `qrcode.blood` gains `data_url` (Go's `qrDataURL`).
The step-up of the setup and of a password-less account is `adm_step_up` (`requireStepUpAlways`), and
the password confirmation under the sign-in limit is the password route's `confirm_current`.
Cross-check with the Go binary on one seeded database: the same 20-step scenario (setup, a stale
step-up, wrong and right codes, a replayed code, recovery codes for disable, recovery regeneration,
the restrictions and bad JSON) gives the same statuses and messages for 18 steps, the same database
state and the same audit rows. Two steps differ outside the 2FA routes: the sign-in answer's body
(its shape is the sign-in route's, not ported here) and a GET on a route (Go's JSON 405, the router's
plain 405). Deviations: no e-mail notice (mail is not sent); passkeys are off, so Go's
`hasSecondFactor` is `totp_enabled`; the step-up answer lists no SSO providers (none are ported); a
key that cannot be read answers 500 before any guess is counted (Go would check against an empty
key); a body that does not decode reads as empty fields. Tests: 10 (the setup's step-up and its
refusal, a second setup refused, the enable's pending and wrong-code refusals and the right code, the
disable's password, code and success, the refusal of an account without two-factor, the recovery
codes, the restrictions, the session and CSRF refusals, the recovery code shape and hashes, the QR
data URL).

**P4 — addons.** Git workspace, jobs, notifications, lint, MCP (`pkg/mcp` exists).
Each addon gets its own module + tests mirroring the Go `_test.go` coverage.

**P4, first increment — the audit hash chain (`audit_chain.blood`).** Ported
the chain primitives of `audit.go`: `auditChainKeyOf` (SHA-256 of the data key
and the label) and `auditHashWith` (`h2:` + HMAC-SHA256 over the JSON array of
the previous hash and the entry's fields). The JSON follows Go's `json.Marshal`
byte for byte, including the `\u003c`/`\u003e`/`\u0026` and U+2028/U+2029
escapes. Pure functions, no database writes: a Blood row written without the
chain would fail Go's integrity check, so the chained storage waits for this.
Vectors come from a Go program that copies the two functions verbatim (kept
outside the repo); the test asserts the chain key, and the hashes of an entry
and a second, escaped entry chained to it.

**P4, second increment — the audit_log table and a fail-closed verifier
(`audit_store.blood`).** Ported Go's `audit_log` schema (the base table plus
the four columns Go adds with ALTER) and the core of `verifyAuditChainFrom`:
each entry keyed (`h2:`), linked to the one before, and hashed with the chain
key. The verifier is fail-closed: an unkeyed entry, text with a NUL byte, a
broken link or a changed entry is reported as not verified, never as OK. A log
with a signed mark (`_audit_mark` in `app_settings`) is checked (fourth
increment, below). Key rotation is ported for every stored value except the audit log
(`keyrotate.blood`, the `rotate-key` command in `main.blood:195`). The CLI's unkeyed
entries are not ported either; they fail the link or hash check, so they are reported,
not passed.

**What OK means:** the chain is intact. Without a mark it does not prove the
log is complete at its end, because removing the newest entries is detectable
only with the mark. With a mark, OK also means the log reaches the mark. The
first PR's text said a log with marks was refused; the code did not do that
until the follow-up fix (`_audit_mark` refusal, with tests).

The check reads a three-entry chain that Go's functions produced (zero ids
stored as NULL, as Go's insert does), and it catches a changed entry, a removed
entry, an unkeyed entry, a mark and a wrong key.

**P4, third increment — the signed mark's pure core (`audit_mark.blood`).**
Ported `auditMark`'s JSON form (`@derive(std.Json)`, Go's field names), `mac`
(HMAC-SHA256 over the label and the fields, lower hex), `signedBy` with the
current chain key (constant-time compare, `std.crypto.ct_eq`) and `startMoved`
(the retention rule). The MAC matches the Go mark byte for byte, and the JSON
decodes Go's stored form. Not in this increment: reading and moving the mark in
the database, the earlier signing keys after a rotation, and the in-process
memory of the newest mark.

**P4, fourth increment — the verifier checks the signed mark
(`audit_store.blood`).** A stored mark is now checked instead of refused. The
mark must parse, be signed by this log's chain key, be reached by the log (the
entry it names is there with the hash it signed), and name the log's first
entry. Otherwise the log is refused, with the reason. A mark signed by an
earlier key (after a rotation) and moves at the start (retention) are not
ported, so those logs are refused too. Tests: a valid mark verifies; a log cut
off before its mark, a changed mark, a mark from another key, an unreadable
mark and a log that starts at another entry are each refused.

Cross-binary check (`audit_go_fixture.blood`): the 11-row log that the Go binary
wrote, with its `_audit_mark`, verifies in full. A copy cut off before the mark's
last entry is refused.

**P4, fifth increment — the chained write (`audit_append.blood`).** Ported
Go's `auditAppend` branch that writes one entry and moves the signed mark in the
same transaction. The transaction takes the write lock first (`sql.tx_write`,
as `auditTx` does). The new row's hash is the chain hash over the previous hash
and the fields; the mark is the JSON Go writes (field order and escapes), with
its MAC under the chain key, and `first_id`, `first_ts` and `keyed_from` follow
`auditExtend`. A log without a mark gets its mark together with
`security.audit_mark_created`, as Go writes it. Requests the chain cannot take
are refused with nothing written: no data key, a NUL byte, an unreadable,
forged or unreached mark, or a moved start. `format_rfc3339` keeps nanoseconds,
so the stamp is cut to whole seconds (`now_rfc`) before it is written. Tests:
the Go vectors for an empty log, four appends and a legacy log; a Go-written log
that Blood extends; tamper detection after an append; each refusal. A scratch
run of Go's own verifier accepted the logs Blood wrote.

**Not ported (as of this increment):** `security.audit_broken` (a forged, unreached or
moved-start log is refused instead of recorded), the PostgreSQL form, the
`auditWrite` call sites (redaction, the details limit, the program log, alerts,
SIEM, `keepWrite`), and the admin API. Legacy logs with unkeyed entries: Blood
appends and writes the mark, but `verify_chain` still refuses such a log at the
unkeyed entry (existing behaviour). The earlier signing keys after a key rotation,
the in-process memory of the newest mark, and the retention trim were ported later
(see their increments below).

**P4, append-only triggers (`audit_store.blood`).** Ported Go's
`audit_log_no_update` and `audit_log_no_delete` triggers (`createAppendOnlyTriggers`,
SQLite form). They are created with the table in `ensure_schema`, with Go's names
and messages, so Go's `CREATE TRIGGER IF NOT EXISTS` is a no-op on a Blood
database. Refused: any UPDATE of `audit_log`, and a DELETE of an entry younger
than seven days. The retention trim deletes only older entries, so it passes.
Tests that tamper with the log drop the triggers first, as Go's tests do (the
attacker has the file). `trim_log` runs `ensure_schema` first, which creates the
triggers again, so the Go-written trim test calls the trim core inside the
transaction instead. Test: `append-only: the log refuses an UPDATE and a DELETE of
a recent entry; an older one can go`. Not ported: the PostgreSQL form, and the
triggers of `file_transfers`, `session_recordings` and `file_edits` (those tables
are not in Blood yet).

**P3, session keepalive (`keepalive_routes.blood`).** Ported `GET /api/auth/keepalive` (main.go
apiAuthKeepaliveHandler): the browser polls it every minute, and a 401 ends its session view. The
route runs the same session checks as every route (session_user: the cookie, the idle expiry, the
screen lock, which allows this route), and answers Go's map in Go's key order:
`{"status":"alive","user_id":N}`. Test: a signed-in user gets the answer; no session gets 401.
Smoke test with the built binary: the same two answers.

**P3, step-up confirmation (`step_up_routes.blood`).** Ported `POST /api/auth/step-up`
(roles.go apiAuthStepUpHandler), the confirmation that a sensitive action asks for. The account's
password confirms the holder, and its second factor too when it has one (the sign-in's second-step
check); the session's `step_up_at` is then the moment of the confirmation, which the freshness rule
(`step_up_minutes`) reads. The order is Go's: CSRF, the session (a restricted one is 401), the body,
the confirmation limit (429 with the minutes to wait, Go's text), the password, the second factor,
the store and the `auth.step_up` entry; a wrong guess is counted, audited as `auth.step_up_failed`,
and at the limit the session is deleted (`auth.confirm_signed_out`, reason `step-up: …`) and answered
401 with `signed_out: true` and the cookie cleared. Deviations: a passkey proof is refused with 403
before any guess is counted (passkeys are not ported); an account with no password gets Go's
passkey-only answer; a second factor or key that cannot be read is 500 and the attempt stays counted.
Tests: the right password, a wrong one, no session and a restricted session, a passkey proof, a body
that does not decode, the CSRF header, and the sign-out at the limit. Smoke test with the built binary:
the CSRF refusal, the wrong and the right password with their audit entries.

**P4, admin verify route (`admin_audit_routes.blood`).** Ported `GET /api/admin/audit/verify`
(audit.go apiAdminAuditHandler, the verify branch). An administrator or a security auditor may read
it (requireAuditRead); the answer is Go's auditVerifyResult in Go's field order, and the
`admin.audit_verify` entry carries Go's details (`{"broken_at","checked","ok"}`). The check is
`verify_chain_known` against the newest mark this process remembers (audit_mark_memory.blood), so
the route is the caller that the verifier's public entry needed. Deviations: a key that cannot be
read is 503 (Go checks the entries without the key); `unsigned` and `weak` are always 0 (an unkeyed
entry is refused by this build's verifier, and the command-line entries of old versions are not
ported); the table is made by the verifier when the installation has no audit entry yet (Go makes
it at start). Tests: an administrator, a plain user (403, Go's message), an auditor, and a changed
entry (ok false at that entry). Smoke test with the built binary: no session 401; the administrator
`ok true`; a row changed with `sqlite3` (after the triggers are dropped) answers `ok false` with
`broken_at` 1. The list route (`GET /api/admin/audit`) is in the entry below.

**P2, snippets API (`snippets_routes.blood`, `snippets.blood`).** Ported the four routes of
`/api/snippets` (snippets.go apiSnippetsHandler): `GET` the list (the snippets the user sees, their
own and the shared ones, each with its owner's name when it is another user's), `POST` a create,
`PUT /api/snippets/{id}` an update and `DELETE /api/snippets/{id}` a delete. The storage (the rules
of validateSnippet, the owner's and the administrator's checks, the 1000 limit) is `snippets.blood`,
whose functions are now public. Go's order is kept: the CSRF rule, the sign-in, the id, the
visibility ("Not found" before the body is read on an update), the body, the storage's checks.
Answers: a create and an update answer 200 with the stored snippet (Go's shape, no owner on the
answer), a delete answers `{"ok":true}`. Audit: `snippet.created`, `snippet.updated` and
`snippet.deleted`, with Go's details keys in Go's sorted order and the command cut to 300 characters.
Deviations: the events stream is not told of a change (events are not ported); a database error is
503 (Go answers 500, or ignores a failed delete and answers 200); an unknown scope names the value
as the text reads it; a GET on one snippet is not declared, so the router answers it. Tests: the
create and the list with the audit entry, the refusals (a missing name, a bad body, a group that is
not text), the owner's update and another user's "Not found", the owner's delete and a second
delete, a plain user's share refused and an administrator's share seen by another user with its
owner, and the sign-in and CSRF refusals. Smoke test with the built binary: create, list, update,
delete, a missing name (400), and the three audit entries.

**P4, admin audit list (`admin_audit_routes.blood`, `audit_store.blood` `list_entries`).** Ported
`GET /api/admin/audit` (audit.go apiAdminAuditHandler and queryAudit): the entries newest first, as
Go's auditEntry in Go's field order, with its filters: `q` (free text over the action, target,
details, user name and address), `action` or `type` (a prefix), `user`, `conn` and `session`
(positive numbers), `from` and `to` (a bare date is its whole day, a minute or an RFC 3339 time is
its UTC second, an offset is converted), `before_id`, and `limit` (1 to 1000, 200 otherwise). The
reader is the verify route's (an administrator or a security auditor). The list writes no entry, as
Go's does. Deviations: a query string this build cannot read is 400 (Go takes the first of a repeated
parameter); a database error is 503 (Go answers 500 with the error text). Tests: newest first and the
filters, the date range, the refusals, a plain user (403) and no session (401); `time_bound` on Go's
forms. Smoke test with the built binary: the list, `limit`, `q`, `action`, the date range and
`before_id`. The `format=csv` branch is the next entry.

**P4, audit CSV export (`audit_csv.blood`, `admin_audit_routes.blood`).** Ported the `format=csv` branch
of `GET /api/admin/audit` (audit.go apiAdminAuditHandler). It reads the rows of the list with the same
filters, newest first, up to 100000 (queryAudit's cap; `limit` is not read). The header and the column
order are Go's. The values are Go's: `csvSafe` on user, target and details (an apostrophe in front of a
value that starts with `=`, `+`, `-`, `@`, a tab or a carriage return), and encoding/csv's quoting, which
quotes a field that holds a comma, a double quote, a carriage return or a line feed, starts with a
Unicode space, or is `\.` (the double quotes doubled, the line feeds kept). A missing connection or
session id is an empty cell. The answer is `text/csv; charset=utf-8` with
`attachment; filename=wrm-audit-<local time>.csv`. The export writes `admin.audit_export` with
`{"rows":N}` after the rows are read and before the body, as Go does, so the entry is not in its own
file. `format` must be exactly `csv` (Go does not trim it; `format=CSV` and `format=%20csv` are the JSON
list). The access rule is the list's: an administrator or a security auditor, a plain user is 403 with
Go's message. Deviations: a database error is 503 (Go answers 500 with the error text); the time in the
file name is UTC when the system cannot give the zone offset (`local_stamp`, serve.blood). Tests
(audit_route_test.blood): the exact body of four rows that exercise each quoting and formula rule, the
header and the audit entry, the filters and the ignored `limit`, the `format` cases, a plain user (403)
and a security auditor (200), and the cap (100005 rows give 100000, newest first). Cross-check
against the Go binary (on databases seeded with the same rows, 10 demo rows with the quoting cases and
a 100005-row bulk set): thirteen filtered exports and the cap are byte-identical in body, status and
content type, both `format` fallbacks are JSON, and the `admin.audit_export` entries have the same
counts. The unfiltered export was compared by its header and its seeded rows only: the sign-in and
first-run entries of the two binaries differ, because at the time of that check the serve-path entries were not all written yet
(the sixth P4 increment, above, writes the sign-in and registration entries). A plain user's 403 on the CSV was not compared with Go.

**P4, security alert rules, slice S1 (`alerts.blood`, namespace `wrm.alerts`).** Ported the pure
decisions of `alertCheck` (`alerts.go`) and their texts: the switch in Go's order (the first case that
claims an entry decides it, even with its setting off), the eleven rules (break-glass sign-in with no
notice, break-glass access, new administrator, secret reveal, AI full access, audit broken, audit lost,
recording failed, SIEM entries skipped, the identity provider's last administrator, audit or SIEM turned
off), each `alert_*` setting, the failed sign-ins (the address and account keys, the window, the limit,
one alert per key per window, the two texts), and the hourly and daily dedupe (`alertOnceIn`) over an
injected clock value. The texts are Go's, English and Croatian, character for character. The inputs are
an entry (action, username, address, target, details as text) and the settings as explicit values; the
history of failed sign-ins and the claimed dedupe keys come in as values, and the caller records them.
Not ported, by design (slices S2-S6): raising the alert (the `security.alert` audit row and the notice to
administrators, which need the notices and SIEM tables and `notifyUser`), `mailObserve`, the SIEM export,
the leader forwarding of a failed sign-in (cluster state), the pruning of the failure table at 10000 keys,
and `alert_cli_reset` (its alert is raised by the CLI path, not by `alertCheck`; ported with that path, see the CLI reset item).
**Premise correction.** The scoping said "security.* entries never match (alerts.go:45)". Go's guard is
the prefix `security.alert` only. `security.audit_broken` and `security.audit_lost` are rules (their
cases in `alertCheck`), so they do match; the port keeps Go's behaviour, and the tests say so.
**Go comparison.** A throwaway Go test (outside the repository) ran Go's `alertCheck` on 41 cases from
one shared case table (every rule, every `alert_*` setting off, the repeats that dedupe, the failed
sign-in threshold over three calls, the mixed-case account). Blood gives the same rows, text and notice
flag for all 41 cases (24 cases raise rows; the other 17 are the none-cases). A flipped expected flag
makes the comparison fail, so it is not vacuous. Deviations: the rules are `priv` until S2 wires them
(the lint's unwired-export rule, as in `sessions.blood`); the detail values are text (Go's `detStr`:
a bool is `true`/`false`, a number is `fmt.Sprint`), so the S2 caller converts the JSON; the account key
is lower-cased with Blood's `std.text.lower` (Go's `strings.ToLower`); the caller, not this file, records
the clock value of a claimed dedupe key. Tests: 25 rule and decision tests (one per rule, each setting
off, the guard, the failed-sign-in threshold and window on a fake clock, hourly and daily dedupe, the
break-glass notice).

**P4, security alert rules, slice S2: the write path raises the alerts (`audit_queue.blood`, `alerts.blood`, `serve.blood`, `break_glass.blood`).**
The local part of the hooks. Every stored audit entry goes through the rules (`alerts.blood`
`observe`, Go's alertObserve and alertCheck) under the audit queue's lock, in the order the entries
are stored: a row written at once, a row that waited and is written late, and the security.audit_lost
row all count. The queue hands back the alerts the entries raised, and the route's `audit_write`
writes each one after the lock is released: a `security.alert` row (user `system`, no address, the
rule as target, Go's details with the keys sorted: rule, summary, summary_hr, source_action, user,
ip, target). It is an ordinary audit write, so it is chained and waits in the queue when the database
refuses it. When the rule says notify, each active administrator gets the in-app event
(`security.alert`, `wrm.break_glass.tell_admins`) with Go's title and body in the recipient's
language. The failed sign-in history and the dedupe keys live in the queue's state, per process, as
Go's alertFailures does (the pruning above 10000 keys included). The settings are read on each write,
from the stored settings and the environment. The guard is the `security.alert` prefix only, so the
alert rows never feed themselves, and `security.audit_lost` and `security.audit_broken` are rules, as
in Go.

Not sent, by the owner's decision (1) below: no channel of `notifyUser` (the notification subscriptions
and their dispatcher), no mail, no SIEM copy, no webhook. Not ported: the leader forwarding of a
failed sign-in (no cluster in Blood). The CLI reset alert (`alert_cli_reset`) is ported with the CLI path; see the CLI reset item.
**Notification subscriptions and quiet hours (`notify.blood`, `notify_routes.blood`, `notify_api.blood`; Go: `notify.go`, `apiNotifyHandler`, `notifyPrefs`).** GET and PUT `/api/notify` are ported, with Go's field order, texts and status codes. The tables `notify_channels`, `notify_subscriptions`, `notify_prefs` and `notify_pending` are created with Go's DDL and indexes (additive). GET answers `enabled`, the 34 events, the enabled channels, the user's subscriptions, the prefs and the pending count. PUT checks, in Go's order, the limit of 200 subscriptions, then each subscription (the channel must be enabled and the event known), then the prefs (the zone, then the quiet hours as HH:MM). It stores the prefs, drops the subscriptions of the enabled channels and of deleted channels, all in one transaction, and audits `notify.settings_changed` with Go's details. The body limit is Go's 64 KiB, and a body that is not JSON is `Bad JSON`.
  Not ported, each with its reason: (1) **channels**: creating or changing one is not ported, because every channel kind (email, Telegram, Slack, Teams, Discord, ntfy, Gotify, Pushover, webhook) sends off the machine (owner decision (1)). A subscription to a channel that another server made is refused with `CHANNEL_NOT_PORTED`, since its address cannot be checked here. (2) **the queue**: no `notify_pending` row is written, so the pending count shows only what the table holds. (3) **the message text** (`title` and `body`, in the user's language) and the test message (`POST /api/notify/test`, which is unrouted here). (4) **the zone check** reads `/usr/share/zoneinfo`; Go's `LoadLocation` also reads `ZONEINFO`, which this build does not. Tests: `notify_test.blood` (the rules) and `notify_route_test.blood` (the routes).

**Route limit: the SIEM routes moved to `SiemApi`.** Adding `/api/notify` pushed `WrmApi` over the derive's "plan wired visit limit" again. The five SIEM routes moved to `siem_api.blood` (`service SiemApi`, mounted from `WrmApi` like the JIT and proxy routes). The paths, methods and answers are the same, and the SIEM route tests are unchanged.

**Leader forwarding, single server and decision (`cluster_leader.blood`, `alerts.blood` `observe_standing`).** Go's
standing with no cluster (`cluster == nil`, no `WRM_NODE`) is the leader: `forward_to` returns nothing, and the failed
sign-in is counted here (`alertFailedSignIn`). Ported exactly so, as `Standing.Alone`, which is the only standing Blood
builds. The clustered rule of `alertCheck` (`cluster != nil && !leads() && leaderName() != ""` hands the failed sign-in
to the leader and counts nothing here; a node with no known leader counts it itself) is ported as the decision with its
inputs (`Standing.Clustered { leads, leader }`) and tested; nothing builds a clustered standing, because the cluster
(nodes, the leader lock, the node rows, `cluster_leader`) is not ported, and the call to the leader is an outbound send
that owner decision 1 keeps out. Not ported: that call (`tellNodes`), the receiving side (`msgFailedSignIn`, which counts
on the leader), and the leader state of the cluster (`clusterState.leads`, its heartbeat lock). Go comparison (single
server, 2 sign-in sequences, 13 and 11 audit rows): the audit rows of Go and Blood are identical, and both write no
cluster rows (Go's cluster tables exist, empty; Blood does not create them on a fresh database). Deviations:
(1) the rows are written by the request that stored the entry, not by a background worker, so the
timing differs from Go; the order in the log is the same in the comparison below; (2) an in-app notice
that the database refuses is passed over, as Go ignores the errors of `notifyUser`; the row itself is
queued; (3) a whole number in the details prints as Go's float64 does (from 1e6 in the exponent form,
`1e+06`); a number with a fraction keeps its JSON text, since WRM writes no fractions into its audit
details.

Go comparison (2026-12-31; Go built from origin/main b836ea6 and the Blood build of the same tree;
empty seeded databases, one per scenario; the same requests from 127.0.0.1): (a) ten wrong passwords for
one account, two more, then a right one: the account lock at the tenth, two `security.alert` rows
(address, then account) at the tenth and none after, the in-app notices to the three administrators in
both languages; (b) ten unknown names from one address: one address alert; (c) a break-glass account
signs in twice and an ordinary account signs in: a `break_glass` row after each break-glass sign-in and
no notice; (d) the first administrator's registration: no alert in either. The audit rows agree in
action, user name, user id, address, target, details and order; the in-app notices agree in event,
title, body, recipient and read state. A new administrator's alert cannot be compared: Blood has no
route yet that writes an `admin.*` account entry, so that rule is covered by its tests only. The Go
check is a scratch script outside the repository.

Tests: `alerts.blood` (the details of a JSON object as detStr reads them, the number text, the settings
and their stored values, the failed sign-ins per key on a fake clock with one alert per window, the
guard, the break-glass row with no notice, a disabled rule, a deduplicated claim, the pruning);
`audit_route_test.blood` (a burst from one address writes one row with Go's details; a break-glass
sign-in writes its row, no notice, and the row is not checked again; `alert_break_glass` off writes no
row; a row the database refuses waits in the queue and the next audit write after the wait writes it,
and the chain verifies). The two break-glass count tests now count their `security.alert` rows.

**P4, security alert rules, slice S3: the local SIEM file, kind `jsonl` only (`siem_jsonl.blood`, `store.blood`, `serve.blood`).**
The SIEM export, for the one kind that stays on this machine. After every stored audit entry, the
audit write runs the export pass (`audit_write_ref`, after the alert rows; Go's `siemNotify` and
`siemRunOnce`): each enabled `jsonl` destination gets the entries after its cursor, one line each.
The table `siem_destinations` is Go's DDL, added by `store.ensure_schema` with `CREATE TABLE IF NOT
EXISTS` (additive). Each binary's start on the other's database was run (the runtime check below). A line is Go's `siemEvent`
document as `json.Marshal` writes it: keys sorted at every level, Go's string escapes, a float64 for
each number (`number_text`, `go_float`), the identity of the user from the users and identity tables
(`identity_of`, the OIDC and LDAP shapes of Go's `siemIdentityOf`). A detail that is not JSON, or has a
number outside the float64 range, is `{"text": ...}`, as Go's decoder leaves it. The file is created
0600 (`open_mode_os` with `Append`), a symbolic link is refused, the path must be absolute with a
`.jsonl`, `.json` or `.log` name in a folder that exists (`check_path`), and the file is rotated beyond
100 MB keeping three old files (`append_lines` takes the limit, so the tests use 10 bytes). Entries are
written all of them or none (Go's `siemAppend`: a failed write is cut back to the size it had). The
cursor moves only after the lines are written (`UPDATE ... WHERE cursor < last`); an entry that the
destination's `actions` prefixes do not select is passed over without a line, as Go's `wants` does.
A failed write leaves the cursor where it was and records `failed`, `last_error` and `last_error_at` in
the row; the next stored entry tries again. The audit write is done before the export and cannot fail
with it: a write that the export cannot make is logged and recorded.

Boundary (owner decision (1), below): every other kind is off-machine (syslog, splunk, elastic,
sentinel, http). `create` refuses them with the reason, and nothing is stored (no silent acceptance);
the pass reads only the rows of kind `jsonl`, so no row of another kind is written to, and no request
leaves the machine. The admin route for this kind is ported (the paragraph after the concurrency check below), and
so is its test event (the leftovers paragraph after the admin route). Not ported: the off-machine kinds. Their
validation is ported only for syslog's address (see the syslog paragraph below); the secrets and the
certificates of the other kinds, and of syslog, are not (the syslog paragraph gives why). `siem.entries_skipped` is not ported either: Go reports it only
for an entry a destination refuses, and a jsonl write refuses none (the leftovers paragraph gives the evidence).

Deviations: (1) no backoff: Go waits 10 s to 5 min between the tries of a failing destination (in
memory); here the next stored entry is the next try, and each failure is also written to the program
log (Go only records it); (2) no lock around the pass: it runs on the request that stored the entry.
That is safe in this build, because every request runs on one thread (the check below); a lock is
needed before requests run on worker threads (the audit queue's lock does not cover the pass); (3) the
pass runs inside the write that stored the entry, while Go's dispatcher is a goroutine woken by
`siemNotify`, so Go's counts can lag a moment behind the write (the comparison waited for it before it
read the counts); (4) `observer.version` is this build's name, not Go's AppVersion; (5) a path that ends
in a slash is refused (Go cleans it and accepts it); (6) the identity tables are read when both tables of
a pair exist (Go reads them and gets the same result), and there is no one-minute cache; (7) a failed
write is recorded as the refusal's reason, or as "the lines could not be written to <path>" (Go includes
the OS error text). Apart from (4), a line has the same bytes as Go's for the same entry.

Go comparison (2026-12-31): a Go driver outside the repository (`siem-jsonl-scripts/gocopy`, a copy of
remote-manager with a test that sets up the Go database, inserts the users and the identities, builds
seven `siemEvent` documents and writes them with `siemSendFile`). The seven documents cover a security
alert, a login with a connection and a session, an administrator change by an auditor (nested arrays,
numbers, `<`, `&`, U+2028, a quote in a string), a non-JSON detail, an empty detail, an out-of-range
number, and an OIDC user and an LDAP user. The seven Go lines are byte-equal to Blood's: the test
`a line is Go's bytes for each of the seven vectors` compares the lines built from the rows, and
`the identities come from the tables` compares the lines built from the database. Rotation: the Go
driver at a 300-byte limit writes five one-line batches and keeps four files (the current one and
three old ones), all 0600; the Blood rotation test keeps the same count (`rotation keeps the current
file and three old ones`). Not compared: a real OIDC provider or LDAP server (the identity rows are
written by hand, in both).

Tests (`siem_jsonl_test.blood`, 21 new in all with the pure decisions in `siem_jsonl.blood`): the seven
Go vectors; the identities from the tables; the path rules (absolute, the name, the folder, the
symbolic link); a symbolic link refused and its target not written; 0600 on the real file system (a
scratch folder under /tmp); rotation at an injected limit, and a file under the limit not rotated; the
pass writes each entry once and moves the cursor; a new destination starts at the newest entry or takes
all; the actions select the lines and the cursor passes the rest; a failed write leaves the cursor,
records the failure and the next pass writes what waited; a kind other than jsonl refused at creation,
and a row of that kind never written to; a disabled destination skipped; the table additive on a second
ensure; the number and detail rules (the 'f' and 'e' forms, sorted keys, out-of-range numbers); two route
tests: a login writes its entry to the jsonl file, and a failed export does not fail the login (the entry
is kept and the failure recorded).

**S3 check: do request handlers run concurrently? No, in this build (no code change).** The export pass
has no lock, so the question was whether two requests can run it at once. Evidence, from the source of the
Blood http package this build compiles (the cache entry `f5ffc6d8…`) and the signatures in the Blood skill
(`pkg.sig`), not from a runtime test:
- `fn http.serve(port: u16) needs { App, std.sys.Net, std.sys.Poll, std.sys.Clock } fails { std.sys.IoError,
  RouteConflict }`; `main.blood` calls it with the port only (`server/app_service.blood:845`).
- `serve_with` runs `serve_router_on` (`app_service.blood:797`), which opens one `Reactor`, or the io_uring
  loop of `serve_router_uring_core` (`server/uring_reactor.blood:1724`), and dispatches each ready connection
  in that loop (`r.dispatch_service_sockets(t, router, cur)`). The reactor's doc: "one thread serving many
  connections" (`server/reactor.blood`, line 1).
- A route runs inside that dispatch: `response_service_dispatch` calls `dispatch(router, mut req)` and the
  answer is written before the loop takes the next connection (`server/app_service.blood:343-352`).
- Worker threads come only from `http.WorkerLane` (`server/worker.blood`): routes marked `BodyPlan.Worker`,
  and only when a `WorkerLane` is provided around `BoundServer.run` or `serve_exchange`. `WorkerLane.None` is
  the default; `serve.blood` declares no worker route, `main.blood` provides no `WorkerLane`, and
  `serve_sharded_until` (the multi-shard server) is not called.
- In Blood's own code `std.tasks.PoolTasks` appears only in a test (`login_limit.blood`).

So the pass and the audit queue never overlap in this build. A lock is needed before any route runs on a
worker thread (a `WorkerLane`, a `PoolTasks` fork or a shard). It would be a `std.sync.Shared` with
`new_mutex`, as `audit_queue.blood` holds its state, and it must cover the cursor read and the write. Runtime check (2026-12-31, origin/main 2f70e1d, scratch folders under /tmp, invented names). 20 parallel
clients sent 200 snippet creates to a running build; each is an audit write with a jsonl export. The file
held the 226 audit entries once each, in order, with no gap or repeat, and the cursor equalled the newest
id. A second run of 200 writes on a database a Go binary had written gave 205 entries and 205 lines. The
build's process had one OS thread throughout (sampled every 10 ms), so the reading above holds for this
build; it is not a proof for every interleaving.

The same run checked the file. Mode 0600 on the file and on the rotated file. A symbolic link was refused at
creation (400) and at export time: the cursor stayed, `failed` was recorded, the target was not written, and
the next write delivered the waiting entries. Rotation at the fixed 100 MB limit (a sparse 101 MB file, since
the route has no limit setting) kept four files and dropped the oldest.

Cross-binary start, both ways: the Go binary started on a Blood-written database and listed its jsonl
destination; the Blood binary started on a Go-written database and listed its destination. Both answered
`/api/auth/config` with 200. (At that check Go's `/api/` answered 401 to an unknown path without a session and
Blood answered 404; the catch-all item below closes that.) Go wrote its upgrade-copy entry and a
sign-in to the Blood database, Blood wrote a sign-in to the Go database, and each export reached the file.

**The `/api/` catch-all: Go's answers for a path no route takes (`api_catchall.blood`, `static_ui.blood`, `serve.blood` `signed_in`).**
Before this change a request under `/api/` that no route took got this router's own 404 or 405, and an unknown
path without a session got 404 where Go answers 401 (the runtime check above). Go's rule is not per route. It is
Go's `securityMiddleware`, then `authGate`, then the mux (remote-manager/security.go, main.go `newRouter`, net/http's
ServeMux), in this order for every request under `/api/`:
1. **CSRF** (`securityMiddleware`, unchanged in `static_ui.blood`): an unsafe method without `X-WRM-Request: 1`, or
   from another origin, is 403 `Request blocked by CSRF protection …` before anything else.
2. **Sign-in gate** (`authGate`): a path that is not on Go's `publicAPIPaths` needs a usable session. Without one it
   is 401 `{"error":"Unauthorized"}` for every method and shape, unknown paths and trailing-slash variants included;
   a database that cannot say is 503. The public list is Go's `/api/` entries: the exact paths `/api/health`,
   `/api/version`, `/api/admin/backups/restore-report`, the `/api/auth/` sign-in and recovery paths, and the prefixes
   `/api/share/`, `/api/hooks/`, `/api/addon-panel/`, `/api/mcp/`. The restricted, locked and auditor refusals stay
   with the routes (below).
3. **The mux's path cleaning**: a path (after percent-decoding) that Go's `path.Clean` changes (`//`, `/./`, `/../`)
   is 307 to the cleaned path, with the query. GET and HEAD get Go's HTML link; the other methods get no body.
4. **The SIEM handler's paths** (`admin_siem_unmatched`, above): the administrator check, then 404 `Not found`.
5. **The router**: a route takes the request. A route with another method is 405 `{"error":"Method not allowed"}`
   (the usual answer of Go's handlers). A path no route takes is 404 `404 page not found` as text/plain, which is
   Go's `http.NotFound` in the root handler (`rootHandler`).

Go comparison (2026-12-31; scripts `api-catchall-scripts`, outside the repository). Invented names (demo-admin, demo-user);
the Go binary and the Blood binary on copies of one seeded database; each request is sent with no session, as
demo-user and as demo-admin, and the unsafe methods with and without the header. The matrix has 99 paths from Go's
route table (43 exact routes: about a third of Go's 114, plus the version, sign-in and SIEM routes; 18 subtree
roots: about a quarter of Go's 58, plus the SIEM, MCP, share and webhook prefixes; 19 unknown sub-paths under those
roots; 3 unknown top-level; 5 trailing-slash variants; 3 bare subtree paths; 8 odd shapes) and 7 methods (GET, HEAD, OPTIONS, POST, PUT, DELETE, PATCH): 693 shapes and 3267 requests. The
same status and body (Go's trailing newline ignored) in every field: **1303 of 3267 before, 2048 of 3267 after**.
Differing requests by class, before → after: UT 63 → 0 (of 99), TS 84 → 0 (of 165), EX 837 → 561 (of 1419), SR 371 → 273
(of 594), UP 369 → 271 (of 627), OD 177 → 72 (of 264), TN 63 → 42 (of 99). The gap is the routes this build does not
port and the handlers' own answers, listed here (the counts are the 1219 requests after the change):
- **E10, 713 requests: a route this build does not port.** Go's handler answers (200, 303, 400, 403, 405, 409), this
  router has no route and answers 404. Includes the administrator subtrees' 403 for a demo-user, and the
  `/api/admin/users/…` and `/api/admin/nodes/…` answers. Per route; the ports are the open items.
- **E9, 327 requests: the same 404, another body.** Go's subtree handlers answer an unknown sub-path with
  `{"error":"Not found"}`, this build with `404 page not found`. Not copied: the same handlers answer 405, 400, 403
  or 200 to other sub-paths, so a per-prefix table would match only the 404 part.
- **E7, 58 requests: Go's handler ignores the method.** `/api/version`, `/api/auth/me`, `/api/auth/logout` answer 200 to
  any method in Go; the router answers 405. Per route.
- **E6, 9 requests: HEAD on a GET route.** The router answers HEAD as GET (200); Go's handler answers 405 (or 404,
  `/api/me/events`). Router-wide; not changed here.
- **E8, 5 requests: the role before the method.** A demo-user's OPTIONS and writes on `/api/admin/audit`: Go answers
  403 (its role check comes before its method check), the router 405 first.
- **E5, 10 requests: a route collision.** `POST /api/connections/order` (Go's exact route) is taken by this build's
  `/api/connections/{id}` (`Bad ID`). Per route.
- **E1, 21 requests: a percent-encoded path** (`/api/%76ersion`): the router does not decode `%XX`; Go answers 200.
- **E2, 24 requests: `/api` without a slash.** Outside `/api/`, the static layer answers 405 for the write methods and
  OPTIONS; Go's root answers 404.
- **E11, 11 requests: `/api/me/events`** with POST, PUT, PATCH or OPTIONS: Go's handler answers 404 `Not found`, the
  router 405 (the route's method set). Per route.
- **E3, 14 requests: the public MCP subtree** (`/api/mcp/`): Go's MCP handler checks the session itself (`requireAuth`)
  and answers 401; this build has no MCP route and answers 404. Not ported.
- **E5, other methods on `/api/health`: only GET is ported.** `GET /api/health` answers Go's `healthHandler` (main.go:1138,
  `health_routes.blood`): the ping (`select 1`, the statement the Go driver's Ping runs), the encryption key (the key
  reader `wrm.crypto.load_key`) and the data directory (the directory of the database file), 200 or 503, with Go's
  headers and JSON. Differences that remain: no `disk` entry (Blood keeps no database-full flag, so that check has no
  counterpart and is not invented); `version` is the Blood build string; the key check reads the key file again, so a key
  file deleted after start is `missing` here where Go, which holds its key in memory, says `ok`. Go answers the same
  body for every method and this build has a GET route only, so other methods answer 405, as E7 describes for
  `/api/version`. The 503 database-unavailable answer is checked as an answer (`unavailable_answer`); neither binary
  can make its ping fail from outside. Evidence: `health_route_test.blood` (5 tests) and a Go comparison of the healthy
  server, the key file deleted after start and the data directory moved after start (scratch scripts outside the repository).
- **E4, 14 requests: a bare subtree path** (`/api/mcp`): Go's mux redirects to `/api/mcp/` (307); this build answers
  404, because it cannot tell which bare paths Go routes itself (exact routes such as `/api/git` or `/api/update` are
  not redirected by Go). A copy of Go's route table would be needed for the redirect.
- **E12, 13 requests: the same status, another body.** Session ids, timestamps, counts and the build string
  (`v14.63.4` in Go, `wrm-blood 0.2.0` here). `/api/auth/me` has another body shape in this build (a route difference).

Not compared by the matrix, so not claimed: a signed-in session that is restricted, screen-locked or an auditor's
(authGate's 423 and 403 for these sessions on paths no route takes; this build answers 404 there); a redirect whose
query is not UTF-8 (this build answers 400); a redirect target with characters that need escaping (this build writes
the decoded path as it is). The tests: `api_catchall.blood` (3 pure: the public list, the cleaning of a path, the
escaping of a redirect), `api_catchall_route_test.blood` (6 route tests: no session 401 on unknown paths for every
method, a session 404 for an administrator and a user, the 405 after the sign-in, a public path's skip of the gate, the
cleaning redirect after the sign-in, and the CSRF rule first); `static_ui.blood`'s CSRF test now expects the gate's 401
for the header-bearing POST and for a GET. The suite: 595 passed, 0 failed (586 before, plus these nine).

**P4, S3 admin route: `/api/admin/siem`, kind `jsonl` only (`admin_siem_routes.blood`, `siem_jsonl.blood`).**
Ported the list, the create, the update and the delete of Go's `apiAdminSIEMHandler` for the jsonl kind. The
routes are `GET` and `POST /api/admin/siem` and `PUT` and `DELETE /api/admin/siem/{id}`, declared in
`serve.blood`. The answers are Go's: the list `{"alerts", "destinations", "hostname", "kinds"}`, each
destination with its keys in Go's order (`state` and `waiting` computed as Go does, the stored `config` as
written); a create `{"id":N}`; an update and a delete `{"ok":true}`; Go's texts for a missing name, an
unknown kind, a path that is not absolute or not named, a duplicate name, the count of twenty, and Bad JSON.
The checks run in Go's order: the CSRF rule, the administrator, the row (404 "Not found"), the body, the
step-up (`require_step_up`), the name, the kind, the path, the count and the name's uniqueness. The audit
entries are Go's: `siem.destination_created` (`enabled`, `kind`, `siem_id`, `start_from`),
`siem.destination_updated` (`enabled`, `kind`, `siem_id`) and `siem.destination_deleted` (`kind`,
`siem_id`), with the administrator's name. A create writes its entry after the row, so the export pass
sends that entry to the new destination too, as Go does.

Refusals: every kind but jsonl. An off-machine kind in a create or update gets 400 with the reason of
`siem_jsonl.refused_kind`; a row of another kind, found by id in a shared database, is refused by PUT and
DELETE with the same reason and left out of the list. Go has no refusal for an off-machine kind (it accepts
and stores it), so that text is this build's own; the unknown-kind text is Go's.

Go comparison (2026-12-31): the same 25 requests against Go's binary (built from this branch's
`remote-manager`) and this build, each on a fresh database with the administrator signed in (invented names,
scratch folders under /tmp; scripts `siem-admin-scripts`, outside the repository). All 25 answers have the
same status and body, with timestamps and the scratch folder normalised. The six `siem.*` audit rows (action,
target, details, user name) and the destination rows (id, name, kind, url, config, enabled, cursor, sent,
failed, last error, and whether `created_by` is set) are the same. The script waits after each write before
it reads the counts, since Go's export runs in a goroutine (deviation (3) above). The one difference is the
syslog request: Go stores a disabled syslog destination (200 `{"id":1}`); this build refuses it (400) and
stores nothing, the boundary of owner decision (1).

**Syslog validation (`admin_siem_routes.blood`: `syslog_address_ok`, `syslog_problem`).** A syslog create or update
(and an update that turns a row into syslog) is checked in Go's order before the refusal: the address is
`host:port` as Go's `net.SplitHostPort` reads it (IPv6 in brackets; an empty port, a missing port, a bracket with no
port, or too many colons gets Go's text, `enter the syslog server as host:port, ...`). A CA or client certificate
in `config` is refused with its own text, because this build has no X.509 parser and cannot check the PEM
(the key pair, the CA) as Go does. A valid address with no certificate gets the off-machine refusal, and nothing is
stored, as before. The secret of a syslog destination is read and not checked (it is only used with a client
certificate). Tests: `admin_siem_route_test.blood` (2 new tests, the addresses and the certificate text, and the update).
Not ported (open): the off-machine kinds (the create and update refuse them, and so does the test); a trailing
slash on the collection or on a destination (Go trims it, see the leftovers paragraph); `siem.entries_skipped`
(see the leftovers paragraph). The answers to a path or method that Go's handler does not take under
`/api/admin/siem` are Go's now (the leftovers paragraph), not the router's 404 or 405.

Deviations: a secret in the body is read and not stored (a jsonl write takes none); the stored config keeps
only the actions (Go also keeps the other fields of `siemConfig`, which a jsonl write never reads, and its
list would show them); the list has no `retry_at` (no backoff is kept); a failed read of the destinations or
the alerts is logged and listed as empty (Go is silent); a delete whose write fails answers 503 where Go
answers ok after ignoring its error; the body's keys are matched exactly (Go matches them without regard to
case); a body longer than 128 KiB is Bad JSON (Go's `LimitReader` cuts it); the list shows the jsonl rows only
(Go shows every kind); a detail that is a number or a boolean is not read as text (Go's `detStr` reads it;
the alert details hold only text); the answers have no trailing newline, as in the rest of this port.

Tests: `admin_siem_route_test.blood` (9 route tests: the empty list, the create with its audit entry and its
export, the syslog and unknown-kind refusals, the update, the delete, a row of another kind, the names and
paths, the sign-in and CSRF order, the step-up); `admin_siem_routes.blood` (4 pure: the body, the kinds, the
actions, the detail text); `siem_jsonl.blood` (1 pure: the state and the stored config). The suite: 579 passed
(565 before, plus these 14).

**P4, S3 leftovers: the test event, the status, `siem.entries_skipped` and the admin paths (`jsonl` only; `static_ui.blood`, `admin_siem_routes.blood`, `siem_jsonl.blood`).**
- *The test event, `POST /api/admin/siem/{id}/test`: ported for `jsonl`.* Go's `siemTest` writes only to the
  destination (siem.go: `siemSend` to a file for the jsonl kind), so it is local. It appends one line, Go's test
  event (id 0, the message "Test event from WRM PRO", the administrator's name, no user, address, connection,
  session or hash; `siem_jsonl.send_test`), through the export's path checks and rotation, then the audit entry
  `siem.tested` or `siem.test_failed` with `{"siem_id":N}` and the destination's name as target. The answers are
  Go's: `{"ok":true}`, or `{"error":"...","ok":false}` (status 200) when the file cannot take the line. The test
  writes no cursor and no count, as in Go; it does not look at `enabled` and has no step-up, as in Go. A row of
  another kind is refused with 400, as PUT and DELETE refuse it. The test of an off-machine kind stays unported
  (owner decision (1)).
- *The status endpoint: no change.* Go has no other status route: `siemJSON` is written only by the list
  (`GET /api/admin/siem`, siem.go:1064). The list's destination keys (`sent`, `failed`, `last_ok_at`,
  `last_error`, `last_error_at`, `waiting`, `state`) are already ported in Go's shape with no new state. Go's JSON
  has no `cursor` key (the comparison below shows the list without it), so none is added. The one key this build
  lacks is `retry_at`, which Go shows while a backoff is pending (no backoff here: the earlier deviation).
- *`siem.entries_skipped`: not ported, and it cannot happen for jsonl.* Go calls `siemReportSkipped` only with the
  entries a destination's `*siemRefused` answer leaves out (siem.go:389-408). A `siemRefused` is made by the
  syslog connection (siem.go:689) and the Elasticsearch answer (siem_elastic.go:60-76). `siemSendFile`
  (siem.go:820) returns a plain error and never a `siemRefused`, and its line carries every field the entry has
  (a detail that is not JSON becomes `{"text": ...}`), so a jsonl pass never skips an entry. The counter waits for
  an off-machine kind (owner decision (1)).
- *The paths and methods under `/api/admin/siem`: Go's answers.* Go's handler sits behind authGate, so a request
  without a session gets 401 for any method and shape, a signed-in non-administrator 403 ("Admin access required"),
  and an administrator 404 ("Not found") for a method or path the handler does not take. Blood's router used to
  answer 404 or 405 first. Now the catch-all (below) runs the CSRF rule, then the sign-in gate for every `/api/`
  path (the 401 for these paths is the gate's), then, for a SIEM path no route takes (`siem_route_taken` is false),
  `admin_siem_unmatched`: its administrator check (Go's `requireAdmin`, which signs in too) and the 404 "Not found".
  The SIEM rule is the handler's own check, not a second copy of the gate. The routes are GET and POST on the
  collection, PUT and DELETE on `{id}`, POST on `{id}/test`. Not compared: restricted and screen-locked sessions on
  these paths.
- *Deviations of this slice:* a trailing slash on the collection or a destination is not taken (Go trims it: an
  administrator lists with `GET /api/admin/siem/` and edits row 1 with `PUT /api/admin/siem/1/`; this build answers
  404 to an administrator, and the unauthenticated 401 is Go's); a failure to read the row for the test is 503 (Go
  answers 404 for any `loadSIEM` error); a failed test words a path or write error as this build does, the folder
  check as Go's `siemCheckPath` does, a write as "the lines could not be written to <path>" (Go adds the OS error);
  Go's test line can land before the lines of earlier entries, because Go's export is a goroutine and this build's
  pass runs inside the write (deviation (3) above); the answers have no trailing newline.
- *Tests (6 new):* `admin_siem_route_test.blood`: the test writes Go's line and audits `siem.tested`; a test the file
  cannot take answers `ok false` and audits `siem.test_failed`; an unknown id, a non-numeric id and a row of another
  kind are refused and audit nothing; no header, no session and a non-administrator are refused, and a stale session
  with step-up on still gets the test; the SIEM paths no route takes get 401 without a session, 403 for a
  non-administrator and 404 for an administrator, and the CSRF rule still comes first (this test runs the `StaticUi`
  layer, where the rule lives). `admin_siem_routes.blood`: the pure path rule (`siem_route_taken`, `siem_handler_path`).
  The full suite: 586 passed, 0 failed (580 on origin/main before this slice, plus these six).
- *Go comparison (2026-12-31):* the Go binary and the Blood binary, each on a fresh database with the administrator
  signed in, run the same requests (scripts `siem-left-scripts`, outside the repository; invented names, scratch
  folders under /tmp). Unauthenticated and signed-in probes: 21 requests, 20 with the same status and body; the one
  difference is `GET /api/admin/siem/` for an administrator (Go lists, Blood 404; the deviation above). Test
  scenario: 9 requests, the same status in all 9 and the same body in all 9 after the scratch folder and the
  timestamps are normalised (Go's trailing newline ignored); the same 5 `siem.*` audit rows; the same 2 destination
  rows after the scratch path is normalised; the jsonl file has the same 10 lines in both, as a multiset after the timestamps, the chain hashes, the
  folder and the observer version are normalised (the order differs as described above). Regression, the earlier
  25-request admin comparison: 25 of 25 with the same status and body, and the same audit and destination rows.
  The syslog scenario differs as before (owner decision (1)).

**Proxy API (`proxy_routes.blood`, `proxy_api.blood`, `proxy_route_test.blood`).** Ported the five routes of
apiProxiesHandler (proxy.go): `GET /api/proxies` (the proxies the user can see, without secrets; `can_define`,
`container`, `tunnel_offers`), `POST /api/proxies` (create, 200), `PUT /api/proxies/{id}` (change, owner only),
`DELETE /api/proxies/{id}` (owner only; 409 while a connection or folder uses it) and `POST /api/proxies/{id}/test`.
The routes are a second `@derive(http.Api)` service, `ProxyApi`, mounted by `WrmApi` under `/api` (the same reason as
the JIT rule routes: `WrmApi` is at the derive's method limit). Passwords are sealed with the data key and never sent
back. Grants, shared-with-everybody (administrators only), the 200-proxy limit, the audit entries (proxy.created,
proxy.updated, proxy.granted, proxy.grant_revoked, proxy.deleted) and Go's error texts are as in Go.
Not ported, each a refusal with a text that says so: WRM tunnel proxies and vault logins (`credential_id`), both on
create and on change; a change of a proxy that uses a vault login or a tunnel (400); the test, which dials the
network (501); an address change of a proxy that has a saved password or is in use (403: Go asks the owner to
confirm, this build cannot ask). `tunnel_offers` is always empty. An IPv6 literal host is refused as Invalid proxy
host. Notifications to live sessions and the tunnel restart are no-ops, as in the folder routes.
Tests: `proxy_route_test.blood` (5 tests: list and create, refusals, owner-only change and delete with a connection in
use, the address-move refusal, the test route, Bad ID and the policy).

**P2, bookmarks (`bookmarks.blood`, `bookmarks_routes.blood`).** Ported the owner's bookmarks
(bookmarks.go): the table as Go creates it, the rules of validateBookmark (path, control characters,
name and note lengths, colour, the global, folder and connection scopes, sharing only for global),
the storage, and the routes: `GET /api/bookmarks` (the list), `GET /api/bookmarks?conn=ID` (the
bookmarks that apply to that connection, with `resolved` and `cd` filled in, and the start directory
of the most specific scope), `POST` a create, `PUT /api/bookmarks/{id}` an update and
`DELETE /api/bookmarks/{id}` a delete. The path variables (`{host}`, `{name}`, `{user}`, `$USER`,
`${USER}`) and the cd line (`shellQuote`, a leading `~` outside the quotes) are Go's; `host` is cut
at its port as net.SplitHostPort does (a bare IPv6 address is kept). Audit: `bookmark.created`,
`bookmark.updated` and `bookmark.deleted`, with Go's details keys in Go's sorted order. Deviations:
a tag scope is created and changed with its tag normalized by `wrm.tags` (the paragraph below), and a
gap character in a tag is dropped, as Go drops it; a tag bookmark that Go stored is shown, matched on the
connection's tags by a case-insensitive comparison; the share access (`share_token`) is not declared, so the router answers those paths; a
query string this build cannot read is 400 (Go takes the pairs it can read); a database error is 503;
the events stream is not told of a change.

**P2, tag scope (`tags.blood`, `wrm.tags`).** Ported Go's tag normaliser (inventory.go normalizeTag): a
tag is lower case, made of letters, digits and `_ . : / @ + # -`, its words joined with `-`, and cut to
64 bytes at a character boundary. Create and update store the normalised tag with scope id 0; a text
that leaves nothing is 400 "tag is required". Go decides letter and digit by the Unicode categories L
and N, lower-cases with the simple mapping and splits words at `unicode.IsSpace`. Blood's
`std.text.is_alphanumeric` is the Alphabetic property or a number, `std.text.lower_char` the simple
mapping, and `std.text.is_whitespace` the White_Space property. Blood's answers differ from Go's on 14343 code points, the **gap**, in 285 ranges (`TAG_GAP` in
`tags_gap.blood`): 12833 unassigned in Unicode 17.0.0 (Blood's tables are 18.0.0 and assign them), 1380
combining marks (939 Mn and 441 Mc: Other_Alphabetic, so Blood keeps them) and 130 symbols (circled and
parenthesised letters, Other_Alphabetic). Go drops every one of them, and Blood keeps every one. The table
is generated from the Unicode 17.0.0 files UnicodeData.txt and PropList.txt and from Blood's answers
(`tools/unicode17_gap_blood18.blood`) by `tools/unicode17_gap.py`, which checks the SHA-256 of both files
and that Go drops every gap code point; the header of `tags_gap.blood` names the generator and its date.
No code point that Go keeps is dropped by Blood, and the spaces agree everywhere. A gap character is dropped
as Go drops it: the drop happens at the step where Go strips the characters, after the words are split, so a
gap character takes a word of its own when a space is next to it. Go gives `a--b` for `a`, a space, the gap
character, a space, `b`, and `a-b` for `a` and `b` with two spaces. (The earlier note that Go's output for the
refused inputs equals its output without their gap characters held only for the inputs of that run; it is
not a rule.) Checks, against Go 1.27 (`unicode.Version` 17.0.0): a scratch Go program (outside the repository) copies
normalizeTag, tagStripRe and tagColonRe from inventory.go and truncateStr from helpers.go verbatim, and runs
them on every scalar value between "a" and "b" (1,112,064 inputs), on every scalar value alone (1,112,064),
and on 20,000 random texts (seed 17; 129,803 code points, half of them uniform over the range). Blood's
`normalize_tag`, with the drop, gives Go's output on all 2,244,128 of these inputs (a scratch test, not
committed: 2,244,128 equal, 0 mismatches, 46,889 of them with a gap character). Before the drop, Blood refused
those 46,889 with 400. The
committed fixture `testdata/tags_go17_matrix.txt` (4,050 inputs with Go's outputs: both forms of each of
the 1,025 range boundaries, and 2,000 random texts) is checked by a test; a changed Go output in it fails
the test (checked once on purpose). Tests: `tags_test.blood` (the ASCII rules, the accented,
Cyrillic, Greek and CJK texts, digits and letter numbers, the 64-byte cut that leaves a dash, the
drop of a mark, a circled letter and a newer letter (with the gap between spaces, `a--b`), the range
boundaries of the fixture, and `is_gap` at the range ends), and the route test of the tag bookmark (the
stored tag and scope id 0, the view on the connection that has the tag and not on the other, a gap
character dropped from a stored tag (`ab`), the update, the blank tag). HTTP cross-check, the
Go binary and the Blood binary with the same 70 tag texts (create, then update of a seeded bookmark):
the same status and body in 132 of 141 answers. The 9 others were all gap refusals: three texts
with a mark or a circled letter that Go normalises, and one text of a letter newer than Unicode 17 that Go
strips to nothing (400 "tag is required"). The drop closes them (the Go comparison below). The owner's plain list
answered `mine` true in Blood, where Go answers false (Go's list does not set `mine`); fixed in the
same change, and the plain list now answers `mine` false, as Go does (cross-checked on the same
seeded bookmark, identical apart from `updated_at`).

Go comparison of the drop (2026-12-31): the Go binary built from this tree (`cd remote-manager && go build`) and
the Blood binary built from the same tree each receive a tag bookmark with each of 4,061 texts (created, then
deleted): the 4,050 inputs of the fixture and 11 texts with gap characters (alone, between spaces, next to
a colon, inside a word, or repeated). The stored tag and the status are equal in 4,061 of 4,061 (200: 2,055, 400: 2,006; 0
mismatches). Go's stored tag equals the fixture's recorded output in 4,050 of 4,050. The scripts are outside
the repository (`/tmp/opencode/tag-drop-scripts`).

`POST /api/bookmarks/import-winscp` (bookmarks.go importWinSCPHandler) reads a WinSCP.ini as the raw
body and answers `{"found", "imported", "skipped"}`. The parser (`winscp_parse`, `winscp_unescape`) is
Go's parseWinSCPBookmarks: the `[Configuration\Bookmarks\Remote…]` sections, the numeric and empty
names that take the default name, the `%XX` escapes (a bad escape keeps the value, as url.PathUnescape
fails), the `/` and `~` paths, and the repeats in the file. Its output on a sample with those cases
(a BOM, CRLF, a site subsection, bad escapes) equals Go's function on the same text, checked by running
the Go function. The import skips a bookmark that the owner already has (same name and path), a
refused one and one past the limit, and stores the rest as global bookmarks; the audit entry
`bookmark.imported` (target `WinSCP.ini`) is written for every request, an empty file included.
The route's body cap is 8 MB (`max_body` on its `@http.post` attribute, a per-route limit of the
framework; the API default is 1 MB), so a file of 1 MB to 4 MB is read as Go reads it. Deviation: the
route's own 4 MB check answers 400 "The file is too large (4 MB at most)", as Go does, for a body of 4 MB
to 8 MB; a body over 8 MB is refused by the framework with 413 before the route runs, where Go answers
400. The framework's cap must be finite (the body is buffered), so this stays. Bytes that are not UTF-8
read as replacement characters (Go keeps the
bytes); a database error other than busy, timeout or connection answers 503 (Go ignores a failed
insert and goes on); the line scan stops at a line of about 1 MiB (Go's scanner buffer; the exact
byte is not tested). Tests: the parser on the sample (the order, the notes, an empty file and a file
of comments), the sign-in and CSRF refusals, the counts with the duplicates and the audit entry, a
second import, an empty file, a 1.1 MB file (read, 200), a 4.1 MB file (400 with Go's message), and 413
over the 8 MB cap. Smoke test with the built binary (before the cap change): the sample imported (14
found, 13 imported, 1 skipped), the second import (0 imported), an empty body, 403 and 401, a GET (405),
a 1.1 MB file (413), and the three audit entries.

`POST /api/bookmarks/reorder` (bookmarks.go, reorder) gives the ids in the body positions 1, 2, …
(at most 1000 ids); another user's id is left alone, and no audit entry is written (Go writes none).
Deviation: a failed write is 503 (Go ignores it and answers ok).

`POST /api/bookmarks/resolve` (bookmarks.go, resolveBookmarkHandler) takes `{"id", "conns"}` and
answers the bookmark resolved for each of the caller's connections, keyed by connection id. Connections
of another user are skipped; an unknown bookmark or another user's bookmark is 404 "Not found"; an
empty or over-200 list is 400. Deviations: a request without a session is 401 (Go answers 404); the
keys come out in insertion order (Go's JSON map is sorted).

Tests: the create and the list with the default name and the audit entry, the refusals (a missing path,
a control character, a bad colour, a tag scope, an unknown scope, a bad body), the connection view
(expansion, the quoted cd line with an apostrophe, the start directory, another user's connection
"Connection not found"), the owner's update and another user's "Not found", the delete and a second
delete, and the sign-in and CSRF refusals; reorder (positions, another user's id left alone, a bad
body, no session); resolve (the expansion, an unknown connection skipped, another user's connection
and bookmark refused, an empty list). Smoke test with the built binary: a connection, a global and a
connection-scoped bookmark, the view with the start directory, the tag refusal, the delete, and the
three audit entries; then reorder (positions, a bad body, no CSRF header), resolve (expansion, an
unknown bookmark 404, an empty list 400, no session 401) and no audit entry for the reorder.

**P2, per-user state and the event list (`user_state_routes.blood`, `user_state_store.blood`).**
The HTTP layer over the storage that was already in place (user_ui.go, workboard.go). `GET`, `PUT` and
`DELETE /api/me/ui/{key}`: the keys `layout`, `workboard`, `appearance`, `lock`, `ai` and `prefs`; any
other key is 404 "Not found". `PUT` checks the CSRF header, the key, then the body: over 256 KiB is 400
"Too large (256 KiB at most)", and a body whose `value` is not a JSON object is 400 "value must be a
JSON object". The stored text is the value as Go writes it on the next read: `compact_json` drops the
insignificant whitespace and escapes `<`, `>`, `&` and the two line separators inside strings, which
is what `json.RawMessage` gives through `json.Marshal` (checked against Go's output on the test inputs).
The GET answer keeps Go's key order (`updated_at`, then `value`); an unset key is `null` with an empty
time. `GET /api/me/events?limit=N` answers `{"events": [...], "unread": n}` with each event's keys in
Go's order (id, event, title, body, at, read); a limit outside 1..200 is 50. `POST /api/me/events/read`
takes `{"ids": [...]}` (at most 200 ids are taken) or `{"all": true}`, and `DELETE /api/me/events`
clears the list. Each user sees only their own state and events. Tests: the compacting of the escapes
and whitespace, the sign-in, CSRF and key refusals, a value stored and read back and reset, the
refusals of a non-object value and the size cap, the isolation between users, and the event list
(the order, the unread count, the limit, the marks, a bad body and the clear). Smoke test with the
built binary: the same answers, the headers (`application/json`) and a 405 on the key for POST.
Deviations: the `events_changed` push is not sent (no events stream, as elsewhere in this build); a
body with two `value` keys keeps the first (Go keeps the last); the events body with data after the
JSON object is 400 (Go's decoder reads the first value and ignores the rest); a database error on the
list answers 503 (Go answers the empty list). Creating events is not wired yet: the break-glass notice
is the one caller so far.

**P2, connection shares, the owner side (`shares.blood`, `shares_routes.blood`).** The owner's routes
of shares.go: `GET` and `POST /api/shares` (the list, newest first, and a create), `GET`, `PUT` and
`DELETE /api/shares/{id}`, `POST /api/shares/{id}/rotate` (a new link), and `GET`, `POST` on
`/api/shares/{id}/members`, `PUT` and `DELETE` on `/api/shares/{id}/members/{uid}`. The tables are the ones
Go's main.go creates (`share_links`, `share_items`, `share_members` with its unique index,
`share_participants`, `share_teams`, `teams`, `team_members`); the share's rows are read as Go's
shareDetails writes them. The rules are Go's: the access modes (members, users, link; link only when the
setting allows it or the owner is an administrator), the default role of a guest, the expiry (in the
future, stored in UTC to the second, and the link-expiry rule when `link_share_max_days` is set), the
name (trimmed, 120 bytes), the roles of members and teams (operator by default, moderator at most, never
owner), the owner who is never a member, and a member added having its ban cleared. Every change is one
transaction. The audit entries are `share.created`, `share.updated` (with the `changes` Go lists),
`share.deleted`, `share.link_rotated`, `share.member_added`, `share.member_removed` and `share.member_role`,
with Go's detail keys in Go's order. A share's owner, or an administrator who is not disabled, may manage
it; another user gets 404. The order of the checks is Go's: CSRF (403), sign-in (401), the id (400), the
share (404), the body (Bad JSON), the rules (400), the write (503), then the audit entry and the stored
share.

Cross-check with the Go binary built from the same base: the same sequence (create with a connection and
a member, read, list, rename, rotate, the member refusals, delete, read after delete) gives the same
status codes and the same JSON bodies, except that Go's bodies end with a newline and Blood's do not; the
audit rows are identical, including the nested `changes` object.

Deviations: `online` is always 0 and no open room is closed on a change or a delete (this build has no
room; Go's `revalidateShare` and `closeShareEverywhere` do nothing here). The share by its link
(`/api/share/{token}`), `/api/shared`, the access cookies and the guests are not ported,
so the router answers those paths. The owner's participants routes
(`/api/shares/{id}/participants`) are ported (`serve.blood:212-216`, see P2 below). A database error while
counting a share's connections is 503 (Go counts 0 and answers 200). The write failures use the busy
text or the unreachable text; Go's disk-full wording is not ported. The member bodies: a body that does
not decode is an empty change, but Go keeps the fields it decoded before the bad one, and Blood keeps
none. A share's password hash is stored as NULL when there is none, as Go stores it. Deleting a share
removes its rows explicitly in the transaction, so the result does not depend on foreign keys being on.
A nested folder is found by walking `folders.parent_id` in Blood: this build's SQL does not run
recursive queries. `folders.parent_id` is added here as Go's migration adds it (a duplicate column is
the no-op case). Link expiry compares against 86400 seconds per day plus the hour of slack; Go adds
calendar days in local time, which can differ by an hour across a daylight-saving change.

Tests (`shares_route_test.blood`, invented names only): the owner's create (the connection, the member,
the response fields and the audit entry), the list, the read, the other user's 404, the bad id, the
rename and the audit entry, a past expiry, a bad access mode, a bad body, a rotate with a new token, the
member refusals (not found, the owner, a bad role), the add, the role change, the removal, the delete,
and the read after the delete; an administrator reads another user's share with a password; a change
without the CSRF header is 403, and it writes nothing. Smoke test with the built binary: create, list,
read, rename, an expiry in the past (400), rotate, CSRF (403), no session (401), delete, read after
delete (404) and the four audit entries.

**P2, connection shares, participants on the owner side (`shares.blood`, `shares_routes.blood`).**
`GET /api/shares/{id}/participants` lists the people who have joined the share (shareParticipants): only
rows that have been seen, most recent first, each with its effective role (the override, else the member
role, else the guest role; the owner's is owner), `guest`, `member`, `banned`, the seen times and the last
address. `PUT /api/shares/{id}/participants/{pid}` sets a role and/or a ban: a member's role is changed in
the member list; anyone else gets a per-share override (`""` clears it); a ban clears the ban of a member
and removes the member, as Go does. A role that is not one a member can have is 400 "Invalid role"; a
participant of another share is 404. The audit entry is `share.participant_updated` with Go's keys.
The join that writes these rows is not ported, so the tests seed them. Cross-check with the Go binary on
a seeded guest row: the list, the role, the ban, the refusals and the audit rows are identical (after the
trailing newline). Deviations: `online` is always false (no room); a database error on the list is 503
(Go answers the empty list); the user of a row is read from its `user_id` column (Go reads the id out of
the `u:` key; both are written together); a body that does not decode is an empty change, but Go keeps
the fields it decoded before a bad one. Tests: the list with a member and a guest, another user's list
(404), the guest's override, the member's role, the ban that removes the member, the owner role (400), an
unknown id (404), another user (404), and the audit count.

**P2, teams (`teams.blood`, `teams_routes.blood`, `teams_route_test.blood`).** The teams of teams.go:
`GET /api/teams` (the signed-in list of every team by name, with member counts, and the caller's own
teams as `mine`), and the administrator's directory: `GET` and `POST /api/admin/teams`, `PUT` and `DELETE`
`/api/admin/teams/{id}`. The list carries each team's members (user, name, lead, disabled) and the
who-policies that name it. A save creates or changes a team (rename, description, members) in one
transaction; a repeated member is kept once with its first lead flag, an unknown user is skipped, and a
member not in the body is removed. A name is Go's `validTeamName` (trimmed, words joined, 1 to 40 ASCII
characters, the first a letter or digit), and a name another team has (without case) is 400. A team a
who-policy names (`teams:<names>` in any policy key) cannot be renamed (case-only changes are allowed) or
deleted: 409, with the policy keys, as Go. A delete removes the team, its members and its share links. The
checks run in Go's order: the sign-in (the restricted, locked and auditor refusals), the administrator, the
step-up of a change (`require_step_up`, `action` "team"), the path (Bad ID 400, Team not found 404), then the
method (405). The audit entries are `admin.team_created`, `admin.team_updated` (`renamed_from` and the member
counts when sent) and `admin.team_deleted` (`members`, `shares`), with Go's detail keys in sorted order.
The tables are Go's: `teams.blood` creates `teams`, `team_members` and `share_teams` (the share counts and the
delete read it), and the teams routes first make the chain the share routes make (store, accounts,
connections, shares), so a database without the share tables yet is handled. The paths the
router does not take (another method, a trailing slash, a second segment) are answered before the router
(`api_catchall.blood`), as the handler answers them. Tests: 21 in all, 14 in `teams_route_test.blood` (the
sign-in and the administrator, the list shapes, create and its refusals, the update and the member
rules, the who-policy refusals, the delete, the id part, the step-up, the paths the router does not take,
and the who-policy key order), and 7 pure ones in `teams.blood` and `teams_routes.blood` (the names, the
who-policy keys, the paths and the ids). Cross-check with the Go binary: 38 requests (creates, renames, member
changes, refusals, the policy refusals, the delete, the step-up and the unmatched paths) give the same
statuses and the same bodies (after the trailing newline and the timestamps), and the same 8 `admin.team_*`
audit rows and team rows. A Go binary starts on a Blood-written database with the team tables and answers
`/api/teams` with the same list, and the reverse; neither prints a schema line.
**What remains of teams:** `/api/auth/me` still carries `teams: []` and the who-policy flags of the payload
answer the administrator only (`auth_payload.blood`, the `teams:` TODO): they need the caller's team names
passed to `me_payload`/`policy_map`. The who-policy setting write still refuses `teams:<names>`
(`ADM_TEAMS_NOT_PORTED`, `admin_settings_routes.blood`): it needs `validateWhoValue` with the stored team
names. A team member's share role and the shares a member sees through a team (`teamShareRole`,
`jit.go` and the share list), and the handover of a leaving user's team lead (`handOver`), are not ported.
The live pushes of a change (`revalidateShare`, `rolesChanged`, the hub's `ai_policy_changed`) are not
sent: no room is open in this build. Deviations: a database error on the list is 503 (Go's teamsList
answers an empty list); a database error on a delete is 503 (Go ignores the three delete statements); the
JSON body must be one value (Go reads the first value and ignores what follows it: `{...} junk` is created
by Go and refused here as Bad JSON); the space check is
ASCII (Go's `strings.Fields` also splits on Unicode spaces).
**JIT status for teams.** `access_policy.blood` already takes the team names of the approver as an input
(`who_allows`, `approver_allowed`, `policy_allows`), with a test per Go case, so a `teams:` approver needs
no change in the pure function. What is missing is the caller: the JIT rule and request routes (slice 4)
read the approver's teams with `wrm.teams.teams_of_user` and pass the names in. The owner question b
(teams as approvers) is still open for the approvers themselves; membership is now available for it.

**P5 — parity & ship gate.** Feature-by-feature diff vs. the Go binary; version,
CHANGELOG, release notes, help articles (en/hr) per repo conventions; security
review (`wrm-security-review` skill) before anything is called production-ready.

**P5 ship gate checklist** (decided 2026-12-30: a checklist the owner signs off).
Nothing is called production-ready until every line is checked, or has an accepted
reason written next to it.

- [ ] **Parity:** every Go route and setting is ported, or refused with the reason
      listed in this file. No silent gap.
- [ ] **Cross-checks:** for each route family, Go and Blood on the same seeded
      database give the same statuses and bodies, except the documented deviations.
- [ ] **Audit:** `GET /api/admin/audit/verify` passes on a Go-written log and on a
      Blood-written log.
- [ ] **Upgrade path:** a Go-written database opens in Blood, and a Blood-written
      database starts on the Go binary. Both tested.
- [ ] **Platform:** the Linux x86-64-v3 and arm64 builds pass the smoke test. Other
      platforms stay `TODO(platform)`.
- [ ] **Crypto audit:** done by a named reviewer, findings fixed, then the full
      source re-check done and recorded here (TODO list, first item).
- [ ] **Security review:** the `wrm-security-review` checklist and scanners run,
      findings fixed.
- [ ] **Soak:** the Blood build ran on a staging instance for the period the owner
      sets (suggested: 14 days), with no data loss, no audit-queue loss and no
      unexplained errors in the log.
- [ ] **Rollback:** the way back to the Go binary is written down and was tested on
      a copy.
- [ ] **Release docs:** CHANGELOG, release notes and help articles (en and hr), per
      the repository's conventions.
- [ ] **TODO list:** every item is done, or still refused with its reason.

Owner sign-off: name ____________ date ____________ (not signed yet).

## P2 spike results (2026-12-28)

The spike program is kept as `blood/spikes/http_api.blood.txt` (its manifest as
`http_api_package.blood.txt`); it is documentation, not part of the `wrm` package.

**What was proven (all on Blood 0.0.25, this machine):**
- `blood pkg add http` works; it needs caps `.Clock, .Fs, .Net, .Process, .Random,
  .Scheduler` plus grants for its transitive `schedule`, `tls` and `tls.io` deps.
- The typed service API (`@derive(http.Api)` + `service` + `layer`) compiles, and
  its loopback test (`http.Call.Loopback`, no sockets) passes.
- The built binary serves real HTTP: `POST /notes` (JSON body) → `201
  {"id":1,"text":"milk"}`, `GET /notes` → the list, `GET /notes/1` → the note.
  Typed `fails` errors map to statuses (`std.NotFound` → 404) per the package docs.
- Static files: `http.serve_file(root, raw_path, req, options)` exists with
  path-traversal handling (`%2e%2e` etc. tested in the package), a
  `max_buffered_bytes` cap and a documented symlink-swap security precondition —
  suitable for the sidecar `static/` tree.
- **No `embed` in Blood** (no keyword, no std helper): the Go `embed.FS` pattern
  has no equivalent; ship `static/` beside the binary (recommended) or generate a
  data file at build time.

**Resolved since the spike:** the UI catch-all (the `StaticUi` layer),
serving the tree efficiently (sidecar + prefix mapping), and the browser
exit gate (fourth increment above). Session/cookie plumbing lands with P3.

## Egress guard (decision layer, 2026-12-31)

**Ported: the decisions of the egress guard, `egress.blood`.** These are `guardEgressHost`
and `guardEgressIP` (security.go), `egressPrivateAllowed` (egress_allow_hosts: an entry is an
exact text, or a CIDR network that holds the address; the exact text is also compared with the
address's canonical text, Go's `ip.String()`), `isPrivateHost` for a name (localhost and
*.localhost), and the address rules of netguard.go: `embeddedIPv4` (NAT64 64:ff9b::/96, 6to4
2002::/16, IPv4-compatible ::a.b.c.d except ::1 and ::), `addressForms` (the four places of the
local NAT64 prefix 64:ff9b:1::/48), `nonPublicIP` with Go's `nonPublicNets`, and `isMetadataIP`.
`egress_policy` is read as Go reads it: only the text `public_only` refuses private addresses,
and any other text, `PUBLIC_ONLY` included, is allow_private. Metadata names and addresses, and
link-local addresses in any form, are refused under both policies, and no allowlist entry lifts
them. The module is pure. The caller splits the host (port and brackets off), normalises it with
`host_key`, and for a name resolves it and checks each resolved address with `address_refusal`
before dialling it. A name that resolves to a private address is refused at that check, and the
resolved address is the input to the test.

**Tests and Go comparison.** `egress_test.blood` covers each range with its edges, the two policy
values, the metadata and link-local refusals, the IPv4-mapped and embedded forms, the allowlist
texts, the canonical text, and a name that resolves to a private address. Its last test reads
`testdata/egress_go_matrix.txt`: 4,572 cases of Go's decisions from the real guard of
remote-manager (117 addresses, 20 host names, 16 allowlists, the policy values). The matrix was
written by a scratch driver outside the repository, which is not kept in the tree. The full matrix
(12,192 cases) also matches; the committed file is the subset that keeps the file small.

**Not ported.** The dialer that pins each connection to the checked address (`egressDialContext`,
and its loop over the resolved addresses), the HTTP transport that drops the proxy
(`egressHTTPTransport`; a proxy would resolve the destination itself), the redirect rule
(`guardEgressRedirect`), the DNS lookup and its IPv4-first order (`lookupTarget`), the desktop
and tool targets (guacd, the Docker host names, the other user's tunnel, `checkedToolAddress`),
and the URL parse of `guardEgressURL`. Nothing is wired and nothing is sent.

**Deviations.** The functions are `priv` until the first outbound slice calls them (the lint's
unwired-export rule, as in `alerts.blood`). `host_key` lower-cases with `std.text.lower`, not
Go's `strings.ToLower`; the two may differ on non-ASCII host names, which the tests do not cover.
A malformed address text is a parse error for the caller, not an input here (Go's
`ip.To16() == nil` branch cannot be reached with a parsed address).

## JIT access (Go: `jit.go`, `jit_manage.go`, `jit_scope.go`)

**Slice 1 (done): the pure policy and the schema. No route, no gate, no behaviour change.**

- `access_policy.blood`: the who-values (`who_parts`, `policy_allows`, `who_allows`,
  `validate_who_value`, `approver_allowed`), the terms (`effective_terms`, `check_request`),
  the rule validation (`rule_from_input`), the scope match (`in_scope`, `in_folder`, `tag_match`,
  `scope_rules`, `covers`, `applies_to`, `binds_others`) and the scope and terms part of
  `answers` (`grant_answers`). The functions stay private until a route calls them (the lint's
  unwired-export rule). Checked against Go: 5133 generated cases, every line equal (the fixture
  `testdata/access_policy_go.txt`, written by a driver that ran the Go functions on a SQLite
  database; the driver is not in the repository).
- `access_store.blood`: the tables `access_rules` and `access_requests` with the `target`
  column and the three indexes, from `store.ensure_schema`. Additive only. Its shapes equal the
  output of Go's statements. A Blood binary and a Go binary each start on a database the other
  wrote, and each answers `/api/auth/config` with 200 and logs no upgrade or schema line.
- **Not in slice 1, and why:** the server-keyed matching (`needs`, `route`, `sameServer`,
  `serverKeys`, `server`, `routeServers`, the BMC hops, the connection branch of `answers`): it names
  a server by its address and host key (`normalizeHostKeyHost`, `ensurePort`, the BMC address
  helpers, `isLoopbackHost`); the grant time checks (`grantsOf`, `parseTS`, the clock); the
  database reads of the gate (`loadJITIndex`, `check`, `jitDecisionTerms`, the names in
  `jitRequestTarget`); the gate (`jitAllows`, `jitCheckReq`, `jitRequire`) and the call sites.

**Slice 2 (done): the requests and their decisions, with the server matching they need.**

| Slice | Content | Needs (not yet ported) |
|---|---|---|
| 2 | Server-keyed matching: `needs`, `sameServer`, `route`, the connection branch of `answers` | the BMC and tunnel address helpers; the connection layer |
| 3 | The read side and the gate: `loadJITIndex`, `check`, `grantsOf` with the time checks, `jitAllows`, `jitCheckReq`; the connection refusal of `connections_routes.blood` lifts here | slice 2; the clock port for grant times |
| 4 | The rule and request routes: `/api/admin/access-rules`, `/api/access/*` (create, list, pending, grants) | the caller reads the approver's team names (`wrm.teams.teams_of_user`; the teams module is ported); the notification channels for approvers, or in-app only first |
| 5 | The decisions: approve, deny, cancel, revoke, and their step-up and lockdown checks | step-up (ported) and lockdown (ported); slice 4 |
| 6 | Expiry and session ending: `jitLoop`, `jitExpireDue`, `jitEndGrantSessions`, the early revoke | live sessions and tunnels (not ported) |
| 7 | Break-glass (the reason, the audit entry, the alert, the notices), the other call sites (tunnels, web open, secrets, BMC, SSH keys, shares) | vault, proxies, BMC, notification channels |

- `access_index.blood`: the matching index, as `jitIndex` builds it: the server name of a
  connection (`normalize_hostport`, `ensure_port`, `host_only`, `is_loopback_host`, the jump-host
  route), `needs`, `route_of`, `same_server`, `server_keys`, the scope rules (`scope_rules_of`).
  Refused under JIT, with Go's 403 "unported" text when rules exist: a proxy, a vault login, a BMC,
  an IPv6 address, a non-digit port, an inet_aton-style IPv4 spelling.
- `access_requests.blood`: the request rows and their queries (pending, the active and recent
  grants, the counts, insert, cancel, approve, deny, revoke).
- `access_routes.blood`, with the routes in `serve.blood`: `/api/access/requests` (GET, POST),
  `/api/access/pending`, `/api/access/grants` (`?all=1` for the approver's list),
  `/api/access/requests/{id}/cancel|approve|deny|revoke`, and the approval counts of
  `/api/auth/me` (`pending_approvals`, `active_grants`). Audit `access.request`, `access.cancel`,
  `access.approve`, `access.deny`, `access.revoke`; in-app notices to the requester and the
  approvers (`user_state.event_record`); step-up for approve and revoke (`adm_step_up`).
- Checked against Go with `cross`-style comparison (`/tmp/opencode/jit-s2-scripts/compare_s2.py`,
  not in the repository): 31 requests on two seeded databases, 31 of 31 statuses and normalised
  bodies equal; audit rows 8 of 9 equal, the one difference is listed under "Deviations" below.
- Index decisions made from Go's logic: an admin is exempt from the change guard only (Go's open
  gate does not exempt admins; that gate is not ported, as Blood has no open route). Lazy expiry: a grant past `expires_at` reads as
  expired on every call; there is no background loop (Blood's serve has no maintenance loop).

**Slice 3 (done): the admin rule routes.** `access_rules_routes.blood`, routed in `serve.blood`:
`GET|POST|PUT|DELETE /api/admin/access-rules` (the id in the body or, for DELETE, in the query),
`GET|POST|PUT|DELETE /api/admin/access-rules/{id}`, `GET /api/admin/access-rules/choices` and the
preview (`GET` with the query, `POST` with the body). Writes need the step-up action `access.rule`;
they are audited as `access.rule_set` and `access.rule_delete`. The list counts the connections each
rule covers and the ones it covers through a shared server (`covered`, `covered_also`). Checked against
Go: 69 requests on two seeded databases, all statuses and normalised bodies equal; the step-up refusal
(403 with `step_up: true`) equal. `rule_from_input` (slice 1) is now called with the existence checks
Go makes (`rule_refs`).

- Deviations in slice 3: a tag with a character this build cannot normalize is refused in the preview
  (400, as the request route refuses it); Go normalizes it with its own tag table. An approver that
  names a team is refused, as in slice 2 (owner question b). The routes answer the same statuses and
  texts as Go for the paths they take, including the 405 and the "Bad ID" for a segment that is not
  a rule id.

**Slice 4 (done): the change guard on the connection routes (`access_gate.blood`, namespace `wrm.serve`).**
Ported: `jitGuardChange` (jit_scope.go), `losesRule`, `answers` (the connection branch, the scope branch and
the terms, with `grant_terms_hold` shared by both), `check`, `jitAllows` for a connection, and `jitRecordUse`
(`access.use`, once per grant, sets `used_at`). `PUT /api/connections/{id}` runs the guard where `jit_blocks`
ran: after the storage checks and the login-method refusals (Go's `checkAuthRefs` comes first too), and before
the saved-secret step-up, as Go's `setConn` guard does.
`DELETE /api/connections/{id}` runs it before the rows are removed. The guard checks each connection that loses
a rule (a rule covered it and does not cover it after, or it gets another server; a gone connection loses every
rule that covers it), with the state before the change, as Go does. A change that loses nothing is allowed.
The index after the change is the index with the connection replaced: `changed_conn` takes the new address,
protocol, host, folder, jump host (the new folder's when the input gives none; none when it is negative or SERIAL) and tags, and
`with_conn` takes a deleted connection out (Go's `delete(ix.conns, id)`). Create is not gated, as in Go.
`jit_blocks` and `CONN_JIT_NOT_PORTED` are removed: no connection route uses them any more. The folder routes use the
folder guard (`guard_folder_move`, `guard_folder_delete`, see the folder paragraph).

Break-glass is not ported as a path, and that is a change from owner decision (e). In Go the bypass is reached
only through `jitCheckReq` on the connect paths. A break-glass account is always an administrator
(`break_glass = 1 AND is_admin = 1`, `users.blood` `is_break_glass`), and the change guard exempts
administrators, so the bypass has nothing to bypass on the change paths. Blood has no connect route, so the
bypass has no path here. It lands with the open gate, with its audit `access.break_glass` (the alert for that
row already exists in `alerts.blood`).

Tests: `access_gate_test.blood` (7 tests): a covered change without a grant is refused with Go's text and
nothing changes; an uncovered connection changes freely; a change that keeps the server needs no grant; a grant
lets the change through, is audited once as `access.use`, and ends with its address; an administrator is not
stopped by a rule on the administrator's own connection, and the guard is off while `jit_enabled` is off;
a delete needs a grant and a granted delete is audited; a grant counts only from its start to its end, read at
each check (lazy expiry); `changed_conn` takes the jump of the new folder, and none for a negative or SERIAL jump. The guard looks that jump up with `folder_jump` of `ConnChange.folder`.
`connections_route_test.blood`: the just-in-time test asserts that with no rule a change and a delete return
200 (the old refusal text is gone). Full suite: 649 passed, 0 failed (642 before slice 4). Lint: 0 warnings,
advice 7 (the origin baseline).

Checked against Go with `compare_s2.py` (not in the repository): the connection phase is a fresh seed with
rule 1 on demo-connection. 17 requests, 17 of 17 statuses and normalised bodies equal; audit rows 13 of 13
equal in order (`connection.updated` x3, `access.request`, `access.approve`, `access.use` x2,
`connection.deleted`). The earlier 69 requests and the step-up phase are unchanged (69 of 69; step-up 3 of 3).

- Deviations of slice 4:
  - The `jit_*` marks of a connection view are not ported (Go's `jitMarkViews`: `jit_protected`,
    `jit_grant_expires`, the effective minutes and reason rule, `jit_break_glass`). The connection list has
    no lock marker and no request marker for a covered connection. The comparison leaves those keys out on
    both sides.
  - Any BMC in the database refuses a change of a covered connection with the unported 403 (the index does
    not read BMC addresses, `bmc_any`). The matching of a BMC is not ported, so a connection with a BMC is
    not matched exactly; Go would read its hops.
  - The break-glass bypass: see above.
  - A grant's decider has no teams (teams are not read, owner question b).
  - Grants are read on each check of a changed connection. A database error there is 503 and stops the
    change. Go logs the error of the `access.use` write and goes on; here that write's error is a 503 too.
  - A folder move, a folder route, an import and a share do not reach the guard: this build has none of them.

**Split of the rule routes (after slice 4).** `@derive(http.Api)` refused `WrmApi` once it had 103 methods (main: 89), with "plan wired visit limit"; removing the 14 new methods made the check pass, so the limit is on methods per service. The rule routes moved to `jit_api.blood` (`service JitApi`, its own layer `JitApiLive`), and `WrmApi` mounts it under `/api` (`@http.mount(path: "/api")`, `jit_api`). Paths, methods, checks and audit entries are unchanged; `access_rules_route_test.blood` (21 references to the rule paths) passes. (The folder refusal that this paragraph describes was replaced by the folder guard; see the folder routes.)

**Still open after slice 4.**

- The gate on opening a connection (`jitAllows` and `jitCheckReq` on the connect paths) and the break-glass
  bypass: they wait for an open route (no connect route exists in Blood yet).
- The connection view marks (`jitMarkViews`): see the deviations of slice 4.
- Not ported, and not planned in these slices: the expiry loop (`jitLoop`, `jitExpireDue`), because
  Blood has no scheduler; session ending on revoke (`jitEndGrantSessions`), because Blood has no
  live-session model.

**Deviations from Go in slice 2.**

- The revoke audit entry has no session counters (`ai_sessions_ended`, `apps_closed`,
  `file_sessions_ended`, `rooms_left`, `terminals_ended`, `transfers_ended`, `tunnels_stopped`).
  Blood ends no sessions, so these are not ported.
- The index reads connections, folders and host keys even when no rule exists, so that a request
  for a connection can find its server (Go's `loadJITIndex` returns early). The answer is the same:
  with no rule the request is refused as "does not require a just-in-time request".
- Approvers that name a team are refused with Go's "unknown team" text, because teams are not read
  in this slice (owner question b).
- Approving keeps the approvers and the maximum minutes of the request as they were; the response
  is built from the old row with the new fields, as Go's response is.

**Owner questions (from the JIT scoping report).** Decided by the owner, as applied in slices 2 to 4: a
(admins are exempt from the change guard only), c (lazy expiry, no loop), e (break-glass as Go has it;
in slice 4 it has no path in Blood, see the slice 4 paragraph), h (done in slice 4: no `jit_blocks`
remains). Still open: b, d, f, g.

- a. Admins under the gate: with `jit_enabled` on, are administrators also held to a grant?
- b. Teams as approvers: port team membership, or keep approvers administrator-only? (Membership is ported, see the teams paragraph; the choice is still open.)
- c. Expiry: checked lazily on read (no status or audit until a loop exists), or wait for a loop?
- d. Revoke: accept that it cannot end open sessions until the live-session model exists?
- e. Break-glass: port it (audit, alert and notice), or refuse it?
- f. Notices: in-app only until notification channels exist?
- g. Proxy, vault and BMC connections: keep refusing them under JIT?
- h. `jit_blocks` per route: keep the refusal on each route until that route's gate lands?

Also open: the defaults conflict. `jit_max_minutes` has a minimum of 15 (`settings.go:64`), while
rule validation accepts 1.

## TODO (Blood port)

Open items, in the order they should be handled. Each one is still outstanding
as of 2026-12-30.

- **Crypto review (standing rule).** Before every Blood update lands, check the
  review status of the crypto audit. When the audit completes, re-check the whole
  Blood source (crypto, the audit chain and mark, key handling, sessions and
  sign-in first) and record the result here. Status: no reviewer named yet.
- **Participant join and guest access.** The join, guest cookies,
  `/api/share/{token}` and `/api/shared` need a room and a guest access model.
  Shares stay accounts-only until P5; guest access is built after that.
- **Share room behaviour.** `online` is always 0, and no open room is closed on a
  change, because this build has no room. Lands with the room model.
- **Bookmark shares.** `share_token` on `GET /api/bookmarks?conn=ID`. The resolve route,
  `POST /api/bookmarks/resolve`, is routed (`serve.blood:159`) and tested
  (`bookmark_resolve_test.blood`).
- **Folder-share revalidation: a documented no-op.** Go's `revalidateFolderShares`
  (shares.go:1607) runs after a folder's defaults change, a folder reorder and a folder delete.
  Its effects are `revalidateRoom` (collab.go:980: a room member gets the new role or is removed;
  the room model lands with P5) and `endHere` (live_access.go:321: every live terminal, desktop,
  tunnel, AI session, transfer or app whose share access no longer passes ends). This build has no
  live session, tunnel, transfer or room to act on, so the folder routes call nothing for it. The
  share walk (`shared_folder_ids`, shares.blood) only counts. Revalidation changes no stored share
  row and writes no audit entry, so the no-op leaves no stored state behind. A route test per
  trigger comes with the live-access model and the room model.
- **Folder routes: ported (list, create, update, reorder, sort, delete), with refusals.** The
  storage and the pure rules are `folders.blood` (`wrm.folders`: Go's columns, the path, the natural
  order, the parent check, the sort plan and the subtree delete). The label rows are
  `visual_labels.blood`, the stored proxies `proxies.blood` (the proxy API writes them: see the proxy API
  paragraph). The routes are `folders_routes.blood`, declared in `serve.blood`: the same paths, methods,
  JSON, status codes, error texts and audit entries (`folder.created`, `folder.updated`,
  `folder.reordered`, `folder.sorted`, `folder.deleted`, with Go's detail keys in Go's order).
  Tests: `folders_test.blood` (storage and rules) and `folders_route_test.blood` (the routes, each
  refusal, the audit entries and the subtree rule on delete). A Go comparison (below) ran the same
  scenario against both binaries on the same seeded database.
  Not ported, each refused (a 403 or 400 with a text that says so) or a documented no-op:
  - **Just-in-time (`jitGuarded`, jit_scope.go:759): ported.** The update, the reorder and the delete run
    `guard_folder_move` and `guard_folder_delete` (access_gate.blood) before they write, as Go does: a change that
    takes a connection a rule covers out of the rule's folder, or deletes it, needs a grant, else 403 with the
    rule's text. With no rule, or with `jit_enabled` off, or for an administrator, nothing is checked. The create is
    not guarded in Go and is not refused here. Tests: `folder_jit_test.blood` (4 tests).
  - **The password step-up (`movedPasswords`, `confirmSavedSecretMove`, secret_moves.go).** A change
    of a folder's default jump host or proxy is refused 403 `FOLDER_MOVE_NOT_PORTED` when an
    inheriting connection is reached through a jump host by a connection with a saved password, a
    BMC login or a proxy. Go asks the owner to confirm the move in that case; this build cannot ask,
    so it refuses every such move (conservative).
  - **A WRM tunnel proxy** (`kind wrm_tunnel`) with a tunnel on an inheriting route is refused 400
    `FOLDER_TUNNEL_NOT_PORTED`: its own-tunnel check reads `connection_tunnels`, which is not read here.
  - **`restartTunnels`, the status monitor poke, `endConnections`** (on a delete): nothing runs in
    this build for them, so they are no-ops.
  - **A connection's folder change: ported.** `conn_write` (connections_routes.blood) takes the folder as Go
    does: a folder that is not the user's is not taken (`folder_taken`: an update keeps the stored folder, a
    create has none); no folder sent is none, as Go writes the column. The route is compared with the folder's
    defaults (`folder_route`, `eff_jump`, `eff_proxy`), as Go's `routeChanged` compares the effective route, and
    a change that moves the route of a saved password (or a BMC login, or a connection routed through one) is
    refused 403 `CONN_MOVE_NOT_PORTED`, as the step-up would ask. The just-in-time guard takes the new folder in
    `ConnChange.folder`. The audit `connection.updated` carries `folder_before` and `folder_id`. Tests:
    `connection_folder_test.blood` (4 tests). Not yet compared against the Go binary.
  - **A connection's visual label: ported.** The label is checked as Go's `checkNotesAndLabel` checks it
    (`problem`, the same colour and icon rules as a folder's label), before anything is stored, and a bad
    label is refused 400 with Go's text. Create and update store it in `visual_labels` (kind `connection`).
    The view carries `label` first, and only when the connection has one (Go's `omitempty`). The update's
    audit `changed` list gets `label` after `monitor` and before `notes`, when the colour or the icon differs.
    Deviation: Go writes the connection and its label in one transaction; here the label row is saved as a
    second statement after the connection write, so a failure between the two can leave the connection
    without its new label. The list and the single view read labels per row (`connection_label`). The
    table is created by `wrm.connections.ensure_schema`. Tests: `connection_label_test.blood` (2 tests) and
    the label refusal in `connections_route_test.blood`. Not yet compared against the Go binary.
  - **Quick connections: ported.** `POST /api/connections/quick` (`connections_quick_route` in `connections_routes.blood`, the service `QuickApi` in `quick_api.blood`, mounted under `/api`; the rules and the address parsing in `quick.blood`) makes a temporary connection from an address. It has Go's name (`⚡ ` and the host), the create route's checks (the same `conn_write` refusals and messages), monitor off, and `temp_until` 24 hours on. The audit entry is `connection.quick` with `host`, `protocol` and `route`. A PUT with `temporary: false` saves it: `temp_until` is cleared and monitor is set on, and the audit's `changed` list gets `saved` last (the `monitor` entry only when the request sent `monitor`). The cap of 20 per user runs before each insert, as Go's DELETE does. Deviations, each in `quick.blood`: (1) No timer runs in this build. The expired quick connections are removed when a quick connection is made and when the connections are listed (`cleanup_expired`), not every 10 minutes. (2) "In use" is not tracked, since this build keeps no connection open. An expired one is removed whatever its use, and the touch on use is not done. (3) The URL form is split as text (`split_host_field`), not by `url.Parse`, so the host and port characters are not checked there; the storage checks the host. The IP test is `http.parse_ip`. (4) Go sets `ignore_cert` on an RDP quick connection; this build has no `ignore_cert` option, and the create route does not set it either. (5) The create and the `temp_until` mark are two statements, not one transaction: a failure between them leaves a normal connection. The cap and the cleanup delete through `wrm.connections.delete`, which also clears the child rows that Go's cap leaves behind. Tests: `quick_test.blood` (5 pure tests) and `quick_route_test.blood` (5 route tests). `connections_route_test.blood` now expects a saved quick connection to answer 200. Not yet compared against the Go binary.
  - **Tunnels** are not ported. The proxy API is ported for socks5, socks4 and http (see the proxy API paragraph).
  - **Concurrency.** Go serialises the folder tree writes with `folderHierarchyMu` (create, reorder,
    sort and delete). Blood's serve starts no thread or spawn (serve.blood, main.blood), so no second
    request can interleave with one; the folder writes run in `sql.tx_write` transactions (folders.blood)
    and there is no mutex to port.
  Deviations: a database error answers 503 (Go answers 500, or part of its list); a quoted name in a
  message is not escaped as Go's `%q` does (names with quotes or control characters); the natural
  order compares ASCII digit runs only; a trailing slash on a folder path is not matched; the rollback
  of a refused route write propagates its own error (Go ignores it); `folders_sort` in `user_ui` is
  written with SQL (the generic UI write refuses that key); a method the literal paths
  `/api/folders/reorder` and `/api/folders/sort` do not take is the router's 405, which is not
  preceded by the sign-in (Go checks the sign-in first and answers "Method not allowed" in JSON); a
  201 answer is `text/plain` in Go (the header is written after the status) and `application/json`
  here, as the connection create already is.
  Go comparison (2026-12-31, the Go binary of origin/main 217ce7d and the Blood binary of this branch,
  one seeded database copied for each run, invented names only): 38 requests as a signed-out, a
  plain and an administrator user, with and without the CSRF header. Status and body (after Go's
  trailing newline) are the same in all 38; the folder audit rows (7), every audit action count, and
  the folder, label and sort rows are identical. With a just-in-time setting on, the three changes by
  the plain user are the rows above (Go 200, Blood 403), so those audit rows and rows differ.
  Cross-binary: Go starts on a Blood-written database (2 connections, 3 folders) and Blood on a
  Go-written one, both answer 200 on `/api/auth/config`, and neither log has a schema error.
- **First-run choices refused until P5.** Allowlist and proxy access, the Business
  and Enterprise levels (first-run refusal at `first_run.blood:77-78`; the levels
  themselves are enforced, `security_level.blood:32,86-87` and `users.blood:850-866`),
  and self-signed HTTPS (which needs TLS).
- **TLS and HTTPS enforcement.** `require_https` and `hsts` are implemented: `hsts`
  follows a trusted proxy's `X-Forwarded-Proto` (`security_headers.blood:143-147`), and
  `require_https` refuses plain-HTTP sign-in (`users.blood:850-866`, `serve.blood:759-760`).
  Only the TLS listener is missing; `pkg/tls` is unaudited.
- **Blocked:** passkeys/WebAuthn (no P-256 verifier in `blood/`), SSH CA (`ssh_ca.go`
  imports `golang.org/x/crypto/ssh`, so it needs a package) and device trust (needs OIDC and
  LDAP, not ported: `security_posture.go:387-389`).
- **JIT access:** slices 1 to 4 are done (policy, schema, requests and decisions, admin rules, the change
  guard on PUT and DELETE). The gate on opening a connection and break-glass wait for an open route; the
  view marks wait for the connection list's JIT fields; teams, notice channels and live sessions are
  internal dependencies, not packages: `jit*.go` import only the standard library.
- **Alert and SIEM hooks: the local parts (S2, S3) are done; channels remain.** The rules (S1,
  `alerts.blood`), the local write path (S2: the `security.alert` rows, the in-app administrator
  notices, the failed sign-in history) and the local SIEM file (S3: the `jsonl` kind, `siem_jsonl.blood`)
  are done and local-only. Still open, exactly: (a) channel delivery: the notification subscriptions and
  their dispatcher (`notify_subscriptions`, `notify_pending`) and the Slack, Discord and webhook channels;
  (b) mail (`mailObserve`); (c) the off-machine SIEM kinds (syslog, splunk, elastic, sentinel, http): their
  validation, their delivery, their test event and `siem.entries_skipped` (which cannot happen for jsonl: the
  leftovers paragraph gives the evidence). The jsonl kind is complete at the admin route: the list, the create,
  the update, the delete and the test event are ported (`admin_siem_routes.blood`), and the paths and methods
  no route takes are answered as Go answers them. The other kinds are refused with 400, so their create,
  update and test wait for owner decision (1); (d) the outbound call that hands a failed sign-in to the
  cluster's leader (`tellNodes`, the decision is ported in `cluster_leader.blood`) and the cluster itself
  (nodes, leader lock, node heartbeats; not ported). Also open, not one of the four: the CLI reset alert (`alert_cli_reset`) is ported with the reset path
  (`cli_reset.blood`, `admin_cli_reset_routes.blood`); the alert is a call inside it, in Go's order.
  Blockers, from the scoping: (1) owner decision on which external channels are allowed (mail, SIEM
  destinations, webhooks); (2) SMTP password crypto: the mail password is a stored secret, and its
  encryption can use `crypto.blood` (owner decision 1, 2026-12-28; the crypto review
  standing rule applies); (3) nothing in
  (a) to (d) may send anything before the owner decides (1). The `jsonl` kind writes a file on this
  machine and is not blocked by (1); it does not need the egress guard.
  The off-machine outbound slices (mail, SIEM, HTTP) also need the egress guard: its decision layer is
  available (`egress.blood`, the egress guard section above); its dialer, HTTP transport and
  redirect rule are still missing, and nothing is wired.
- **CLI password reset (`wrm -reset-password`, Go `cli_reset.go`): ported, with the gaps listed.** The command
  `wrm -reset-password USER [-reset-2fa] [-reset-code CODE]` (`cli_reset.blood`, dispatch in `main.blood`) keeps
  Go's order: the flags are read and checked before the database opens (usage errors exit 2). The mode is the
  stricter of the `cli_password_reset` setting and the environment (`alert`, `stopped`, `confirm`). The reset
  sets a 16-character temporary password, ends the sign-ins, clears the failed sign-ins and the lock, makes the
  local password the way to sign in (`sso_only` off, LDAP identities removed), turns the 2FA off with
  `-reset-2fa`, and writes `admin.user_password_reset` and the `cli_reset` `security.alert` through the audit
  path (`alert_cli_reset` decides the alert). The `stopped` mode refuses while WRM runs. Go's rule is a
  `server_heartbeat` row younger than 60 s. A Blood server writes that row too (`heartbeat.blood`, below), so the
  command finds it; the command also probes the database lock that `serve` holds (`wrm.keyrotate.lock_database`),
  which is the answer when the row is missing. The `confirm` mode files a row in
  `cli_reset_requests` (additive table, `cli_reset_ensure_schema`). An administrator approves or rejects it in
  Admin → Security (`/api/admin/cli-resets`, `admin_cli_reset_routes.blood`). A filed request takes effect
  when another administrator approves it, when the user's own 2FA code is given with `-reset-code`, or when
  the command is run again after one hour (Go's `cliResetDelay`).
  Heartbeat, ported (`heartbeat.blood`, `serve.blood` in `main.blood`): the Blood server writes the row `server_heartbeat`
  (id 1, the process id, the host name, the time as RFC 3339 in UTC with whole seconds; the same four columns as Go's
  CREATE) at start and every 20 seconds, on the periodic turn of `http.serve_with` (`tick_ms` 20000), with no thread.
  Go's 60-second rule reads it. Go comparison (one server each on its own copy of one Go-made database, both still
  running): both write one row with the same column types and shape, and the later row was written 40 seconds
  after the start row in both (two beats of 20 seconds). The CLI reset with `WRM_CLI_PASSWORD_RESET=stopped` is refused with Go's
  text and exit 1 by both commands against both writers' rows (4 of 4 cells; the password is unchanged); with the
  rows made more than a minute old and the servers stopped, all 4 cells reset (exit 0). Missing, exactly: (a) the feed
  of each write's result to the disk-full state (Go's `databaseHeartbeat`, `disk_full.go`: Blood has no disk-full
  module yet); the row is not deleted at a graceful stop, because Blood's serve has no stop hook (it ages out after a
  minute, as after a crash). (b) The mail notice to the user
  (`mailSecurityNotice`, `mailDeliverDue`): mail is not ported. (c) From Go's `changeSignIn`, the parts that end
  `storeAccessEnd` (access grants to stores), `dropStarted` (unfinished browser sessions on the cluster nodes)
  and `mcpRevoked` (AI connection tokens) have no Blood counterpart yet; only the sign-in sessions end.
  Deviations: the wait is shown in UTC (Go shows local time); the usage text for a missing value is one line
  (Go's flag package also dumps every flag); the `DB ready` line of Go's startup is not printed; the random
  password is drawn from `std.sys.Random` with a modulo over the same 57-character alphabet, not Go's
  base64 mapping; an unknown flag that is not a reset flag goes to Blood's general usage (stdout, exit 2), as on
  `main` before this port.
- **Platforms.** Every `TODO(platform)` target in the OS support table. Linux is the
  only target for now.

## Decisions needed from the owner

0. **First administrator on a Blood database.** The setup code is ported, so a
   Blood database creates its first administrator with the code the log and
   `first-admin-setup-code.txt` show. The first-run choices the build cannot apply
   (an allowlist or proxy access mode, the Business or Enterprise level, self-signed
   HTTPS) are refused with the reason. **Decided (2026-12-30, on the recommendation):
   keep them refused until P5.** Such administrators are created with the Go binary
   until then; porting them needs the enforcement and the TLS setup.
0a. ~~**Register clears no address count on success.**~~ **Decided (2026-12-30, on the
   recommendation): keep the stricter rule.** Go clears the address after a
   registration (users.go:531); this build does not, because registration needs
   no password and open registration would let one address reset its count with
   each new account. A later change could match Go only with a per-account limit
   that a new account cannot reset.
0b. ~~**Serve without a data key.**~~ **Decided (merged as PR #32, 2026-12-30):**
   `serve` follows Go's start-up. It loads the key as Go does (`ENCRYPTION_KEY`,
   `ENCRYPTION_KEY_FILE`, `<db>.key`, `<dir>/keys/wrm.key`) and checks it against
   `_encryption_key_check`. A database with no encrypted values gets a new key in
   `<db>.key` (64 hex characters and a newline, mode 0600). Any other database
   without its key is refused with Go's message, exit 1, before the listener opens.
   Not ported (refused or left for later): `WRM_KEYSTORE` (refused at start), the
   pending `.next` files of a key rotation (a check mismatch is refused instead),
   the "kept key" hint, the legacy default-key migration (values under the public
   default key stay as they are until the Go binary starts), and the audit mark's
   signature (a mark with no key that opens any value is refused, where Go accepts
   a mark signed by the key).
0c. ~~**The `connections` base table.**~~ **Decided (merged with the connections
   storage):** `connections.blood` owns the table: Go's `CREATE TABLE` and the 17
   ALTERs, in Go's order. `sessions.blood` calls its `ensure_schema`, so there is
   one definition. The folders table (Go's full columns) is created first by
   `wrm.folders.ensure_schema`, because SQLite refuses an insert into `connections`
   while `folders` is missing; the folders port is done (`folders.blood`).
0d. ~~**Settings writes and `security_level`.**~~ **Decided (2026-12-30): keep the
   refusal.** The generic settings write refuses `security_level` with 400, so the
   level changes only through the security page, which shows what changes first; Go
   does the same (settings.go). The first-run screen is not affected: it stores the
   level through its own path (`first_run.plan`, Go's applyFirstRunLevel), and
   `WRM_SECURITY_LEVEL` still locks the level there.
0e. ~~**First-account write order.**~~ **Decided (2026-12-30): one transaction** for the
   account, its first-run choices and the retirement of the setup code
   (`first_run.create_first_admin`). The data key is not in it: it is a file, written at start-up
   before any account exists. **Decided (2026-12-31, owner request): the first account's audit
   entries follow Go.** They are written after the transaction through the audit queue, as Go
   writes them after the insert: an entry the database cannot take waits, and the account stays.
   This replaces the stricter refusal (a failed audit write refused the account with 503), which
   was the implementer's choice and is no longer in the code. An unreadable data key no longer
   refuses the first account either; the audit write handles it as it does for any registration.
1. ~~**Crypto gate:**~~ **Decided (2026-12-28): use Blood's crypto**, in the
   Go-compatible format (see blocker 1 above and `blood/crypto.blood`). The
   caveat stands: Blood's crypto is unaudited, so the Go binary stays the
   running server until the P5 parity/ship gate and a crypto audit.
   **Decided (2026-12-30): proceed without waiting for the audit.** Every Blood
   update checks the review status first, and the full source is re-checked when the
   audit completes (TODO list).
2. ~~**Targets:**~~ **Decided (2026-12-30): Linux only for now** (x86-64-v3 and
   arm64). Every other WRM target stays `TODO(platform)` (see the OS support status
   table above) until Blood supports it and the owner adds it back. Until then the
   Go build covers those platforms, so the Blood build is a dual build: Go for the
   other targets, Blood for Linux.
3. ~~**UI strategy:**~~ **Decided (2026-12-29): keep the sidecar `static/`
   folder as it is in P2**, served with `http.serve_file` from
   `BLOOD_STATIC_DIR`. No embedded/generated data file for now. The comparison
   below is kept for reference; revisit only at P5 if one-file distribution
   becomes a requirement.

   | Criterion | Option A: sidecar `static/` directory (current P2) | Option B: build-time generated data file (embedded) |
   |---|---|---|
   | How it works | Ship the `static/` tree beside the binary; `static_ui.blood` serves it with `http.serve_file` from `BLOOD_STATIC_DIR` | A build step turns the `static/` tree into a Blood data file/source that is compiled into the binary; a Blood handler serves it from memory |
   | Single-file deployment | **Con:** binary + directory must be packaged and installed together (Docker, AppImage, systemd, zip) | **Pro:** one executable, matching the Go `embed` model; atomic install/upgrade |
   | Work already done | **Pro:** implemented, tested and browser-verified in P2 (prefix, cache headers, traversal blocking, 390–1920 px check) | **Con:** does not exist yet; generator, memory reader, routing and tests must be built |
   | UI updates | **Pro:** fix UI text/CSS without rebuilding the binary; `BLOOD_STATIC_DIR` can point to a new tree | **Con:** every UI change means regenerate + rebuild binary |
   | Build simplicity | **Pro:** no generator; vanilla JS/HTML stays a normal directory | **Con:** custom generator in the toolchain; generated file is large/noisy in diffs and may slow `blood check`/`lint`/`build` |
   | Runtime config | **Con:** new failure mode if `static/` is missing or wrong path; needs env/config and startup checks | **Pro:** no external path to configure; UI always matches the binary version |
   | Security / integrity | **Con:** files can be altered on disk if permissions are wrong; traversal/symlink risk (mitigated by `serve_file`, 16 MiB cap and tests) | **Pro:** no runtime static-directory traversal; UI is as immutable as the binary |
   | Memory / binary size | **Con:** still 4.7 MB on disk; read per request/buffered by `serve_file` | **Con:** 4.7 MB embedded in the binary plus memory/buffer cost; may need chunking |
   | Effort to switch later | **Pro:** the current implementation can stay as the default while an embedded option is added behind a flag/build config | **Con:** choosing embedded now requires reworking P2's `static_ui.blood` end-to-end |
   | Best fit | **Recommended for now:** keep P2's sidecar; revisit at P5 if one-file distribution becomes a hard requirement | Best if one-file/immutable deployment outweighs toolchain and rebuild cost |
4. **Naming/branching:** this work lives on a `claude/…` branch per repo
   convention; the Blood tree does **not** touch `ROADMAP.md` versions until the
   owner says the port is a roadmap item.

5. ~~**Participant join and guest access.**~~ **Decided (2026-12-30, on the
   recommendation): shares stay accounts-only until P5.** Guest access is built
   after that. The open items are in the TODO list.
6. ~~**P5 ship gate.**~~ **Decided (2026-12-30, on the recommendation): a checklist
   the owner signs off**, below the P5 paragraph. The soak length is still for the
   owner to set (suggested: 14 days).

## How to run the skeleton

```sh
export PATH="$HOME/.blood/bin:$PATH"
cd blood
blood check && blood test     # inner loop
blood build -o wrm            # binary
./wrm version | settings | serve
DB_PATH=/tmp/wrm.db ./wrm settings-set registration open
DB_PATH=/tmp/wrm.db ./wrm settings-db        # effective settings, env-locked marked
```

Requires: Blood 0.0.30, Clang 16+ (Clang 18+ for arm64), Linux x86-64-v3 or arm64 (or macOS 15+ arm64).