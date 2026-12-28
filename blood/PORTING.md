# WRM PRO → Blood port: plan and status

This directory holds the start of a port of WRM PRO (`remote-manager/`, Go) to the
[Blood](https://github.com/anomalyco/blood) language. Blood is **pre-alpha (v0.0.25)**:
there is no backwards compatibility guarantee before 1.0, and its crypto and TLS
stacks are **unaudited — not for production**. This document is the working plan;
update it as phases land.

## Status today

| Piece | State |
|---|---|
| `package.blood` | Blood package `wrm`, entry `wrm.main` |
| `main.blood` | CLI skeleton: `version`, `settings`, `serve` (stub) |
| `settings.blood` | Port of the `settingSpec` shape from `remote-manager/settings.go`: kinds, validation (`validate`), env forcing `WRM_<KEY>` (`env_name`, `resolve`) for 7 of the ~60 specs |
| `audit.blood` | Port of the audit redaction rules from `remote-manager/audit.go` (`is_secret_key`, `redact_detail`) |
| Tests | 10 tests, all passing (`blood test`) |
| Build | `blood build` produces a working binary; `blood check` clean |

Scale of what remains: `remote-manager/` is **653 Go files (~268,500 lines, 323 test
files)** plus a **4.7 MB** embedded web UI (`static/`, 40 files). The skeleton above
covers the shape of two modules; the rest is planned below.

## Blood readiness assessment (v0.0.25)

**Ready or close:**
- CLI, args, stdio, env, filesystem (`std.sys.Host`) — the skeleton uses these.
- HTTP server / router / SSE / WebSocket: the `http` package exists (needs a spike).
- SQLite: `sql` package with `sql.sqlite` driver (needs a spike; WRM uses SQLite with
  additive migrations only — the driver's migration story must be checked).
- Config: `config` package (dotenv + TOML); `log` (with `std.Log` sinks); `cache`
  (LRU/TTL/single-flight); `schedule` (retry/backoff/cron); `ratelimit` (GCRA);
  `pool`; `regex`; `time`; `semver`.
- Concurrency: tasks, channels, `Mutex`, atomics — WRM's goroutine patterns have
  direct equivalents.

**Blockers / risks (do not port these yet):**
1. **Crypto at rest** (`encryptValue`, secrets never sent to the browser). Blood's
   `std.crypto`, `pkg/secp256k1`, `pkg/bls`, `pkg/jwt` are **unaudited**. Porting
   secret encryption now would put unaudited crypto in a security product.
   → Keep the Go binary for anything secret-bearing until Blood's crypto is audited,
   or gate the port behind an explicit owner decision.
2. **TLS / HTTPS enforcement** (`require_https`, `hsts`). `pkg/tls` is unaudited.
   → Same gate as above.
3. **Cross-platform targets.** Blood supports macOS 15+ arm64, Linux x86-64-v3 and
   arm64. WRM cross-builds for Windows, FreeBSD and 32-bit arm. Those targets are
   **lost or need work** (check `blood guide packages` for exact coverage).
4. **Embedded UI.** `static/index.html` is embedded in the Go binary via `embed`.
   Whether the Blood `http` package can embed static assets (or we ship them
   alongside the binary) is an open spike.
5. **Passkeys / WebAuthn, SSH CA, JIT access** — no equivalent packages yet; these
   features stay Go-only or wait for packages.
6. **Audit trail integrity.** WRM's audit log is a security feature; the port must
   reproduce redaction (done in skeleton), ordering and completeness before any
   production use.

## Go → Blood module map

| Go area (in `remote-manager/`) | Blood plan | Status |
|---|---|---|
| `main.go` (4,473 ln): bootstrap, routing, embed | `main.blood` + `http` pkg | skeleton only |
| `settings.go` (1,061 ln) | `settings.blood` | shape + 7 specs ported; table, storage, admin API remain |
| `audit.go` / `audit_mark.go` / `auditor.go` | `audit.blood` | redaction rules ported; storage/API remain |
| `users.go` (1,982 ln), auth, sessions, passkeys | `users.blood` + auth | **blocked** on crypto audit (passkeys blocked outright) |
| SQLite storage (`initDB`, migrations) | `sql.sqlite` via `sql` pkg | spike needed: migrations, WAL, concurrency |
| `static/` web UI (4.7 MB, vanilla JS) | serve as static assets | spike: embedding vs. sidecar files; translations `LANGS.en`/`LANGS.hr` unchanged (JS stays) |
| Addons (git, AI, MCP, notify, jobs, lint…) | one Blood module per addon | later phases; several need packages that don't exist yet (MCP exists: `pkg/mcp`) |
| Secrets at rest (`encryptValue`) | **stay Go** until crypto audit | blocked |
| SSH CA, JIT, device trust | — | blocked (no packages) |
| `tools/` (test-parts, check-ui, check-links, wiki) | keep as-is (Node/shell) | no change |

## Phases

**P0 — skeleton (done).** Package builds, tests pass, CLI prints version/settings.
Exit gate: `blood check`, `blood lint`, `blood test`, `blood build` all green.

**P1 — settings & storage parity.** Full `settingSpec` table (~60 entries), SQLite
storage with additive migrations (a previous binary must still start on the new
database), env forcing, admin read/write API. Spikes: `sql.sqlite` migration story,
`config` for defaults. Exit gate: settings round-trip tests against a real SQLite
file; additive-migration test (old DB → new binary).

**P2 — HTTP core.** Router, static UI serving, sessions (in-memory + SQLite-backed),
`mePayload`-equivalent per-user policy flags. Exit gate: UI loads in a real browser
(no console errors, en/hr texts, 390 px phone width, no top-bar overlap 1100–1920 px).

**P3 — accounts & access model.** Users, roles, security levels, access modes
(any/allowlist/proxy). **Gate: owner decision on unaudited crypto** — until then
this phase stays in Go, or the port ships without secret-bearing features and says
so loudly.

**P4 — addons.** Git workspace, jobs, notifications, lint, MCP (`pkg/mcp` exists).
Each addon gets its own module + tests mirroring the Go `_test.go` coverage.

**P5 — parity & ship gate.** Feature-by-feature diff vs. the Go binary; version,
CHANGELOG, release notes, help articles (en/hr) per repo conventions; security
review (`wrm-security-review` skill) before anything is called production-ready.

## Decisions needed from the owner

1. **Crypto gate:** port secret encryption now (unaudited, risky) or keep WRM's
   secrets in the Go binary until Blood 1.0 / audited crypto? (Recommendation:
   keep Go.)
2. **Targets:** is dropping Windows/FreeBSD/32-bit arm acceptable for the Blood
   build, or is a dual-build (Go + Blood) the shape?
3. **UI strategy:** embed assets in the Blood binary vs. ship `static/` next to it.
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
```

Requires: Blood 0.0.25+, Clang 16+, Linux x86-64-v3 or arm64 (or macOS 15+ arm64).