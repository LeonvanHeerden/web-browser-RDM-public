# WRM PRO — Claude plugin

Work on your servers through your own WRM PRO from Claude: logs, files, services and commands,
under WRM's permissions, approvals and audit. Claude never receives the server credentials. The
plugin needs no settings and works in the Claude app (desktop and claude.ai, Cowork) and in
Claude Code.

## Install

**Claude app:** *Customize → Plugins → Add → Add marketplace*, enter
`vedranius/web-browser-rdm-public` in lowercase, then install **WRM PRO**. If adding the
marketplace fails, *Add → Upload plugin* with `claude-plugin-wrm-pro.zip` from the
[latest WRM release](https://github.com/vedranius/web-browser-RDM-public/releases/latest)
installs the same plugin.

If the Claude app only says *Failed to add marketplace*:

- Type the repository in lowercase. The Claude app names the marketplace after the repository,
  and GitHub accepts the repository name in any case.
- Look under *Customize → Plugins* for a marketplace that is already there (an earlier attempt or
  another repository with the same name): remove it, or use *Check for updates* on it.
- The real reason is in the app's log: on Windows `%APPDATA%\Claude\logs\claude.ai-web.log`,
  on macOS `~/Library/Logs/Claude/claude.ai-web.log`; look for `MARKETPLACE_ERROR` or
  `REMOTE_SYNC_FAILED`.

**Claude Code** (2.1.275 or later):

```
/plugin install wrm-pro --marketplace vedranius/web-browser-RDM-public
```

or in a terminal `claude plugin install wrm-pro --marketplace vedranius/web-browser-RDM-public`.
Older versions: `/plugin marketplace add vedranius/web-browser-RDM-public`, then
`/plugin install wrm-pro@wrm-pro`.

## Use

Type **`/wrm-pro:wrm`** (typing `/wrm` finds it).

1. The first time, Claude asks for your WRM address, the one you open WRM with in the browser
   (for example `http://192.168.1.10:8780` or `https://wrm.example.com`).
2. WRM opens in the browser. Sign in and choose which servers, mode (read-only, ask before
   changes, automatic within limits), permissions and lifetime this app gets, then *Allow*.
3. Back in Claude, `/wrm-pro:wrm` lists your servers and everything WRM can do. Ask for what you
   need, for example "why is nginx down on demo-web".

When the access expires, or to switch to another WRM, run `/wrm-pro:wrm` or `/wrm-pro:connect`
again. An administrator turns on AI connections, with OAuth sign-in, in WRM → Settings → AI
connections.

## What is in it

- **MCP server `wrm`** (`server/wrm.mcpb`): a small Node.js bridge, packed as an
  [MCP bundle](https://github.com/modelcontextprotocol/mcpb), that runs on your computer and talks
  to your WRM's `/mcp`. The Claude app runs it with its built-in Node.js, so it reaches a WRM on
  your own network and over plain HTTP. Until it is connected it offers one tool,
  `wrm_connect`, which signs in through WRM in the browser. Every tool call runs on WRM: it
  checks the connection's mode and scopes, asks you to approve changes, redacts secrets and
  writes the audit log.
- **Skill `wrm`** (`/wrm-pro:wrm`): connect when needed, show the servers and what WRM offers,
  and how to work through it.
- **Skill `wrm-safe-operator`**: sessions, reading before changing, saying what will run before
  every change, what to do after a denial.
- **Skill `linux-incident-triage`**: a read-first checklist for a server or service that is down,
  slow, erroring, out of disk or memory.
- **Command `/wrm-pro:connect`**: sign in again or switch to another WRM.

In the Claude app the bundled server runs in Cowork; chat in the desktop app ignores local
servers of plugins, so for chat use WRM → Settings → AI connections → *Claude Desktop* (the
extension) or *All AI apps at once* (a script that also connects Claude Code, Codex, Gemini CLI,
VS Code, Cursor, Windsurf and OpenCode with the same sign-in).

## What the plugin runs and connects to

Everything the plugin does is listed here; it has no hooks and no telemetry.

- **The bridge** (`server/wrm.mcpb`) is started by the Claude app or Claude Code as a local MCP
  server with `node`. It has no dependencies. Its readable source is
  [`remote-manager/mcpb/server/index.js`](https://github.com/vedranius/web-browser-RDM-public/blob/main/remote-manager/mcpb/server/index.js);
  the bundle is built reproducibly from that file, and the repository's tests fail if the
  committed bundle differs from the source.
- **Network:** the bridge connects only to the WRM address you give it (`/mcp` and WRM's OAuth
  endpoints `/oauth/*` and `/.well-known/*`). It contacts no other host.
- **Sign-in:** `wrm_connect` opens WRM's sign-in page in your default browser (`open`,
  `xdg-open` or `rundll32 url.dll`) and listens on `127.0.0.1` on a random port only until the
  browser returns the OAuth code (PKCE). Nothing listens on other interfaces.
- **Files:** it reads and writes `~/.wrm/mcp.json` (WRM address and access token, readable only
  by you) and `~/.wrm/mcp-tools.json` (the last tool list, so Claude keeps its tools while WRM is
  unreachable). `WRM_MCP_CONFIG` moves both; an optional CA file (`ca_file`, `WRM_MCP_CA_FILE`)
  is only read.
- **Desktop notifications:** while WRM waits for your approval it shows a system notification
  (PowerShell on Windows, `osascript` on macOS, `notify-send` on Linux).
- **Not run by the plugin:** the same file has a `--setup` mode for WRM's "All AI apps at once"
  script, which registers the bridge in other AI apps (with a backup of every file it edits).
  It runs only when you start it yourself from WRM → Settings → AI connections.
- **Skills and the command** are text instructions for Claude. They tell Claude to say what it
  will run on a server and to wait for your approval; WRM enforces the same on its side.

## Privacy

This section is the privacy policy of the WRM PRO plugin.

- **What is collected:** nothing by the plugin's author. The plugin sends no data to the author,
  to Anthropic or to any third party. It has no analytics, telemetry or crash reporting.
- **What is used and stored, and where:** the bridge stores the WRM address and an access token
  in `~/.wrm/mcp.json` and WRM's tool list in `~/.wrm/mcp-tools.json` on your computer. Tool calls (for example a command, a log name, a file
  path) go to your own WRM, which runs them on your servers over SSH or WinRM and keeps its own
  audit log on your WRM server. Server passwords and keys stay in WRM and are never given to
  Claude, and the token never passes through the chat.
- **Third parties:** what Claude reads through WRM (command output, log lines, file content,
  after WRM's redaction of secrets) becomes part of your conversation and is processed by
  Anthropic like anything else in the chat, under your Claude account's terms. Nothing else
  leaves your computer and your WRM.
- **Retention:** the connection file stays until you delete it or sign in again; the token
  expires after the lifetime you chose in WRM and can be revoked at any time in WRM → Settings →
  AI connections. WRM's audit log follows your WRM's retention settings. The plugin keeps
  nothing else.
- **Who it is for:** system administrators; not intended for people under 18.
- **Contact:** open an issue at
  <https://github.com/vedranius/web-browser-RDM-public/issues>; report security problems as
  described in [SECURITY.md](https://github.com/vedranius/web-browser-RDM-public/blob/main/SECURITY.md).

## License

WRM PRO and this plugin are source-available: free for noncommercial use and for internal use in
companies and other organizations; see
[LICENSE](https://github.com/vedranius/web-browser-RDM-public/blob/main/LICENSE) and
[COMMERCIAL-LICENSE.md](https://github.com/vedranius/web-browser-RDM-public/blob/main/COMMERCIAL-LICENSE.md).

## Without the plugin

```sh
claude mcp add --transport http --scope user wrm https://wrm.example.com/mcp \
  --header "Authorization: Bearer wrm_pat_…"
```

with a token from WRM → Settings → AI connections, or from this folder:

```sh
./scripts/connect-claude.sh https://wrm.example.com/mcp wrm_pat_…
.\scripts\connect-claude.ps1 -Url https://wrm.example.com/mcp -Token wrm_pat_…
```

Claude Code opens its OAuth sign-in page only over HTTPS, so a local `http://` WRM needs the
token header there.

## Skills without the plugin

The skills are plain Agent Skills folders (`skills/<name>/SKILL.md`). Agents that read skills
from a folder can use them directly; the skills CLI installs them from this repository:

```sh
npx skills add vedranius/web-browser-RDM-public
```

## MCP Registry

`server.json` in the repository root describes the WRM MCP endpoint for the
[MCP Registry](https://registry.modelcontextprotocol.io) as `io.github.vedranius/wrm-pro`: a
remote server whose host is yours (`https://{wrm_host}/mcp`) and an `Authorization` header with
your token. Every release publishes it automatically through
`.github/workflows/mcp-registry.yml` (GitHub Actions OIDC, no stored secret).
