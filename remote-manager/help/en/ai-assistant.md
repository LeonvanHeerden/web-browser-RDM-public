---
id: ai-assistant
title: AI assistant on servers
section: AI
order: 105
summary: Ask about a server in plain language; the assistant reads through WRM's tools and asks before every change.
keywords: ai, assistant, chat, ask, server, terminal, read only, approve, approval, deny, automatic, mode, model, provider, logs, file assistant, opencode, sessions, transcript, kill switch
ui: .ai-panel, #btn-ai, .ai-head
open: ai_setup
---
Click **AI** in the title bar of an SSH terminal or file manager (or **✦ AI** in the top bar for the last used server). Choose the service, model and mode and ask: *why is nginx failing?*, *free some disk space*.

## How it works
The model never gets a shell. It can only call WRM's tools (system info, read file, list directory, logs, journal, services, packages, processes, disk, network, run command, write and edit file). The **server-side permission engine** decides about every call:
- **Read-only:** only reads.
- **Ask:** every change shows the exact command or a diff; you **Approve**, **Edit** or **Deny**.
- **Automatic within limits:** an allow list with a time and action limit you opt into (new installations keep AI connections to read-only and ask until an administrator allows automatic mode). A delete that depends on the current directory (`cd /srv/app && rm -rf dist`), commands that take the network down, and commands that read private keys, `.env` or other sensitive files (also through `find`, `grep -r` or `sh -c`) always ask, also with `*`; a recursive delete of a folder in `/srv`, `/opt`, `/home` or a system folder by its full path is refused. *Files it must not change* also covers deleting, moving and changing the rights of a file.
- **Full access** never overrides the core destructive class: wiping disks or protected data, disabling audit or SSH access, deleting backups and WRM's own recovery stay refused; repeated blocked destructive attempts turn AI off for that user and alert administrators, who can turn it on again in *Admin → AI assistant*.
What you edit is what runs, and WRM checks it by the same rules as the assistant's own version. Only a command, a PowerShell script or a file's new content can be edited; reads, transfers and addon calls are approved as shown.
A command WRM cannot read with certainty (for example `$'…'` quoting, brace expansion such as `file{a,b}`, or input redirection from a sensitive file) is never treated as read-only and always asks. The same goes for an option WRM does not know for that command, and for a recursive search (`grep -r`) of a folder that may hold keys or passwords; `/var/log` or `--include='*.log'` is fine. Lookups such as `dig` and `ping` ask when they name a DNS server outside your network or an unusually long name, because a name can carry data out. Commands that run without a question run in `/bin/sh`; an approved command runs in the login shell of the account, exactly as shown. On a server without `/bin/sh` (Windows over SSH, some network devices) every command asks.
Destructive commands are refused unless an administrator allows them, and secrets in output are masked. Destructive commands and addon changes are always approved in WRM itself, with step-up when the administrator requires it.

## Plan mode
Tick **Plan first** in the assistant setup (on by default) to make the assistant propose a plan before it uses any tool: a summary and numbered steps with a target and expected effect, each marked `read`, `change`, `destructive` or `opaque`. The plan card waits in the chat until you **Approve plan**, **Deny** or **Edit plan** the summary and steps. After approval the assistant works step by step through the normal tools; every change still follows the session's mode and may need approval, and destructive rules and step-up stay in force. A denied or expired plan runs nothing. Plan mode is available in the assistant panel (not for AI apps over MCP or OpenCode agents).

## Other assistants
- **Log assistant** in the log viewer (only reads), **file assistant** in the editor (proposes diffs), **Chains** (drafts a chain), **Help AI** (explains WRM).
- **OpenCode agents** can work on a server in a sandbox, with every action as a WRM approval.

## AI activity rail
The **📡 AI activity** panel (Panels menu or the right-panel tabs) keeps every AI session in view:
- **Now** — running sessions with server, mode chip, provider/model, elapsed time, tokens/cost, Stop and End; connected AI apps.
- **Needs you** — every waiting approval across all sessions, newest first, as a risk card: `read`, `change`, `destructive` or opaque; the exact command or diff in a scrolling monospace area, the model's reason, why WRM asks and expiry. Approve once, Deny, Edit where the engine allows it, Copy command and Transcript. Kept-for-later requests stay until they expire.
- **History** — recent sessions; pick one to see its last tool calls, decisions and results, and open the transcript.

The **📡** top-bar button shows how many approvals wait and opens the approval inbox for all sessions (bulk Deny is allowed; bulk approve is not). Risk classes are display-only; the permission engine still decides. The rail is a normal panel: dock, stack, float, hide or lock it like any other.

## Sessions and control
**🧠 AI sessions** (Panels menu) lists your sessions: search, open the transcript, continue, save, export. *End all* stops them. Administrators see every session, usage and cost in *Admin → AI assistant* and have a **kill switch**.
