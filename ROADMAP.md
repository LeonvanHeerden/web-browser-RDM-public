# Roadmap

What WRM can do today is in the [README](README.md), and what each version brought in [CHANGELOG.md](CHANGELOG.md). This file has only what is agreed and not built yet. A finished item leaves it in the same pull request.

## Work that waits in branches

Each of these was started on an old state of `main`. Before a merge: merge `main` first (never `git checkout --ours` a whole file), add tests, run the `wrm-security-review` skill, and fix what is named here.

- **Addon studio, publishing, and addons that work on servers** (`claude/project-thread-b6ugu8`). An addon that an administrator trusts can run any command without approval, and writes files without the checks for protected paths. Its commands must pass the same guard as commands of the AI (`aiDestructive`, the stop switch, never automatic for the core class), and its writes the same path checks. The setting starts with administrators only, and is off at the Business and Enterprise level.
- **Network scanner and browser tunnels** (`claude/project-thread-v8rsej`). Both settings start with administrators only, and are off at the Business and Enterprise level. A scan from the WRM server never includes link-local and cloud metadata addresses. A browser tunnel goes through WRM's own signed-in proxy, as addon apps do, instead of a port on every address that only looks at the client's IP.
- **Chains: maintenance, acknowledging, repair actions** (`claude/project-thread-39d5jg`, draft PR #194). Tools of the AI and MCP must check the connections of a chain for each new action.

## Later, when the owner asks

- **Access:** Kubernetes and databases with an audit of every query (the native PostgreSQL and MySQL protocols, a `kubectl` proxy).
- **Sign-in:** SAML 2.0, Kerberos/SPNEGO, client certificates.
- **Interface:** a content security policy without `'unsafe-inline'`, and `index.html` split into files.
- **Addons:** CLI commands beyond lint and the development server, hooks that run by themselves and not only by hand, safe mode after repeated crashes at the start, signed addons and a registry with automatic updates.
- **Editor:** a VS Code extension that connects to WRM.

## Decisions that stay

- **Addons:** code on the server runs in a WebAssembly sandbox (`wazero`, pure Go, no cgo) unless the operator allows native code. Addons for the interface register into defined slots and themes and do not touch the page itself. An addon declares what it needs, and the installer shows it first. The community index has trust levels (`official`, `reviewed`, `community`, `unverified`) and checksums. Every user may install personal addons; an administrator approves network access and secrets.
- **Medium:** `deploy-config` (servers, environments, `projects/*.yaml`) stays the source of truth and is read without conversion. Destinations use the connections saved in WRM, and keys never leave its store. State on the servers (`current.json`, `history.jsonl`, backups) stays in the format that the original tool reads. Build and `post_deploy` commands run code of the project, so Medium stays limited to trusted operators.
- **No agent of WRM on servers.** WRM works over SSH, RDP and WinRM, with SSH certificates and access for a limited time.
