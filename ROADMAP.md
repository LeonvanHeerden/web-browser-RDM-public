# Roadmap

Accepted work through **v12.8.1** is delivered in [CHANGELOG.md](CHANGELOG.md); the current release is **v14.61.0** and later work is tracked there.

## Next: security fix plan (accepted 2026-12-17)

The next versions after v14.24.0 (connection sandbox, PR #243) follow [docs/SECURITY-PLAN-2026-12.md](docs/SECURITY-PLAN-2026-12.md), item by item: P0 clipboard switch in the sandbox, P1 service data directory with ACLs, P2 WinRM transport, P3 hardening bundle, P4 HTTPS, P5 access model (personal local-only with sharing, server access modes), then the gates for the unmerged branches (B1-B4). That file has the files, tests and release steps for each item and is removed when every item is done.

## Access platform, later (only when the owner asks)

The access platform plan of 2026-12-22 is delivered in v14.47.0 to v14.57.0 (see [CHANGELOG.md](CHANGELOG.md)). Not started: Kubernetes and database access with per-query audit (native PostgreSQL and MySQL protocols, a `kubectl` proxy).

## v13 (delivered through v13.5.0)

Goal: WRM explains a server instead of only connecting to it, and it can be extended from inside itself, in the spirit of Omarchy: an addon is a folder that is dropped in and discovered at runtime, not a plugin compiled into the core.

Delivered (see [CHANGELOG.md](CHANGELOG.md)):
- v13.0 log engine, service inventory, journal sources, AI log tools and the addon core (sandboxed panels, themes, WebAssembly server hooks);
- v13.1 service monitoring, wall-clock replay, recording levels and the community addon index with checksum-verified installs;
- v13.2 screen lock (#115);
- v13.3 the AI addon loop with drafts; v13.4 the OpenCode Go provider and fixes;
- v13.5.0 the log viewer, log search and log settings, the file editor with an AI assistant, log AI chats, and the Claude plugin, skills and MCP Registry entry.

Delivered after v13.5.0: the community repository and community addon index (v13.1), addon lint and the dev server (v13.12), addon web apps, server lists, background checks, notifications and MCP tools (v13.9-v14.18), and the automated MCP Registry release workflow (`mcp-registry.yml`).

Still open from v13:
- addon CLI commands beyond lint/dev-server and administrator-driven hooks beyond a manual Run.

Addon decisions already taken: server code runs in a WASM sandbox (`wazero`, pure Go, no cgo) unless the operator opts into native code; UI addons register into defined slots and themes instead of touching core DOM; addons declare capabilities, which the installer shows before installing; the community index uses trust levels (`official`, `reviewed`, `community`, `unverified`) with checksums, plus a security and hobby-project liability notice.

## Addon platform v2 (accepted 2026-10-23, one version per step)

Goal: an addon written by any user (or their AI) can show live data in a WRM window, keep its settings and survive restarts, without being able to read WRM secrets, reach arbitrary hosts, hang the app or escalate beyond what was approved. Decisions: every user may install personal addons (network access and secrets are approved by an administrator); secrets per instance entered by an administrator, with a personal override that wins; later steps added internal web apps (`app.proxy`), background checks with history (`jobs`) and notifications/MCP tools with explicit permissions.

Delivered: v13.9.0 step 1 (manifest v2, personal addons, themes for Appearance, instances, server-side store, remembered windows, bridge v2 with watchdog, CSP and integrity, permission sheets), v13.11.0 step 2 (web requests through WRM with an origin allowlist, SSRF guard, administrator approval and private-network opt-in, secrets per instance with a personal override, rate limits and a request log), v13.12.0 step 3 (addon lint with structured diagnostics, dev server, starter templates, JSON Schema and `llms.txt`), v14.16.0 internal web apps with their own origin and WRM identity/cookies, v14.17.0 server lists, connection fields/secrets and background checks, v14.18.0 addon notifications and MCP tools, and v14.23.0 addon security hardening (MCP role/step-up gates, permission atoms, notification limits, cookie isolation and path checks); see [CHANGELOG.md](CHANGELOG.md).

Later, when needed: safe mode after repeated startup crashes, signed addons and a registry with automatic updates.

## Security and enterprise identity (accepted, versions before v12.7.0)

Goal: the same WRM fits a home lab, a small company and a large organisation. Security is checked automatically on every change, the operator chooses a security level, and companies sign in with their directory (Microsoft Entra ID / AD, LDAP, other identity providers) so every action is traceable to a domain user and can be stopped at once.

v12.6.20 delivered the continuous security pipeline, v12.6.21 signed releases, SBOM, build provenance and the nightly fuzz and ZAP tests, v12.6.22 the security levels (Home / Business / Enterprise), deviations and the security posture page, v12.6.23 roles, teams, step-up re-authentication, the break-glass administrator and handover on delete, v12.6.24 directory sign-in (OIDC), v12.6.25 LDAP / Active Directory and SCIM, v12.6.26 SIEM export, security alerts, *Stop user* and lockdown (see [CHANGELOG.md](CHANGELOG.md)).

Later, when needed: passkeys/WebAuthn, SAML 2.0, Kerberos/SPNEGO, trusted proxy headers, client certificates, encryption key in an external key store with key rotation, a CSP without `'unsafe-inline'`, encrypted backups.

## Medium without Docker (delivered through v12.8.0)

Goal: Medium keeps the original deploy tool's interface, options and `deploy-config` format, but runs on WRM's own engine. No Docker runtime, no Python virtual environment, no dependency installation, and the same behaviour whether WRM runs on Linux or Windows.

Agreed design:
- **Interface:** the original tool's screens (overview, comparison, details/diff, plan and exclusions, dry run, confirmations, progress, lock, history and rollback, server/environment/project settings, YAML editor, config Git actions) stay as they are. WRM serves them and answers their requests from Go.
- **Configuration:** `deploy-config` (servers, environments, `projects/*.yaml`) stays the source of truth and is read without conversion. The editor keeps comments and layout; validation runs before every deploy.
- **Connections and keys:** destinations use the connections already saved in WRM (keys, vault/Bitwarden keys, host-key checks, jump hosts) instead of a separate SSH profile ZIP. Keys never leave WRM's store.
- **Transfer and state:** WRM's native SSH transfer, lock, backup, integrity check and rollback, writing the server-side state (`current.json`, `history.jsonl`, backups) in the format the original tool reads, so existing history stays valid.
- **Where builds run** (per project, shown in the plan before anything runs):
  - on the WRM host (for example WRM on a Linux server with the needed toolchain);
  - on a chosen Linux build server over SSH, in a temporary directory, with only the prepared source sent (no Git or SSH keys); the result is then transferred to the destinations;
  - no build (deploy the selected files as today).
  Platform and architecture of the build server are checked against the destinations.
- **Trust:** build and `post_deploy` commands still run code from the project/config; Medium stays limited to trusted operators.

Delivery plan (v12.6.0 delivered the deploy-config reader/validator, the native plan and the comparison with the original tool; v12.7.0 native deploy, dry run, lock, backup, history and rollback through WRM connections with a per-project engine switch; see [CHANGELOG.md](CHANGELOG.md)):
1. **v12.7.3 – build locations (delivered):** projects with a build step deploy natively; per project the build runs on the WRM host, on a chosen Linux build server over SSH (temporary directory, only the prepared source sent, no Git or SSH keys) or not at all, chosen and shown in the plan before anything runs, with the build server's platform and architecture checked against the destinations.
2. **v12.8.0 - switch-over (delivered):** the original tool's screens served from Go (details/diff, YAML editor, settings, config Git actions), `build_user`, line-ending handling (`eol_only`), native engine as the default on Linux and Windows; the Docker runtime is optional and can be retired. Later Medium, storage and chain work is recorded in [CHANGELOG.md](CHANGELOG.md).
