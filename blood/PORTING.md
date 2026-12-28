# WRM PRO → Blood port: plan and status

This directory holds the start of a port of WRM PRO (`remote-manager/`, Go) to the
[Blood](https://github.com/anomalyco/blood) language. Blood is **pre-alpha (v0.0.26)**:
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
| Tests | 33 tests, all passing (`blood test`), incl. SQLite round-trip, additive-migration, static-UI prefix/traversal/redirect tests |
| Build | `blood check`, `blood lint` (0 findings), `blood test`, `blood build` all green; binary smoke-tested end to end against a real SQLite file |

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
3. **Cross-platform targets.** Blood supports macOS 15+ arm64, Linux x86-64-v3 and
   arm64. WRM cross-builds for Windows, FreeBSD and 32-bit arm. Those targets are
   **lost or need work** (check `blood guide packages` for exact coverage).
4. **Embedded UI.** Resolved by the P2 spike: Blood has **no `embed` mechanism**
   (no keyword, no std helper), so the 4.7 MB `static/` tree cannot be baked into
   the binary the way Go does it. Options: ship `static/` next to the binary and
   serve it with `http.serve_file` (recommended — `serve_file` has path-traversal
   and symlink-swap protections and a buffered-size cap), or generate a single
   data file at build time. Decision 3 below.
5. **Passkeys / WebAuthn, SSH CA, JIT access** — no equivalent packages yet; these
   features stay Go-only or wait for packages.
6. **Audit trail integrity.** WRM's audit log is a security feature; the port must
   reproduce redaction (done in skeleton), ordering and completeness before any
   production use.

## Go → Blood module map

| Go area (in `remote-manager/`) | Blood plan | Status |
|---|---|---|
| `main.go` (4,473 ln): bootstrap, routing, embed | `main.blood` + `http` pkg | skeleton only |
| `settings.go` (1,061 ln) | `settings.blood` + `store.blood` | full table + validation + env forcing + SQLite storage ported; the "who" policy enum extension (operators / teams) and structural JSON validation remain; admin write API remains (CLI `settings-set` covers the write path) |
| `audit.go` / `audit_mark.go` / `auditor.go` | `audit.blood` | redaction rules ported; storage/API remain |
| `users.go` (1,982 ln), auth, sessions, passkeys | `users.blood` + auth | **blocked** on crypto audit (passkeys blocked outright) |
| SQLite storage (`initDB`, migrations) | `sql.sqlite` via `sql` pkg | app_settings ported and tested (additive); the other ~40 tables follow with P2 |
| `static/` web UI (4.7 MB, vanilla JS) | sidecar `static/` dir served via `http.serve_file` | P2 spike: no Blood `embed`, so sidecar files are the shape; translations `LANGS.en`/`LANGS.hr` unchanged (JS stays) |
| Addons (git, AI, MCP, notify, jobs, lint…) | one Blood module per addon | later phases; several need packages that don't exist yet (MCP exists: `pkg/mcp`) |
| Secrets at rest (`encryptValue`) | `crypto.blood` (owner decision 2026-12-28) | format-compatible port done; CLI `secret-encrypt`/`secret-decrypt`/`secret-db`; server use lands with P3 |
| SSH CA, JIT, device trust | — | blocked (no packages) |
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

**P3 — accounts & access model.** Users, roles, security levels, access modes
(any/allowlist/proxy). ~~Gate: owner decision on unaudited crypto~~
**Crypto gate decided (2026-12-28): use Blood's crypto** (see blocker 1);
the caveat stands — Blood's crypto is unaudited, so the Go binary stays the
running server until P5 and a crypto audit.

**P4 — addons.** Git workspace, jobs, notifications, lint, MCP (`pkg/mcp` exists).
Each addon gets its own module + tests mirroring the Go `_test.go` coverage.

**P5 — parity & ship gate.** Feature-by-feature diff vs. the Go binary; version,
CHANGELOG, release notes, help articles (en/hr) per repo conventions; security
review (`wrm-security-review` skill) before anything is called production-ready.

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

## Decisions needed from the owner

1. ~~**Crypto gate:**~~ **Decided (2026-12-28): use Blood's crypto**, in the
   Go-compatible format (see blocker 1 above and `blood/crypto.blood`). The
   caveat stands: Blood's crypto is unaudited, so the Go binary stays the
   running server until the P5 parity/ship gate and a crypto audit.
2. **Targets:** is dropping Windows/FreeBSD/32-bit arm acceptable for the Blood
   build, or is a dual-build (Go + Blood) the shape?
3. **UI strategy:** Blood has no `embed`; the spike recommends shipping `static/`
   next to the binary and serving it with `http.serve_file`. Confirm, or prefer a
   build-time generated data file.
4. **Naming/branching:** this work lives on a `claude/…` branch per repo
   convention; the Blood tree does **not** touch `ROADMAP.md` versions until the
   owner says the port is a roadmap item.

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

Requires: Blood 0.0.26+, Clang 16+, Linux x86-64-v3 or arm64 (or macOS 15+ arm64).