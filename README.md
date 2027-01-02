<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/svg/wrm-lockup-on-dark.svg">
    <img src="docs/brand/svg/wrm-lockup-on-light.svg" alt="WRM PRO — Web Remote Manager" width="420">
  </picture>
</p>

# Web Remote Manager PRO (WRM)

**A remote server manager that runs in any web browser, with an AI assistant and guided setup for AI agents.** Add your own AI provider or a local model: WRM offers model suggestions, an Ollama setup wizard and connection presets for MCP agents to help you start practical work on your servers quickly.

**Optional automatic Ollama installation:** from WRM, an administrator can install the Ollama server on the **WRM host**, start it as a background service and download the chosen model. Enable `ai_ollama_manage` in Admin → AI, then confirm each action in the provider wizard. Choose the suggested local model or another supported model; installation and setup actions are recorded and audited. Connect **Codex CLI, Claude Code, Gemini CLI, OpenCode, Cursor / VS Code, Claude or ChatGPT** through the MCP wizard, which supplies the connection commands or configuration and lets you choose the servers and permissions.

Manage **SSH terminals, SFTP / FTP / FTPS files and RDP / VNC desktops**, Git service comparison and deployment, jump hosts, proxies, tunnels, BMC and serial consoles, keys and credentials, inventory imports, server-to-server transfers, notifications and collaboration with voice. AI tools can inspect logs and services, diagnose problems, run permitted commands and propose file changes with read-only, approval or limited automatic modes. WRM also provides sharing roles, 2FA, audit logs and session recordings. Run WRM as one self-hosted binary, a Docker container or a Linux AppImage.

**Current version: v14.65.0** · [Download](https://github.com/vedranius/web-browser-RDM-public/releases/latest) · [Release notes](RELEASE_NOTES.md) · [Changelog](CHANGELOG.md) · [Wiki](https://github.com/vedranius/web-browser-RDM-public/wiki) · [Security](SECURITY.md) · [Architecture](ARCHITECTURE.md) · [For organisations](docs/WRM-FOR-ORGANISATIONS.md)

## What's new in v14.65.0

**Sudo, without typing it every time.** Some work on a server needs root: changing file permissions, restarting services, installing software. An administrator can give an account the *sudo access* permission. On connections it owns, a **Sudo** box then stores a password (the connection's login password, a specific one encrypted on the server, or none) and chooses which facilities may use it — AI commands, the terminal (which shows a hint when a command needs root), security checks, software installations, system changes and monitoring checks. WRM never types the stored password into a terminal, so a program on the server cannot trick it into sending it. Passwords never reach the browser, every use is audited, and an export carries one only when it carries secrets.

## What's new in v14.63.4

- **Share dialog:** folders and connections are one tree, sorted by name. Open the folder you need and choose all of it, a subfolder or single connections (#209).

## What's new in v14.63.3

**Tried on real servers.** WRM was run against OpenLDAP, Active Directory, S3, Vault, syslog, RDP, VNC and others, and this is now repeated every week. What that showed is fixed: saving at the same moment, or during a flood of audit entries, no longer ends with "database is locked", a directory that is down is not a wrong password, `@` and `€` arrive in remote desktops, and large Git updates work. Dialogs keep what you typed, imports are complete or not stored at all, self-signed certificates renew themselves, and assistants ask before a lookup that could carry data out. It also closes a gap in the AI guard: `find -- …` could change a server in read-only mode. With LDAP, read [Upgrading](docs/UPGRADING.md) first.

## What's new in v14.63.1

**The second part of the review.** When you edit a command before you approve it, the edited one runs, checked by the same rules. Installing the service again keeps its settings, key and database. A failed FTP upload leaves the existing file alone, a planned restart waits for its Git update, and linking an account to LDAP cannot lock out an administrator. More secrets are hidden from assistants, and a small Excel file can no longer fill the memory. Details: [changelog](CHANGELOG.md).

## What's new in v14.63.0

**Passkeys.** Sign in with your fingerprint, your face or a security key: Windows Hello, Touch ID, Face ID, Android, a phone next to the computer or a password manager. A passkey can replace the password, be the second step after it, unlock the screen lock and confirm sensitive actions. Fingerprint, face and PIN never leave your device, a PIN alone never signs in, and a fake page cannot use your passkey. Administrators choose what passkeys may do. Needs HTTPS on a host name.

## 📜 License: free for personal use and as a work tool in companies

WRM is **source-available**. You may use it under the **[PolyForm Noncommercial License 1.0.0](LICENSE)** or the **[PolyForm Internal Use License 1.0.0](LICENSE)**, whichever fits.

| | |
|---|---|
| ✅ **Free for personal & noncommercial use** | Personal use, home labs, learning, hobby projects, non-profits, schools and universities, public research, government. You may **use, fork, modify and share** it, including modified versions. Keep the [LICENSE](LICENSE) and its `Required Notice:` lines. |
| ✅ **Free for companies as a work tool** | Companies of any size may run WRM on their own servers and use it for their work, **including paid work for their customers** (e.g. managing customers' servers), and may modify it for internal use. |
| 💼 **Needs a commercial license** | Offering WRM to others as a hosted service / SaaS, **charging anyone for access to or use of WRM**, reselling, renting or white-labelling it, bundling it in a product or appliance, or using its code in a product you offer to others. Contact the owner first. See **[COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md)**. |
| 🤝 **Contributions welcome** | Ideas, bug reports, translations and pull requests. See **[CONTRIBUTING.md](CONTRIBUTING.md)**. |

Copyright © 2026 vedranius. Third-party libraries keep their own licenses.

**No warranty.** WRM is provided as is, without any warranty, and its author is not liable for any damage arising from its use or from a flaw in it, as far as the law allows (see the *No Liability* section of the [LICENSE](LICENSE)). Each organisation is responsible for its own installation, configuration, audits and the security layers around WRM. See [WRM Pro for organisations](docs/WRM-FOR-ORGANISATIONS.md#responsibility-no-warranty-shared-security).

## ☕ Support the project

WRM is built in my spare time. If it saves you time, you can buy me a coffee:

[![Support me on Ko-fi](https://ko-fi.com/img/githubbutton_sm.svg)](https://ko-fi.com/vedranius)

**https://ko-fi.com/vedranius**. Thank you! ❤️

---

## Table of contents

1. [What WRM is](#what-wrm-is) · [How WRM compares](#how-wrm-compares)
2. [Quick start](#quick-start)
3. [Upgrading](docs/UPGRADING.md) (notes for every version)
4. [How it works](#how-it-works)
5. [Features in detail](#features-in-detail)
   - [Accounts, sign-in & two-factor authentication](#accounts-sign-in--two-factor-authentication)
   - [Connections & folders](#connections--folders)
   - [Quick connect & connection notes](#quick-connect--connection-notes)
   - [SSH keys & credentials vault](#ssh-keys--credentials-vault)
   - [SSH user certificates and opkssh](#ssh-user-certificates-and-opkssh)
   - [SSH certificate authority (WRM CA)](#ssh-certificate-authority-wrm-ca)
   - [Jump hosts (bastions)](#jump-hosts-bastions)
   - [Proxies (SOCKS / HTTP)](#proxies-socks--http)
   - [SSH tunnels (port forwarding)](#ssh-tunnels-port-forwarding)
   - [Web interfaces (HTTP / HTTPS connections)](#web-interfaces-http--https-connections)
   - [Tags & inventory import (CSV, Excel, NetBox)](#tags--inventory-import-csv-excel-netbox)
   - [Import from other tools](#import-from-other-tools)
   - [Windows, tabs & snapping](#windows-tabs--snapping)
   - [Panel layout: dock, stack, float and lock](#panel-layout-dock-stack-float-and-lock)
   - [Appearance, themes and accessibility](#appearance-themes-and-accessibility)
   - [Screen lock](#screen-lock)
   - [Workboard: the shared canvas and addons](#workboard-the-shared-canvas-and-addons)
   - [Addons](#addons)
   - [SSH terminal](#ssh-terminal)
   - [Remote desktop: RDP, VNC, Telnet](#remote-desktop-rdp-vnc-telnet)
   - [Out-of-band management, consoles & serial ports](#out-of-band-management-consoles--serial-ports)
   - [Snippets & run on connect](#snippets--run-on-connect)
   - [Folder bookmarks](#folder-bookmarks)
   - [Broadcast input](#broadcast-input)
   - [Live up/down status](#live-updown-status)
   - [Logs: viewer, search and log settings](#logs-viewer-search-and-log-settings)
   - [Notifications (e-mail, chat, push, webhook)](#notifications-e-mail-chat-push-webhook)
   - [Git workspace: service functionality and configuration](#git-workspace-service-functionality-and-configuration)
   - [Git workspace: compare services](#git-workspace-compare-services)
   - [Git workspace: update, upgrade, rollback & restarts](#git-workspace-update-upgrade-rollback--restarts)
   - [Git workspace: tab explanations](#git-workspace-tab-explanations)
   - [Git workspace: Simple mode](#git-workspace-simple-mode)
   - [Git workspace: environments, deploy plans & safe deploys](#git-workspace-environments-deploy-plans--safe-deploys)
   - [Git workspace: activity, deploy history & what is where](#git-workspace-activity-deploy-history--what-is-where)
   - [Git workspace: new servers (install & transfer)](#git-workspace-new-servers-install--transfer)
   - [Git workspace: .gitignore helper](#git-workspace-gitignore-helper)
   - [Git workspace: CI integration (optional)](#git-workspace-ci-integration-optional)
   - [Git workspace: every file and partial checks](#git-workspace-every-file-and-partial-checks)
   - [Help and the help AI](#help-and-the-help-ai)
   - [AI assistant](#ai-assistant)
   - [AI desktop apps (MCP)](#ai-desktop-apps-mcp)
   - [Network tools](#network-tools)
   - [File manager (SFTP / FTP / FTPS)](#file-manager-sftp--ftp--ftps)
   - [Search in files](#search-in-files)
   - [Text editor](#text-editor)
   - [Server-to-server transfer](#server-to-server-transfer)
   - [Storages (S3)](#storages-s3)
   - [Chains: live service-chain monitoring](#chains-live-service-chain-monitoring)
   - [Workspace sessions](#workspace-sessions)
   - [Clipboard panel](#clipboard-panel)
   - [Sharing: members, roles & links](#sharing-members-roles--links)
   - [Real-time collaboration](#real-time-collaboration)
   - [Voice calls](#voice-calls)
   - [Settings](#settings)
   - [Audit log, session recording & file transfers](#audit-log-session-recording--file-transfers)
   - [File edit history](#file-edit-history)
   - [Admin panel](#admin-panel)
   - [Security levels and posture](#security-levels-and-posture)
   - [Protected backups](#protected-backups)
   - [Copies WRM makes by itself](#copies-wrm-makes-by-itself)
   - [Encryption key and key store](#encryption-key-and-key-store)
   - [After an incident](#after-an-incident)
   - [Roles, teams, step-up and break-glass](#roles-teams-step-up-and-break-glass)
   - [Directory sign-in (OIDC)](#directory-sign-in-oidc)
   - [LDAP / Active Directory and SCIM](#ldap--active-directory-and-scim)
   - [SIEM export, alerts and lockdown](#siem-export-alerts-and-lockdown)
   - [Updates & self-update](#updates--self-update)
   - [GitLab mirror](#gitlab-mirror)
   - [Mobile, responsive UI & installable app](#mobile-responsive-ui--installable-app)
6. [Keyboard shortcuts](#keyboard-shortcuts)
7. [Configuration](#configuration)
8. [Docker, service, reverse proxy & firewall](#docker-service-reverse-proxy--firewall)
9. [Security model](#security-model)
10. [Limitations](#limitations)
11. [API reference](#api-reference)
12. [Building from source & releases](#building-from-source--releases)
13. [Troubleshooting](#troubleshooting)
14. [Contributing](#contributing)

---

## What WRM is

WRM is a **single executable** with a built-in web server and a built-in web app. You start it on any machine: your PC, a Raspberry Pi, a VPS or a company server. Then you open it in a browser and manage your remote servers from there:

- **SSH terminals** in the browser (xterm.js, 256 colors, full-screen apps like `nano`, `vim`, `htop`, `mc`), with **snippets** (saved commands with variables, one click or Ctrl+Shift+Space), **run on connect** (`sudo -i`, `cd /srv/app`…) and **broadcast input** (type into many terminals at once, with a safety check for dangerous commands).
- **Command palette:** `Ctrl/Cmd+K` (or the search icon in the top bar) searches open windows (with mode, connection state and focus marker), layout panels (activates or shows them), connections, common actions, help articles and recent items from the keyboard; it reuses the normal actions and permissions.
- **`wrm doctor` and Admin panel → Diagnostics:** read-only installation checks for the database, encryption key, data directory, web server, HTTPS and guacd, with a concrete fix for each problem (`-doctor-json` for scripts; the Admin panel tab runs the same checks in the server). `/healthz` reports `ready` and `checks` for database, encryption key and data directory as well.
- **Pinned and recent connections:** star a connection (or right-click → **Pin to top**) to keep it in the **Pinned** section of the sidebar; **Recent** lists the last connections you opened. Both follow the active filters and stay per user in this browser only (no secrets, nothing sent to the server).
- **Bitwarden runtime consent and clearer progress (v14.40.0):** opening the Bitwarden tab no longer starts an installation by itself; an administrator clicks **Prepare runtime** after a short explanation, then sees the current step, start/elapsed time, download MB and an always-visible log until ready or an error with **Try again**; sign-in errors are shown inline and the authenticator code field is clearly visible.
- **Seamless Bitwarden runtime (v14.39.0):** native builds prepare the official Bitwarden CLI automatically once (pinned Node.js + `@bitwarden/cli`, checksum verified, install scripts disabled, private runtime in `<DB>.bitwarden/runtime`); no terminal or manual installation, Docker already includes it, and `WRM_BITWARDEN_CLI`/system `bw` still take precedence.
- **Addon health, trust and permissions (v14.38.0):** **Settings → Addons** shows administrators an **Addon health and trust** summary (counts and addons needing attention), per addon an install-source badge (Local program offer, Community library, Uploaded archive), health pill, plain-language capability tooltips, a **Permissions** list in words and background-check health (passing jobs, last run, last error); read-only, existing permissions and approvals unchanged.
- **Git deployment confidence (v14.37.0):** the Git workspace Simple mode opens with a **Deployment confidence** card (chips by state, last check time and a *What runs where* matrix of service, environment, status, deployed and target versions, lock and drift, with **Show** to jump to the card) and each deploy review shows a live **Risk summary** of added/changed/removed files, exclusions, warnings, typed confirmation and options; existing checks and confirmations stay in force.
- **Simple and Advanced interface mode (v14.36.0):** Advanced is the default until a user chooses (since v14.40.1); Simple keeps daily work (terminals, files, deploys, logs, monitoring, Home, Activity) while hiding advanced Settings/Admin tabs, raw audit filters and the Git workspace mode switcher; Advanced shows everything. Switch in **Settings → General → Interface mode**, the account menu or the command palette; the per-user choice follows you on the server and is cached in this browser, and administrators can lock Simple with `ui_mode_lock` (not a security boundary).
- **Home dashboard and setup checklist (v14.33.0):** the **Home** panel (first tab in the right panel, also in the command palette) shows saved servers with up/down counts, pending approvals, running work, security posture for administrators, pinned connections and quick actions; administrators get a six-step setup checklist with direct links to the right screen or help article. Checklist ticks and hide/show stay per user in this browser only.
- **Activity Center (v14.32.0):** the **🗂 Activity** panel (and the top-bar 🗂 button with badge, or the command palette) collects background work: **Running now** (AI sessions, connected AI apps, running Git check, file transfer), **Needs attention** (waiting approvals, failed AI sessions, Git checks with errors) and **History** (recent AI sessions, Git checks and transfers with kind filter). **Open** jumps to the normal session, transcript, approval inbox, Git workspace or AI live view; nothing is started, cancelled or retried by the Activity Center itself, and transfer/Git history is per user in this browser only.
- **Live up/down status** of every saved connection in the sidebar, with latency, server banner and a notification when a server goes down.
- **Quick connect** — type `root@10.0.0.5:22` (or `rdp://…`, `vnc://…`) and connect without saving; **notes & runbooks** per connection (procedures, contacts, links); **network tools** — port check, ping, traceroute, DNS and HTTP/TLS check from the WRM server or **from any of your servers** ("can app-01 reach the database on 5432?").
- **Out-of-band management** — power on/off/restart, health and inventory through the server's **BMC** (iDRAC, iLO, XClarity, Supermicro, OpenBMC via **Redfish**, or **IPMI**), and its **serial console** (BMC SSH or IPMI Serial-over-LAN) in a terminal window; **serial ports** of the WRM machine for switch and router consoles; and **serial / USB devices on your own computer** (Arduino, ESP32, STM32, Pico, USB-serial adapters) from the browser through Web Serial.
- **Remote desktops** — **RDP** (Windows), **VNC** and **Telnet** in a browser window, also behind jump hosts, with clipboard, Ctrl+Alt+Del, recording and replay (through guacd, the Apache Guacamole proxy).
- **File manager** for **SFTP** (over SSH), **FTP** and **FTPS**: browse, upload, download, rename, delete, edit, search.
- **SSH keys & credentials vault**: generate SSH keys, put them on many servers at once (like `ssh-copy-id`), see **who has access** to a server; one shared login such as `root@dc1` for many connections, shared with colleagues without revealing it, with **password rotation** on all its servers.
- **Jump hosts** (like `ssh -J`): reach servers behind a bastion, also in chains — for terminals, files, transfers and tunnels. **Proxies** (SOCKS5/4, HTTP CONNECT) as a connection setting, like in PuTTY, also combined with jump hosts; **folder defaults** for the jump host and proxy of everything in a folder.
- **Bookmarks** for deep directories (like WinSCP): per server, per folder or tag, or global, with variables such as `{name}` — one click opens the directory in the file manager or `cd`s there in the terminal.
- **Notifications** when a server goes down or comes back, a password is due for rotation or a new service version is out: in WRM, in the browser, by e-mail, Telegram, Slack / Mattermost, Microsoft Teams, Discord, ntfy, Gotify, Pushover or a signed webhook.
- **SSH tunnels** (like `ssh -L / -R / -D`, PuTTY, mRemoteNG): reach the web interface of a switch, an iDRAC/iLO or a database behind a server; a SOCKS proxy into a whole management network. **Web interface connections** open such pages with one double-click.
- **Import** your server inventory from **CSV / Excel** files and **NetBox** (with tags for environment, site and rack, and sync), and your connections from **mRemoteNG** (with passwords, folders and SSH tunnels), **PuTTY** (with proxies), **OpenSSH** `~/.ssh/config`, **Remote Desktop Manager**, **RDCMan**, **MobaXterm**, **WinSCP**, **Remmina** and `.rdp` files, with a preview first. **Tags** filter the sidebar and mark production servers.
- **Git workspace**: which version of which service runs where — compare installations on your servers **file by file** with **GitLab / GitHub** or an **offline bundle**, see what is *old*, *missing* or *changed by hand*, with diffs and notifications — and **update, upgrade or roll back** them over SSH (backups, atomic writes, checks, automatic rollback, opt-in restarts, maintenance windows), deploy to **environments** of ordered servers with a reviewed one-shot plan, a dry run, a server-side lock, history and rollback per deploy, or **install them on a new server** and **transfer** them between servers with their per-host configuration; a **.gitignore helper**, and optional **CI integration** (GitLab / GitHub / Jenkins webhooks, bundles from CI artifacts, deploy through a pipeline).
- **AI desktop apps (MCP):** connect Claude (desktop or claude.ai), ChatGPT or any other MCP client to WRM — with OAuth or a personal access token, or through the small stdio bridge in the WRM binary. The app gets time-limited access to the servers, mode and scopes you choose; every call goes through the same permission engine, changes wait for your approval (in WRM or in the app), an **AI connected** indicator shows the session and revokes it with one click.
- **AI assistant** next to the terminal and the file manager: ask about a server and the assistant reads logs, services, packages and files through WRM's own tools. **Read-only**, **ask before every change** (the exact command or a diff, approved, edited or denied by you) or **automatic within limits** (an allow list, a time and an action limit you opt into). Destructive commands are always refused; administrators decide which modes, providers and models are allowed per connection, folder or tag, and every request, tool call and approval is audited and recorded. Works with the Anthropic API, OpenAI, Azure OpenAI, AWS Bedrock, Google Vertex AI and OpenAI-compatible local models, with the organisation's key or your own.
- **Server-to-server copy** between two SSH servers, without downloading to your computer first.
- **Workspaces**: many terminal and file windows side by side, tabs, snapping, saved sessions. **Installable as an app** (PWA) on desktops, tablets and phones.
- **Sharing with roles**: give colleagues or guests access to some connections — as *Observer*, *Viewer*, *Operator* or *Moderator* — without ever revealing the passwords.
- **Live collaboration**: chat with history, file exchange, **voice calls** (like Discord/Jitsi), terminal sharing with snapshots, remote keyboard control on request, raised hands and moderation.
- **Enterprise security**: two-factor authentication, closed registration, admin-managed accounts, password & session policies, account lockout, audit log (with CSV export and SIEM-friendly log lines), SSH host-key verification, encrypted secrets, CSRF protection and strict security headers.

Everything is stored in one local **SQLite** file ([PostgreSQL](#postgresql) is optional). There is no external database to run, no Docker requirement, no CDN and no cloud account: the binary also serves all scripts and fonts, so WRM works in closed networks.

**Supported platforms (prebuilt binaries):** Linux (x86-64, arm64, ARMv7/Raspberry Pi, ARMv6, 32-bit), Windows (x86-64, arm64), macOS (Intel, Apple Silicon, Universal), Android arm64 (Termux), FreeBSD (x86-64, arm64), OpenBSD (x86-64).

---

## How WRM compares

A short, fair comparison with tools sysadmins often use for the same job. It is based on the vendors' public pages as of November 2026; products change, so check the vendor before you decide, and [open an issue](https://github.com/vedranius/web-browser-RDM-public/issues) if a cell is wrong.

| | **WRM PRO** | Devolutions RDM | mRemoteNG | MobaXterm | Royal TS / TSX | Termius |
|---|---|---|---|---|---|---|
| **Licence / price** | free for personal use and internal company use (source available) | commercial, free edition | free, open source (GPL) | free Home edition, paid Professional | commercial, free with a connection limit | free tier, paid plans |
| **Runs on** | a server or PC you choose; used from any browser (Windows, macOS, Linux, tablet, phone) | Windows, macOS, Linux, iOS, Android apps | Windows | Windows | Windows (TS), macOS (TSX), iOS, Android | Windows, macOS, Linux, iOS, Android |
| **Nothing to install on the client** | ✅ browser only | ❌ app | ❌ app | ❌ app (portable exe) | ❌ app | ❌ app |
| **Self-hosted team server** | ✅ one executable with SQLite, PostgreSQL optional | ✅ with Devolutions Server (separate product) | ⚠️ shared SQL Server database | ❌ | ⚠️ shared documents, Royal Server (separate product) | ❌ vendor cloud sync |
| **SSH terminal** | ✅ | ✅ | ✅ (PuTTY) | ✅ | ✅ | ✅ |
| **RDP and VNC** | ✅ in the browser | ✅ | ✅ | ✅ | ✅ | ❌ |
| **SFTP file manager** | ✅ also FTP/FTPS, server-to-server copy | ✅ | ⚠️ basic transfer dialog | ✅ | ✅ | ✅ |
| **SSH tunnels and jump hosts** | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| **Share connections without revealing passwords** | ✅ roles Observer → Moderator, guest links | ✅ with a team data source | ❌ | ❌ | ⚠️ through shared documents | ✅ team vault (paid) |
| **Works offline in a closed network** | ✅ no CDN, no cloud account | ✅ | ✅ | ✅ | ✅ | ⚠️ needs an account for sync |

**Where WRM is different:** it is one self-hosted program that the whole team opens in a browser, with live up/down status of every server, out-of-band management (Redfish / IPMI power and serial console), a Git workspace that compares and updates deployed services, chains that monitor whole service paths, live collaboration (chat, voice, shared terminals) and an AI assistant and MCP server whose every change waits for your approval. **Where others are stronger:** native desktop apps with deep Windows integration (RDM, Royal TS), the X11 server and local Unix tools of MobaXterm, and polished mobile apps (Termius, RDM).

## Quick start

1. Download the binary for your system from **[Releases](https://github.com/vedranius/web-browser-RDM-public/releases/latest)** and optionally verify it: put `SHA256SUMS.txt` and `SHA256SUMS.txt.sig` next to it and run `wrm-pro-… -release-verify SHA256SUMS.txt` (signature and SHA-256), or compare the SHA-256 yourself. `gh attestation verify <file> --repo vedranius/web-browser-RDM-public` shows which workflow and commit built it.
2. Run it:

   **Linux / macOS / FreeBSD / OpenBSD**
   ```bash
   chmod +x wrm-pro-v14.65.0-linux-amd64
   ./wrm-pro-v14.65.0-linux-amd64
   ```
   On macOS, if Gatekeeper blocks the file: `xattr -d com.apple.quarantine wrm-pro-*-darwin-*`.

   **Windows** (PowerShell), or just double-click the `.exe`:
   ```powershell
   .\wrm-pro-v14.65.0-windows-amd64.exe
   ```

   **Linux AppImage (x86_64 / ARM64)**
   ```bash
   chmod +x wrm-pro-v14.65.0-linux-amd64.AppImage
   ./wrm-pro-v14.65.0-linux-amd64.AppImage
   # On ARM64 use wrm-pro-v14.65.0-linux-arm64.AppImage instead.
   ```
   Open **http://localhost:8080**. The AppImage runs in a terminal and binds to localhost by default; use `PORT` or `LISTEN_ADDR` to change that. Stop it with Ctrl+C. If FUSE is unavailable, run with `--appimage-extract-and-run`.

   Data is stored in `${XDG_DATA_HOME:-$HOME/.local/share}/wrm-pro/`, or at your explicit `DB_PATH`. Replace the AppImage to upgrade; the data and encryption key stay in place. For a boot service use the standalone Linux binary with `-install-service`.

   **Android (Termux)**
   ```bash
   pkg install wget
   wget https://github.com/vedranius/web-browser-RDM-public/releases/download/v14.65.0/wrm-pro-v14.65.0-android-arm64
   chmod +x wrm-pro-v14.65.0-android-arm64 && ./wrm-pro-v14.65.0-android-arm64
   ```

   **Docker**
   ```bash
   git clone https://github.com/vedranius/web-browser-RDM-public.git && cd web-browser-RDM-public
   docker compose up -d          # https://<host>:8080 (self-signed certificate)
   ```
   See [Docker](#docker) for details.
3. Open **http://localhost:8080** (or `http://<server-ip>:8080`; on a non-loopback address the first-run screen offers self-signed HTTPS). For voice calls from other computers use HTTPS — the quickest way is `HTTPS_SELF_SIGNED=1` (see [Configuration](#configuration)).
4. **Create the administrator account** (the first account). The wizard also asks whether WRM runs on **your computer** (personal: main interface on localhost, optional HTTPS share listener) or on a **server** (choose how it is reached: from any address, only from an address allowlist, or only through an access proxy; Business and Enterprise require allowlist or proxy). After that, self-registration is **closed**: the administrator creates accounts in *Admin panel → Users* (or opens registration in *Security policies*).
5. Click **+ Connection**, enter host, user and password or key, then double-click the connection to open it.

On the first start WRM creates, next to the database:

| File | What it is |
|---|---|
| `remote_manager.db` | SQLite database (users, connections, shares, audit log). Mode `0600`. |
| `remote_manager.db.key` | Random 256-bit key that encrypts stored passwords, private keys and 2FA secrets for an interactive run or a user service. Mode `0600`. **Back it up separately** — without it stored secrets cannot be decrypted. Or set your own key with `ENCRYPTION_KEY` / `ENCRYPTION_KEY_FILE`. |
| `keys/wrm.key` | Key generated by a system service in its private data directory (Windows `%ProgramData%\WRM`, Linux `-data-dir`, default `/var/lib/wrm`, macOS `/Library/Application Support/WRM`). Mode `0600` or a protected Windows DACL. **Back it up separately.** |
| `remote_manager.db.lock` | Made at every start: the running server keeps it locked, so that no second WRM starts on the same database. It holds nothing but a process number and may stay. |
| `recordings/` | Terminal session recordings (`YYYY/MM/<id>.cast.gz`, mode `0600`), created when the first session is recorded. Location: `WRM_RECORDINGS_DIR`; with an S3 [file storage](#file-storage) they only wait here for the upload. |

A **system service** stores these files, its environment file and log in a private data directory (`%ProgramData%\WRM` on Windows, `/var/lib/wrm` on Linux/BSD, `/Library/Application Support/WRM` on macOS; `-data-dir DIR` overrides it). On Windows the directory and files get a protected DACL for SYSTEM and Administrators only; on Unix they are `0700`/`0600` and owned by the service user.

Locked out? `./wrm-pro-… -reset-password admin` prints a new temporary password (add `-reset-2fa` to also turn off two-factor authentication). Depending on the security level it works only while WRM is stopped or needs a confirmation, see [Password reset on the server](#password-reset-on-the-server).

### E-mail

WRM writes from one mail account (*Admin panel → E-mail*), to confirm users' addresses and to send security notices.

| Preset | Server | What it needs |
|---|---|---|
| Gmail | `smtp.gmail.com:587`, STARTTLS | 2-Step Verification on the Google account and an **app password**; the user name and the sender are the Gmail address (or an alias set up in Gmail) |
| Outlook.com | `smtp-mail.outlook.com:587`, STARTTLS | two-step verification on the Microsoft account and an **app password** |
| Microsoft 365 | `smtp.office365.com:587`, STARTTLS | the tenant must allow authenticated SMTP (SMTP AUTH) for the mailbox; many keep it off, then use the organisation's relay |
| Other SMTP server | as your mail administrator gives it | STARTTLS (587), TLS (465) or none (only a relay on the same machine); without a user name WRM sends without signing in |

- It works the same for WRM on your own computer and on a server, as long as that machine reaches the mail server.
- **WRM's address for links** (e.g. `https://wrm.example.com`) goes into the links in mail; WRM never takes it from the request.
- The password is encrypted at rest and never sent to the browser. Changing the server or the user asks for the password again, a password is sent only over STARTTLS/TLS (or to a relay on the same machine), and the sender name cannot contain line breaks.
- *Send a test message* sends at once with the saved settings, to your own confirmed address or else to the sender address (never to an address typed in, so the button cannot mail anyone else), and explains a failed Gmail/Microsoft login. *Recent messages* lists what was sent, is waiting or failed (with the error).
- Mail goes through a queue (`mail_outbox`) that the running server delivers with retries (1 min, 5 min, 30 min, 2 h, 6 h; given up after six tries); messages are kept 30 days.
- **Users' addresses:** *Settings → Security → E-mail address* sends a link valid for 24 hours that works once; the address is used once it is opened. Changing or removing it needs a fresh password/2FA confirmation, and a confirmed previous address is told about the new one. Administrators set an address in *Admin panel → Users → ⋯ → Set e-mail address* (also confirmed by the user) and see it in the user list. Policy `user_email_self` (on) lets users set their own.
- **Security notices** (policy `mail_security_notices`, on) go to a confirmed address: password changed, reset by an administrator or with `wrm -reset-password` (sent at once even while WRM is stopped), two-factor authentication turned on or off (also by an administrator), new e-mail address. Each message is in English and Croatian.
- Audited: `admin.mail_settings_changed`, `admin.mail_test`, `user.email_change_requested`, `user.email_verified`, `user.email_removed`, `admin.user_email_set`, `admin.user_email_removed`.

#### Forgot password, invitations and registration

These use the same mail account and need WRM's address for links in *Admin panel → E-mail*.

- **Forgot password?** on the sign-in page asks for a user name or a confirmed e-mail address and mails a link to `/?reset=…` that is valid for one hour and works once. The answer is the same whether or not an account matched, so the form does not reveal accounts. A user gets at most one link every two minutes, and one address may ask five times in 15 minutes.
  - On the link the user chooses a new password (the password rules apply). An account with two-factor authentication must also enter a code or a recovery code, so a mailbox alone is not enough. Every other sign-in of the account ends, the user then signs in normally (2FA included), and a security notice confirms the change.
  - Never offered to: accounts without a confirmed address, disabled accounts, directory (LDAP/AD) and single sign-on accounts, local accounts while local sign-in is limited to break-glass administrators, and anyone but break-glass administrators during a lockdown.
  - Policy **`password_reset_mail`** (*Admin panel → Policies → E-mail*): `all` (default), `users` (not administrators, required at the Enterprise level, so taking over an administrator's mailbox is not enough) or `off`.
- **Invitations.** *Admin panel → Users → New user* takes an e-mail address. With *Send an invitation*, WRM mails a link to `/?activate=…` valid for three days: the user chooses the password there, and opening it confirms the address. No password is shown to the administrator. Without an invitation, the address is confirmed by the usual link and the password is given as before.
- **Self-registration** (when registration is open): with mail set up and the policy **`registration_verify_email`** on (default), the form asks for an e-mail address and the account starts once the link sent to it (valid 24 hours) is opened. Until then signing in says to confirm the address first. Accounts never confirmed are removed after a week; an administrator can also enable one in the user list (marked *registered, e-mail not confirmed yet*).
- Audited: `auth.reset_link_requested`, `auth.reset_link_refused` (with the reason), `auth.reset_link_used`, `admin.user_invited`, `auth.register` (with `pending_confirmation`), `auth.account_activated`.

### Password reset on the server

Whoever can run WRM's executable against its database on the server can reset any password, including an administrator's. That cannot be prevented completely (the same person can read the database and its key), so WRM makes it loud and, at stricter levels, slow. The setting **`cli_password_reset`** (*Admin panel → Policies → Accounts → Password reset on the server*) decides:

| Value | Level | What `wrm -reset-password USER` does |
|---|---|---|
| `alert` (default) | Home | Resets at once and prints a temporary password the user must change. Every administrator gets a security alert. |
| `stopped` | Business | As `alert`, but refused while a WRM server uses the database (it writes a heartbeat every 20 s). Stop the service, run the command, start WRM. A refused attempt is reported too. |
| `confirm` | Enterprise | Files a request and reports it. The reset takes effect when the command is run again and another administrator approved it in *Admin panel → Security* (with a fresh password/2FA confirmation; nobody approves a reset of their own account), or at once with the user's own current 2FA or recovery code (`-reset-code 123456`), or after one hour unless an administrator rejected it. A request without `-reset-2fa` cannot be used to turn off 2FA. |

- Every reset, refused attempt, request and wrong 2FA code is a `security.alert` (rule `alert_cli_reset`, on by default) with the server's host name: it reaches every administrator's inbox and notification channels, the audit log and the SIEM. The reset itself is audited as `admin.user_password_reset` with `cli` and the mode; requests and decisions as `admin.cli_reset_requested`, `admin.cli_reset_approved`, `admin.cli_reset_rejected`.
- The command runs in its caller's environment, so `WRM_CLI_PASSWORD_RESET` and `WRM_ALERT_CLI_RESET` set there can only make it stricter than what the server stores, never looser.
- An AI or MCP session never runs `wrm -reset-password`, `-reset-2fa` or `-lockdown` on a server (hard block `wrm_recovery`, also under full access), and a temporary password in a command's output is masked before an AI sees it.

---

---

## How it works

```
 Browser (any device)                      WRM server (one binary)                     Your servers
┌──────────────────────┐   HTTPS/HTTP   ┌──────────────────────────────┐   SSH / SFTP   ┌───────────┐
│ Web UI (embedded     │ ─────────────▶ │ REST API  (/api/...)         │ ─────────────▶ │ Linux/BSD │
│ single-page app,     │                │ WebSockets:                  │   FTP / FTPS   │ servers,  │
│ xterm.js terminal)   │ ◀───────────── │  /ws/ssh     terminal        │ ─────────────▶ │ NAS, ...  │
│                      │   WebSockets   │  /ws/share/  collaboration   │                └───────────┘
└──────────┬───────────┘                │  /ws/events  live updates    │
           │  voice (WebRTC, DTLS-SRTP) │ TURN relay  UDP/TCP 3478     │
           └────────────────────────────┤ SQLite: users, connections,  │
             peer-to-peer or via relay  │ shares, audit log, settings  │
                                        └──────────────────────────────┘
```

- **The WRM server makes the connections.** Your browser talks only to WRM, and WRM talks to your servers with SSH (`golang.org/x/crypto/ssh`), SFTP (`pkg/sftp`) and FTP (`jlaffaye/ftp`). Your servers only need to be reachable **from the WRM machine**.
- **Terminal:** every terminal window is a WebSocket (`/ws/ssh`) bound to one SSH session with a PTY. Keystrokes and output go as **binary frames**, so large outputs and multi-byte UTF-8 are never corrupted. The PTY size follows the window.
- **Flow control:** when a command prints faster than the browser can draw, the browser asks the server to pause and resume. Nothing is lost.
- **File operations** use a small **pool of SFTP connections** per saved connection (reused for 5 minutes and health-checked). Uploads are **streamed**; downloads and ZIP archives are streamed to the browser.
- **Secrets at rest** (connection passwords, private keys, 2FA secrets) are **AES-256-GCM encrypted**. Session tokens are stored only as SHA-256 hashes.
- **Collaboration:** `/ws/share/{token}` is the room of a share. The server decides identities and roles and relays chat, files, terminal streams (only to people watching them), remote-control keystrokes (only to the person who granted control) and voice signalling.
- **Jump hosts and tunnels:** WRM logs in to the jump host, opens an SSH `direct-tcpip` channel through it and runs a second, separately encrypted SSH session inside it (like `ssh -J`). Tunnels listen on the **WRM machine** (local / SOCKS) or on the SSH server (remote) and forward every connection through SSH. Tunnel ports are opened by WRM, not by the browser.
- **Voice:** audio flows **directly between browsers** (WebRTC, end-to-end encrypted with DTLS-SRTP). When browsers cannot reach each other (NAT, firewalls), the **built-in TURN relay** carries the still-encrypted audio.

---

## Features in detail

### Accounts, sign-in & two-factor authentication

- The **first account becomes administrator**. Afterwards **self-registration is closed** (policy); administrators create accounts, optionally with a generated temporary password that must be changed at the first sign-in.
- Passwords are stored as **bcrypt** hashes (cost 12). Minimum length is a policy (default 8).
- **Two-factor authentication (TOTP)** with any authenticator app (Google/Microsoft Authenticator, 1Password, Bitwarden, FreeOTP…): *Settings → Security → Two-factor authentication*. A QR code is shown; **10 single-use recovery codes** are generated. Codes cannot be replayed. Administrators can **require 2FA** for administrators or for everyone — users without it must set it up at their next sign-in.
- **Passkeys (WebAuthn, v14.63.0)** with Windows Hello, Touch ID, Face ID, Android, a phone next to the computer, a password manager or a FIDO2 security key: *Settings → Security → Passkeys*.
  - They sign in without a password, serve as the second step after it, unlock the screen lock and confirm step-up actions. Fingerprint, face and PIN stay on the device, which must check the person; **a PIN alone never signs in**.
  - Browsers allow them only on a host name with HTTPS (or on `localhost`), and each one works only on the exact address where it was added.
  - Policies: `passkeys`, `passkey_login`, `passkey_synced`. A 2FA reset by an administrator removes them. Adding and removing one sends a security notice.
- **Brute-force protection:** 20 failed sign-ins from one IP within 10 minutes lock that IP for 5 minutes; an **account** locks for 15 minutes after 10 wrong passwords (policy). Failed sign-ins take the same time whether the user exists or not.
- **Sessions:** HttpOnly, SameSite cookie (`Secure` on HTTPS); the database only stores a hash of the token. Sessions end after inactivity (default 7 days) and after a maximum age (default 30 days) — both policies. *Settings → Security* lists your **signed-in devices** and signs out one or all others. Changing your password signs out every other device. When a sign-in ends (sign-out, expiry, a password or 2FA reset), the terminals, desktops, file transfers, manually started tunnels and AI sessions opened in it end too. Closing the browser is not a sign-out.
- If your login expires while terminals or transfers are running, WRM shows a message instead of reloading the page.

### Connections & folders

Folders can have a **Parent folder** (up to 32 levels); right-click a folder to create a subfolder or edit its parent. The sidebar renders the hierarchy and connection pickers show the complete folder path; tabs and window titles show only the connection's name, with the folder path in their tooltip. The row above connection tabs filters open tabs/windows by folder and focuses its most recently used window. Config export/import and new mRemoteNG imports preserve nesting. Deleting a folder moves its child folders to its former parent and keeps their connections. Sharing a folder includes descendants; jump/proxy defaults apply to the immediate folder only.

<a id="sorting-folders-and-connections"></a>**Sorting folders (v13.14.0) and connections (v14.11.1).** Folders keep the order you give them by drag and drop. Right-click a folder for **Sort subfolders A–Z (all levels)** or **Keep subfolders sorted A–Z**, and the top level offers **Sort all folders A–Z** and **Keep all folders sorted A–Z**. A kept-sorted folder puts new, renamed and moved subfolders in their place by name at every level below it. Names compare without case and with numbers in their natural order (`srv2` before `srv10`). Connections inside a folder are listed by name until you drag one above or below another connection: from then on that folder keeps your order, and connections you have not placed follow by name. Dropping a connection on a connection in another folder moves it there at that place; moving it with *Move to folder…* or onto a folder row puts it after the placed ones. The order is per user, so a colleague's tree is unaffected. Right-click a connection for **Move connection up / down** and **Sort connections here A–Z**, or a folder for **Sort connections in this folder A–Z**. Sorting is audited as `folder.sorted`, `connection.reordered` and `connection.order_reset`.

Left sidebar ("PRO MANAGER"):

- **+ Connection** creates a connection:
  - **Protocol:** `SSH` (terminal, plus files over SFTP), `SFTP` (opens the file manager by default), **🖥 RDP**, **🖥 VNC**, **Telnet** (see [Remote desktop](#remote-desktop-rdp-vnc-telnet)), **🔌 Serial port** of the WRM server (see [Serial ports](#out-of-band-management-consoles--serial-ports)), `FTP`, `FTPS` (FTP with explicit TLS; file manager only), **🌐 Web interface** `HTTPS` / `HTTP` (see [Web interfaces](#web-interfaces-http--https-connections)).
  - **Host : Port** (default port 22 for SSH/SFTP, 21 for FTP/FTPS, 443/80 for web interfaces), **Username**, **Folder**, **Tags** (comma separated, e.g. `env:prod, site:dc1, rack:a12, web`; the most used tags are offered below the field).
  - **Jump host (connect via):** another saved SSH connection to go through (see [Jump hosts](#jump-hosts-bastions)).
  - **Proxy:** a saved SOCKS / HTTP proxy for everything the connection does over TCP (see [Proxies](#proxies-socks--http)). With a jump host the proxy is reached through it; the dialog shows the route, e.g. `⤳ Route: bastion → socks5://10.1.1.1:1080 → app-01`.
  - Both show *— as the folder: … —* when the folder has a default (see below); *no jump host / no proxy (not the folder's)* overrides it.
  - **🔀 SSH tunnels:** port forwards of this connection (see [SSH tunnels](#ssh-tunnels-port-forwarding)).
  - **⚡ Out-of-band management:** the BMC of the server (see [Out-of-band management](#out-of-band-management-consoles--serial-ports)).
  - **📝 Notes & runbook:** procedures, contacts, links (see [Notes](#quick-connect--connection-notes)).
  - **Authentication:** *Password*, *Private key (paste)*, *Key file (path on the WRM server)*, *Auto* (tries `~/.ssh/id_rsa`, `id_ed25519`, `id_ecdsa`, `id_dsa` of the WRM server user), **🔑 SSH key from the key store** or **🗝 Credential from the vault** (see [SSH keys & credentials vault](#ssh-keys--credentials-vault)). *Key file* and *Auto* use keys of the **WRM server itself** and are therefore limited to administrators (policy). Password authentication also answers keyboard-interactive prompts. RDP, VNC, Telnet and FTP log in with a password or a vault credential.
  - **Use the server's hostname as the name:** leave the name empty; after saving, WRM logs in once and reads the hostname (SSH, SFTP), or looks the address up in DNS (other protocols, or the first label of a typed host name), and names the connection after it. Until then the address is the name. A host key that is not known yet is shown for approval first. *Rename to the server's hostname* in the connection menu does the same later.
  - **🔌 Test connection** logs in once and shows the result, latency and — for a new server — its host key fingerprint.
- **Secrets stay on the server unless the owner asks for them.** Passwords and private keys are write-only in the form: the edit dialog shows “saved and encrypted — leave empty to keep it”, with an option to remove the saved secret. *Duplicate* copies the connection on the server. **A saved password stays with its address:** giving the connection another host, port, protocol, jump host, proxy or RD Gateway asks for your WRM password (the step-up dialog, also with `require_step_up` off) or for the saved password again; names, tags and everything else that keeps the address never ask. The same holds for saved proxy and BMC passwords, tokens of Git sources, feeds and pipelines, and vault passwords, unless their host list names the new address and every hop to it.
- **👁 Show saved login** (in *Edit connection*, or the 👁 in an empty password field) shows what the connection logs in with: its password or private key, the vault credential's user name and password (only for credentials you own), the key store key or the Bitwarden SSH key, or the path of a key file on the WRM server. You confirm with your WRM password; a domain (LDAP / Active Directory) account confirms with its directory password, and an account that only signs in through an identity provider confirms there (step-up). With *Confirm dangerous actions (step-up)* on, the 2FA code is asked as well. Every reveal is in the audit log (`connection.secret_revealed`, failed attempts `connection.secret_denied`), raises the *secret revealed* alert when it is on, counts towards the sign-in rate limit, and follows the *Allow export of passwords & keys* policy (`allow_secret_export`; administrators always can).
- **Host key verification:** the first connection to a server remembers its SSH host key (and, for FTPS and RDP, the certificate if it is not signed by a CA that the WRM machine trusts). A **changed key is refused** with a clear warning and both fingerprints; the owner of the connection (or an administrator) can accept the new key after checking it, and confirms with the WRM password. Policy: *trust on first use* (default), *strict* (new hosts must be approved) or *off*. A key that WRM first sees through a jump host or proxy an ordinary user chose counts only for the connections of that user; keys seen directly or through an administrator's proxy count for everybody. When the known key cannot be read, or a new one cannot be stored, WRM does not sign in to the server.
- **Double-click** a connection to open it: SSH opens a terminal; SFTP/FTP/FTPS open the file manager. On touch devices a single tap opens it.
- **Right-click** a connection: *Open as Terminal / File Manager* (in a new or an existing window), *Tunnels*, *Start / Stop all tunnels*, *Add tunnel…*, *Network tools from this server…*, *Who has access (authorized_keys)…*, *Deploy SSH key…*, *Notes & runbook*, *Check ports of this host*, *Edit*, *Duplicate*, *Rename to the server's hostname*, *Share*, **Copy username**, **Copy password** (after the same confirmation as *Show saved login*; the password is never shown in the notification), **Copy IP address** (or host name), *Delete*. Web interface connections: *Open web interface*.
- **📁 Folder** creates folders. **Drag** connections onto a folder to move them, or onto *"↓ Drop here"* to move them back to the root. Right-click a folder to *Share* or *Delete* it (its connections move to the root), or **Folder settings…** to rename it and give it a **default jump host** and a **default proxy**: its connections — also new ones and the ones moved into it — use them unless they choose their own (⤳ after the folder name). Export and import keep the defaults.
- **Search box** filters by name, host, username, protocol or tag; `#tag` searches tags only, several words must all match (`#env:prod web`). The **🏷 tag bar** above the list filters by one or more tags (click again to remove). **Multi-select** with **Ctrl/Cmd + click**, then use **🤝 Share**, **🔑 Key** (deploy an SSH key to all of them), **🏷 Tags** (add tags, or remove them with `-tag`) or **Delete**.
- The **dot in front of a connection** is its [live status](#live-updown-status): 🟢 up, 🟡 up but slow (> 300 ms), 🔴 down, a ring = behind a jump host (colored by the jump host's state). A **blue dot after the name** means one of its terminals is connected. **⤳** means it goes through a jump host (hover shows the route), **🔀** that it has tunnels (colored while one runs; click opens them), **WEB** marks web interfaces.
- **Shared with me** lists shares you are a member of (and shares published for all users), with your **role**; ↗ opens the collaboration room.

Folders also support manual ordering: use the folder menu's **Move up / Move down**, or drag into the top/bottom third of another folder to place before/after it. Drop in the center to make it a child, or on the root area to move it to the root. Ownership, hierarchy depth and cycle checks apply. Export/import includes the saved order.

### Quick connect & connection notes

**⚡ Quick connect** — the field at the top of the sidebar (*⚡ Quick connect: user@host:port*) — connects without filling in the connection dialog:

- Type an address and press **Enter**: `root@10.0.0.5`, `admin@sw1:2222`, `10.0.0.7`, or with a scheme: `ssh://`, `sftp://`, `rdp://admin@10.0.0.20`, `vnc://10.0.0.30:5901`, `telnet://sw1:23`, `https://10.0.0.11/ui`. Without a scheme it is SSH.
- A small dialog asks for the **login** — a password, a **vault credential** or a **key from the key store** — and optionally a **jump host**. Enter connects: a terminal, file manager, remote desktop or web interface opens like for a saved connection (host key check, recording and audit included; audit action `connection.quick`).
- The connection is listed under **⚡ Quick connections** in the sidebar: 💾 (or right-click → *Save as a connection*) opens the connection dialog to give it a name, folder and tags and keep it; ✕ removes it. Quick connections are kept **24 hours after their last use** (an open terminal keeps them), at most 20 per user, are not monitored and not exported.

**📝 Notes & runbook** — every connection has notes: what runs there, how to restart it, who to call, links to the wiki or the ticket:

- *Edit → 📝 Notes & runbook*, or right-click → *Notes & runbook*. A **📝** after the name in the sidebar and in the window bar of its terminals opens them.
- A small markdown: `# headings`, `- lists`, `**bold**`, `` `code` ``, ```` ``` ```` code blocks and links (`https://…`). Everything else is shown as text (no HTML).
- Notes belong to the owner of the connection: share members don't see them. They are exported and imported with the connection and copied by *Duplicate*. Up to 20 000 characters.

### SSH keys & credentials vault

The **🔑 Keys** button in the top bar opens two lists: **SSH keys** and **Credentials**.

**SSH keys (key store)**

- **Generate key:** ED25519 (recommended), RSA 2048/3072/4096 or ECDSA 256/384/521, with a name and a comment. The key is created on the WRM server and stored **encrypted** like all other secrets.
- **Import key:** paste (or choose the file of) an OpenSSH or PEM private key — keys with a passphrase are asked for it once and then stored encrypted with WRM's key. A **public key alone** (e.g. a colleague's `id_ed25519.pub`) can be imported too: it can be deployed to servers, but WRM cannot log in with it. PuTTY `.ppk` keys: export them with PuTTYgen → *Conversions → Export OpenSSH key* first.
- **Use it:** in a connection choose *Authentication → SSH key from the key store*. The key list shows which connections log in with a key, where it is deployed and when it was last used.
- **🚀 Deploy:** puts the public key on the selected SSH connections, like `ssh-copy-id`: WRM logs in with each connection's current login (password, other key or vault credential — through jump hosts too), creates `~/.ssh` if needed and appends the key to `~/.ssh/authorized_keys` once (a key that is already there is not added again; other lines stay untouched; SELinux contexts are restored). With **"Log in with this key from now on"** WRM then logs in with the key to test it and switches the connections to it. Deploy from the key, from a connection (right-click → *Deploy SSH key…*) or for many selected connections (**🔑 Key** in the sidebar).
- **✂ Revoke:** removes the key from `authorized_keys` on the selected servers. A connection that logs in with that key cannot be selected — WRM would lock itself out.
- **📋 Copy public key**, **⬇ .pub** download, **rename**, **delete** (refused while connections or credentials log in with the key — servers keep a deleted key until you revoke it).
- **🔓 Export private key:** after entering your WRM password again, optionally protected with a new passphrase; recorded in the audit log. Allowed when *allow_secret_export* is on (always for administrators).

**Who has access** (right-click an SSH connection → *Who has access (authorized_keys)…*): WRM reads `~/.ssh/authorized_keys` of the user it logs in as and lists every key with type, size, comment, fingerprint and options (`from=…`, `command=…`). Keys of your key store are named, **the key WRM itself logs in with** is marked (and cannot be removed), and every other key can be **removed** with one click. *Add a key…* deploys one there. Keys allowed elsewhere (`AuthorizedKeysFile`, `AuthorizedKeysCommand`, other accounts) are not shown.

**Credentials (vault)**

A credential is a login that many connections share: a user name with a **password**, an **SSH key** of the key store, or both. Typical: `root@dc1`, `Administrator` of the Windows servers, the iDRAC/iLO admin.

- **New credential:** name, user name (optional — without one each connection uses its own user name), password (🎲 generates a strong one), SSH key, description, a **rotation reminder** in days and **Only for hosts**: host names with `*` and `?` or CIDR ranges, each with an optional port (`*.dc1.example.com, 10.1.0.0/16, bastion.example.com:22`). With a host list the credential works only for matching hosts. Changing the list while keeping the saved password asks for a confirmation.
- **Use it:** in a connection choose *Authentication → Credential from the vault*. SSH, SFTP, RDP, VNC, Telnet and FTP connections can use it. Change the credential once — every connection logs in with the new secret.
- **Share with users:** add colleagues (or, administrators, *all users*). They see the credential in their list and can use it in **their own** connections, but they never see or change the secret. Removing a user stops their connections from logging in with it at once. Because a password is sent to the server when logging in, a shared credential should have a host list: then it only works for those hosts — and, for the people it is shared with, only when every jump host, proxy, tunnel and RD Gateway on the way matches the list too (also when it comes from a folder default; BMC logins check the same). Proxies of the credential's owner and of administrators are always allowed. WRM asks before saving a shared credential without a host list.
- **👁 Show** reveals the stored password to its owner after entering the WRM password again (audited; policy *allow_secret_export*). **🔗 Used by** lists the connections that use it (all users' for the owner).

**Password rotation** (🔄 *Rotate…* on a credential, owner only) changes the password on every SSH server that uses the credential:

1. **Check logins** — WRM logs in to every server with the stored password (through jump hosts, in parallel) and changes nothing. Connections of other users that use the credential are included; the same user@host:port is changed only once.
2. **Rotate now** — the same check first: if one server does not accept the stored password, **nothing is changed**. Then, one server after the other, WRM runs `passwd` over SSH (answering its prompts in a terminal), logs in with the new password to verify it, and finally makes it the password of the credential. The new password is in the vault as **pending** before the first server gets it; if it cannot be stored, nothing is changed. The new password is generated (24 characters: upper and lower case letters, digits and symbols) or entered by you.
3. **All or nothing:** when a server fails (password rules, `passwd` not allowed…), the servers already changed get the old password back and the vault keeps it. If even that fails (e.g. a password history rule refuses the old password), the vault keeps the old password and the pending one. The same happens when WRM is stopped in the middle, or when a server's connection breaks during `passwd` and it answers to neither password afterwards: the credential is marked *rotation incomplete*, *Show* reveals both, and the result lists which servers have which password. Set the right password with *Edit* once fixed.

The progress of every server is shown live. Rotation needs SSH connections to servers where the login user may change its own password with `passwd` (Linux, BSD, macOS). Connections of other types (RDP, VNC, FTP…) block rotation — change those passwords yourself and save the new one with *Edit* (*Edit* with a new password counts as rotated). When the rotation reminder is due, the 🔑 button shows a badge and *Admin panel → Overview* warns.

Everything is in the audit log: `ssh_key.created`, `ssh_key.deployed`, `ssh_key.revoked`, `ssh_key.exported`, `ssh_key.deleted`, `credential.created`, `credential.updated`, `credential.granted`, `credential.grant_revoked`, `credential.revealed`, `credential.checked`, `credential.rotated`, `credential.rotation_failed`, `credential.rotation_incomplete` (never the secrets).

### SSH user certificates and opkssh

A key can log in with an **OpenSSH user certificate** issued for it, by an SSH certificate authority or by [opkssh](https://github.com/openpubkey/opkssh), which turns an OpenID Connect sign-in into a short-lived certificate (`opkssh login` writes `~/.ssh/id_ecdsa` and `id_ecdsa-cert.pub`). WRM offers the certificate first and the plain key after it.

- **Key files on the WRM server** (*Key file* or *Automatic*): WRM reads `<key>-cert.pub` next to the key at every login, so a renewed certificate is used at once; a path to the `-cert.pub` file works too. For opkssh, run `opkssh login` as the user WRM runs as. *Automatic* prefers a key with a valid certificate.
- **Keys in the key store**: *SSH keys → 📜 Certificate* saves the certificate line with the key. The key shows a pill with the expiry (*opkssh* for opkssh certificates) and the details (key ID, principals, validity, CA fingerprint) in its tooltip.
- **A key pasted into a connection**: paste the certificate line after the private key (what `cat id_ecdsa id_ecdsa-cert.pub` prints).

A certificate must be a user certificate for the same public key, or it is refused. An expired certificate is skipped (the plain key is still offered), and a refused login says that the certificate expired and how to renew it. The server side needs `TrustedUserCAKeys` (or opkssh's `AuthorizedKeysCommand`); WRM does not change it.

### SSH certificate authority (WRM CA)

WRM can be the SSH certificate authority itself: **Admin panel → SSH CA** creates an ed25519 CA key on the server (private key encrypted at rest, never returned by an API or written to logs), rotates it with overlap and installs the trusted CA on servers. A connection whose login is **WRM SSH certificate (WRM CA)** gets a fresh ed25519 key pair in memory at dial time and a short-lived OpenSSH user certificate signed by the active CA key; nothing static is stored on the server. The certificate key ID names the WRM user and session (`wrm:<username>:<session>` for people, `wrm-ai:<username>:<session>` for the AI assistant and MCP), so the server's log shows who logged in. This works for direct SSH/SFTP connections and jump hosts; password, key, external certificate and opkssh logins are unchanged.

- **Rotation and KRL:** *Rotate key* makes a new key active and keeps the old one **trusted** until an administrator retires it. Logins go on meanwhile: when a server does not accept the certificate of the active key, WRM offers one of the old key in the same login. **Download trusted keys** returns the `TrustedUserCAKeys` content for active and trusted keys; **Download KRL** returns an OpenSSH KRL that revokes the retired CA keys (with every certificate they signed) and explicitly revoked serials (`RevokedKeys`).
- **Settings:** `ssh_ca_enabled` (default off), `ssh_ca_ttl_seconds` (default 300, 60–3600; ValidAfter is now minus 60 s, ValidBefore is now plus the TTL), `ssh_ca_principals` (default `{conn_user}`; templates `{conn_user}`, `{wrm_user}`, `{team:<name>}` and literal text such as `wrm-{wrm_user}`) and `ssh_ca_source_address` (comma-separated egress addresses/CIDRs written as the `source-address` critical option). Certificates always carry `permit-pty`; `permit-port-forwarding` is added only when tunnels are allowed for that WRM user, and `permit-agent-forwarding`, `permit-X11-forwarding` and `permit-user-rc` are never added.
- **Who gets a certificate for which account:** the user name of a connection decides who somebody is on every server that trusts the CA, so by default only connections owned by administrators get certificates (`ssh_ca_users`). When other users may use them too, `ssh_ca_user_principals` lists the server accounts they may log in to (`deploy, app-*`; a pattern never covers `root`). People a connection is shared with use it as it is. Refusals are audited as `ssh_ca.refused`.
- **Install helper:** in *Admin panel → SSH CA → Connections* choose a connection. WRM first shows the exact commands, then (with the connection's current login) writes `/etc/ssh/wrm_user_ca.pub`, the drop-in `/etc/ssh/sshd_config.d/50-wrm-ca.conf` with `TrustedUserCAKeys /etc/ssh/wrm_user_ca.pub` (or puts a marked block at the top of `/etc/ssh/sshd_config` when there is no `Include` that applies to everybody), checks with `sshd -t` and `sshd -T` that the setting really holds and only then reloads sshd; on failure it restores the previous files. A server that already trusts another SSH CA is left as it is, and WRM names the file to add its keys to. **Test login with WRM CA** connects once with WRM CA before the connection is switched, and says when the server still accepts only an old key.
- **Audit and posture:** `ssh_ca.create`, `ssh_ca.rotate`, `ssh_ca.retire`, `ssh_ca.install` and `ssh_ca.issue` (serial, key ID, principals, connection, validity and whether the active or an old key signed) are audited. With the CA enabled, Business and Enterprise show the posture check **SSH connections with static logins** (`ssh_static_secrets`), counting SSH connections that still log in with a stored password or key.
- **Help:** see the article *SSH certificate authority (WRM CA)* in the app help.

### Bitwarden SSH keys

Open **Keys & credentials → Bitwarden**, choose the cloud/EU/self-hosted HTTPS server, and sign in with email, master password and supported two-step code. Personal API credentials plus a master password are also supported when email login requires a bot challenge or another MFA flow. Unlock the vault, sync if needed, then choose **Bitwarden SSH key** in an SSH/SFTP connection and select a native SSH key item. Secure-note attachments and arbitrary text fields are not SSH key items.

Native builds prepare the official [Bitwarden CLI](https://bitwarden.com/help/cli/) on demand: an administrator opens the Bitwarden tab and clicks **Prepare runtime** in the consent card (nothing is downloaded before that click). WRM downloads the pinned official Node.js archive (SHA-256 verified), extracts only node and npm, installs the pinned `@bitwarden/cli` with lifecycle scripts disabled and keeps it privately in `<DB>.bitwarden/runtime`; progress shows the current step, start/elapsed time, download MB and an always-visible log. Docker includes CLI 2026.9.1. Both install its packages from `bitwarden_cli/package-lock.json`, with fixed versions and checksums. After an upgrade of WRM the runtime that is there goes on working, and an administrator sees **Prepare again** when this version brings newer packages. `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` count for the CLI. `WRM_BITWARDEN_CLI` and a `bw` on PATH still take precedence, and `WRM_BITWARDEN_NPM_REGISTRY` selects an npm mirror. Each WRM account has its own CLI profile. The connection stores its item ID; private keys are fetched server-side for authentication and are not returned to the browser or copied into the connection database. Master passwords and unlock session keys are not persisted. CLI `data.json` is sealed with the WRM encryption key between commands and recovered at startup after interrupted calls.

The default unlock inactivity is 15 minutes; a WRM restart, WRM logout, Lock or Sign out also ends unlock access. Lock prevents new key retrieval; existing SSH sessions continue. Refreshing keys and manual vault synchronization extend interactive inactivity; background SSH operations do not. Cloud login requires reachability from the WRM host. Errors distinguish missing CLI/locked vault from login failures without exposing CLI output.

### Jump hosts (bastions)

Servers in data centers and customer networks are often reachable only through a bastion ("jump host"). WRM goes through it like `ssh -J` / `ProxyJump` and like the *SSH tunnel* setting of mRemoteNG:

1. Create the bastion as a normal SSH connection, e.g. `bastion-dc1` → `203.0.113.10:22`.
2. Create the internal server, e.g. `app-01` → `10.0.0.21:22`, and choose **Jump host (connect via) → bastion-dc1**.
3. Double-click `app-01`. The terminal shows `Connecting to 10.0.0.21:22 via bastion-dc1…`.

```
 WRM ──SSH──► bastion-dc1 ──SSH inside the first connection──► app-01 (10.0.0.21)
```

- **Everything works through it:** terminal, file manager (SFTP), FTP/FTPS (the FTP connection is made from the jump host), search, editor, server-to-server transfer, *Test connection*, tunnels and web interfaces.
- **Chains:** a jump host can have its own jump host — up to 5 hops, e.g. `vpn-gw → bastion-dc1 → app-01`. Loops are refused when you save.
- **Every hop logs in with its own credentials** (password, key, key file) and **its host key is verified** (trust on first use / strict), like a direct connection. WRM opens no port on the jump host; it uses a `direct-tcpip` channel, so the bastion only needs `AllowTcpForwarding yes` (the OpenSSH default).
- The route is shown in the sidebar (**⤳**), in *Test connection* (`… via bastion-dc1`), in the terminal, in *Sessions & recordings* and in the audit log.
- Jump hosts are your own saved SSH connections. **Shares** of a connection behind a jump host work too — members never see the credentials of either.
- Deleting a jump host makes the connections that used it direct again (or use their folder's default jump host).
- A folder can give its connections a **default jump host** (*Folder settings…*); a jump host that is itself in the folder does not go through itself.

### Proxies (SOCKS / HTTP)

Some servers are reached through a SOCKS or HTTP proxy instead of (or after) a bastion, like PuTTY's *Connection → Proxy*. A proxy is defined once and chosen per connection, like a vault credential:

- *🔑 SSH keys & credentials → 🌐 Proxies → New proxy* (or *＋ New proxy…* in the connection dialog's **Proxy** field). Types:
  - **SOCKS5**, with an optional user name and password (RFC 1929) — encrypted, or a **vault credential**;
  - **SOCKS4 / SOCKS4a** (a user id, no password);
  - **HTTP CONNECT** with Basic authentication;
  - **WRM SOCKS tunnel of a connection:** a dynamic tunnel (`-D`) of one of your SSH connections. WRM starts it when a connection needs it and stops it after 30 minutes without traffic. Every dynamic tunnel of yours that no proxy uses yet is offered directly in the **Proxy** lists of the connection and folder dialogs (*SSH SOCKS tunnels (-D)*) and under *Proxies* (*Use as proxy*): picking it creates this proxy, also when the tunnel's port is *auto*.
- **DNS at the proxy** (PuTTY: *Do DNS name lookup at proxy end*, default on): the proxy resolves host names (SOCKS5 domain names, SOCKS4a). Off: WRM resolves them and sends the address.
- **Everything a connection does over TCP goes through it:** SSH terminal, SFTP, search, transfers, tunnels, key deploy and password rotation, FTP/FTPS (also the data connections), RDP / VNC / Telnet (guacd connects to a local relay on `desktop_tunnel_bind`), web interfaces (opened through a local relay on `127.0.0.1`), *Test connection*, live status, network tools from the server, Redfish (when *Through the jump host* is ticked). **IPMI and Serial-over-LAN use UDP** and cannot go through a proxy: WRM refuses that combination.
- **Proxy and jump host together:** the proxy is reached through the jump hosts, then the target:

```
 WRM ──SSH──► bastion ──direct-tcpip──► proxy 10.1.1.1:1080 ──SOCKS CONNECT──► app-01:22
```

  The route is shown in the sidebar, the dialog, the terminal, *Sessions & recordings* and the audit log: `bastion → socks5://10.1.1.1:1080 → app-01`. Jump hosts can have proxies of their own.
- **Clear errors** that tell the proxy and the target apart:
  - `proxy socks5://10.1.1.1:1080: not reachable: connection refused` — the proxy itself;
  - `proxy socks5://…: authentication required` / `authentication failed: wrong user name or password` (HTTP: `407`);
  - `proxy socks5://… cannot reach 10.0.0.5:22: connection refused (SOCKS5 reply 5)` — the proxy works, the target does not answer (HTTP: `502` / `504`).
- **Live status** checks through a *WRM SOCKS tunnel* proxy only while that tunnel runs (it is never started or kept alive by a check); otherwise the state is *unknown*.
- A proxy address on the WRM machine that is a running SSH tunnel of **another user** is refused (*this address is an SSH tunnel of another user on the WRM server*): tunnel listeners have no login of their own.
- **Sharing:** share a proxy with users (or, administrators, with everybody): they can use it but never see its login. A proxy shared **with a password** is not reached through the grantee's own jump hosts (they could read the plain-text proxy login there). WRM tunnel proxies are not shared.
- **Folder default:** *Folder settings…* → *Default proxy*.
- **Policy `proxies`** (`all` / `admins` / `off`): who may define proxies. Everybody can use proxies shared with them.
- Export and import keep proxies by name (the export lists your proxies, passwords only in an export with secrets; an import creates the missing ones); *Duplicate* keeps the proxy.
- **Docker:** inside a container `127.0.0.1` is the container itself. `docker-compose.yml` maps `host.docker.internal` to the Docker host (`extra_hosts: ["host.docker.internal:host-gateway"]`): for `ssh -D 1080` or a proxy on the host use `host.docker.internal:1080`, and let it listen on an address the container reaches (not only `127.0.0.1` of the host). WRM warns when a proxy at `127.0.0.1` is saved while it runs in a container.

### SSH tunnels (port forwarding)

Like `ssh -L / -R / -D`, the tunnels of PuTTY and the SSH tunnel feature of mRemoteNG. You configure tunnels in a connection (**✏ Edit → 🔀 SSH tunnels**, or right-click → *Add tunnel…*) and start and stop them in the **🔀 Tunnels** panel in the top bar.

| Type | What it does | Example |
|---|---|---|
| **Local (-L)** | A port on the **WRM machine** leads, through the SSH connection, to a host:port **as seen from that server**. | Listen `127.0.0.1:2443` → target `10.0.0.5:443`: open `https://127.0.0.1:2443` to reach the web UI of a switch behind the server |
| **SOCKS proxy (-D)** | A SOCKS5 proxy on the WRM machine. Every destination is reached through the server. | `127.0.0.1:1080`: set it in the browser (e.g. FoxyProxy, *SOCKS v5, proxy DNS*) and browse the whole management network, or `curl --socks5-hostname 127.0.0.1:1080 http://10.0.0.5` |
| **Remote (-R)** | A port **on the SSH server** leads back to a host:port reachable **from WRM**. Off by default (`tunnel_remote_forward`); administrators can opt in. | `127.0.0.1:9000` on the server → `10.10.0.2:80`: the server downloads from a mirror on your side |

**Fields of a tunnel**

- **Listen:** address and port. `127.0.0.1` (default) means only programs on the WRM machine can use the tunnel. Leave the port empty for a free port chosen automatically (shown while running). Local and SOCKS ports must be 1024–65535. A network address (`0.0.0.0`, a LAN IP) makes the tunnel reachable by **anyone who can reach that port, without signing in to WRM** — administrators only, unless the policy allows it.
- **Target:** host:port, as seen from the server (local) or from WRM (remote). Not used by SOCKS.
- **Open as** `http`/`https` + path: adds a **🌐 Open** button that opens the tunnel in a new browser tab.
- **Start:** *Manual* (▶ in the Tunnels panel); *With terminal* (starts with the first terminal of the connection and stops about 15 s after the last one closes); *Always* (starts with WRM and keeps running, also after a restart and after you sign out). A tunnel you start by hand ends with the sign-in you started it in. Without [just-in-time access](#just-in-time-access-for-people-plan-a1) to a protected connection, or to a protected server the tunnel leads to, an *Always* tunnel shows *Waiting for access* and starts by itself within half a minute of the approval. The same happens while the tunnel policies do not allow tunnels for your role or teams.
- **Templates:** web interface (HTTPS 443 / HTTP 80), SSH, RDP and VNC to an internal host, PostgreSQL, MySQL/MariaDB, iDRAC / iLO / IPMI web, SOCKS proxy.

The hint under each tunnel says in plain words what it will do, e.g. *Connections to 127.0.0.1:2443 on the WRM machine go through Site1 to 10.0.0.5:443.*

**The 🔀 Tunnels panel** lists your tunnels by connection: state (🟢 running, 🟡 reconnecting or waiting for access, 🔴 error), listen → target, open / total connections, traffic ↑↓, since when and who started it, with **🌐 Open**, **📋 Copy address** (for SOCKS as `socks5h://…`), **▶ Start** and **■ Stop**. The number on the button counts running tunnels. Administrators can show **all users'** tunnels and stop them (also in *Admin panel → Overview*).

**Reliability:** every running tunnel has its own SSH connection (through the jump hosts), checks it every 30 seconds and **reconnects automatically** (after 2, 5, 10, 30, 60 s…) while its port stays open. Changing a connection restarts its running tunnels; deleting it stops them. Each start, stop (with the bytes transferred) and error is in the **audit log**.

**Where is the tunnel port?** On the computer where **WRM runs**:

- **WRM on your own PC** (the usual case): open `http://127.0.0.1:<port>` in your browser, or point any program (DBeaver, RDP client, `psql`, FileZilla…) at `127.0.0.1:<port>`.
- **WRM on a server you reach over the network:** a `127.0.0.1` tunnel is usable only on that server. An administrator can use listen address `0.0.0.0` (or the server's LAN address) and allow the port in the firewall — then everyone who can reach that port can use the tunnel, so prefer a restricted network. Or forward the port to your PC with plain SSH (`ssh -L 2443:127.0.0.1:2443 wrm-server`).

**Example — the web interface of a server behind a site gateway** (PC → WRM → `Site1` → `Site1-Webserver:443`):

1. Connection `Site1` (SSH to the site gateway).
2. *Edit `Site1` → 🔀 SSH tunnels → + Local (-L)*: listen `127.0.0.1:2443`, target `10.1.0.20:443` (the web server as seen from `Site1`), open as `https`.
3. *🔀 Tunnels → ▶ Start → 🌐 Open* → `https://127.0.0.1:2443`.

Even simpler: save it as a [web interface connection](#web-interfaces-http--https-connections) with jump host `Site1`.

### Web interfaces (HTTP / HTTPS connections)

Save the web interfaces of your devices — iDRAC / iLO / IPMI, switches, firewalls, NAS, hypervisors, monitoring — as connections with protocol **🌐 Web interface (HTTPS)** or **(HTTP)**: host:port, an optional **path** (e.g. `/login.html`) and an optional **jump host**.

- **Double-click** (or right-click → *Open web interface*) opens it in a new browser tab.
- **Without a jump host** the browser opens the address directly (`https://10.0.0.200/login.html`).
- **With a jump host** WRM opens a **temporary tunnel** on the WRM machine (`127.0.0.1:<free port>` → host:port as seen from the last jump host) and opens that. The tunnel is reused while you work and stops after 30 minutes without traffic; the Tunnels panel shows it as *temporary*.
- *Test connection* checks that the port answers (through the jump hosts).
- TLS goes end to end from your browser to the device; for self-signed device certificates the browser shows its usual warning.
- As with all tunnels, the temporary tunnel is on the WRM machine: when WRM runs on another computer, WRM shows the address instead of opening it (see *Where is the tunnel port?* above).

### Tags & inventory import (CSV, Excel, NetBox)

**Tags** describe connections: free words (`web`, `db`) and tags with a key — `env:` (environment), `site:` (location), `rack:`, `role:`, `tenant:`, `platform:`, `cluster:`. Tags are lower case, without spaces (`Rack A 12` becomes `rack:a-12`), at most 30 per connection.

- Set them in the connection dialog or for many connections at once (**🏷 Tags** after a multi-select; `-tag` removes one).
- The **🏷 tag bar** above the connections lists the most used tags with their counts; click tags to show only connections that have all of them (with *+N* for the rest). The search box finds tags too (`#rack:a12`).
- **Environments stand out:** `env:prod` (also `production`, `prd`, `live`) gets a red **PROD** badge and a red edge, staging/UAT a yellow, test/QA a blue and dev/lab a green badge — so a production server is never mistaken for a test one.
- Tags are kept by *Export* / *Import* and *Duplicate*.

**Import inventory** (*Settings → Data → Import inventory*):

*CSV / Excel*

- Choose a **CSV** file (comma, semicolon, tab or `|` separated — detected automatically; UTF-8, UTF-16 or **Windows-1250** as Excel saves it in Croatian, so `č ć š ž đ` come out right) or an **Excel workbook (.xlsx)** with a sheet selector. Old `.xls` files: save them as `.xlsx` or CSV first.
- WRM reads the first row as column names and **guesses the mapping** (English and Croatian names: *Name/Naziv/Hostname, IP/IP adresa/Address/URL, Port, Protocol/Protokol, User/Korisnik, Password/Lozinka, Folder/Mapa/Grupa, Tags/Oznake, Environment/Okruženje, Site/Location/Lokacija, Rack, Role/Uloga, Platform/OS, Jump host/Bastion, Path*). The preview shows the first rows under a field selector per column — change any column or set it to *ignore*.
- The host column understands `10.0.0.5`, `10.0.0.5:2222`, `root@10.0.0.5`, `10.0.0.5/24`, IPv6 and URLs (`https://idrac-01/` becomes a web interface connection, `ssh://admin@sw1:2222` an SSH connection). A *Platform* containing *Windows* makes an RDP connection. *Environment*, *Site*, *Rack*, *Role* and *Platform* become tags; a *Jump host* column links connections to a jump host by name.

*NetBox*

- Enter the NetBox address and an **API token** (read-only is enough), optionally filters (sites, roles, tenants, a NetBox tag, status), whether to use the **primary IP** or the **name (DNS)** as address, and the name of a custom field that holds the environment. *Load from NetBox* reads **devices** and/or **virtual machines** (all pages) and shows them; objects without an address are marked.
- Sites, racks, roles, tenants, platforms, clusters, the environment and NetBox tags become tags; Windows platforms become RDP connections.
- **Sync:** imported objects remember their NetBox id. Loading again marks them as *imported*; with **Update the ones imported before** their address, NetBox tags and folder follow NetBox (your own tags, the name and the login stay). Objects that disappeared from NetBox are listed — WRM never deletes connections on its own.
- *Remember address and token* stores the address, filters and the token (encrypted) for your account; the token is never shown again.

*For both:* choose the **login** of the imported connections — none (set it later), a **vault credential** (e.g. `root@dc1`) or a **stored SSH key** — a default user name and protocol, **folders** (from a column, one per site / role / tenant, all in one, or none) and extra tags for all. Rows with their own password keep it. Existing connections (same name, host and protocol) are skipped, so importing again is safe. The result lists what was imported, updated and skipped (with reasons).

### Import from other tools

*Settings → Data → Import from another tool* opens one dialog for every format. Choose the file: WRM detects the format (or pick it in the list), and shows a **preview** of the connections it would create (name, protocol, host, user, folder, jump host, 🔑 when a password or key comes along), the number of new folders, jump hosts and tunnels, and what it would skip and why. Nothing is saved until **Import**. *Put everything into folder* places the whole import under one folder. An encrypted file asks for its master password inside the dialog; the password is used for this import only. A connection whose name, host, protocol and folder match one you already have is skipped, so importing the same file again is safe; the same server in two folders of the source is imported into both. A file that is not WRM's own JSON export, chosen in *Import connections*, opens the same dialog.

| Tool | File | What comes over |
|---|---|---|
| mRemoteNG | `confCons.xml` (also fully encrypted files from versions before 2.6, AES or Twofish) or *Export → mRemoteNG CSV* | see below |
| Remote Desktop Manager | CSV export | groups as folders, RDP, SSH, SFTP, VNC, Telnet, FTP and web entries with port, user, domain and the password when the export contains it |
| Remote Desktop Connection Manager | `.rdg` | groups as folders, RDP servers with display name, user, domain and gateway; passwords protected by Windows DPAPI cannot be read and are noted |
| Remote Desktop file | `.rdp` | one RDP connection: address, port, user, domain and gateway |
| MobaXterm | `.mxtsessions` or the `[Bookmarks]` of `MobaXterm.ini` | folders, SSH, RDP, VNC, Telnet, FTP, SFTP and browser sessions with port and user; other session types are listed as skipped |
| WinSCP | `WinSCP.ini` | sites with folders as SFTP (also SCP sites), FTP or FTPS with user, port and **stored passwords** (decrypted unless WinSCP uses a master password); WebDAV and S3 sites are listed as skipped |
| Remmina | `.remmina` | SSH, RDP, VNC and SFTP profiles with their group as folder; the password is encrypted per installation and is not imported (noted) |
| OpenSSH | `~/.ssh/config` | see below |
| PuTTY | `.reg` export of the saved sessions | see below |

Details for the three most common sources:

- **mRemoteNG** — the `confCons.xml` file (`%APPDATA%\mRemoteNG\confCons.xml`, or *File → Export* in mRemoteNG):
  - containers become folders (`DC1 / Rack A`); SSH1/SSH2 connections become SSH connections, RDP, VNC and Telnet connections remote desktops (with their options), HTTP/HTTPS connections web interface connections (with the path of the URL);
  - **passwords are decrypted** (current AES-GCM format, older AES-CBC format, *FullFileEncryption*) and stored encrypted in WRM. If the file is protected with a **master password**, WRM asks for it;
  - inherited settings (*Inherit* user name, password, port, domain, SSH tunnel) are resolved from the parent folders;
  - the **SSH tunnel** setting (`SSHTunnelConnectionName`) becomes the **jump host**;
  - ICA, rlogin and other protocols WRM does not open are listed as *skipped*; connections that already exist (same name, host, protocol and folder) are skipped too, so importing again is safe.
- **OpenSSH config** — `~/.ssh/config` (folder *SSH config*):
  - `Host` entries with `HostName`, `User`, `Port`; defaults from `Host *` and from wildcard patterns;
  - **`ProxyJump`** (also `user@host:port`; a jump host that is not its own `Host` entry is created) and `ProxyCommand ssh -W …` become the **jump host**;
  - **`LocalForward`, `RemoteForward`, `DynamicForward`** become tunnels that start with the terminal;
  - `IdentityFile` becomes *Key file* authentication (only if key files on the WRM server are allowed for you; otherwise a note asks you to add the key or a password);
  - `Match` blocks and wildcard-only hosts are skipped.
- **PuTTY** — a registry export of the saved sessions (folder *PuTTY*). In `regedit` right-click `HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions` → *Export*, or run `reg export HKCU\Software\SimonTatham\PuTTY\Sessions putty.reg`. Both UTF-16 (regedit's default) and UTF-8 files are read:
  - session names are decoded (`My%20Server` → *My Server*); `HostName` (also `user@host`), `PortNumber`, `UserName` and `Protocol` are imported. *Default Settings* is not imported as a connection, but its values are the defaults of the other sessions;
  - **SSH** and **Telnet** sessions become connections; raw, rlogin and serial sessions (a COM port of the Windows PC) are listed as *skipped*;
  - `PublicKeyFile` gives a note: convert the `.ppk` with PuTTYgen (*Conversions → Export OpenSSH key*) and add it under *🔑 SSH keys*;
  - **proxies:** SOCKS4, SOCKS5 and HTTP proxies (`ProxyMethod`, `ProxyHost`, `ProxyPort`, `ProxyUsername`, `ProxyPassword`, `ProxyDNS`) become [saved proxies](#proxies-socks--http) named e.g. *PuTTY socks5 proxy.example.com:1080*, linked to the connections. Sessions with the same proxy share one; a proxy you already have (same type, address, login and DNS setting) is reused, so importing again creates nothing new. PuTTY's *SSH proxy* becomes the **jump host** (by name); Telnet and local-command proxies get a note. Needs the policy `proxies` to allow you to define proxies;
  - **with mRemoteNG:** connections whose *PuttySession* names an imported PuTTY session get that session's proxy (unless they have a proxy already). The order does not matter: the second import links connections that the first one created.

After the import a summary lists the imported connections, folders, jump host links and tunnels, what was skipped and what to check (e.g. connections without a user name or password).

**Size limit:** every import file (WRM export, mRemoteNG, PuTTY, OpenSSH config, CSV / Excel inventory) may be up to **20 MB**. The browser checks the size before sending; a larger file gets *The file is too large (… MB): the import limit is 20.0 MB* (HTTP 413 from the API).

### Windows, tabs & snapping

Every opened connection is a **window** inside the workspace. There is also a **tab** for it in the tab bar.

- **+ New Window** (or **Alt+N**) opens an empty window with quick buttons for your connections and **saved sessions**.
- **Title bar:** drag to move, **double-click** to maximize or restore. Buttons: *snap layouts*, **↻ Reconnect** (SSH windows), **📂 Files** (SSH terminals), 📡 *share terminal* (in a collaboration room), minimize, maximize, close.
- **📂▾ Files** in an SSH terminal's title bar is a menu that opens the **file manager of the same server** ([#24](https://github.com/vedranius/web-browser-RDM-public/issues/24)); a file manager of that connection that is already open is brought to the front and moves to the chosen directory:
  - **Open here:** the terminal's current directory. When the remote shell reports it with OSC 7, WRM uses it right away (bash: `PROMPT_COMMAND='printf "\033]7;file://%s%s\033\\" "$HOSTNAME" "$PWD"'` in `~/.bashrc`). Otherwise WRM asks the server over a separate SSH channel of the same connection: it finds the terminal's shell among the server's processes (`/proc` or `ps`, Linux and BSD), prefers the terminal's foreground program, and reads its working directory (`/proc/<pid>/cwd`, `pwdx`, `procstat` or `lsof`). Nothing has to be configured. When the directory cannot be found (no `/proc` / `ps`, another user's process after `sudo -i`, a non-OpenSSH server), WRM says why and offers home or `/`.
  - **Open /** and **Open home**.
- **Snapping:** left, right, **top and bottom halves**, the four **quarters**, and **maximize**. Use the buttons in the title bar, the compact *snap layouts* menu in narrow windows, or the tab's right-click menu.
- **Drag-to-edge snapping:** drag a window with the pointer to an edge (half) or a corner (quarter) of the workspace. A blue preview shows where it will go.
- **Windows can never leave the workspace:** moving and resizing stop at all four edges. When the browser is resized or zoomed, or a panel changes size, windows are moved and shrunk to stay visible. Snapped and maximized windows keep their slot.
- **Resize** from any edge or corner. Dragging a snapped window restores its previous size.
- **Tabs:** click to focus or restore, **drag to reorder**, **middle-click** to close, **right-click** for *Reconnect*, *Duplicate window*, snap layouts and *Close*. SSH tabs show the connection state (🟡 connecting, 🟢 connected, 🔴 disconnected).
- **Close confirmation** can be *Always*, *Never* or *Only when connected* (Settings).
- The browser warns you before leaving the page while terminals are connected or a transfer is running.

### Appearance, themes and accessibility

*Settings → Appearance* (`static/appearance.js`) changes how WRM looks for you; the choice is stored on the server (`/api/me/ui/appearance`) and follows you to every browser.

- **Themes:** Graphite (default), Midnight (OLED black), Fjord, Solar dark, Forest, Ember, Daylight, Paper, Solar light, High contrast dark and High contrast light. *Follow the system light / dark setting* switches between a dark and a light theme of your choice. Every theme also sets the terminal colours.
- **Your own colours:** every colour token (backgrounds, text, borders, accent, status colours and their text variants, terminal background, foreground and ANSI colours) has a colour picker and a CSS field; your changes apply on top of the theme and can be reset one by one or all at once. **Save as my theme** keeps the result (up to 30), **Export** / **Import** move a theme as JSON (`{"wrm_theme": 1, "name", "mode", "tokens", "term"}`).
- **Fonts and size:** interface font (including readable choices such as Atkinson Hyperlegible, Lexend and OpenDyslexic when installed), monospace font for terminals, editor and logs, interface size 70–160 %, spacing (compact, normal, roomy with larger click targets), rounded corners, line and letter spacing, heavier text.
- **Colour vision:** deuteranopia, protanopia, tritanopia and achromatopsia switch OK / warning / error / info colours and diffs to an Okabe–Ito based palette, optionally also in terminals. *Do not rely on colour alone* adds ✓ ✕ ! signs to status badges and toasts, shapes to connection status dots (● up, ◆ slow, ■ down) and underlines links.
- **Other options:** contrast (normal, more, maximum), minimum contrast in terminals (WCAG 4.5:1 or 7:1), animations (system, reduce, full), reduce transparency and blur, strong keyboard focus outline, underline links.
- **Custom CSS** for your own interface only (`appearance_custom_css`, default on).
- **Save changes to this theme** writes your colour changes into the selected theme of your own instead of making a copy. A **contrast check** beside the preview shows the WCAG ratio of text, secondary and faint text on panels, text on the accent and terminal text (4.5 passes AA, 7 AAA) while you edit.
- **Themes for everyone (administrators):** **📢 Share with everyone** on one of your themes publishes it to every user under *From your organisation* (up to 12, stored in `appearance_shared_themes` with the same value checks as addon themes); **Default for everyone** can then make it the default, and **Stop sharing** removes it.
- **Lock colours** (`appearance_lock`, Admin → Policies → Appearance): every user gets the default theme; choosing, editing and importing themes and custom CSS are hidden. Accessibility options (colour vision, contrast, motion), fonts, size and spacing stay with each user, and administrators are not locked so they can keep editing themes.
- **Themes from addons:** an enabled addon offers its themes here (`ui.themes` in `addon.json` with `id`, `name`, `name_hr`, `mode`, `tokens` and/or `css`; the older single `ui.theme` stylesheet appears as one theme). Nothing is applied to users who did not pick it. An administrator can make any theme the default with **Default for everyone** or `appearance_default_theme`.

### Screen lock

The lock covers WRM and asks for the account password; terminals, file transfers, tunnels, AI and MCP sessions keep running. *Settings → Security → Screen lock* (per user, `/api/me/ui/lock`):

- **Lock now** (also 🔒 in the top bar and a keyboard shortcut, Ctrl+Alt+L by default).
- **When:** after inactivity (off, 1 minute to 4 hours or a custom time, with an optional 10/30/60 s warning; activity in any WRM tab counts, mouse movement optionally), when WRM is not visible (immediately or after 1/5/15 minutes, unless another WRM tab is visible), when the computer locks (browser idle detection, Chrome/Edge, asks for permission once), after the computer sleeps, and on every start or reload.
- **Lock screen:** blurred, dimmed or solid background, clock, your name, how many windows keep running, a message of your own, and a neutral tab title. Notifications are held while locked and shown after the unlock; desktop notifications do not show their text.
- **Unlocking:** the account password (local or directory/LDAP), or a personal 4–12 digit **PIN** (`screen_lock_pin`). Accounts that only sign in through an identity provider can set a PIN right after signing in, or sign out from the lock screen. Every lock, unlock and failed attempt is audited; five attempts per minute at most, and `screen_lock_max_failures` signs the browser session out after that many wrong attempts.
- **How strict** (`screen_lock_mode`): `server` (default) remembers the lock per sign-in session and refuses that session's requests with `423 Locked` until the unlock, so a reload, a new tab or the browser's developer tools do not get past it; `remember` keeps the lock over a reload but lets the page refresh underneath; `browser` is the page-only lock of earlier versions. All WRM tabs of the browser lock and unlock together.
- **The keyboard stays on the lock screen:** a terminal that reconnects behind it, a click on the dimmed page or a return to the tab puts the focus back on the password/PIN field, and keys never reach the page behind it.
- **Administrator limit:** `screen_lock_max_minutes` is the longest idle time a user may choose (0 = no limit); users cannot turn the idle lock off below it.

### Panel layout: dock, stack, float and lock

The side panels are yours to arrange (v12.6.8). *Connections*, *Sessions*, *AI sessions*, *AI activity*, *Snippets*, *Clipboard* and the AI live view (while an AI app works) are **panels**, each with a tab. Panels share a tab bar in a **group**; groups sit in a **dock zone** (left, right, or at the bottom under the windows) or **on the canvas**, anywhere between your windows (v12.6.10).

- **Drag a panel by its tab** (a blue frame shows where it lands):
  - onto another tab bar: the panels share it as tabs (dropped between two tabs, it goes there);
  - onto the top or bottom 30 % of a panel: that column is split, the dragged panel above or below (left or right part in the bottom zone);
  - onto the **Left**, **Right** or **Bottom** strip at the edges of the workspace: it docks there as a new group;
  - anywhere else on the canvas: it is placed right there, between your windows. It shares their stacking order (click it to bring it to the front), stays inside the canvas when the browser or the side panels change size, and lands on the grid when *Snap to the grid* is on.
- **Resize:** the line between two groups, the inner edge of the left and right zones and the top edge of the bottom zone. A panel on the canvas moves by the empty part of its tab bar and resizes by its bottom right corner.
- **⋯ on every group:** *Dock on the left*, *Dock on the right*, *Dock at the bottom* (as a tab of the zone's first group), *On the canvas (anywhere)*, *Hide*, *Lock the layout*, *Panels…*, *Reset the layout*.
- **Panels** (the *Panels* section of the **▤ Workboard** menu since v14.11.2; ▦ in the top bar only for accounts without the Workboard) lists every panel and where it is (left, right, bottom, on the canvas, hidden). Tick a panel to show it again where it was, untick to hide it. The AI live view is listed but appears only while an AI app works on a server.
- **Lock the layout** (in *Panels*, the ▤ Workboard menu or any ⋯ menu): no panel or window can be dragged, split, resized or moved (the snap and maximize buttons still work), and the ▦ button shows 🔒. Switching tabs, collapsing the side panels and showing or hiding panels still work. Dragging a tab while locked says how to unlock.
- **Reset the layout** puts every panel back: *Connections* left; *Sessions*, *AI sessions*, *AI activity*, *Snippets* and the AI live view as tabs on the right with *Clipboard* under them.
- **Saved per user on the server** (`/api/me/ui/layout`), so the layout follows you to every browser, with a copy in the browser for an instant start. A zone without panels disappears. While the AI live view is shown in a side zone, that zone keeps its own width (up to half the window).
- **Phones** (below 760 px) keep the fixed layout: the connection list and the Sessions/Snippets/Clipboard drawer; the AI live view is a sheet at the bottom.
- **Workboard addons** docked as a panel are panels too; *Panels* lists them under *Workboard addons*, and hiding one puts it back onto the canvas as a window (see [the canvas](#workboard-the-shared-canvas-and-addons)).

### Workboard: the shared canvas and addons

The window area is **one canvas** (v12.6.10): terminals, file managers, desktops, **Workboard addons** and the panels you place on it share it, and you arrange it as you like. **▤ Workboard** (in the *Settings · Workboard* group of the top bar, or its ⋯ menu when the bar is narrow) opens the canvas menu, which manages **panels and addons together** (v14.11.2). Addons start **empty**: you add only what you want from the catalog (**＋ Add to the Workboard**, also on the empty canvas; it lists the built-in panels first, with *Show* for a hidden one), up to 24, the same addon several times if you like (for example two *Server load* addons for two groups of servers).

- **Addons are windows:** move by the title bar, resize from any edge or corner, snap by dragging to an edge or with the snap buttons, double-click to maximize, minimize, switch with the tabs. Title bar buttons: **↻** refresh (addons that fetch data; hover the title to see how old the data is), **⚙** settings, **⇥** dock as a panel, and the usual minimize, maximize and **✕ remove** (it asks first when settings or a note would be lost). Addons stay visible with any connection folder tab chosen. A new addon finds a free spot beside your windows.
- **Window menu** (right-click a title bar or a tab), for every window: snap layouts, **📌 Pin in place** (no moving or resizing until unpinned; 📌 shows in the title bar) and **Always on top**; for addons also *Settings*, *Refresh now* and *Dock on the right / left / at the bottom*.
- **Docked as a panel**, an addon is a panel of the [panel layout](#panel-layout-dock-stack-float-and-lock): stack it with *Sessions*, split a column, move it to another edge or anywhere on the canvas. Its bar keeps ↻, ⚙ and **⧉ Back onto the canvas as a window**, which returns it to its last place.
- **The ▤ Workboard menu:**
  - *Add to the Workboard…*
  - **Panels** (v14.11.2): every panel with where it is (left, right, bottom, on the canvas, hidden) and the addons docked as panels; tick to show, untick to hide. This is the list the ▦ *Panels* button used to open; that button now appears only for accounts without the Workboard.
  - **Canvas:** *Snap to the grid* (windows and panels land on grid lines when moved, and moved edges when resized), *Grid size* 10 / 20 / 40 px, *Canvas background* (*only with the grid* shows dots while snapping is on; or always dots, lines, plain).
  - *Tile the windows* (a grid of all shown, unpinned windows), *Cascade the windows*, *Minimize all windows*, *Show all minimized windows*, *Minimize / Show the addons*, *Lock the layout* (the ▤ button then shows 🔒), *Reset the layout*.
  - **Saved layouts:** *Save this layout…* stores the addons with their places and settings, the panel layout and the canvas settings under a name (up to 10); tick *Also the open terminals, file managers and desktops* to keep those windows too (like a [workspace session](#workspace-sessions)). Choosing a saved layout replaces your addons and panel layout; with windows in it, WRM asks whether to replace or add to your open windows. *Manage saved layouts…* applies or deletes them.
  - *Export the layout (JSON)* downloads the addons, canvas settings, panel layout and saved layouts as `wrm-workboard-<date>.json`; *Import a layout…* reads such a file (up to 512 KiB, everything checked as when loading), replaces your addons and panel layout and adds its saved layouts to yours. Exported files contain addon settings and notes, but no secrets.
  - A short help text.
- **Every addon's settings:** your own title, *Colour* (a coloured edge on the title bar), *Text size* (small to extra large), the addon's own options, and *Remove*.
- **Saved per user on the server** (`/api/me/ui/workboard`, with a copy in the browser), so the canvas follows you to every browser. Places are kept as fractions of the canvas, so they fit other screen sizes.
- Addons load and refresh **only while visible**: not minimized and not completely covered by other windows (a countdown still ends on time).
- **Phones** (below 760 px): every window, addons included, is full screen and switched with the tabs; addons are not docked as panels there.

| Addon | Shows | Settings |
|---|---|---|
| 🟢 **Server status** | Down, slow (over 300 ms), unknown and up connections from the [live status](#live-updown-status), problems first, with latency or since when; a click opens the connection | connections (none chosen: all with a status), *only problems* |
| 📈 **Server load** | Per server: CPU, RAM (with total), load per CPU, uptime and disks (fullest first; more in a tooltip). Bars turn yellow at 75 % and red at 90 %. Each server names its source, *Monitoring (Zabbix agent)* or *read over SSH*, and the age of the values; errors (SSH refused, not Linux …) are shown as they are | up to 8 SSH/SFTP connections |
| 🔔 **Notifications** | Everything WRM notified you about, newest first, unread marked; *Mark all read*, *Clear*; the ▤ Workboard button counts unread ones | — |
| 🕒 **Clock** | Local time and date, and other time zones | IANA time zones (`UTC`, `Europe/London` …), seconds |
| ⎇ **Recent commits** | The last commits and pushes of a Git service (author, branch, short SHA, age, link to the commit on the Git server), refreshed every 5 minutes | service of the Git catalog, branch (empty: the branches the service tracks), 5 / 10 / 20 |
| 🔀 **Running tunnels** | Running tunnels with their local address; *Tunnels…* opens the tunnel panel | — |
| ⚡ **Quick connect** | Buttons with a status light that open the connection | up to 12 connections |
| 📝 **Notes** | A note to yourself (up to 2000 characters), saved with the addon | — |
| 🗂 **Saved sessions** | Your saved sessions with their number of windows; a click opens one | — |
| 🔗 **Links** | Your links to web pages (dashboards, wikis, tickets), opened in a new tab | up to 30 lines `Name \| https://address` (only http and https) |
| ⏱ **Timer** | A countdown with a progress bar that blinks and notifies (toast and, when allowed, a browser notification) when time is up, or a stopwatch; *Start* / *Pause* / *Reset*; keeps running across reloads | countdown or stopwatch, minutes (1–1440) |

**Where the values of *Server load* come from:** when the server has Monitoring (📊 in the top bar, Zabbix agent) on and its last sample is younger than 5 minutes, WRM uses that sample and does not log in. Otherwise WRM logs in over SSH with the connection's own credentials and runs one read-only command (`uname -s`, `/proc/loadavg`, `/proc/stat` twice one second apart, `MemTotal`/`MemAvailable` from `/proc/meminfo`, `df -P -k` without tmpfs/overlay mounts, `/proc/uptime`, `nproc`): at most once a minute per server while the addon is visible, one login per server at a time, results cached for 25 s. Reading over SSH works on Linux and can be turned off by an administrator (`workboard_ssh_metrics`); then only servers with Monitoring show values. Only your own SSH/SFTP connections can be chosen.

**Notifications in WRM:** every notification WRM sends you is also kept in your in-app list (newest 200), whatever channels or events you chose in *Settings → Notifications*, and even when an administrator turned sending off (`notifications_enabled`). Repeated reminders (expiring keys and credentials, a new version, upcoming Git jobs) are kept once a day.

### Remote desktop: RDP, VNC, Telnet

Windows servers (RDP), Linux desktops and KVM/IPMI consoles (VNC) and old network gear (Telnet) open in a WRM window next to your SSH terminals — no RDP client, no plug-in.

```
 browser ──WebSocket── WRM ──guacd protocol── guacd ──RDP / VNC / Telnet── server
```

**Setup (once):** WRM uses **guacd**, the proxy daemon of [Apache Guacamole](https://guacamole.apache.org/), which implements the protocols. Run it on the same machine as WRM:

| Where WRM runs | Install guacd |
|---|---|
| Debian / Ubuntu | `sudo apt install guacd` (listens on 127.0.0.1:4822). The package can be older than 1.6.0; the Docker image is the safer choice |
| Docker | `docker compose up -d` — `docker-compose.yml` contains a `guacd` service that shares WRM's network |
| Any Linux with Docker | `docker run -d --name guacd --network host --restart unless-stopped --cap-drop=ALL --security-opt=no-new-privileges:true guacamole/guacd:1.6.0 -b 127.0.0.1` (without `-b 127.0.0.1` it would listen on every address of the machine) |
| Windows / macOS | **nothing by hand:** WRM starts the official guacd container in Docker Desktop when `guacd_address` is local (`127.0.0.1:4822`). Docker Desktop must use **Linux containers**. Install/start it; otherwise run guacd on a Linux machine and set `guacd_address`. WRM also replaces its container when a new WRM needs a newer guacd, once no desktop is open |

**Use guacd 1.6.0 or later.** Versions up to 1.5.5 have a known security hole ([CVE-2024-35164](https://www.openwall.com/lists/oss-security/2025/07/01/2): a Telnet server can run code in guacd), and WRM cannot tell them which RDP certificate to accept. The compose file and WRM's own container use 1.6.0, pinned by digest. A container `wrm-guacd` that `-setup-guacd` made on Linux is updated by running `-setup-guacd` again; while remote desktops are open in it, that command changes nothing unless you add `-force`.

*Admin panel → Overview* shows whether guacd answers and warns about an old version (so do *Diagnostics* and `wrm doctor`); *Test connection* on an RDP/VNC connection checks the server's port, the RDP certificate **and** guacd.

**Connections:** choose protocol **RDP**, **VNC** or **Telnet**, host (default ports 3389, 5900, 23), user, password and optionally a jump host. **🖥 Remote desktop options**:

- **RDP:** domain, security (automatic, NLA, TLS, RDP, Hyper-V console), keyboard layout of the server, what happens when the window is resized (adapt the desktop size, reconnect, or keep and scale), colors, start program, accept any certificate, console (admin) session, sound, clipboard, wallpaper, **RD Gateway** (host, port, user, domain).
- **VNC:** colors, local or remote mouse pointer, view only, clipboard and its character set.
- **Telnet:** font size, colors, login and password prompt patterns (for automatic login).

**Certificate of an RDP server:** WRM checks it before guacd connects, like an SSH host key. A certificate that is valid for the name passes; another one, which is what Windows makes for itself, is remembered at the first connection, and guacd may then accept only this one. When it changes, the window shows both fingerprints: an administrator can accept the new one, for example after Windows renewed it. The policy `host_key_policy` applies (*strict*: also the first one needs approval).

- New connections check the certificate. Connections made before v14.54.0 keep their choice, which was **Accept any certificate**: turn it off in *Remote desktop options* to check them too.
- With the check on, *Security: Automatic* uses what the server offers, NLA or TLS, and never the old RDP security, which has no certificate. *Security: RDP* connects without a check.
- WRM must reach the server itself. If only guacd can, or several servers answer under one name (a farm, a connection broker), turn on *Accept any certificate*.
- Behind an **RD Gateway** WRM checks the certificate of the gateway. guacd remembers the one of the server in its own container until that is replaced; *Security: Automatic* means NLA there. The certificate of a Hyper-V console is also remembered by guacd, not by WRM.
- guacd before 1.6.0 cannot compare certificates: WRM still checks before it connects, but not the connection of guacd itself. Behind a gateway such a guacd refuses self-signed certificates.

**Working in a desktop window:**

- **Double-click** the connection (or right-click → *Open remote desktop*). The window shows the remote screen, scaled to fit; **⤢ Fit** switches to 1:1 with scroll bars, **⛶** to full screen. With RDP the remote desktop adapts its size to the window.
- **Keyboard and mouse** go to the remote computer while the window has the focus (click it). **Ctrl+Alt+Del** has its own button.
- **Clipboard:** when the policy `desktop_clipboard` **and** the connection's **Clipboard** switch (dialog or desktop toolbar; on by default, applies on the next connect) are on, text copied on the remote computer appears in WRM's clipboard panel and in your clipboard; **Clipboard** sends text to the remote clipboard. **Type** types text as keystrokes — for login screens, BIOS/iDRAC consoles and other places without a clipboard.
- **File transfer (RDP):** with the policy `desktop_file_transfer` and the connection's **File transfer** switch (off by default) on, the remote computer shows a drive for files and a PDF printer. Transfers are logged with size and SHA-256. On the guacd machine the files lie in `/tmp/wrm-drive-*`. WRM deletes the folder when the session ends, if guacd runs on the same computer as a user whose files WRM may delete, or in WRM's own container; the compose service deletes folders where nothing changed for 7 days. For any other guacd add a rule for systemd-tmpfiles on its machine: `echo 'e /tmp/wrm-drive-* - - - 7d' | sudo tee /etc/tmpfiles.d/wrm-drive.conf` (with `PrivateTmp=yes` in its service the files go when guacd restarts).
- **Sound** from RDP plays in the browser only when the connection opts in (`audio=true`); it is off by default.
- If the server asks for credentials that are not stored (e.g. an empty password), WRM asks for them.
- **↻** reconnects; the tab and the window show the connection state.
- **Behind a jump host**, WRM opens a temporary tunnel through the jump hosts for the session (listed as *Remote desktop (temporary)* in the Tunnels panel) and closes it with the session.
- Saved workspace sessions restore desktop windows too.

**Audit and recording:** every desktop session appears in *Sessions & recordings* and the audit log (`desktop.open`, `desktop.close`, `desktop.error`). With session recording on, WRM records the screen stream (no passwords: they are sent to guacd during the handshake and never appear on screen) and **▶ Replay** plays it in the browser with play/pause and seek; *⬇ .guac* downloads it (playable with Guacamole's tools).

**Security:** the browser never picks the target: WRM performs the handshake with the stored host, user, password and options, and afterwards forwards only display data and input instructions from an allow-list. Clipboard and file transfer need the policy and the connection's own switch; the server tells guacd to leave out what is off and refuses such data in both directions. Audio defaults off and needs the connection option. Access follows the same rules as terminals (owner; share members with the *Operator* role or higher). Policies: `desktop_enabled` (`REMOTE_DESKTOP_ENABLED`), `desktop_clipboard`, `desktop_file_transfer`, `guacd_address` (`GUACD_ADDRESS`, default `127.0.0.1:4822`), `guacd_auto` (Windows/macOS: start the local guacd container in Docker Desktop; default on), `desktop_tunnel_bind` (address of jump-host tunnels for guacd, default `127.0.0.1`). The managed guacd container and the compose service drop all capabilities, set `no-new-privileges` and limit processes.

### Out-of-band management, consoles & serial ports

**The BMC of a server** (iDRAC, iLO, XClarity, Supermicro, OpenBMC, any IPMI controller) is set in the connection: *Edit → ⚡ Out-of-band management*:

- **Type:** **Redfish** (the HTTPS API of current BMCs) or **IPMI** (IPMI over LAN with `ipmitool`).
- **BMC address** (`10.0.100.11`, or `host:port`), **login**: a user name and password (stored encrypted), or a **vault credential** (e.g. one `idrac-root` for all servers).
- **Through the jump host:** when the management network is only reachable from the bastion, WRM reaches the BMC through the connection's jump hosts — Redfish over an SSH channel of the last hop, `ipmitool` runs **on** the last hop (IPMI uses UDP).
- **Serial console command** for the BMC's SSH (`console com2` for iDRAC, `vsp` for iLO, `console 1` for XClarity; suggested from the BMC's maker) and its SSH port.

**⚡ Power & status** (right-click → *Power & status (BMC)…*):

- Power state, health (with fault messages over IPMI), maker, model, serial number, BIOS, CPUs and memory, BMC model and firmware, power draw and inlet temperature (as far as the BMC tells).
- **Power on**, **Shut down** (graceful), **Restart** (graceful), **Force off**, **Force restart**, **Power cycle**, **NMI** — only what the BMC offers. Everything except *Power on* asks first and explains what happens; every action is in the audit log (`bmc.power`, `bmc.power_failed`).
- Redfish certificates are mostly self-signed: WRM pins the certificate on first use like an SSH host key and refuses a changed one (accept it after checking, like a host key).

**📟 Serial console** (right-click → *Serial console*, or the button in *Power & status*) opens a terminal window with the console of the machine — BIOS/UEFI setup, boot loader, kernel messages, a login prompt when the network is down:

- **Redfish BMCs:** WRM logs in to the BMC's SSH with the BMC login and types the console command (iDRAC `console com2`, iLO `vsp` …).
- **IPMI:** Serial-over-LAN (`ipmitool sol activate`, an old session is deactivated first), on the jump host or on the WRM server (Linux). `~.` ends it.
- Consoles are terminal sessions like any other: audited, recorded (`protocol` *console* / *sol*), visible to administrators — and only the connection's owner opens them (not share members). Saved workspace sessions restore console windows.

**🔌 Serial ports of the WRM machine** (USB console cables, `ttyS0`): protocol *Serial port*, the device name (`ttyUSB0`, `ttyACM0`, `ttyS0`) as host and the line settings — speed (default 9600; 115200 is common too), data bits, parity, stop bits, flow control (none, RTS/CTS, XON/XOFF). *Test connection* opens the port; a double-click opens it in a terminal (raw, recorded). Serial ports belong to the WRM server like its key files: by default only administrators may add them (policy `serial_ports`: off / admins / all); WRM must run on Linux, as a user that may open the device (group `dialout`).

**Serial / USB devices on your own computer** (*Tools → Serial / USB devices…*, since v14.12.0): for a board or adapter plugged into the computer in front of you rather than into the WRM server. **Select USB device** asks the browser for permission (Web Serial: Chrome, Edge and other Chromium browsers, over HTTPS or localhost); authorised ports are listed again next time. WRM recognises common boards by USB VID:PID (Arduino Uno / Mega / Nano, ESP32 native USB, STM32 virtual COM port, Raspberry Pi Pico, CP210x / CH340 / FTDI bridges; an adapter is named as an adapter, since the board behind it cannot be known), suggests baud rate and framing, opens a terminal with a send box and line ending (none, LF, CRLF, CR) and counts bytes and errors. *Save profile* keeps a name and settings per device in this browser for your user. *AI recognition prompt* and *AI coding prompt* copy a prompt for the AI assistant. Serial data never goes to the WRM server. Hidden when the user's serial policy is off.

Policies: `bmc_enabled` (`BMC_ENABLED`), `serial_ports`.

### Snippets & run on connect

Snippets are saved commands. Open them in the right panel (**⚡ Snippets** tab), or press **Ctrl+Shift+Space** in a terminal (or ⚡ in its title bar) for a quick picker.

- **Click** a snippet: it is typed into the focused terminal and run. **Shift+click** (or ⎘) types it without Enter, so you can edit it first. **Right-click:** run, insert, copy, edit, duplicate, delete.
- **Quick picker:** type to filter, ↑ ↓ to choose, **Enter** runs, **Shift+Enter** inserts, **Esc** closes, **＋ New snippet** saves the selected terminal text as a snippet.
- **Groups** (Diagnostics, Services, …), a description, and the scope: **all connections**, the connections of **one folder**, or **one connection**. The picker only offers snippets that apply to the terminal's connection.
- **Multi-line snippets:** every line is one command.
- **Variables** are filled in for each terminal: `{{host}}`, `{{port}}`, `{{user}}`, `{{name}}` (connection), `{{folder}}`, `{{wrm_user}}`, `{{date}}`, `{{time}}`. **Prompts** are asked before the snippet runs, with a live preview: `{{?Service}}` or with a default `{{?Service=nginx}}`. Example: `journalctl -u {{?Service=nginx}} --since "{{?Since=1 hour ago}}" --no-pager`.
- **Run on connect:** tick *Run on connect* and WRM types the snippet into the shell as soon as a terminal of a matching connection is connected (also after a reconnect) — `sudo -i`, `cd /srv/app`, `tmux attach || tmux new`, `export KUBECONFIG=…`. Right-click a connection or a folder → **⚡ Run on connect…** creates one. Order: all-connection snippets, then folder, then connection snippets. A message lists what ran; the audit log records it (`terminal.auto_run`).
- **★ Recently used:** with more than five snippets, the last ones you ran or inserted are listed on top (remembered in this browser, per user).
- **Shared snippets:** administrators can share a snippet with all users (read-only for them, all connections, never auto-run) — a team runbook in the terminal.
- **✨ Add example snippets** creates a starter set (disk, memory, top processes, failed services, journal errors, listening ports, big files, service status/restart…).
- Snippets are included in *Export* / *Import*, copied with *Duplicate*, and removed with their connection or folder.
- Dangerous-looking commands (see below) ask for confirmation before they run.

### Folder bookmarks

Bookmarks are named remote directories, like WinSCP's: the same deep folders (`/opt/app/servers/<server>/downloads`) are one click away on every server.

- **★ in the file manager** (next to the path bar): **☆ Bookmark this directory…**, the bookmarks of this connection, and **⚙ Manage bookmarks…**. Picking a bookmark opens that directory. If it does not exist on this server, a message says so and the current folder stays open.
- **★ in a terminal's title bar** and in the **Ctrl+Shift+Space** picker (after the snippets): picking a bookmark types `cd -- '<path>'` into the terminal (shell-quoted; a leading `~/` stays outside the quotes so the shell expands it). In a [broadcast](#broadcast-input), **📣** next to a bookmark sends the `cd` to every terminal of the group, each with its own connection's variables.
- **Scope:** **one connection**, the connections of **a folder**, the connections with **a tag**, or **all SSH / SFTP / FTP connections** (global).
- **Variables**, filled in by the server for each connection: `~` (home directory), `$USER` / `${USER}` / `{user}` (the connection's user name), `{host}` (without the port), `{name}` (connection name). Example: `/opt/app/servers/{name}/downloads`.
- **Start directory:** tick *Start directory* and the file manager of a matching connection opens there; a terminal types the `cd` when it connects (also after a reconnect), before the [run-on-connect](#snippets--run-on-connect) snippets. The most specific start directory wins: connection, then tag, then folder, then global. Right-click a connection or a folder → **★ Start directory…** creates one.
- **Name, colour and note**; **Manage bookmarks** renames, reorders (↑ ↓), moves bookmarks between scopes and deletes them.
- **Sharing:** a global bookmark marked *Share with share members* is offered (read-only) to the people who use your connections through a [share](#sharing-members-roles--links).
- **Import from WinSCP:** *Manage bookmarks → Import WinSCP.ini* reads the remote directory bookmarks (`[Configuration\Bookmarks\Remote\…]`) of a WinSCP configuration file and adds them as global bookmarks, with the WinSCP site in the note. Bookmarks that already exist (same name and path) are skipped.
- Bookmarks are included in *Export* / *Import*, copied with *Duplicate*, and removed with their connection or folder.

### Broadcast input

Type the same command into many servers at once — like *MultiSSH*, *cssh* or mRemoteNG's multi-SSH.

1. Open the terminals (e.g. all web servers of a cluster).
2. Top bar → **🧰 Tools** → **📣 Broadcast…** → select the terminals → **Start broadcast** (asks once).
3. Everything you type in one of them now goes to all of them. An orange bar shows how many terminals receive it; included windows get an orange frame. **📣** in a window's title bar adds or removes that terminal; **■ Stop** ends it.

Safety:

- **Dangerous commands ask first:** before Enter is sent for a line that looks dangerous — `rm -r/-f`, `shutdown`/`reboot`/`halt`, `init 0/6`, `systemctl stop/restart/disable…`, `mkfs`, `dd … of=`, `fdisk`/`parted`, `wipefs`, writing to `/dev/sd*` or `/etc/…`, `kill -9`, `pkill`, `chmod 777`, `chown -R`, `iptables -F`, `ufw disable`, `DROP/TRUNCATE TABLE`, `DELETE FROM`, `crontab -r`, package removal, `docker rm`, `kubectl delete`, `terraform destroy`, a fork bomb … — WRM shows the command and the number of terminals; **Cancel is the default button**.
- **Pasting several lines** into a broadcast asks for confirmation too.
- **Snippets** run on every terminal of the broadcast, each with its own `{{host}}`/`{{user}}`, after one confirmation.
- The check works on what you typed in this broadcast (not on commands recalled from the shell history with ↑).
- Each terminal records when it joined and left a broadcast (`terminal.broadcast`, with the number of terminals) and, as always, the session recording shows what happened on each server. Administrators can turn the feature off (`broadcast_enabled`).

### Live up/down status

WRM checks every saved connection in the background and shows the result in the sidebar:

- 🟢 **up** (hover: latency, since when, SSH server version), 🟡 **slow** (more than 300 ms), 🔴 **down** (pulsing; hover: since when and why — *connection refused*, *timeout*, *host name not found* …), a **ring** for connections behind a jump host.
- A folder shows how many of its connections are down (**2↓**). When something is down, a red bar above the tree shows **only the connections that are down** with one click.
- **Notifications:** a message when a server goes down or comes back, and a desktop notification while WRM is in the background (*Settings → General → Notify when a server goes down*). Outside the browser: e-mail, chat or push through [Notifications](#notifications-e-mail-chat-push-webhook).
- **Through a proxy:** connections with a proxy are checked through it (and through their jump hosts when *Check through jump hosts* is on).
- **🔄 Check status now** (right-click a connection or a folder) checks immediately — also **through the jump hosts** — and shows the result per connection.
- **How it checks:** a TCP connection to the connection's port (SSH 22, FTP 21, web 80/443 or the port you set). SSH checks read the server banner and answer with `SSH-2.0-WRM_status_check` before closing, FTP checks read the 220 greeting and send `QUIT` — the same as Nagios `check_ssh`/`check_ftp`. Nothing logs in. A failed check is repeated once before a server counts as down. Each distinct host:port is checked once per round, however many connections and users point to it.
- **Behind a jump host** a connection shows the state of its jump host (a red ring when the jump host is down). With the policy *Check through jump hosts*, WRM logs in to the jump host once per round and checks the ports behind it through that SSH connection.
- Untick **Monitor up/down status** in a connection to leave it out (e.g. servers that are often off on purpose).
- Policies: `status_enabled` (on), `status_interval_seconds` (60, 15–3600), `status_jump_checks` (off).

> **fail2ban / IDS:** the check is an ordinary connection without a login. Default fail2ban `sshd` filters do not count it, but the *aggressive* / *ddos* modes may. Add the WRM server to `ignoreip`, raise the interval, or untick monitoring for such hosts.

### Monitoring: servers, limits, checks and events

*📊 Monitoring → Servers* shows one card per SSH server.

- **Many servers:** the **Folder** filter keeps one folder and everything below it, **Monitored only** hides the rest (remembered in this browser), and the server list is grouped by folder. *✏️ Edit connection* on a card opens the connection dialog.
- **Map** tab: folders, their subfolders and connections as a tree. A connection behind a jump host or a proxy is drawn to the right of it, also when it lies in another folder. The map shows the connection settings and changes nothing; for live checks of a whole service use [Chains](#chains-live-service-chain-monitoring).
- **Panel:** *▣ Show as panel* (or *▤ Workboard* / *▦ Panels* → *Monitoring*) lists the monitored servers with state, CPU, memory and the fullest disk next to your terminals, read again every 30 seconds. A click opens the card. Hidden until you show it.
- **Per connection:** the connection dialog has a closed **📊 Monitoring** section with on/off and the interval; *Limits, checks and log alerts…* opens the full settings. A new connection is not monitored until you turn it on.

- **Without an agent** (default): tick servers or *Select shown* and click **Start monitoring**. Every minute (30 s to 24 h) WRM runs read-only commands over the connection's SSH account (`/proc`, `df`, `systemctl`, `ps`, `timedatectl`): CPU, memory, swap, load per core, I/O wait, disks and inodes, network rates, processes, TCP connections, failed units, pending reboot, clock sync and the busiest processes. A Zabbix agent (through SSH, the network route or a Zabbix server API) remains a choice per server.
- **State and reasons:** *Healthy*, *Warning*, *Failed*, *Unverified* or *Not monitored*, with the reasons on the card (*Disk /var 91 % full (limit 85 %)*, *Check failed: nginx*, *Log alert: …*); counters on top filter the cards. A state change is an event and a notification (*Settings → Notifications*).
- **Settings** per server (owner only): **alert limits** for warning and problem (CPU, memory, swap, disk, inodes, load per core; polls in a row for CPU and load; certificate days; pending reboot; a limit above 100 % turns the rule off), **checks** that run on the server itself (systemd service, Docker container, HTTP address with expected status, TCP port, process, TLS certificate; *Suggest from server*) and **log alerts** (file or `journal:unit`, text or regex, minimum lines, hold time; only lines added since the previous poll count).
- **📈 History:** 1 h to 90 days per metric (average with the min-max band, hourly roll-ups kept 90 days), availability and the server's latest events. **Events** tab: every state change and log alert, newest first.

### Logs: viewer, search and log settings

*Monitoring → Logs*, choose a server.

- **Discovery** runs over the connection's SSH account without sudo: one read-only command reads systemd units, Supervisor programs and Docker containers, a second one runs `find` over the scan paths with a time budget. Accounts without a shell (SFTP only) fall back to an SFTP walk. Scripts and code (`.py`, `.sh`, `.js` …) are never listed as logs, even in a log folder.
- **Discovery never gets stuck on one folder:** Python virtual environments (`venv*`, also renamed copies such as `venv.bak.2026-07-16`, `.venv*`, `site-packages` …), package caches and `.git` are always skipped, an unreadable folder is noted and skipped, and a folder that does not answer within 15 seconds is skipped too. When the time budget runs out, the files found so far are listed. A discovery stays valid while a log is open or searched; if it expired, the viewer and the search run it again by themselves (owner only; audited as `monitor.logs_discovered` with `automatic`).
- **File list:** sort by newest, oldest, name, size, service, operator or path; filter by operator, service, folder and name; tick files to search only those. Each file shows its operator and service labels, whether it sits in a **log folder** (`/var/log`, `log`, `logs` …) or an **app folder** (scripts, application), its folder, size and modification time. Services are compared without case, so a log folder `/var/log/VideoX_NOVA` and a script folder `/home/scripts/Videox_NOVA` are one service with both folders.
- **Folder tree** (*View: Folder tree*): logs grouped under their **main folder** (the scan paths, the Git workspace server roots and the main folders from *Log settings*) and its subfolders. Open or close a folder with a click; its checkbox ticks every shown log in it. The **Folder** filter lists the same tree and keeps one folder and everything below it, in either view.
- **Operators:** labels from the path patterns and fixed folders come first. With *Guess operators* on (default), a word that repeats across service and folder names is an operator unless it is the product (the first word of several names) or an environment word (`qa`, `test`, `dev`, `prod`, `bkp` …): `VideoX_NOVA`, `VideoX_NOVA2`, `novatv` and `INGEST_SFTP_novatv` give operators `nova` and `novatv`. Operators where one name starts with another (at least four letters) form a group; the operator filter offers the group (*nova (5) · nova, novatv*) and each member. Guessed operators are marked `≈`.
- **Log tabs:** line numbers, level colours (a stack trace keeps the level of its line), highlighting of times, IPs, URLs, HTTP status codes, UUIDs and key=value pairs, **find** in the log (regex, case, ↑ ↓, *only matching lines*), level chips (errors, warnings, info, debug, other), **Follow** (new lines every 2.5 s; for the journal by cursor), *Load older lines*, *Go to line*, wrap, line numbers, copy, download and *open a terminal here*. Keys: `/` find, `n` / `N` next and previous hit, `g` go to line, `f` follow, `w` wrap.
- **Search tab:** the search runs **on the server** (grep), so large and old logs are searched quickly: literal or regex, case, whole word, context lines, *From* / *To* in your date format with quick ranges (15 minutes to 30 days), the time zone of the logs, the selected or the shown files. Hits are sorted by time (either order) with level chips, a per-file filter and a timeline you can zoom. A click opens the file at that line.
- **🧩 Patterns tab:** the last 1,000 to 50,000 lines per log of the ticked (or shown) logs grouped into templates (numbers, IPs, ids, times and quoted strings become placeholders) with count, level, first and last time, a 24-step timeline and *new*/*rising* marks. Per pattern: search all logs for its fixed text, **🔔 Alert on this** (adds a monitoring log alert for that file, text editable) and ask the AI; *Ask AI about these* sends the 40 most frequent.
- **⚙ Log settings** (per server, only its owner can change them): scan paths, **main folders** for the folder tree, *Guess operators*, excluded names, **path patterns** that give operator and service labels (default `/home/*/{operator}/{service}/{logdir}/**`, `/srv/{operator}/{service}/{logdir}/**` …), extra log name patterns, depth, maximum files and age, time budget, rotated and compressed files, empty files, the systemd journal, systemd/Supervisor/Docker metadata, explicit folders and journal units, and the method (`auto`, `ssh`, `sftp`). Zabbix settings stay in the Zabbix dialog.
- **🤖 AI log assistant:** a chat panel next to the logs that searches every discovered log with `search_logs`, reads around the hits and explains what failed, since when, how often and which services are affected. It is always read-only. Its chats are listed separately from terminal chats, with title, date and time.
- **Date and time format:** EU (`dd.mm.yyyy hh:mm`) by default; ISO, US or the browser's locale in *Settings → Date and time format* (saved per browser).

### Notifications (e-mail, chat, push, webhook)

WRM tells you about events outside the browser too. **Administrators** set up the channels (*Admin panel → Notifications*), **users** choose what they receive and where (*Settings → Notifications*). The in-app messages and browser notifications stay as they are.

- **Channels:**

| Type | What it needs |
|---|---|
| E-mail (SMTP) | server, port, security (STARTTLS / TLS / none), optional login, from, to. A login is only sent over TLS or to a server on the WRM machine |
| Telegram | bot token (@BotFather), chat ID; optionally the address of a local Bot API server |
| Slack / Mattermost / Rocket.Chat | incoming webhook URL (Slack format) |
| Microsoft Teams | a *Workflows* webhook URL (*Post to a channel when a webhook request is received*); sent as an Adaptive Card |
| Discord | webhook URL |
| ntfy | server (ntfy.sh or your own), topic, optional access token |
| Gotify | server, application token |
| Pushover | application token, user or group key |
| Webhook | URL; WRM POSTs JSON (`title`, `text`, `events`). With a signing secret the header `X-WRM-Signature: sha256=<HMAC-SHA256 of the body>` lets the receiver check it |

- Secrets (passwords, tokens, webhook URLs) are **encrypted** and never shown again; leave a field empty to keep it. **📨 Send test** sends a test message at once and shows the service's answer (*HTTP 400 chat not found*, *SMTP login: …*). The last delivery and the last error are listed per channel.
- *Users may enter their own recipient* (e-mail, Telegram, ntfy, Pushover): each user can enter their own address, chat ID, topic or user key (e-mail: plain addresses only); otherwise the channel's is used. A channel without a default recipient needs the user's own. Slack-format and Discord messages cannot mention `@channel` / `@everyone` through connection names.
- **Events:** a server went down, a server is up again (only the owner's own monitored connections; connections with monitoring off are left out), credential rotation is due (again every 7 days while it stays due), credential rotation is incomplete (again every day).
- **One message per round:** what happens in one status round (or within a few seconds) goes out as **one digest** per user and channel, and a channel sends to the same recipient at most once per `notify_min_interval_seconds` (60); what comes in meanwhile goes into the next message.
- **Quiet hours** (per user, in the browser's time zone): messages wait and are sent together when the quiet hours end.
- Messages are in the user's language (English / Hrvatski). Waiting messages survive a restart; a failing channel is retried with a growing delay and gives up after 6 attempts.
- Policies `notifications_enabled` (on) and `notify_min_interval_seconds`. Channel changes and tests are audited (`admin.notify_channel_*`), subscriptions too (`notify.settings_changed`).

### Git workspace: compare services

**⎇ Git** in the top bar opens a full-screen workspace (its code, `static/git.js`, loads only then). It answers *which version of which service runs where, and what was changed by hand* — for any GitLab or GitHub (cloud or self-hosted) that you connect. WRM ships no services or organisation-specific configuration. Servers need no git, Python or internet access: WRM reads the Git provider's API itself and works on servers over its existing SSH connections, so jump hosts, proxies and the vault apply. Checks only read; servers are changed only by the runs described in the next section.

- **Sources** (*Settings*): GitLab (API v4), GitHub (REST; `github.com` or Enterprise `<url>/api/v3`) or Gitea (API v1, `<url>/api/v1`) with a **read-only token** (encrypted, never sent back to the browser). *Test* lists the projects of the catalog's groups / organisations (with subgroups). Self-signed Git servers are pinned on first use.
- **Few API calls:** one recursive tree listing per version (cached forever, a commit never changes) gives the blob ID of every file; a file's content is downloaded only for a blob WRM has not seen yet and cached by blob ID — the same file in 20 versions is fetched once.
- **Offline bundles** (*Settings → Offline bundles*): when WRM cannot reach the Git server, import a `.tar.gz` built elsewhere — one top directory with `bundle.json` (per service the target ref and the hash and history of every file) and `payload/<service>/<path>`; `deploytool.py` and `README.txt` are ignored, protected files of the payload are never used. The list shows the bundle's age, author and source. *Services → Export bundle* writes the same format for servers that only a file-based deploy tool can reach. *Targets from*: automatic (the Git API, otherwise the newest bundle), the Git API or a bundle.
- **Service catalog** (*Services*): name, project, ref (`tag:latest`, `tag:v2` = the newest `v2.x`, or a branch), branch for tags, tag filter (regex), **subdirectory** of the repository that is the installation root, include / exclude globs, **protected** per-host files (`config*`, `*.ini`, `.env`; matched like Python's `fnmatch` on the path and the file name) that are never overwritten and only shown, **fingerprint** files that recognise an installation, install hints (directory names) and kind (app, library, tool). *Suggest from repository* fills an entry from the repository tree. *Import catalog* (merge or replace) and *Export catalog* use catalog JSON (`gitlab.url` / `groups`, `fallback_branches`, `server_roots`, `apps`, `ignore_dirs`). Services of imported bundles work without a catalog entry.
- **Refs:** only tags whose commit is on the chosen branch count (*branch-aware*); versions sort numerically (`v1.10` after `v1.9`); `tag:latest` without a matching tag uses the branch head, and a missing branch falls back to `fallback_branches` or the default branch — both with a warning. *Ref* in the overview: as in the catalog, one branch for all, or each project's default branch.
- **Discovery** (*Installations → Discover*, and with every check): one SSH call per server walks the server roots (`/opt`, `/srv`, …) to depth 3 and finds installations by their fingerprint files. Paths that look like copies or backups are skipped (segments with `bkp`, `backup`, `bak`, `old`, `orig`, `prev`, `copy`, `kopija`, `stari`, `recyclebin`, `trash`, `snapshot`, policy `git_backup_words`, plus the catalog's `ignore_dirs`). The environment comes from the path: `/srv/scripts/test/App` → *test*, `/opt/App_prod` → *prod*. Installations can also be added by hand.
- **Comparison:** the server hashes its files with `tr -d '\r' < f | sha256sum` (or `shasum` / `openssl`); WRM compares them with the target (SHA-256 with CRLF → LF) and with the earlier versions of every file (the earlier tags of the branch, *History depth* in *Settings*). Files are **ok**, **old** (*n behind*, with the tag it matches), **modified**, **missing**, **extra** (only on the server) or **protected**; an installation is **review** when a file is modified, **needs update** when a file is old or missing, otherwise **up to date**. `VERSION.md` and `updates.jsonl` of deploy tools, `.deploy-bak`, `.git`, `__pycache__` are left out.
- **Version from the code:** the deployed version is concluded from the compared files, not from `VERSION.md`. When every tracked file matches one known version, that version is shown exactly; an older consistent version is looked up in its Git commit tree; a mix or a hand-edited file shows **Mixed / modified** with the per-file states and is never guessed as one version. The checkbox next to *Check now* (off by default) also compares `VERSION.md` and warns when it disagrees; deployments and updates still write it for compatibility.
- **Details:** the detected version, commit and date, the optional `VERSION.md` version (when the checkbox is on), the systemd / supervisor units whose unit file mentions the directory, the file states and a coloured **diff** of a file (server → target).
- **Overview:** the target of every service (version, latest tag, source, warnings) and a **servers × services matrix** with the state, environment, detected version and *n behind* of each installation, filtered by state, environment, folder, tag and text.
- **Periodic checks** (*Settings → Periodic checks*): while WRM runs, the chosen servers are checked every `git_check_interval_minutes` (60). Checks never change anything. They notify (one digest per round) about **a new version** of a service, **drift** (an installation that turns to *review*) and **unreachable servers** — subscribe to the *Git* events in *Settings → Notifications*.
- Everything is per user (sources, catalog, installations). Policies `git_enabled` (hides the workspace), `git_checks` (who may run checks: everyone), `git_check_interval_minutes`, `git_backup_words`. Checks, bundle imports / exports, source and catalog changes and viewed diffs are audited (`git.*`).

### Git workspace: service functionality and configuration

Open **Monitoring → Functionality**, or the **Functionality** button in Git Simple mode. It uses the existing service catalog and installations, including GitLab sources. Manual and periodic Git checks inspect all Supervisor workers on each selected server, failed systemd services, installation disk usage and Linux memory usage (90% warns). Each installation checks discovered/configured units and reports healthy, warning, failed or unverified state with timestamps and bounded error logs. A running Supervisor worker never hides a failed sibling. Missing installations remain visible. Read access failures, absent tools, no runtime check and incomplete scans cannot be reported as healthy.

Edit a service to set optional runtime units, an HTTP health URL or a TCP `host:port`. HTTP accepts 2xx, follows no redirects and verifies TLS; probes originate through SSH from the selected server. Unit commands use the SSH account, without automatic sudo or restart. Commands are bounded by a 30-second runtime step (individual commands use a six-second timeout where available); endpoints use six seconds. The server inventory caps workers at 256 and failed systemd units at 64, with an explicit warning if incomplete. Logs are capped at 16 KiB per check and redacted before storage.

**Configuration** reads configuration files on demand and displays section, variable/function, configured value and comment description. Explicit relative `config_files` paths take precedence; otherwise WRM discovers `.ini`, `.conf`, `.cfg`, `.env*` and config/settings files. JSON is flattened into setting paths; INI and assignment-style settings are parsed without executing source code. Unrecognized lines are counted. Secret-name values, credential URLs and known token formats are masked; configuration contents are not stored in the database. Up to 20 files of 256 KiB each and 2,000 entries per file are inspected. Symlink escapes, unreadable/missing files and limits are reported.

Optional catalog fields (existing catalogs remain valid):

```json
"functionality": {
  "units": [{"kind": "systemd", "name": "demo-api.service"}, {"kind": "supervisor", "name": "demo-workers"}],
  "http": "http://127.0.0.1:8080/health",
  "tcp": "127.0.0.1:8080",
  "config_files": ["config.ini", ".env"]
}
```

Subscribe in **Settings → Notifications** to `git.functionality_problem`, `git.functionality_recovered`, `git.server_problem` and `git.server_recovered`. The server events include workers with no catalog association. Notifications report transitions/changed warnings and do not repeat an identical result on each check.

### Functionality configuration profiles

In **Monitoring → Functionality → Config profiles**, upload a reference such as `storage_backend.ini` or `config.py`, choose the catalog service, relative path inside each installation and optional operator label. Run a profile check across that service's installations (or selected installation IDs through the API). The matrix shows hostname, connection, service, environment, operator, path, timestamp, section/key/function and reference/actual values. Search matches server/operator/settings. Values are marked matching, different, additional, missing or masked.

Profiles use the existing static parser: Python expressions are displayed as source text, never evaluated. Parse gaps, missing files, unsafe symlinks and incomplete inspections are explicit. Up to 50 profiles per account, 256 KiB reference files, 50 installations per check and four concurrent reads are supported. Structured reference values are masked and encrypted in SQLite; live remote values are read on demand. These profiles inspect WRM catalog installations; Medium uses its own native config and does not automatically register its private projects in that catalog.

### Git workspace: Medium original deploy tool

Select **Medium** next to Simple and Advanced. Use the combined ZIP fields and **Prepare and run trusted ZIPs** for retained dependency setup and automatic launch; [setup guide](docs/V12.4.5_GUIDE.md). Advanced individual import controls remain available. The original tool is required as a private ZIP and is not bundled in this public repository. An administrator imports the approved tool ZIP; WRM creates its Python virtual environment and installs the archive's pinned `requirements.lock`. Setup may take several minutes and reports status. Each user imports their deploy-config ZIP (`servers.yaml`, `environments.yaml`, `projects/*.yaml`) and optional SSH ZIP (`config`, keys and `known_hosts`). Confirm executable-code/config imports in the UI. Stop the runtime before replacing its config/profile/settings; stopping is refused while a comparison or background deployment is active.

The original tool runs unchanged behind WRM's authenticated `/medium/` bridge, embedded in the workspace or opened in a full window. Its own project editor, server/tag/branch selection, comparison, exclusions, local build, dry run, confirmation, deploy, per-server progress, backups, rollback, history and config Git controls remain available. See the [parity record](docs/MEDIUM_PARITY_v12.4.3.md). Closing the Git window leaves the process running; restarting WRM stops it. Runtime data remains on disk.

Use **Runtime settings** for the original `DEPLOY_CONFIG_REPO`, pull/check cadence, user email/hostname, SSH options, build user and timeout. Each field shows in grey what an empty field means. The original tool's own **Git** section (pull, commit and push of deploy-config) appears only when deploy-config is a Git clone: set `DEPLOY_CONFIG_REPO` to the SSH URL of the deploy-config repository (for example `git@gitlab.example.com:team/deploy-config.git`), import an SSH profile with a key and known host for that Git server (step 4) and start the tool again; it clones the repository itself into `<DB>.medium/users/<id>/git-config`. A deploy-config ZIP has no Git history, and importing one clears `DEPLOY_CONFIG_REPO`. Empty `DEPLOY_SSH_OPTIONS` and `GIT_SSH_COMMAND` mean WRM's SSH options with the user's SSH profile; a value replaces them. An empty `DEPLOY_HOSTNAME` is the WRM computer's name (since v13.14.9; before, the managed container's ID). Preferences are encrypted; stored command/credential values are masked on read. A config Git clone lives separately from the imported flat config. Git identity, keys, known-host verification and repository write access must be configured for native Git push. Uploaded SSH files use the user's private runtime home; a trusted administrator may provide `WRM_MEDIUM_SSH_AUTH_SOCK` for users allowed server-side keys.

Medium runs the original tool in the managed Docker runtime on Linux, macOS and Windows (v12.6.6); Python, git, SSH and rsync come with its Linux image, and WRM installs Docker itself (see below). The host runtime (`WRM_MEDIUM_RUNTIME=native`, and the default on systems without Docker such as FreeBSD) needs Python 3.12+, git, OpenSSH and rsync on the WRM host (`WRM_MEDIUM_PYTHON` can select Python). Builds need their original toolchain and OS user permissions. Git and target hosts must be reachable from the runtime. **Grant Medium only to trusted operators:** editable configs/builds/deploy commands execute as the WRM OS account. Per-user directories/processes are not an OS sandbox. WRM checks authentication, `git_medium`, Git checks and action policies and records the action boundary; the original tool supplies its native review/locks/history. Simple and Advanced continue using WRM's existing engine and catalog.

### Docker for Medium, installed by WRM

Medium uses the same Docker runtime on every operating system (v12.6.6). When Docker is missing, step 2 says which Docker WRM will install and how, and an administrator presses **Install Docker** once. That consent is stored with the administrator's name and time and audited (`git.medium_docker_consent`); from then on a tool ZIP import or **Prepare runtime / retry** installs, starts and prepares everything without further clicks. Each step (*Installing Docker*, *Downloading Docker Desktop*, *Checking the installer's signature*, *Starting Docker*, *Waiting for the Docker engine*) is shown with its time, its output and what to do when it fails, and stays in the activity log.

| WRM host | What WRM does |
|---|---|
| Linux, WRM runs as root | Installs Docker Engine from the distribution's packages (`apt-get install docker.io`, Fedora `moby-engine`, Amazon Linux `docker`, Docker's `docker-ce` repository on RHEL/CentOS/Rocky/Alma, `zypper`/`pacman`/`apk` `docker`) and starts its service (`systemctl enable --now docker`, OpenRC or `service`). From WRM's own sandboxed systemd service (`ProtectSystem=strict`) the commands run through `systemd-run` as a separate unit. WRM's proxy variables (`HTTPS_PROXY`, `NO_PROXY`, …) are passed on. The installation has its own 45-minute budget, so a package manager is never stopped halfway. |
| Linux, WRM runs as a normal account | With passwordless `sudo`, the same through `sudo -n`, then adds WRM's account to the `docker` group (restart WRM once). Otherwise step 2 shows one command to run as root: `sudo wrm -setup-docker -service-user <account>`. It installs and starts Docker Engine, adds the account to the `docker` group and restarts the WRM service. |
| Linux, WRM in a container | Nothing: mount the host's Docker socket and CLI into WRM's container. |
| macOS | Downloads `Docker.dmg` from docker.com, checks that it is signed by Docker Inc. (team `9BNSXJN65R`) and installs it with the accepted licence for the user signed in on the Mac (as root or with passwordless `sudo`; Docker Desktop then runs in that user's session, so someone must be signed in); without administrator rights Docker Desktop is copied to `~/Applications` and started, and its first-start window needs one confirmation on the Mac. |
| Windows | Downloads the Docker Desktop installer from docker.com, checks its Authenticode signature (Docker Inc.) and installs it quietly for the signed-in user (`install --user --quiet --accept-license --backend=wsl-2`). The first time Windows may ask once to enable WSL (an administrator prompt) and to restart. As a Windows service WRM cannot run Docker Desktop: install it for the signed-in user or run WRM as that user. |

Docker Desktop (Windows, macOS) is free for personal use, education, non-commercial open source and small businesses (fewer than 250 employees and less than USD 10 million annual revenue); larger organisations need a paid subscription. WRM shows this and the [Docker Subscription Service Agreement](https://www.docker.com/legal/docker-subscription-service-agreement/) and installs Docker Desktop only after the administrator accepts it. Docker Engine on Linux is open source and needs no licence acceptance. The policy `medium_docker_install` switches automatic installation off; the administrator's consent can be withdrawn with `POST /api/git/medium/docker` `{"accept": false}`. A running Docker that refuses WRM's account (*permission denied*) is reported with the same `-setup-docker` command.

**Proxies and antivirus that inspect HTTPS.** Medium's Docker runtime trusts the root certificates the WRM host trusts, in addition to the image's own: the Windows certificate stores (user, machine, group policy, enterprise), the macOS keychains or the Linux/BSD CA bundle. WRM writes them to `<database>.medium/host-ca.pem` (public certificates only) and mounts it read-only into each Medium container, where pip, Python, git and curl use the combined bundle. Without this, pip inside Docker fails with *self-signed certificate in certificate chain* on networks whose proxy or antivirus inspects HTTPS. Turn it off with the policy `medium_host_ca`; when the proxy's root is not in the host's store, export it as PEM and set its path in `medium_ca_file`.

### Medium step by step, status and activity log

The Medium view (v12.6.5) separates its two parts: the **original deploy tool** (it deploys and rolls back) and the **WRM preview** (read-only, see below). The original tool's card has a light (*off*, *working*, *running*, *needs attention*) and a numbered guide:

1. **Deploy-tool ZIP** (administrator, once): imports the approved tool and starts step 2 by itself.
2. **Prepare the runtime** (administrator): Docker (installed by WRM after the administrator's one-time consent, started if needed), the Docker image and Python environment, then the tool's Python packages, or Python, a virtual environment and packages on the WRM host. The first time this downloads an image and packages and can take several minutes; **Prepare the runtime / try again** repeats it.
3. **Your deploy-config ZIP**: WRM checks it at once with its own reader (the same rules as the original tool) and names the file and key of an error. If the runtime is not ready yet or another Medium operation runs, the ZIP is kept and checked by the original tool and applied at your next start; the WRM preview already uses it. A deploy-config the original tool rejects is discarded and the previous one stays in use; when the check cannot run (for example Docker is not running), the ZIP stays kept.
4. **Your SSH profile ZIP** (optional): kept the same way.
5. **Start / Stop**: start runs the original tool's config check, copies your files into the runtime, starts the process and waits until it answers; only then is it shown as running and its tabs open below. Stop ends only your process, also while it is starting.

A step that cannot run yet says why (for example *the runtime is still being prepared*) and its button is disabled with the reason as tooltip. While an operation runs, everyone sees what it is, who started it and since when; its starter sees every step with its start time and duration and can show the live output. When an operation fails, the failed step, the error and **what to do** stay shown, with the last lines of the output. Another click while an operation runs is refused with `409` naming the operation, the user and the start time. *Or all at once* keeps the combined *Prepare and run* form.

The **activity log** below lists every Medium action (imports, preparation, starts, stops, settings, WRM preview runs, requests to the original tool) with time, user, result and duration; click a row for its steps and output. Users see their own rows and the shared runtime's; administrators see all. Command output (Docker, pip, the config check, the original tool's process) is kept for each operation (at most 200 lines), with secrets redacted and encrypted in the database (`medium_activity`, the newest 1000 rows per user and for the shared runtime). `medium_log_output` decides who sees output: `all` (default: the user who ran it, administrators, and everyone for the shared runtime), `admins` or `none`. WRM's console logs each operation and step as `Medium (user): …`.

### Medium native engine

The Medium view has a **WRM engine** panel. It compares a branch or tag with every server of an environment and, for a project on the native engine, deploys and rolls it back without Docker and without the original tool ([roadmap](ROADMAP.md)). With the native engine as the default (`medium_default_engine=native`) the panel comes first and opens, and the original tool's card is folded away as optional; a deploy-config ZIP can also be imported from the WRM engine panel.

- **Configuration:** the imported `deploy-config` (`servers.yaml`, `environments.yaml`, `projects/*.yaml`) is read as it is by a Go reader with the original tool's validation: unknown and duplicate keys, YAML 1.1 booleans and `<<` merges, names, hosts, ports, `allowed_refs`, per-environment `servers` lists, ignore rules, absolute paths, `source_dir`, state locations (`.deploy/<app>` or `state_dir`) and destinations that overlap or nest. Errors name the file and the key.
- **Environment server limits:** an environment's `servers: [name, ...]` restricts every project target in that environment to those servers, as in the original tool. A listed server must exist in `servers.yaml`; unknown, duplicate and empty lists are refused. Leave the key out to allow every server.
- **Servers and WRM connections:** each server is matched to a saved SSH connection with the same address and user (*Automatic*), or linked to a chosen one. The link is stored per user and audited (`git.medium_server_linked`). Keys stay in WRM.
- **Source:** the repository of a project is served by the WRM Git source (GitLab, GitHub or Gitea API) on the same host. Branches, tags, full refs and commits are resolved there; files below `source_dir` are fetched through the blob cache, symlinks keep their targets, and a path that is absolute or has `.` or `..` components stops the comparison.
- **Plan:** for each destination of the environment, WRM walks the application directory over SFTP and computes what `rsync -rlc --delete` with the project's exclusions would do: new, changed (SHA-256, computed on the server with `sha256sum` where available), deleted, type changes, kept directories that hold excluded items and the "cannot make way" error. It shows the server state in the original format (`current.json`, recent `history.jsonl` entries, the lock owner), `allowed_refs` and confirmation rules, and the `post_deploy` command. Tick changes and *Compare again without the ticked ones* to leave them out of this deployment.
- **Compare with the original tool:** with Medium running, the original comparison (fetch, export, build, `rsync --dry-run`) runs through the authenticated bridge and the native plan is computed on the same prepared source. Each server shows *Same result as the original tool* or the changes found by only one engine. The WRM Git source is also checked against the original export.
- **Engine per project:** *Original tool (Docker)* or *WRM native*. A project nobody chose an engine for uses `medium_default_engine` (`native` for users allowed by `medium_native`, else the original tool). Switching needs the `medium_native` policy (default `admins`) and is audited (`git.medium_engine_set`). The server state is the same for both, so a project can be switched back at any time.
- **Dry run and Deploy:** a deployment uses the comparison you reviewed (its revision) and is refused when the comparison changed, the environment's `allowed_refs` does not allow the ref, or the environment has `confirm` and its name was not typed. Per destination, in config order: lock (`lock/` and `lock/owner.json`), compare again under the lock (a different result writes nothing), backup manifests, removals into `backups/<deploy_id>/`, new directories, uploads to temporary files next to their targets with a SHA-256 check, replacement (the old version goes to the backup first), `post_deploy` in the application directory through the account's login shell (`medium_command_timeout`), a final check, `current.json`, `history.jsonl`, pruning of old backups (the current deployment and the last five applied ones are kept) and the lock released. A dry run stops after the second comparison. A destination that fails after it started changing gets a partial history entry, can be rolled back, and the next destinations are skipped.
- **History and rollback:** per server the current version, the lock (owner and age), the recent history with counts, and which deployment a rollback undoes and what it restores (chosen from the history as the original tool chooses). *Dry rollback* shows what would happen; *Roll back* restores files, links and directories with their modes from the backup and records a `ROLLBACK` entry (`rollback-<id>/` keeps what it replaced). A lock older than the longest a deployment may take (from `medium_command_timeout` and `medium_transfer_timeout`, at least 30 minutes) can be released with *Release lock* if its owner did not change.
- **Progress:** one deployment or rollback per user runs in the background with a live log (commands and their output), the result per destination and *Cancel*, which stops before the next destination starts changing. Each run is a row in the Medium activity log. Stopping a user or a lockdown cancels their runs.
- Deploying, rolling back and releasing a lock need the `medium_native` policy and, with step-up on, a fresh confirmation; all are audited (`git.medium_native_deploy`, `git.medium_native_rollback`, `git.medium_native_lock_released`, `git.medium_native_cancelled`, and `git.medium_native_<kind>_done` with the outcome per destination). Comparisons and dry runs need `git_medium` like the rest of Medium and are audited (`git.medium_native_preview`).
- **File details:** every changed file of a plan has **Details**: the server's version against the branch, line by line, as in the Git workspace (up to 512 KiB per side; new and deleted files, links, directories and binary files are explained instead). Opening one is audited (`git.medium_native_diff`).
- **Line endings:** a changed file whose content without `\r` equals the branch's is marked *line endings only* (`eol_only`) and counted separately; the hash is computed on the server with `tr -d '\r' | sha256sum` (over SFTP when `sha256sum` is missing), for files up to 8 MiB and at most 2000 files per server. The plan does not change: the deployment sends those files, and the history entry's `counts.eol` records how many there were.
- **deploy-config editor:** *Edit deploy-config* opens `servers.yaml`, `environments.yaml` and `projects/*.yaml` as text. **Check** loads the whole configuration with your edit; **Save** writes the file only when it loads and the file did not change since you opened it (otherwise *reload*). Comments, layout and CRLF line endings are kept; project files can be created and deleted (never `servers.yaml` or `environments.yaml`). Needs the `medium_native` policy; audited (`git.medium_config_edit`) and listed in the Medium activity log.
- **Build locations:** for a project with a build step, choose where the build runs before previewing: on the WRM host, on a chosen Linux build server over SSH, or not at all (`none`). The choice is stored per user and project and audited (`git.medium_build_set`). The whole commit is prepared, the configured `build` command runs in the repository root, and `source_dir` is read from the result. A build server gets a temporary directory with only the source (no Git metadata or SSH keys) and the directory is removed afterwards; the build runs through the account's login shell. The plan shows the build location, its platform and architecture, and the last build output; a destination whose platform or architecture differs is refused with the reason. WRM-host builds need a POSIX host with the toolchain, so on Windows use a Linux build server or `none`.
- **Build user:** with `medium_build_user` set (for example `wrm-build`), WRM-host builds run as that account: WRM must run as root on Linux or another Unix system; root, accounts in the root group and accounts that can read the WRM database, its key or `<DB>.medium` are refused with the reason. The build directory is handed to the account, the build gets only `PATH`, `HOME`, `USER`, `LOGNAME`, `LANG` and `TMPDIR` (no WRM variables), and the plan shows *as wrm-build*. Afterwards WRM takes the directory back before reading the result and refuses hard links to files the account does not own.
- **deploy-config from Git:** with `DEPLOY_CONFIG_REPO` in the Medium settings and a WRM Git source serving it, the editor's **Git** section shows the repository, branch, pulled commit, whether Git has newer commits, and the local changes. *Pull from Git and use it* makes WRM's copy (`<DB>.medium/users/<id>/native-config`) the configuration in use; the imported deploy-config stays untouched. *Pull* replaces the copy with the branch head only when there are no local changes (or *Discard changes and pull*), and never applies a head whose configuration does not load. *Commit and push* validates the whole configuration, refuses when a changed file moved on Git since the pull, writes one commit through the source's write token (GitLab commits API, GitHub Git data API with a non-forced ref update, Gitea contents API; author from `DEPLOY_USER_EMAIL` when set) and pulls the result back. *Stop using the Git copy* deletes it and goes back to the imported deploy-config. Needs `medium_native`; audited (`git.medium_config_pull`, `git.medium_config_push`, `git.medium_config_git_stop`) and listed in the Medium activity log.

### Git workspace: every file and partial checks

**Every file of an installation.** The details of an installation (click it in the overview, or *Details*) read the server folder once and list **every file** — not only the ones the catalog tracks — together with every file of the repository at the target ref below the service's subdirectory:

- **Columns:** path, size, modification time, state and **why**: *tracked*, *excluded by the catalog* (with the pattern, e.g. `setup.py` or `tests`), *not in the include list*, *protected* (with the pattern), *not in Git* (only on the server), *written by the deploy tool* (`VERSION.md`, `updates.jsonl`), *compiled file*, *in Git, not tracked*.
- **States:** tracked files as in checks (*ok*, *old*, *modified*, *missing*); files the catalog does not track are *outside the check* and are not compared (since v13.14.0); *extra* (only on the server), *missing* (only in Git), *symlink* (the target is shown, a symlink inside the installation is **never followed**, and one that points out of it is marked; an installation folder that is a symlink itself is read, v14.60.1), *behind a link* (a tracked file that is a symlink or lies in a linked folder: compared, but never replaced), *unreadable* (permission denied, also for directories).
- The catalog's `ignore_dirs`, backup-looking paths and `.git`, `.deploy-bak`, `node_modules`, `__pycache__`, virtual environments are left out; at most 10 000 entries are listed (a notice says when the folder has more).
- **Filters:** *In the check* (the default), *Differing*, *Outside the check*, *All*, a **folder** filter (a tree of the folders with counts; a folder includes everything below it) and a search. The *Why* column says whether a file is in Git, on the server or both.
- **Log files** (`*.log`, `*.log.*`, files below a `log` or `logs` folder, except source and configuration files) are never compared, never offered for a diff and never deployed, unless the catalog's include list names them.
- **Open** shows any file (view only, up to about 1.9 MB; binary files show their size and hash), from the server or from Git. **Diff** compares server ↔ Git for **any file in the repository** — also files the catalog excludes, labelled *informational, not updated* — unified or side by side; line endings are ignored like in the hashing. Binary and large files are compared by hash.
- Files the catalog does not track are **informational**: they never change the state of an installation (*review* / *needs update* / *up to date* still come from the tracked files only).
- **Commits behind:** the details use the detected commit; with the `VERSION.md` checkbox on they use the commit (or version) in `VERSION.md` instead. They show how many commits the target is ahead and list them (GitLab / GitHub compare API). When the code is mixed or modified, no single commit is known, so the list is not shown.
- Server files are read over SSH with quoted paths and POSIX tools only, never cached by WRM. Opening a file is audited (`git.file_viewed`). The other repository files come from the cached tree of the target commit; their contents are fetched and cached like target files (at most 200 unknown files per listing).

**Names and folders in the overview.** Servers are named by the hostname read during checks or by the connection's name, never by a bare IP address (a connection named by its IP still shows it: rename it, or use *Name from hostname*). Besides the connection-folder filter (which includes subfolders), the overview, *Functionality*, *Environments*, *What is where* and Simple mode have a **server folder** filter: a tree of the installation folders with counts, like the log viewer's folder filter.

**Partial and incremental checks.** In the overview and on the *Installations* tab:

- **Filters** by service, server, state (including *not checked*), environment, folder, tag and a search that also matches the host.
- **Selection:** a checkbox on every installation, every server row and every service column (and *all visible*). *Check selected*, *Check visible* (what the filters show), *↻ Check this cell*, *Check only stale* (never checked, or older than 1 hour / 24 hours / 7 days). *Check now* in the header still checks everything (discovery on the servers of *Settings* and fresh targets).
- **Streaming:** a check runs as a job in the background; each installation is saved as soon as it is compared and shows a spinner while it is queued or being checked. *Cancel* skips what is queued and drops the scans that are running.
- **Limits:** `git_check_per_server` (2) installations of one server and `git_check_parallel` (8) installations overall at the same time.
- Installations that are not part of a check keep their result and show *checked X ago*. A failed check keeps the files and counts of the **last good result** and shows it next to the error.

### Git workspace: update, upgrade, rollback & restarts

Runs change servers only when you start or schedule them. Select installations on the *Installations* tab (or open one) and choose an action; a run works on the installations **one after another** and **stops at the first failure** (*rolling*). Everything goes over SSH with POSIX tools (`sh`, `cp`, `mv`, `find`, `awk`, `tr`, `sha256sum`).

- **Update** — the newest version of the ref the installation follows. **Upgrade…** — another branch or tag, picked from the project's branches (⑂) and tags (🏷, newest first) or typed with *Enter a custom ref…* (`main`, `tag:v2`, `tag:latest`), with a warning and a summary per installation: files to change, new files, files changed locally, and files that the new version no longer has (they stay on the server). *Follow this ref from now on* sets the services' ref override, so later comparisons use it. **Rollback…** — restore a backup from `.deploy-bak/`. **Stamp** — write `VERSION.md` where an installation is up to date and has none (*Overwrite an existing VERSION.md* forces it). The dialog lists the files that differ; *Also stamp installations that are not up to date* writes it anyway with each file's actual version (older files their matching version, hand-changed files `(local)`) and a `Napomena` line saying the installation is partial. Dialogs opened from another one have **← Back** (Alt+←).
- **Choosing files:** *old* and *missing* files are ticked. A file **changed by hand** is written only when you tick it, with a warning (its content stays in the backup). **Protected** files are never written. *Show all files* lists the current ones too.
- **Confirmation:** a summary, and for **production** installations — tag `env:prod` (or `prod`, `production`, `prd`, `live`) or an environment directory with that name — you type the server name. The server checks it again.
- **Steps per installation**, shown live in the run's details:
  1. **Compare again** (a fresh scan): a file changed since the last check stops the run unless it was ticked as changed.
  2. **Dangling Python imports:** when `.py` files are written, a `from mod import name` in another file of the installation whose `name` the new `mod.py` no longer defines (a scan of its top-level `def`, `class`, assignments and imports; relative imports and packages are resolved) stops the run before anything is written. *Skip the check for dangling Python imports* turns it off for one run.
  3. **Backup** of the files that are replaced (and `VERSION.md`) to `<install>/.deploy-bak/<id>-<YYYYMMDD-HHMMSS>/<path>`; `<id>` is the bundle ID for targets from a bundle, else the run ID `wrm-<YYYYMMDD-HHMM>`.
  4. **Atomic writes:** each file is written to a temporary file in the same directory (copied from the old file first, so **mode and owner stay**) and verified by hash, then all are renamed into place. **Line endings stay**: a CRLF file gets CRLF; a new file gets what most files of the installation use; new files get mode `644` (`755` with a `#!` line) and the installation's owner.
  5. **Checks:** `python3 -m py_compile` for `.py` (when `python3` exists; its `.pyc` files go to a temporary directory), `node --check` for `.js`, `sh -n` (`bash -n` for bash scripts) for `.sh`, and an optional **custom command** per service (run in the installation directory, exit code 0 = OK; remembered for the next run).
  6. **Automatic rollback** on any failure: the replaced files come back from the backup (atomically), new files and new directories are removed and the backup is dropped. A run that fails before writing changes nothing.
  7. **`VERSION.md`** and a line in **`updates.jsonl`**, then the installation is compared again.
  8. Optionally a **restart** (below).
- **Compatibility with file-based deploy tools** — WRM writes their formats, so both can be used side by side:
  - `VERSION.md` in the installation root, with the installation's line endings (never part of the comparison):

    ```
    # demo-api - v1.10

    - **Servis**:      demo-api
    - **Verzija**:     v1.10
    - **Grana/ref**:   main (tag)
    - **Commit**:      0123456789 (2026-09-10)
    - **Azurirano**:   2026-10-09 21:05:07
    - **Host**:        app-01
    - **Korisnik**:    deploy
    - **Bundle**:      wrm-20261009-2105

    ## Services (3)

    | Datoteka    | Verzija    | Datum      |
    | ----------- | ---------- | ---------- |
    | config.ini  | (per-host) | -          |
    | lib/util.py | v1.10      | 2026-09-10 |
    | run.py      | v1.10      | 2026-09-10 |
    ```

    Rows are sorted by path; columns are padded to the longest value. *Verzija* is the tag of the file's newest history entry, else its commit; older files that were not updated show the version they match, files changed by hand `(local)`.
  - `updates.jsonl`: one line per installation and run (sorted keys) in the first writable of `/var/log/deploytool/updates.jsonl`, `<install>/.deploy-bak/updates.jsonl` and `/tmp/deploytool-updates.jsonl`:

    ```
    {"app": "demo-api", "backup": "/opt/demo-api/.deploy-bak/wrm-20261009-2105-20261009-210507", "branch": "main", "bundle": "wrm-20261009-2105", "env": "prod", "files": ["lib/util.py", "run.py"], "from_version": "v1.9", "host": "app-01", "install": "/opt/demo-api", "services": ["systemctl demo-api"], "time": "2026-10-09T21:05:07", "to_version": "0123456789 (2026-09-10)", "user": "deploy"}
    ```
  - **Rollback** lists the backups of the installation with their time, `VERSION.md` and log line. The files of a backup come from WRM's run history or the `updates.jsonl` line; a file that did not exist before is deleted on restore. For a backup without such a record only the files in it are restored. The current files are backed up first, so a rollback can be rolled back.
- **Service restart (opt-in, off by default).** The units are the systemd / supervisor units found by the check (their unit file mentions the installation directory). Per run: **do not restart** (the installation shows *↻ restart pending*), **right after a successful update** (in the rolling order), **at a chosen time** or **after a delay**. A warning names the units and servers. Every restart is followed by a **health check** (`systemctl is-active` must say `active`, `supervisorctl status` must show `RUNNING`); an unhealthy unit stops the run. `sudo -n` is used when the SSH user is not root and may use it without a password. *Restart…* also restarts installations without an update.
- **Scheduling (maintenance windows):** *When → At a chosen time*. Scheduled runs and restarts are stored in the database, **survive a WRM restart** and can be **cancelled** (*Runs*). A restart that waits for an update is skipped if the update failed. A run is **skipped when WRM was not running at its time** for longer than `git_schedule_grace_minutes` (30). Notifications: 15 minutes before (*a scheduled run starts soon*), at the start and at the end.
- **Runs tab:** history (the last 500 runs per user) and scheduled runs with installations, versions, states and every step; *Stop after the current server* for a run that works.
- **Policies:** `git_update` (update and stamp), `git_upgrade`, `git_rollback`, `git_restart` — `admins` by default, `all` or `off`. Runs are audited per installation (`git.update`, `git.upgrade`, `git.rollback`, `git.restart`, `git.stamp` with the result, files, backup and versions), and so are scheduling, cancelling and skipped runs.

### Git workspace: tab explanations

Every tab of the **Advanced** Git workspace (Overview, Services, Installations, Environments, Runs, Activity, .gitignore, Settings) shows a short plain-language description under the header and the same text as a tooltip on the tab button. The Settings window and the Admin panel show one under their tab bar too (Settings: General, Terminal, Security, Notifications, Voice & audio, Session history, AI connections, Data; Admin: Overview … File transfers). The texts are in English and Croatian (`gtd_*`, `stin_*`, `adin_*` keys). Behaviour and layout are otherwise unchanged; Simple mode keeps its own intro.

### Git workspace: Simple mode

The header of the Git workspace has a **Simple | Advanced** switch. The choice is remembered per user in this browser (`localStorage`); **Advanced** is the default and is exactly the workspace described in the other Git sections.

**Simple** is a single view for people who only want to know what is deployed and to update it. For every environment of every service it shows one card. **No manual setup is needed:** once a Git source is connected and the checker has found your services on the servers, the environments appear automatically (see *Automatic environments* below); environments defined in Advanced → *Environments* are shown as before and win over detected ones:

- **On the server**: the detected version and commit, the optional `VERSION.md` (with the checkbox next to *Check now*) and who deployed it, per destination server (or *Not installed here yet*).
- **Latest on the branch**: version, branch, commit and date of the service target.
- A status: **Up to date**, **Update available**, **Not installed**, **Mixed / modified**, **Cannot compare** or **Problem**.
- Combined filters for service, hostname, environment and status, plus searches for branch, version or commit; each card shows when its server state was compared.
- Big actions: **Install** (not installed yet), **Update** (a newer version exists), **Deploy again** (already current) and **Roll back to the previous version**.

Install, update and deploy open a plain-language review: the version change, how many files are added or changed per server, and an expandable file list with each file's status on each destination. You can choose the successfully compared servers and exclude files before confirmation. Empty selections are refused. Simple mode keeps files removed from the repository; Advanced mode lets you delete them after backup. Optional *post_deploy* and *restart* checkboxes (when allowed), an optional *different version* (tag or branch), and, for protected environments, typing the environment name are also available. Rollback lets you choose which servers to restore and shows the version now on each server and the one it returns to.

**Automatic environments.** Simple mode asks the overview for detected environments (`?auto=1`). For every service of the catalog, the installations the checker found (`git_installs`) are grouped by environment label (the tag or folder-name hint, `default` if none) into virtual environments; a production label asks for the typed environment name, as before. They are only *derived*: nothing is stored and nothing is deployed until you start an install, update or rollback, which runs through the same plan, locks, backups, permission checks and audit. A stored environment with the same name, or one that already lists the same server and folder, takes priority; conflicting or invalid derivations are left out. A notice shows how many were detected and, for users allowed `git_update`, **Save detected environments** stores them in the catalog (`POST /api/git/env/adopt`, audited as `git.env_adopted`; existing definitions are untouched). An empty Simple mode offers **Find services on my servers** (the normal check). The Advanced tabs show stored environments only.

**Servers are shown by hostname.** Wherever the Git workspace lists a server (Simple cards and dialogs, Environments, Activity, Installations, Runs), the label is the server's real hostname instead of the connection name you chose. WRM reads `hostname` over the existing SSH login during checks and deploy plans, caches it (`git_hostnames`, 6 h) and falls back to the connection's host address until it is known. Filters and requests still use the connection name.

Simple mode adds one endpoint (`POST /api/git/env/adopt`) and otherwise uses the environment overview, cell, plan, history and run endpoints of the Advanced deploy, so permissions (`deploy` update / rollback / restart), locks, backups, remembered exclusions, the audit trail and run history are the same. Settings, sources, catalog, activity, `.gitignore`, CI, schedules and other advanced controls stay in Advanced.

### Git workspace: environments, deploy plans & safe deploys

Environments are **optional**. A service without environments keeps using *Update*, *Upgrade* and *Rollback* per installation as before. An environment is a named, **ordered** list of destinations of one service, with its own rules; a deploy is reviewed as a plan, applied once, locked on the server and recorded there.

**Defining environments** (*Environments* tab → ✎, or the catalog JSON):

```json
"environments": [{
  "name": "prod",
  "destinations": [{"server": "app-01", "path": "/opt/demo-api"}, {"server": "app-02", "path": "/opt/demo-api"}],
  "confirm": true,
  "allowed_refs": ["refs/tags/v*"],
  "ignore": ["/data", "*.local"],
  "post_deploy": "./bin/migrate --yes",
  "keep_backups": 5,
  "state_dir": ""
}]
```

- `server` is the name of an SSH connection (jump hosts, vault credentials and proxies work as everywhere); paths are absolute service directories, not system directories.
- `confirm` asks to type the environment name before a deploy or rollback (always for an environment named `prod`, `production`, `prd` or `live`). `allowed_refs` limits what may be deployed (`refs/heads/main`, `refs/tags/v*`; a pattern without `refs/` matches the short branch or tag name). `ignore` adds patterns to the catalog's excludes for this environment. `post_deploy` runs in the app directory after the files — **only when it is ticked** for a deploy or rollback. `keep_backups` (1–50, default 5) deploy backups are kept per destination.
- `state_dir` (optional) moves the server-side state to `<state_dir>/<service>/<path with / as _>`; by default it is `<path>/.deploy-bak`.
- **Validation:** two destinations on the same server where one app path lies inside the other are rejected unless the outer service's excludes (or environment ignores) cover the inner path; a `state_dir` inside any app path is rejected.

**The overview** (*Environments* tab) is a service × environment table. Every cell is read **lazily, one request per cell**: per destination the deployed version and commit, who deployed it and when (from `state.json`, else `VERSION.md`), how many commits it is behind the service's target, and a lock if there is one. A cell warns when **the servers of one environment differ**.

**Deploy:** *▶ Deploy* compares every destination with the target (or another ref: `tag:v2`, a branch) and shows the **plan** per server:

- **States:** *new*, *changed* (with *changed by hand* when it matches no version of the repository, or how many versions behind), **same (CRLF/LF)** — only the line endings differ: counted separately and **sent anyway**, so the deploy normalises the line endings to the repository's —, *removed from Git* (in the repository at the deployed commit but not any more), *only on the server*, *protected*, *ignored* (with the pattern), *same* (*Show all files*).
- **Excluding files:** untick a file to leave it out of **this** run; the choice is **remembered** for the next compare with who and when (*Clear remembered exclusions*). **⊘ service** / **⊘ environment** exclude a file **permanently**: an anchored pattern with glob characters escaped (`/lib/a[[]1].py`) is written to the service's excludes or to the environment's ignore list, unless an existing pattern already covers the file; the plan is compared again.
- **Options:** delete files removed from the repository (opt-in), run `post_deploy` (opt-in, the command is shown), restart the units after each destination (opt-in), the custom check command.
- **Plan errors and warnings:** excluding (or not deleting) something the branch turns from a directory into a file or back is an error; replacing a symlink on the server, files changed by hand, a missing path (**the first deploy creates the path and its parents**) and a lock are warnings.
- Every destination plan has a **fingerprint** of what was compared (the server files with their hashes, the current deploy, the target commit). A plan can be applied **once**; a new deploy needs a new compare.
- **Dry run** uses exactly the options of the real deploy, takes **no lock**, writes **nothing** and needs no typed confirmation; the run log lists what would be added, changed, deleted and run. *Back to the plan* returns to the same plan.

**Per destination, in order** (the run's log refreshes about every second):

1. **Lock:** `mkdir <state>/.lock` (atomic) with an owner file — deploy id, WRM user, WRM host and the **server's** time. A lock held by someone else stops the deploy; a deploy releases **only its own** lock (the owner file must name its deploy id).
2. **The plan again under the lock:** another fingerprint stops the deploy before anything is written (*compare again*).
3. **Transfer:** the files (and `VERSION.md`) as **one tar stream** into `<path>/.wrm-incoming-<id>` (timeout at least 1 hour), verified by hash. An **interrupted transfer** is recorded as **partial** with what had really arrived (removed again); nothing in the installation changes and no new current state is written.
4. **Backup** of what is replaced or deleted to `<state>/<id>/` (the existing backup layout), then deletes and renames (mode and owner of replaced files stay; directories left empty by deletes are removed and remembered with their mode and owner), checks (`py_compile`, `node --check`, `sh -n`, the custom command) and an **automatic restore** on failure.
5. **State:** `deploys/<id>.json` (the manifest: added, changed and deleted files, removed directories, the previous state), `state.json` (`current` and `previous`), the `updates.jsonl` line, `post_deploy` when chosen, then a **DEPLOY** entry in `history.jsonl` with the previous state and the lists of new, changed and deleted files (at most 500 names per kind, plus the real counts). The oldest backups beyond `keep_backups` are removed.
6. A failure stops the run: the remaining destinations are not started. A **failed `post_deploy`** is recorded with a note — the files are already on the server and the new state is current.

**History** (*🕘 History*) merges `history.jsonl` of every destination (one row per destination) with the file lists in an expandable column. **Rollback** works per deploy id on the chosen destinations (default: every destination where it is the latest), **in reverse destination order**:

- Under the lock it checks that this deploy is **still the latest** on the destination and that its backup exists.
- Files the deploy **added** are **moved** to `<state>/backups/rollback-<id>/` (never deleted); the **current versions** of changed files are kept there too, then the backed-up versions come back atomically; deleted files come back; **removed directories are re-created with their mode and owner**.
- **Nothing is done through a symlink** on the server: such items are skipped and the rollback is marked **incomplete** (the state does not change; fix the server and roll back again).
- Then `post_deploy` (when ticked), the stored previous state becomes current again, and a **ROLLBACK** entry with `rolled_back=<id>` is written. The last 5 rollback backups are kept. A dry run shows what a rollback would do.

**Stale locks:** a lock older than max(30 minutes, the transfer timeout), measured by the server's clock, is *stale*. The plan offers *Remove the stale lock* after a confirmation; one server command checks again that it is the same lock (owner id) and still stale before it removes it (audited as `git.lock_removed`).

**🩺 Doctor** checks every destination: SSH login, a clean non-interactive shell (no banner or rc output before the commands), the SSH user (a warning for `root`), the app directory (writable; a missing one is OK when its nearest existing parent is writable), the state directory, unreadable subdirectories, signs of another deploy method (`.git`, `.svn`, `.hg`, `releases` / `current`, a symlinked app path), a path that looks like a public web root, `sha256sum`, `rsync` and `tar` with their versions, and the lock.

Environment deploys and rollbacks are ordinary runs: they appear on the *Runs* tab, can be stopped after the current destination, send the run notifications (not for dry runs) and are audited per destination (`git.update` / `git.upgrade` / `git.rollback` with `env`, `deploy_id`, `dry_run`, `partial`, `post_deploy`).

### Git workspace: activity, deploy history & what is where

The *Activity* tab answers *who changed what on which branch, who deployed what where, and what runs where now*. It has three views, each with its own filters and a **⬇ CSV** export of exactly what the filters show (UTF-8 with a byte order mark for spreadsheets; values that a spreadsheet would run as a formula are prefixed with `'`).

**Git activity** (per service, from the Git source of its target):

- **GitLab:** project events with `action=pushed` (every branch and tag: who pushed, how many commits, from → to) and the commits of the listed branches. **GitHub:** the commits of the listed branches and, where the token allows it, the repository activity (pushes, force pushes, branch creation and deletion, merges). **Gitea:** the commits of the listed branches.
- **Branches:** without a chosen branch, the commits of the service's branch, the target's branch, the default branch, the catalog's `fallback_branches` and the branches of the environments' `allowed_refs` are listed (at most 6). Pick any branch of the project in the filter. A commit on several listed branches appears once, with its branches.
- **Filters:** branch, author (part of the name, user name or e-mail) and dates (default: the last 30 days, at most 366). **Per author** (commits, pushes, branches, last activity) and **per branch** (commits, pushes, authors, last activity, a link to the branch's commits) summaries follow the filters; click a row to filter by it. Each commit links to its commit page, each push to the compare page of its range.
- **API limits:** listings follow the provider's next links up to 10 pages each and stop early when the provider reports that 5 or fewer calls are left; a cut listing says so (with the time calls are possible again when the provider tells it). A rate-limited request (HTTP 429, or 403 with no calls left) becomes a note instead of an error. Results are cached per user, service, branch and dates for 3 minutes (*↻ Refresh* reads again); the author filter works on the cached listing.

**Deploy history:** the `history.jsonl` of every destination of every environment (deploys and rollbacks, one row per destination, read over SSH like the environment cells, **one request per service and environment, three at a time**) merged with the WRM runs (update, upgrade, rollback, install, transfer) of installations without environments — environment runs are left out there because their destinations keep the history. Filters: service, environment, server, action (deploy / rollback / update / upgrade / install / transfer), who, branch, version or commit, dates. Every row shows the result, the version before, the commit (linked) and the per-file lists (new, changed, deleted, excluded, restored, moved aside …) in an expandable column.

**What is where:** per service, environment and server the branch, commit (linked) and version that runs there, who deployed it and when (from `state.json`, else `VERSION.md`), and **how many commits it is behind the head of its branch**, linked to the compare page of those commits. A tag deploy or a `VERSION.md` without a branch counts against the service's branch. Servers of one environment whose commit and version differ from the others are **highlighted** (*differs*). Installations without environments are listed from their last check (no SSH). Cells load lazily like the *Environments* tab; head and compare answers are cached for 2 minutes.

Policies: the activity needs only the Git workspace (`git_enabled`); the deploy history from the servers and the matrix need `git_checks` (WRM's own records are shown without it). Tokens never reach the browser.

### Git workspace: new servers (install & transfer)

Two wizards set up a service where it does not run yet. Both are runs (they appear on the *Runs* tab with every step), start right away and work over SSH with POSIX tools plus `tar`.

- **Install…** (*Installations* tab):
  1. **Target server:** any SSH connection.
  2. **Services**, each at a version: its target (as in the catalog), another branch or tag (`main`, `tag:v2`; needs a GitLab / GitHub source) or an imported **offline bundle** that contains it.
  3. **Target directory** per service, suggested from the server roots (`/opt/<service>`), and an environment label. System directories (`/etc`, `/usr`, `/opt` itself, …) are refused.
  4. **Pre-checks** on the target: free disk space (the files plus 10 %), a writable directory (or the nearest existing parent), `tar`, the `python3` / `node` versions when the service has `.py` / `.js` files (a missing tool is a warning: its checks are skipped), and an **existing installation** (files in the directory) — refused unless you tick *Replace it*; the replaced files and `VERSION.md` are then backed up to `.deploy-bak/` first.
  5. **Per-host files.** WRM writes the files of the ref **without the protected ones** and offers every protected file to fill:
     - **From a template** in the repository: `<name>.example`, `.sample`, `.template`, `.tmpl`, `.tpl`, `.dist`, `.default` (also `settings.example.py` → `settings.py`, `.env.example` → `.env`), or the protected file itself when the repository has it. Its **placeholders** (`{{ name }}`, `${NAME}` / `${NAME:-default}`, `__NAME__`, `@NAME@`, `<NAME>`) and **`key = value` / `key: value` lines** (INI keys as `section.key`, quotes kept) become form fields with the template's defaults; names that look secret are password fields. A field can take a **credential of the vault** (its password or user name; only credentials whose host list allows the target server). Placeholders left empty stay in the file (the run notes them).
     - **Copied** from another installation of the same service (any server), or **typed** by hand, or **left out**.
     - Filled files get mode `640`. Typed values and contents are **never stored** with the run; vault values are read on the server side only.
  6. Optionally a **custom check** command (as for updates).
  7. Optionally a **service unit** (opt-in, with a warning): a **systemd** unit (`/etc/systemd/system/<name>.service`: `User=`, `WorkingDirectory=`, `ExecStart=`, `Restart=on-failure`, `daemon-reload` and optionally `enable`) or a **supervisor** program (`/etc/supervisor/conf.d/<name>.conf` or `/etc/supervisord.d/<name>.ini`, then `supervisorctl reread`). It is written as root or with `sudo -n`, never over an existing file. WRM does not test the command.
  8. Optionally **start** it after the install (policy `git_restart`): the units that mention the directory are restarted and health-checked, as after an update. Otherwise the installation shows *↻ restart pending*.
- **What a run does:** the contents (Git API or bundle, and the filled per-host files) travel as **one tar stream** into a staging directory inside the target (`.wrm-incoming-<run>`), are **verified by hash**, then moved into place by rename; the language checks and the custom check run; any failure **rolls back** (replaced files from the backup, new files and directories removed). Then `VERSION.md` (as an update writes it) and the `updates.jsonl` line, the installation is **registered** (as added by hand, so discovery keeps it) and compared, and the unit is created.
- **Transfer…** (an installation, *Installations* tab or its details): copies it to another server or directory **with its per-host configuration**, but **without** logs (`log/`, `logs/`, `*.log`, `*.log.N`, `updates.jsonl`), `.deploy-bak`, caches (`__pycache__`, `*.pyc`, `.pytest_cache`), the catalog's `ignore_dirs`, backup-looking paths (a backup word as a directory or after the first part of a file name: `data_BKP/`, `run.py.bak`, `config_old.ini`) and the usual prunes (`.git`, `node_modules`, `venv`, `.venv` — recreate them on the target). The wizard lists what stays behind and the source's units (they are not copied; create one in the wizard). The files stream from server A through WRM straight into server B (`tar -c` → `tar -x`, nothing is kept on WRM's disk), with the same pre-checks, overwrite confirmation, backup, verification, checks and rollback; `VERSION.md` gets the new host and user.
- **Confirmation:** a summary; production targets (tag `env:prod`, or a production environment label) and overwrites need the **server name typed**.
- **Policies:** `git_install` and `git_transfer` — `admins` by default, `all` or `off`. Audit `git.install` / `git.transfer` per installation (result, files, backup, versions, source, the new installation). Notifications as for other runs (*started*, *succeeded*, *failed*).

### Git workspace: .gitignore helper

The **.gitignore** tab of the Git workspace builds the `.gitignore` of a service's repository from what the checks found. Pick the service; WRM reads the head of its branch through the API (trees and files are cached like everything else) and shows:

- **Files only on servers** — the files in state *extra* from the latest checks of every installation of the service, with their **size** and the **servers** they were seen on, and a suggested pattern: a known directory (`logs/`, `tmp/`, `cache/`, `venv/`, …), a known extension (`*.log`, `*.pyc`, `*.bak`, `*.sqlite`, …) or the file itself (`/local.txt`).
- **Standard patterns** per stack — Python, Node, Go, Java, Docker, IDE files and **Logs** (`log/`, `logs/`, `*.log`, `*.log.*`; pre-selected when the repository holds log files, which also get a warning). Stacks found in the repository tree (`requirements.txt`, `*.py`, `package.json`, `go.mod`, `pom.xml`, `Dockerfile`, …) are pre-selected.
- The service's **protected globs** (per-host files), pre-selected, and a box for more patterns.
- **Warnings** about committed files that look like secrets (`.env`, `*.pem`, `*.key`, `*credentials*`, `*secret*`, `id_rsa*`, …) or match the protected globs (per-host configuration such as `config.ini`), with the advice to commit a **template** instead (`config.example.ini`, `.env.example` — the install wizard fills those), add the file to `.gitignore` and remove it with `git rm --cached`.
- The service's **exclude / protected lists** of the catalog, editable on the same screen.
- The **current `.gitignore`** (in the service's subdirectory, e.g. `linux/.gitignore`).

**Preview** shows the result as a diff against the current file: only patterns it does not have yet are appended, under a dated comment, with the file's line endings. The output is a **download** by default. **Create merge request…** (GitLab) / **Create pull request…** (GitHub) is a separate, explicit choice: it needs a **write token** on the Git source (optional, encrypted, used for nothing else — the read token stays read-only) and the policy `git_gitignore_mr` (`admins` by default). The confirmation names the repository, and its name must be typed. WRM then creates a branch `wrm/gitignore-<service>-<time>` from the head it read, commits the file and opens the request against the service's branch. Audit `git.gitignore_mr` (repository, branch, number of patterns, the link or the error). WRM never writes to a Git server on its own.

### Git workspace: CI integration (optional)

WRM does not need Jenkins or GitLab CI; each of these is opt-in.

- **Incoming webhook per Git source** (*Settings → Git sources → Webhook…*): turning it on shows the URL (`https://<wrm>/api/hooks/git/<id>`) and a secret **once** (stored encrypted; *New secret* replaces it). A delivery starts an **immediate check** of the affected services — their targets are refreshed and their installations compared — instead of waiting for the interval, with the usual notifications.
  - **GitLab** push, tag push and release events: the secret as *Secret token* (`X-Gitlab-Token`).
  - **GitHub** push and release events: the secret signs the body (`X-Hub-Signature-256`, HMAC-SHA256); `ping` is answered.
  - **Generic POST** (Jenkins, any CI): the header `X-WRM-Token: <secret>`, or a signature `X-WRM-Signature: sha256=<HMAC of "<timestamp>.<body>">` with `X-WRM-Timestamp` (unix seconds, at most 5 minutes off). The body may name `{"project": "group/name"}` or `{"services": ["name"]}`; without one, all services are checked.
  - The services are those whose catalog project is the event's project. Deliveries are **rate-limited** (30 per minute per hook and per client address), **audited** (`git.webhook`, `git.webhook_rejected` with the reason) and **replays are refused** where the provider sends a delivery ID (`X-GitHub-Delivery`, which GitHub deliveries must have, `X-Gitlab-Event-UUID`, `X-WRM-Delivery`) or signs the delivery (GitHub, the generic signature). WRM remembers both for 24 hours, until it restarts; only the generic signature has a time of its own. Deliveries that arrive during a check are merged into the next one. The owner of the source needs the `git_checks` policy.
- **Bundles from CI artifacts** (*Settings → Bundles from CI artifacts*): a URL of a bundle `.tar.gz` — the GitLab job artifacts API (`…/api/v4/projects/<id>/jobs/artifacts/<ref>/raw/bundle.tar.gz?job=<job>` with `PRIVATE-TOKEN`), a Jenkins artifact URL (`…/lastSuccessfulBuild/artifact/bundle.tar.gz` with `Authorization: Basic user:token`, encoded by WRM) or any HTTPS URL — with an optional **auth header** (encrypted, never shown again), fetched **by hand** (*Fetch now*) or **every N minutes**. A changed file is imported as an offline bundle (the feed keeps only its newest one); an unchanged one is skipped. Audit `git.bundle_fetched` / `git.bundle_fetch_failed`.
- **Deploy method "CI pipeline" per service** (the service's *Edit* dialog, policy `git_update`): for services that are built and deployed elsewhere.
  - **Jenkins job:** the job URL, a user and API token (or the job's *trigger builds remotely* token without a user). *Update* / *Upgrade* calls `buildWithParameters` with `server` (the connection's host), `install_path` and `version` (the target version), then follows the queue item and the build until it ends (`SUCCESS` succeeds; `FAILURE`, `UNSTABLE`, `ABORTED` fail the run).
  - **GitLab pipeline:** the GitLab address (default: the Git source), the project (default: the service's project), the branch (default: the target's branch) and a **pipeline trigger token**; the variables are `server`, `install_path` and `version`. The status is read with the read token of the GitLab source on the same host.
  - The run goes through the **same plan, confirmation (production: the server name typed), policies and audit** (`git.update` / `git.upgrade` with `via: ci`, the link and the result) as a normal update. No files are written; the run history shows the CI status and a link. Afterwards WRM compares the installation again when it can log in. *Stop* stops waiting (the job keeps running in CI).

### Help and the help AI

**?** in the top bar, **F1** (a terminal with the focus keeps F1) or *Help* in the account menu opens Help on the side; WRM keeps working next to it.

- **Articles:** one per feature, in English and Croatian (`remote-manager/help/en|hr/*.md`, built into the binary; index on GitHub: [docs/HELP.md](docs/HELP.md)). The same articles, with a screenshot of every feature in English and Croatian, make up the [wiki](https://github.com/vedranius/web-browser-RDM-public/wiki), rebuilt automatically on every release. *Topics* lists them by section, the article about the dialog you have open comes first, and search works with or without č, ć, š, ž, đ.
- **⌖ Pick:** click a button, dialog or window, or drag a frame around an area; Help shows the articles about it and gives the help AI its title, place and visible text (never form values) as context.
- **Help AI:** answers from the articles with menu paths and steps (policy `ai_help`: same as the AI assistant by default, or off / admins / all). It never runs anything. When you ask it to do something it offers up to four buttons, each saying exactly what it does: open a part of WRM, open *New connection* filled in, open a saved connection, open a connection with the AI assistant and its prompt filled in (you send it), or, for administrators, change one setting (asked again with old and new value, through the normal settings API). Questions are audited as `help.ask` without their text.
- **Error messages** have a **?** that opens Help with the error.
- **🧭 Set up AI** (*Settings → AI assistant*, Help): one page with a light per step (AI policy, an AI service, help AI, AI apps) and a button for what is missing.
- **AI apps over MCP** get the read-only tool `wrm_help` (search, read an article, list articles).

### AI assistant

Use the top **AI** button or **Settings → AI assistant** to inspect effective account permission, provider availability and setup blockers. SSH and SSH-backed SFTP windows have an AI button; if access is disabled it opens the diagnostic view. Enabling/disabling policy refreshes open browsers, including after event-bus reconnect. A successful provider test confirms connectivity, and the setup result separately shows whether the account can use the assistant. Terminal AI does not depend on MCP settings.

An AI assistant in a panel **next to the terminal** (also from the file manager). Click **AI** in the title bar of an SSH terminal or file manager window, choose the provider, model and mode, and ask in plain language: *why is nginx failing?*, *free some disk space*, *raise the worker count*. The assistant explains every step and works only through WRM:

**Position and size (desktop):** the panel can be **docked** left, right, top or bottom with the ◧ ⬒ ⬓ ◨ buttons, shown as a **floating window** with ❐, **expanded** over the whole terminal window with ⛶ (or a double-click on the title bar; press again to restore) and **resized** by dragging its inner edge (the corner when floating). Drag the title bar to move it; a docked panel then starts floating. The terminal shrinks beside a docked panel and is refitted. Dock, size and floating position are remembered per user in the browser (`localStorage` key `wrm_ai_win_<user id>`). On compact windows (up to 760 px wide, e.g. phones) the panel keeps its full-window layout and these buttons are hidden.

- **The model never gets a shell.** It can only call WRM's tools: `system_info`, `read_file` (size-limited), `list_directory`, `tail_log`, `find_logs`, `read_log`, `search_logs` (grep over every discovered log), `journal` (journalctl), `service_status`, `list_packages`, `processes`, `disk_usage`, `network_status`, `run_command`, `write_file` and `edit_file`. Every call goes through the **permission engine on the server**, which decides; WRM runs the result over its own SSH connection to that server (jump hosts, proxies and vault logins as for the terminal). On **Windows servers** (RDP connections with *PowerShell remoting for AI* switched on) the tools are `win_system_info`, `win_event_log`, `win_services`, `win_disks`, `win_processes`, `win_network`, `win_files`, `win_security_check` and `run_powershell`, run over WinRM with the RDP connection's login under the same engine ([details](remote-manager/help/en/ai-windows.md)).
- **Three modes per session** (the panel shows the current one; WRM's side of the policy decides):

| Mode | What happens |
|---|---|
| **Read-only** | The read tools and commands the **read-only classifier** accepts (`systemctl status`, `journalctl -u …`, `df`, `ss -tulpn`, `dpkg -l`, `grep … /var/log/…`, pipes of such commands …). Anything that is not clearly read-only — unknown commands, options WRM does not know for a command, redirections, `$( … )`, `sed -i`, `find -delete`, `systemctl restart` — is refused. File edits are not even offered to the model. |
| **Ask before every change** | Reads run directly. Every command that changes something and every file edit becomes a **pending approval** in the panel: the exact command (you can **edit** it before approving) or a **unified diff** (you can edit the new content). Approve or deny with an optional note; an approval that is not answered in time (`ai_approval_timeout_seconds`) is **denied**. A file is written only if it did not change since the diff was made. |
| **Automatic within limits** | Only after an explicit opt-in for this session: an **allow list** and a **deny list** of command patterns (`systemctl restart nginx`, `apt-get install -y *`) and file paths (`/etc/nginx/**`), a **time limit** and a **maximum number of actions** (both capped by policy). Matching changes run without asking; the deny list refuses (for files also deleting, moving and changing their rights); everything else, and everything after the limits, asks again. When the time is over the session falls back to *ask*. An allow list of `*` allows every command, also chains, variables and redirections (still not the blocked or denied ones). AI connections (MCP) can choose **no time or action limit** instead: automatic until the connection expires; their action budget is stored on the connection and counted on the server across parallel calls and sessions. |

- **Always blocked, in every mode, also after an approval:** `rm -rf /` and of system directories, `mkfs` / `wipefs` / partitioning, `dd` to disks, fork bombs, stopping or killing the SSH server, flushing the firewall, killing PID 1, stopping the audit, `crontab -r`, WRM's own account recovery (`wrm -reset-password`, `-reset-2fa`, `-lockdown`), deleting or locking root, writing to `/etc/shadow`, `/etc/passwd`, sudoers, `/boot`, raw disks or `authorized_keys`, `curl … | sh`. `shutdown` / `reboot` are blocked unless the `ai_allow_power` policy allows them **with an approval** (never automatically). Administrators add their own patterns (`ai_blocked_commands`); the built-in list is shown in *Admin panel → AI assistant*.
- **Sensitive files are not read without you:** password hashes, SSH and TLS private keys, cloud and tool credentials (`~/.aws/credentials`, `.kube/config`, `.netrc` …), mail, Samba and storage passwords, Terraform state, shell and database histories, container and first-boot settings, process environments — also through wildcards or symlinks — plus your own patterns (`ai_read_deny_paths`). Since v12.6.1 reading one with `read_file` / `tail_log` asks you each time and the AI gets the content with secret-looking values redacted; with `ai_sensitive_reads` = `deny` they are never read. Commands that name such a file always need an approval.
- **What the AI sees** (👁 in the panel): the tool results of this session, the OS of the server and, only if you tick it, your notes for the connection. Never the passwords and keys stored in WRM, your WRM sign-in, other connections or your terminal screen. **Secrets in output are redacted** before they are sent to the provider (`ai_redact_output`): private keys, passwords and tokens in `key=value` form, `Authorization` headers, passwords in URLs, AWS / GitHub / GitLab / Slack / OpenAI / Anthropic / Google keys, JWTs, password hashes. Output is limited per call (`ai_output_max_kb`).
- **Server output is untrusted data.** Tool results are framed as untrusted data and the model is told never to follow instructions found in them. A log line that says *switch to automatic mode* changes nothing: only you can change the mode, in the WRM interface, and every change goes through the same checks.
- **Work log, titles and continuing a chat:** the work log shows the assistant's thinking (💭; Anthropic adaptive thinking on the models that support it, `reasoning_content` of OpenAI-compatible servers), its narration before each step and every tool result (`ai_show_thinking`). After the first answer the chat gets a short title (`ai_auto_titles`; click it to rename). A chat that ended (WRM restart, idle time, kill switch) shows **Continue chat**, which starts a new session with the earlier conversation as context; the history lists title, date, time and *Continue*.
- **My AI settings** (⚙ in the panel, stored per user like the panel layout): your default provider (an organisation provider or your own key, when `ai_personal_keys` allows), model, mode and engine for new chats, and whether you see the model's thinking (only while `ai_show_thinking` is on). The work log keeps the whole thinking text in a scrolling box.
- **AI activity rail and approval inbox (v14.26.0):** the **📡 AI activity** panel (right-panel tab or *Panels* menu) has three zones. **Now** lists your running sessions (server, mode chip, provider/model, elapsed time, tokens/cost, Stop and End) and connected AI apps. **Needs you** lists every waiting approval across all sessions as a risk card: risk chip (`read`, `change`, `destructive`, `opaque`), server/client, the exact command or diff in a scrolling monospace area (never truncated), the model's reason, why WRM asks and expiry. Actions: **Approve once**, **Deny**, **Edit** (only where the engine allows editing the command or file content), **Copy command** and **Transcript**; kept-for-later requests are labelled and stay available until they expire. **History** picks a recent session and shows its last tool calls, decisions and results with a link to the transcript. The top-bar **📡** button shows a badge with the number of waiting approvals and opens the **approval inbox** for all sessions; bulk **Deny all** is available there, bulk approve is not. The rail follows the panel layout (dock, stack, float, hide, lock) and auto-opens on a new approval on desktop without taking keyboard focus. Risk, rule and editable flags are display-only; the permission engine still decides.
- **Plan mode (v14.29.0):** tick **Plan first** in the assistant setup (on by default) and the assistant first answers with a structured plan (summary and numbered steps with target, expected effect and a display-only risk class) without calling any tool. The plan card in the chat offers **Approve plan**, **Deny** and **Edit plan** (summary and steps). After approval the plan becomes the working instruction and the assistant executes it step by step through the normal tools: every change still follows the session mode and asks for approval, and destructive rules and step-up stay in force — a plan approval never auto-approves a tool call. A denied, cancelled or expired plan runs nothing. Available in the assistant panel (not for the log/file assistants, MCP apps or OpenCode); API `POST /api/ai/sessions/{id}/plan`, events `plan_required` / `plan_resolved`.
- **Stop and kill:** ■ *Stop* cancels the running request and command; ⏻ ends the session. Administrators end one session, all sessions of a user, or every session (*Stop every AI session now*), turn the assistant off for a user, or turn on the **kill switch** (`ai_kill_switch`, also `WRM_AI_KILL_SWITCH=1`), which ends everything and blocks new sessions. Five different blocked destructive commands of one user within two minutes turn AI off for **that user** and alert the administrators (turn it on again in *Admin panel → AI assistant*); when it happens to three users within ten minutes, WRM turns on the kill switch. An **✦ AI** badge on the window shows that a session is active.
- **Providers:** the **Anthropic API** (the latest Claude models, e.g. `claude-opus-5-5`, `claude-sonnet-5-5`, `claude-haiku-5-5`; an optional gateway base URL), the **OpenAI API**, **Azure OpenAI** (deployment + api-version, or the v1 API), **AWS Bedrock** (the Converse API with SigV4 access keys or a Bedrock API key, or the Messages API endpoint with an API key; model IDs such as `anthropic.claude-opus-5-5`), **Google Vertex AI** (Claude through `rawPredict`, or the OpenAI-compatible endpoint, with a service account key) **OpenCode Zen** (pay-as-you-go: free models without a key, every model with an OpenCode account's key), **OpenCode Go** (the Go subscription key; see [OpenCode Zen, Go, agents and helper models](#opencode-zen-go-agents-and-helper-models)) and any **OpenAI-compatible** base URL (Ollama, vLLM, LM Studio …). Responses are streamed; tokens and the estimated cost are counted per request (built-in list prices for Anthropic models, your own prices for others); requests time out and are cancelled with *Stop*.
- **Model lists:** after a passing test the wizard connects to the service and adds every model it offers (every installed model for Ollama and other OpenAI-compatible servers); **⟳ Models** in the list of services does it again (`POST …/ai/providers/{id}/models/sync`, audited as `ai.provider_models_synced`). *Allowed models* (`ai_models`) still limits what users see.
- **Keys:** the organisation's providers are managed by administrators (*Admin panel → AI assistant → Organisation providers*); personal keys (*🔑 My API keys* in the panel) only when `ai_personal_keys` allows them. Keys are encrypted at rest and **never sent to the browser**; *Test* sends one tiny request.
- **Consumer subscriptions do not work here:** Claude.ai and ChatGPT chat subscriptions cannot be used by third-party applications as an API. Use an API key (or your company's gateway) for this panel — or let the chat app itself connect to WRM over MCP: see [AI desktop apps (MCP)](#ai-desktop-apps-mcp).
- **Shared connections:** the assistant can be used on a shared connection by signed-in users whose role allows terminals and file changes (*Operator* and up); their notes are not shared.

**Admin policies** (*Admin panel → AI assistant*): who may use it (`ai_assistant`), the allowed modes (`ai_modes`) and **mode rules per tag, folder, connection or host** — the **most restrictive** matching rule wins, e.g. `[{"match":"tag","value":"prod","modes":["read_only"]}, {"match":"folder","value":"Staging","modes":["read_only","ask"]}]` — the default mode, providers and models (`ai_provider_kinds`, `ai_models`), personal keys, redaction, sharing notes, the approval timeout, the automatic mode's maximum time and actions, power commands, extra blocked commands and unreadable files, the command time limit, the output limit, the steps per request, the idle timeout and the **transcript retention** (`ai_transcript_retention_days`). A running session follows a policy change at its next tool call.

**Audit and transcripts:** every AI request (provider, model, tokens, cost), every tool call with its inputs and its (redacted) output, every approval and denial with who and when, mode changes, stops and kills are audit events (`ai.*`) linked to the connection. The session transcript (redacted) is kept for `ai_transcript_retention_days` and shown to its user (🕘 in the panel) and to administrators (*Admin panel → AI assistant → Transcript*); it is also **recorded like a terminal session** (*Sessions & recordings*, marked ✦ AI, with replay).

### OpenCode Zen, Go, agents and helper models

[OpenCode](https://opencode.ai) is an open-source coding agent (MIT licence) with two model gateways, **OpenCode Zen** (pay-as-you-go) and **OpenCode Go** (a monthly subscription). WRM uses both, in independent parts. Everything stays visible: what runs, which model got what, tokens and cost.

**1. OpenCode Zen as a provider.** Add it in *Admin panel → AI assistant → Organisation providers* (for everyone), or as a personal key under *🔑 My API keys* when `ai_personal_keys` allows it; the provider wizard has an **OpenCode Zen** preset.
- **Without a key** WRM offers only the **free models** (it sends OpenCode's public key, as OpenCode's own client does). Nothing else is needed.
- **With a key** from your OpenCode account (*opencode.ai/auth* → API keys) every model of the account is available, billed by OpenCode.
- The model list comes from OpenCode's public catalog (`models.dev`): names, prices, context size and which API each model speaks. Models that only work over OpenAI's Responses API or Google's API are refused with a clear message; choose another one.

**OpenCode Go.** Go is a subscription with included monthly usage, not a Console balance. A Go key is only accepted by Go's endpoints, so using it as an OpenCode Zen provider makes Console answer *insufficient funds*. Add the separate **OpenCode Go (subscription key)** provider with the key from *opencode.ai/console/go*:
- WRM sends the key to `https://opencode.ai/inference/go/...`, with Chat Completions or Anthropic Messages chosen per model (Qwen and MiniMax M3 use Messages on Go even where the Zen catalog says chat), and a stable `x-opencode-session` per conversation.
- **Load models** asks Go for its current list; if the list cannot be reached, the documented models are offered. Models that only work over OpenAI Responses or Google Gemini are left out.
- The **OpenCode agent** engine accepts the same provider and runs `opencode-go/<model>`; no Zen balance is involved.

**2. Helper models (delegation).** With `ai_delegate` on, the assistant may hand a self-contained text job to a helper model: summarise a long log, classify, explain an error, draft a snippet or some code. The helper gets only the text the assistant passes, with secrets redacted and at most `ai_delegate_max_kb`; it has **no tools** and cannot touch a server.
- **Automatic choice:** with `ai_delegate_models` empty WRM uses the whole catalog of the provider in `ai_delegate_provider` and picks per job: free models first, then coding and reasoning models for code and drafts, reasoning models for explanations, large-context and fast models for summaries. If a model fails, WRM tries the next one (at most three). A list of models narrows the choice.
- **Data-use labels** on every model, in the admin list, the assistant setup and each delegation card: 🛡 *zero retention*, ⚠ *may use prompts for training*, ❔ *unknown terms* (treated like ⚠), 💳 *paid*, 🔑 *your own provider*. The labels follow OpenCode's published terms for its free models.
- **Training is off by default.** Models marked ⚠ or ❔ are only used when allowed: `ai_delegate_training` = `user` (default) lets each user switch them all on for themselves in the assistant setup (*Helper models* → *Also use free models that may use my prompts for training*), `all` allows them for everyone, `off` never.
- Each delegation is a card in the chat (task, model, label, size, tokens, cost), part of the transcript and audited (`ai.delegated`, `ai.delegate_result`, `ai.delegate_denied`; a user's training choice `ai.delegate_training`).

**3. OpenCode agents.** In the assistant setup choose **Engine → OpenCode agent** and an agent: **build** does the work, **plan** looks and plans. The WRM mode (read-only, ask, automatic) applies as for the WRM assistant and is fixed for the session.
- **Installed by WRM, once.** *Admin panel → AI assistant → OpenCode agents* shows the state. **Download and install** asks for confirmation, then downloads the official package for the WRM host from the npm registry (`ai_opencode_registry`, an HTTPS mirror also works), checks its **sha512** against the registry, unpacks only the `opencode` binary into `<DB>.opencode/bin/<version>/` and runs `--version`. The log is shown live; who installed which version is recorded and audited (`opencode.install_started`, `opencode.installed`). Or point `ai_opencode_path` at an OpenCode binary you installed yourself.
- **How it runs:** one `opencode serve` process per session on `127.0.0.1`, in its own folder under `<DB>.opencode/run/`, with a configuration WRM writes: one provider (OpenCode Zen, Anthropic, OpenAI or OpenAI-compatible providers of WRM; the key is passed in the process environment, never written to disk), **all of OpenCode's own tools switched off** (shell, file read and edit, web fetch and search, LSP, questions) and **WRM as its only tool server** (MCP over a loopback-only listener). The process gets a minimal environment without WRM's variables.
- **It works through WRM.** The agent uses WRM's server tools in a WRM session opened for it, so every command and file edit goes through WRM's permission engine and appears in the chat with the same **approval cards**; nothing changes on a server without your approval unless full access is on. OpenCode's own steps are shown too. If OpenCode asks for a permission or a question, WRM refuses it and audits `ai.opencode_refused`.
- **Option: OpenCode's own tools in a Docker sandbox** (`ai_opencode_sandbox` = `admins` or `all`; `off` by default). The setup then offers **🐳 OpenCode's own tools, in a Docker sandbox**. The agent runs in a container on the WRM host and may use its shell, file and web tools there, for scratch work such as scripts, parsing output it got through WRM, or downloads; servers are still reached only through WRM's tools.
  - **Every use asks:** OpenCode's `bash`, file changes and `webfetch` are set to *ask*, and each request is a WRM approval card with the exact command, the diff (secrets redacted) or the URL. It cannot be edited: approve it once or refuse it, with an optional note. No mode, full access included, approves it automatically. Reading files inside the sandbox folder needs no approval; any other permission is refused.
  - **The container:** image `ai_opencode_sandbox_image` (default `debian:stable-slim`; any image with a shell), WRM's own user ID, no capabilities, `no-new-privileges`, read-only root file system, `/tmp` as tmpfs, 2 GB memory, 2 CPUs, 512 processes. Only the session's folder is mounted (`/work`, working folder `/work/work`) plus the OpenCode binary read-only; OpenCode's port is published on `127.0.0.1` only. Containers are labelled per WRM installation and removed when the session ends, when WRM stops and after a crash on the next start.
  - **Setup:** Docker on the WRM host (Linux engine or Docker Desktop with Linux containers; Medium's step 2 can install it) and WRM not running in a container itself. *Download and install* then also fetches the Linux build of OpenCode for the Docker server (sha512-checked), pulls the image and runs OpenCode once in it; the admin page shows *Docker sandbox ready* or what is missing.
  - **Network:** the container has normal outbound network access (web fetches still ask). It reaches WRM's MCP listener through `host.docker.internal` (on Linux WRM listens on the Docker bridge gateway for this, token-protected); an AI provider on the WRM host's loopback address is forwarded to that one container. Tested with Docker Engine on Linux; Docker Desktop on Windows and macOS uses its own `host.docker.internal`.
- **Lifetime:** the session's AI connection (kind `opencode`) works only from `127.0.0.1` and only while the agent runs; ending the session, a kill, the kill switch, an idle timeout or stopping WRM stops the process and removes its folder. At most `ai_opencode_max_sessions` agents run at once; `ai_opencode` decides who may use them (`off`, `admins`, `all`).

**OpenCode on your own computer** can also use WRM as an MCP server: *Settings → AI connections → Connect an AI app → OpenCode* gives the `opencode.json` snippet (token in `WRM_MCP_TOKEN`) or the OAuth login (`opencode mcp auth wrm`).

### AI sessions

**🧠 AI sessions** (a panel; *Panels* menu) lists all of **your own** AI sessions, newest first, whatever started them: the assistant in a terminal, the log and file assistants, OpenCode agents and AI apps over MCP. Nobody else's sessions are listed, also not for administrators (they have *Admin panel → AI assistant → Transcript*).

- **Search and filters:** the search looks in the title, server, model, provider and the conversation itself; filters for kind (assistant, logs, file, OpenCode, AI app), *Live* and *Saved*.
- **Open:** the transcript (redacted, as stored) with thinking, steps, approvals and results; a live MCP session opens its live view, a live chat goes to its window.
- **Continue:** starts a new assistant chat on the same server with the earlier session as context. An MCP or OpenCode session can be continued too: its tool calls and results become the earlier context.
- **Save:** ☆ keeps a session beyond `ai_transcript_retention_days` while `ai_keep_saved_sessions` is on. **Rename** and **Export** (Markdown or JSON; audited as `ai.session_export`).

### AI desktop apps (MCP)

WRM is an **MCP server** (Model Context Protocol). AI apps that speak MCP — **Claude** (the desktop app and claude.ai), **ChatGPT** (connectors / developer mode), Claude Code and other MCP clients — can open a WRM session to a server you chose and work on it, under the same rules as the built-in assistant. The model runs in the app, on your account there; WRM never sees your chat and never needs a provider key.

**Quick start: all AI apps at once (v13.13.0).** *Settings → AI connections → 🧰 All AI apps at once* downloads one script for the computer where your AI apps run (`wrm-setup-all.ps1` for Windows, `wrm-setup-all.sh` for Linux and macOS). Run it there:

```sh
# Windows (in the folder with the file)
powershell -ExecutionPolicy Bypass -File .\wrm-setup-all.ps1
# Linux / macOS
sh wrm-setup-all.sh
```

It opens WRM in the browser, where you sign in and choose the servers, the mode, the scopes and the lifetime (the normal OAuth consent dialog), saves the connection once in `~/.wrm/mcp.json` and adds WRM to every AI app it finds: **Claude Code** (as the WRM PRO plugin), the **Claude app** (`claude_desktop_config.json`, chat and Cowork), **Codex CLI**, **Gemini CLI**, **VS Code**, **Cursor**, **Windsurf** and **OpenCode**. Files it changes are copied to `<file>.wrm-backup-<time>` first; apps it does not find are listed as skipped. All of them start the same small bridge (`~/.wrm/wrm-mcp.js`) with the saved connection, so when the access expires, `wrm_connect` in any one of them signs in again for all. The script holds this WRM's address and the bridge, never a token; with `WRM_MCP_TOKEN` set it uses that token instead of the browser sign-in. It needs Node.js 18 or later. `POST /api/mcp/setup-all` builds it; downloads are audited (`mcp.setup_script`).

**Quick start for the Claude app and Claude Code: the WRM PRO plugin.** This repository is a plugin marketplace. The plugin needs **no settings**:

- **Claude app** (desktop or claude.ai): *Customize → Plugins → Add → Add marketplace* → `vedranius/web-browser-rdm-public` (in lowercase) → **WRM PRO** → *Install*. If adding the marketplace fails, *Add → Upload plugin* with `claude-plugin-wrm-pro.zip` from the [latest release](https://github.com/vedranius/web-browser-RDM-public/releases/latest) installs the same plugin. If it says only *Failed to add marketplace*, see [Troubleshooting](#troubleshooting).
- **Claude Code**: `claude plugin install wrm-pro --marketplace vedranius/web-browser-RDM-public`, or inside Claude Code `/plugin marketplace add vedranius/web-browser-RDM-public` and `/plugin install wrm-pro@wrm-pro`.

Then type **`/wrm-pro:wrm`** (typing `/wrm` finds it). The first time, Claude asks for the WRM address (the one you open in the browser, for example `http://192.168.1.10:8780`) and calls `wrm_connect`, which opens WRM in the browser for sign-in and approval; the token goes straight to `~/.wrm/mcp.json` on your computer, never into the chat. After that `/wrm-pro:wrm` lists your servers and everything WRM can do. The plugin's MCP server is the same bridge as the Claude Desktop extension, packed as an MCP bundle (`packaging/claude-plugin/wrm-pro/server/wrm.mcpb`) that the app runs on your computer with its built-in Node.js, so it reaches a WRM on your own network and over plain HTTP. In the Claude app the bundled server runs in Cowork; chat in the desktop app uses the extension or the setup script above (chat ignores local servers of plugins).

Plain MCP without the plugin (any Claude Code version; a token from the wizard):

```sh
claude mcp add --transport http --scope user wrm "https://wrm.example.com/mcp" \
  --header "Authorization: Bearer wrm_pat_…"
```

A local WRM (`http://localhost:8080/mcp`) works with this command **only with the token header**: Claude Code opens a sign-in page only over HTTPS. *Settings → AI connections* shows the command with your address and token after the wizard creates it, and has a **Copy** button.

> **Using a Claude or ChatGPT subscription with WRM:** consumer chat subscriptions cannot be used by other applications as an API (so the built-in assistant needs an API key). The supported way to use your Claude or ChatGPT account with WRM is the other direction: the chat app connects to WRM over MCP, as described here.

**Connect an AI app (wizard)**

*Settings → AI connections* opens with a step-by-step wizard: **1.** pick the app (Codex CLI, **Claude Desktop**, Claude Code, Gemini CLI, Cursor / VS Code / other, or claude.ai / ChatGPT through sign-in); **2.** pick the servers, how long the token is valid and what the app may do (*look only*, or *look and change with your approval* when the policy allows `ask`); **3.** copy or download the ready command or config file; **4.** press *Test*, which runs `initialize` and `tools/list` against the MCP address with the new token. The token is created by the audited `POST /api/mcp/grants` and shown once; the old form is under *Advanced*. For Codex CLI: `codex mcp add wrm --url <address> --bearer-token-env-var WRM_MCP_TOKEN`; for Claude Code: `claude mcp add --transport http wrm <address> --header "Authorization: Bearer …"`; for Gemini CLI: `gemini mcp add --transport http wrm <address> -H "Authorization: Bearer …"`.

The wizard also offers an `AGENTS.md` / `CLAUDE.md` / `GEMINI.md` text that explains to the agent that **"wrm" is the WRM PRO MCP server**; the server sends the same explanation in `instructions` during `initialize`, so clients no longer ask what *wrm* is.

**Permission messages.** If a tool is refused, WRM answers `Denied by WRM: this AI connection's scopes (…) do not allow <tool>; it needs one of: …`. This is a limit of the **AI connection** (scopes or mode), not of the server or the server account: create a new AI connection with that scope (Settings → AI connections) and reconnect. the `open_session` result lists `not_allowed` and `how_to_allow`.

**How it works**

- An **AI connection** binds **you**, the **servers** you pick (your own SSH connections), one **mode** (read-only, ask before every change, or automatic within limits), the **scopes** and a **lifetime** in hours or days (default 7 days, at most what the policy allows, by default 30 days). It is a **personal access token** you create in *Settings → AI connections*, or an **OAuth approval** you give when an app connects. Tokens are shown once and stored only as a hash; they can be revoked at any time. Creating a token, approving OAuth consent and turning on full access need step-up when `require_step_up` is on; changing or resetting your password revokes your AI connections.
- The app sees these tools: `list_connections` (the servers of the AI connection and the mode WRM applies there), `open_session` / `close_session`, and the WRM tools the scopes allow, each with the `session_id` of an open session. The default `ai_mcp_scopes` allows only `read_logs` and `run_readonly`; every other scope below is an explicit administrator choice:

| Scope | Tools | What WRM does |
|---|---|---|
| `read_logs` | `system_info`, `read_file`, `list_directory`, `tail_log`, `journal`, `service_status`, `list_packages`, `processes`, `disk_usage`, `network_status` | Reads; sensitive files (password hashes, private keys, credentials) are refused |
| `run_readonly` | `run_command`, `run_powershell` | Only commands the **read-only classifier** accepts |
| `run_with_approval` | `run_command`, `run_powershell` | Also commands that change something: each waits for **your approval** (or the automatic-mode allow list) |
| `edit_file_with_approval` | `write_file`, `edit_file` | File changes as a **unified diff** that you approve |
| `transfer` | `transfer_file` | Copies one file from one server of the AI connection to another over SFTP, after your approval; recorded in *File transfers* with size and SHA-256 |

- **Every call goes through the v12.0.0 permission engine**: the read-only classifier, the always-blocked destructive patterns, the approvals, the automatic-mode limits (per connection for MCP, counted on the server across parallel calls and sessions), the mode rules per tag / folder / connection / host (the most restrictive wins — a production server can be read-only for apps even when the AI connection allows *ask*), redaction of secrets in output, and the audit.
- **Approvals** appear in WRM as a card with **Approve**, **Deny** and **Edit** (the exact command, or the diff), on every open WRM tab of yours — and, when the app supports **MCP elicitation** and the administrator enables `ai_mcp_elicitation` (off by default), also as a question in the app for ordinary commands, edits, transfers and sensitive reads. Destructive rules, full-access refusals of them and addon/host changes can only be approved in WRM (with step-up when `require_step_up` is on); an app's "approve" for such a call is treated as a closed question and leaves the request open in WRM. Unanswered approvals are denied after `ai_approval_timeout_seconds`.
- **Server output is untrusted.** Tool results are framed as untrusted data; nothing in them, and nothing the app asks for, can change the mode or the scopes: there is no such tool, and only you change them, in WRM (by creating a new AI connection).
- **Live view:** when an app opens a session, WRM opens a panel that follows it: every tool call with the command or file and WRM's decision (*runs*, *needs your approval*, *refused by WRM*), **Approve** / **Deny** for pending approvals, the outcome, the exit code and the output. *Watch live* in the 🤖 menu reopens it; the checkbox there turns the automatic opening off for this browser. Closing a session's box does not stop the app.
- **Where the live view sits:** it is a panel of the [panel layout](#panel-layout-dock-stack-float-and-lock) (v12.6.8): drag its **🤖 AI** tab anywhere, or use the buttons in its title bar (▕ right, ▁ bottom, ⧉ floating, – hide) or *Layout* in the 🤖 menu.
  - *Right* (default): a **🤖 AI** tab next to *Sessions* and *Snippets*. The tab shows how many AI sessions are open and turns yellow while one waits for your approval; the zone keeps its own width while it shows the live view (drag its left edge).
  - *Bottom*: under the windows; drag its top edge to resize it. Several sessions sit side by side.
  - *Floating*: move it by the empty part of its tab bar, resize it by its corner.
  - *Hidden*: a *Show the AI panel* chip at the bottom left brings it back; it pulses while an approval waits.
  - The layout is stored for your account. Approval cards always pop up at the bottom right, whatever the layout. On a phone the live view is a sheet at the bottom of the screen.
- **After a refusal** (denied in WRM or in the app, or no answer within `ai_approval_timeout_seconds`) the tool result tells the AI where it was refused, **which rule made WRM ask** (the time or action limit, a command outside the allow list, ask mode, a power command) and what you can change in WRM, and to ask you whether to continue, change the command or stop, instead of retrying a variant on its own.
- **Full access (v12.6.2, modes v12.6.3):** the administrator's `ai_full_access` switch applies, depending on `ai_full_access_mode`, to every AI session (`all`, the default: the WRM AI panel and every AI connection), only to AI connections with the scope `full_access` (`connection`; the scope is offered only in this mode), or to users who turn on **Full access for my AI sessions** in *Settings → AI connections* (`user`). Then nothing is refused outright: commands on the destructive list or `ai_blocked_commands`, the connection's deny lists, power commands, protected paths and secret files (also with `ai_sensitive_reads` = `deny`) become approvals marked *FULL ACCESS*, asked every time and never automatic, even with "Allow everything". A read-only connection stays read-only and the other scopes still apply. With `ai_full_access_blocked` = `deny` (v12.6.4) the administrator's `ai_blocked_commands` stay refused even under full access. Turning the policy off restores the refusals at the next call. Approvals created by full access over a destructive rule require WRM itself, never an MCP elicitation answer, and step-up when `require_step_up` is on.
- **Approve later:** an approval nobody answers within `ai_approval_timeout_seconds`, that the app declines on its own, or that the app stops waiting for does not disappear: it stays in WRM for an hour (card, live panel, 🤖 counter). Since v13.8.0 approving it there **runs the call at once** (`ai_mcp_later_approval` = `run`, the default): the output appears in the live view, and when the AI repeats the same call it gets that output (marked as run after your approval) instead of running it again. With `repeat` the approval only lets the identical call run once without asking when the AI repeats it. This also works after the AI app closed its session (v12.6.5): the approval covers the same call once in your next session on that connection. A denial in WRM stays a denial, and so does *Deny* in the app's question (v13.8.0); only closing the question without an answer keeps the request for later. Kept requests and later approvals survive only a normal app close/disconnect or idle end; revocation, grant editing, the kill switch, lockdown, administrator kill and policy changes discard them, and a stored approval matches the connection, mode and permission policy it was reviewed under. `runLater` applies the same full-access, addon and scope checks as a normal call before running. When you decide in WRM, the app's open question is closed. Since v14.11.4 the tool result of a request kept for later names its `approval_id` and tells the AI to **wait**: it calls `wait_for_approval` (`session_id`, `approval_id`, `seconds` 5–55, default 45) again while that says *Still waiting*, and continues only after your decision, so an app's short tool timeout no longer lets it go on without the step. Deciding a request that is no longer waiting tells you who decided it and where (in WRM or in the AI app), or that the AI stopped waiting. Refusals that an approval cannot change (destructive patterns, deny lists, read-only sessions, scopes) say so.
- **Allow everything:** in automatic mode an AI connection can allow every command (`*`) and file (`/**`) with **no time or action limit**: it then stays automatic until the AI connection expires or you revoke it. With `*`, chains, variables, groups and redirections run too. Still refused or asked: the built-in destructive patterns and `ai_blocked_commands`, your deny lists, sensitive files (also when `find`, `grep -r`, `sh -c` or `$(…)` reads them), commands WRM cannot parse, power commands, and servers the connection does not include. The policy `ai_auto_until_grant` (default off) decides whether users may choose no limits; the browser's built-in assistant always keeps its limits.
- **🤖 AI connected** in the top bar shows while an app has an open session (with the number of pending approvals); click it to see the apps and **revoke** one or all with one click. Revoking ends the sessions at once; so do expiry, the kill switch and the policies.
- Each session is an AI session with transport *mcp*: in the audit log (`mcp.*` for connecting, tokens and OAuth; `ai.*` for every tool call, approval and denial), in the transcripts and in **Sessions & recordings** (✦ AI), like the built-in assistant.

**Set up your app** — *Settings → AI connections* shows the address (`https://<your WRM>/mcp`) and, after you create a token, ready-to-copy snippets:

1. **Claude Desktop — one-click extension (recommended for Claude Desktop).** In the wizard pick *Claude Desktop*, choose the servers and press *Create token*, then **Download Claude Desktop extension**. Open the downloaded `wrm-pro.mcpb` (or *Claude → Settings → Extensions → Advanced settings → Install extension…*) and press **Install**: the WRM address and the token are already filled in. The extension is an [MCP bundle](https://github.com/modelcontextprotocol/mcpb) with a small Node.js bridge (`remote-manager/mcpb/server/index.js`, no dependencies) that Claude Desktop runs with its own built-in Node.js; it passes MCP messages, including approval questions, between Claude and WRM's `/mcp`. It runs on your computer, so it reaches a WRM on your own network and over plain HTTP; for a self-signed HTTPS certificate choose the CA file in the extension's settings. Claude Desktop keeps the token in the operating system's secure storage; delete the downloaded file after installing, since it contains the token. When the token expires or is revoked, the extension keeps running and offers `wrm_connect` with the reason (since v13.13.0): ask Claude to connect to WRM again and approve the sign-in in the browser, or download the extension again with a new token. `POST /api/mcp/claude-desktop` builds the bundle; downloads are audited (`mcp.desktop_extension`).
2. **Claude app and Claude Code — WRM PRO plugin** (no settings, see the quick start above). The plugin (`packaging/claude-plugin/wrm-pro`, version 1.2.8) carries the bridge as an MCP bundle, the skills `wrm` (`/wrm-pro:wrm`), `wrm-safe-operator` and `linux-incident-triage`, and the command `/wrm-pro:connect`. Without a saved connection the bridge starts anyway and offers one tool, `wrm_connect`; a wrong, expired or revoked token also leaves it running with that tool and the reason. An unreachable WRM (restarting, updating, hanging or off the network) does not: while the saved access is still valid (`expires_at` in `~/.wrm/mcp.json`), the bridge tells the app that WRM does not answer and that no new sign-in is needed, tries the saved token again before the next request (and picks up a token another app on the computer renewed), and `wrm_connect` reconnects with it instead of opening a new approval (`force: true` signs in again anyway). The first request to WRM gives up after 20 seconds (`WRM_MCP_INIT_TIMEOUT_MS`), so a hanging WRM cannot block the app. Since v14.15.1 the bridge also keeps the app's tool list: it saves WRM's tools in `~/.wrm/mcp-tools.json` and offers them while WRM does not answer and the saved access is valid, so an app never loses the WRM tools of a running conversation and does not ask to reconnect; the next tool call connects to WRM. A refused connection at start is tried up to three times (`WRM_MCP_INIT_TRIES`). Since v14.11.4 the bridge shows every approval request as an operating-system notification (Windows notification area balloon, macOS Notification Center, `notify-send` on Linux) with the server and the command, also when no WRM tab is open or in front; a click opens WRM at the saved address. `WRM_MCP_NOTIFY=0` turns it off. `wrm_connect` registers itself with WRM (dynamic client registration with a `http://127.0.0.1:<port>/callback` redirect, which the default `ai_mcp_redirect_uris` allows), opens WRM's consent dialog in the browser, exchanges the code with PKCE and saves the token in `~/.wrm/mcp.json` (`WRM_MCP_CONFIG` to move it; mode 0600). The app is told that the tool list changed, and the WRM tools appear. `wrm_connect` with another address switches to another WRM. It needs AI connections with OAuth (`ai_mcp_oauth`, on by default). Needs Claude Code 2.1.275 or later for the one-line install.
3. **claude.ai — custom connector with OAuth.** *Settings → Connectors → Add custom connector*, enter `https://<your WRM>/mcp`. Claude registers itself (dynamic client registration), opens WRM in the browser, you sign in (with 2FA) and choose the servers, the mode, the scopes and the lifetime; Claude then gets a token for exactly that. claude.ai connects from Anthropic's cloud, so WRM must be reachable from the internet over HTTPS (put it behind a reverse proxy with a real certificate, and keep the other hardening of [SECURITY.md](SECURITY.md)).
4. **ChatGPT — connector.** *Settings → Apps & Connectors → Advanced settings → Developer mode*, then *Create* (*Add custom connector*): the MCP server URL `https://<your WRM>/mcp`, authentication **OAuth**. ChatGPT opens WRM for your approval, as above. ChatGPT also connects from its cloud: WRM must be reachable over HTTPS.
5. **Any stdio client — the bridge in the WRM binary** (no inbound access from the internet needed; Claude Desktop users prefer the extension above). Copy the WRM binary for your computer's system (the same release file as the server) to your computer, create a token, and add to `claude_desktop_config.json` (*Claude → Settings → Developer → Edit config*):
   ```json
   {
     "mcpServers": {
       "wrm": {
         "command": "/path/to/wrm-pro",
         "args": ["-mcp-stdio", "-url", "https://wrm.example.com/mcp"],
         "env": { "WRM_MCP_TOKEN": "wrm_pat_…" }
       }
     }
   }
   ```
   The bridge (`wrm -mcp-stdio -url … -token …`, or the token from `WRM_MCP_TOKEN` / `-token-file`) passes MCP messages between stdin/stdout and WRM's `/mcp`, including approval questions; `-ca-file` trusts a private CA or a self-signed WRM certificate. Use it for any client that only starts local (stdio) servers.
6. **Other MCP clients** (Claude Code, IDE agents, your own scripts) with streamable HTTP and a header:
   ```json
   { "mcpServers": { "wrm": { "type": "http", "url": "https://wrm.example.com/mcp", "headers": { "Authorization": "Bearer wrm_pat_…" } } } }
   ```
   e.g. `claude mcp add --transport http wrm https://wrm.example.com/mcp --header "Authorization: Bearer wrm_pat_…"`. Clients that support OAuth discovery (the `WWW-Authenticate` answer with `resource_metadata`) can use OAuth instead of a token.

**AI profiles:** instead of these lists an administrator can give a user one AI profile (*Admin → AI assistant*): AI observer, AI rookie (never deletes), AI operator or AI god (see [AI profiles and approvals](remote-manager/help/en/ai-profiles.md)); approval questions and deferred results include a link that opens only that request in WRM.

**Admin** (*Admin panel → AI connections*): every active AI connection (user, app, servers, mode, scopes, expiry, last use and address) with **Revoke** and **Revoke all**, the registered OAuth apps (remove one to revoke its connections), and the policies: MCP on/off (`ai_mcp_enabled`, default off), who may use AI connections (`ai_mcp`: off / admins / all, default admins), allowed scopes (`ai_mcp_scopes`, default `read_logs,run_readonly`) and modes (`ai_mcp_modes`), default and maximum lifetime (`ai_mcp_token_hours`, `ai_mcp_max_token_hours`), OAuth on/off (`ai_mcp_oauth`), the **redirect URI allowlist** (`ai_mcp_redirect_uris`: by default the callbacks of claude.ai / claude.com and ChatGPT, plus `http://localhost:*` for desktop clients), browser origins allowed to call `/mcp` (`ai_mcp_allowed_origins`, CORS), the public address (`ai_mcp_public_url`), approvals in the app (`ai_mcp_elicitation`, default off; destructive and addon changes are always approved in WRM), the transfer size limit (`ai_mcp_transfer_max_mb`) and how many servers one AI connection may include (`ai_mcp_max_connections`, default 1000). MCP storage writes and deletes need an active automatic-mode window whose allow/path list matches the action and consume its shared action budget; chain tools only reach the connection's granted servers. The AI assistant's kill switch, mode rules, blocked commands, unreadable paths, approval timeout, redaction and limits apply to MCP sessions too.

### Network tools

**🧰 Tools** in the top bar (or right-click a connection → *Network tools from this server…* / *Check ports of this host*) — the usual first checks when something does not answer, without opening a terminal:

| Tool | What it does |
|---|---|
| 🔍 **Port check** | TCP connection to up to 100 ports (`22, 80, 443`, ranges like `8000-8010`): **open** (with time), **closed** (refused) or **no answer** (filtered by a firewall) |
| 📶 **Ping** | 4 pings, the output of `ping` |
| 🛤 **Traceroute** | `traceroute` (or `tracepath`; `tracert` on Windows), up to 20 hops |
| 🌍 **DNS** | Addresses, CNAME, MX, TXT, and the name of an IP address (PTR) |
| 🔒 **HTTP / TLS** | One request to the URL (redirects are shown, not followed): status, time, server; for HTTPS the TLS version, certificate name, issuer, validity (**days left**), names and whether it is **trusted** |

**From** chooses where the check runs: the **WRM server**, or **one of your SSH connections** — through its jump hosts. That answers "can *app-01* reach the database on 5432?" or "does the firewall between *dmz-web* and the API let 443 through?". From a server, port and HTTP checks go through SSH channels (nothing to install there); ping, traceroute and DNS run the commands of the server (`ping`, `traceroute`/`tracepath`, `getent`/`dig`/`nslookup`).

Only your own connections can be used as a source; one check per user at a time; targets are host names or addresses only (no options or shell characters), pass the egress guard (cloud metadata and link-local targets are always refused; with `egress_policy=public_only` also private, carrier-grade NAT and reserved addresses unless allowlisted); every check is audited (`nettool.run`). Policy `network_tools`: administrators only (default), all users, or off.

### Addons

An addon extends WRM from inside itself: a panel (a window), colour themes and, for organisation addons, WebAssembly server code. It is a ZIP with `addon.json`, installed in **Settings → Addons**. Nothing runs at install time, every file is pinned by SHA-256, and a new addon is installed **off**.

- **Who installs:** an administrator installs for everybody (*Install for: Everybody*) or only for themselves (*Only me*). Every other user installs **personal addons** that only they see, if the policy `addon_personal` allows it (default: everybody). Personal addons cannot carry server code. Administrators find all users' personal addons under *Personal addons of other users* with **Disable** and **Remove**. An addon that an administrator disabled stays off, also when its owner installs it again, until **Allow again**. Each user may have `addon_personal_max` addons with `addon_personal_mb` MB together.
- **Enabling** shows the **permission sheet**: what the addon may do, written by WRM from `addon.json` (a window without network, *n* themes, *x* KB of settings per instance, notifications, server code). An update that asks for more stays off and shows *waits for approval* with the new lines until you enable it again; a smaller update keeps it on. Installing an older version asks first.
- **Instances:** *Open panel* opens your instance (the first one is created as *Default*). *Instances* in the addon's card creates more (administrators may share one with everybody), opens, renames, **exports** and **imports** their settings, and removes them. Each instance has its own settings and window.
- **Windows** are ordinary WRM windows (move, resize, snap, minimize, tabs). Their place and size are remembered on the server per user, so open addon windows come back after a reload or on another device. **↻** reloads the panel; **⚠ n** lists the errors it reported. A panel that does not start within 5 seconds or stops answering for 45 seconds shows a banner with *Reload*, *Diagnostics*, *Disable addon* and *Close*.
- **Themes** of enabled addons are offered in *Settings → Appearance*; nobody gets one without picking it.
- **Web sites (v13.11):** an addon with the `http` capability lists its sites (`http.origins`), methods, paths and secrets in `addon.json`. The panel asks WRM, and WRM sends the request: only to a listed site, path and method, after an administrator approved the site (enabling an organisation addon approves its sites; a personal addon shows *sites wait for an administrator* with **Approve** for administrators), with names resolved by WRM and loopback, private, link-local and CGNAT addresses refused unless the administrator ticked **private network** for that site (plain `http://` needs that tick too). Redirects (3 at most) are checked again and the secret is not sent to another site. Limits: 256 KB request, 8 MB response, 10 s, 120 requests a minute and 20 at once per instance; identical GETs within 2 s share one answer. **Withdraw** removes the approval. The window's **⚠** diagnostics list the recent requests.
- **Secrets (v13.11):** **🔑 Secrets** on an instance stores the API key or password of a site, encrypted on the server, as the administrator's value for a shared instance (or the owner's for a private one) and optionally **your own** value that replaces it for you. WRM adds it to the request (`Authorization: Bearer`, `Basic` or a named header); the panel only learns whether it is set. Setting and clearing a secret is audited without the value.
- **Internal web apps (v14.16):** an addon with `app.proxy` shows a web UI that runs at `127.0.0.1` on a server WRM manages, used only through WRM. An administrator picks the SSH connection per instance (**⚙ Server**); WRM serves the app on its own origin (a port from *App ports* - one port or a range 1-65535, one port per open instance, low ports need `CAP_NET_BIND_SERVICE` on Linux and some are blocked by browsers - or `app-<instance>.<App domain>`) with WebSocket and streaming, adds the WRM user, role and an instance key to every request, maps WRM roles and teams to *viewer*, *operator* and *admin*, can ask for a fresh 2FA confirmation before changes, and audits every change. `"distribution": "private"` keeps such an addon out of the community registry. See [Internal web apps](docs/ADDONS.md#internal-web-apps-appproxy).
- **Server lists and background checks (v14.17):** `servers.read` lists the viewer's connections with chosen tags and the addon fields of each connection (connection menu → **Addon fields…**, also named secrets that WRM pushes only to the addon's app). `jobs` lets WRM check an app in the background with 24 hours of history and state changes; `wrm:history`, `wrm:instances` and `wrm:app.http` give one panel an overview of all instances. See [Server lists](docs/ADDONS.md#server-lists-serversread) and [Background checks](docs/ADDONS.md#background-checks-and-overviews-jobs).
- **Addon notifications and AI tools (v14.18, hardened in v14.23):** an administrator routes an addon's `wrm:notify` messages and check state changes to notification channels (Notifications, minimum level, 5 a minute per user and instance and 30 a minute per addon, no repeats, audited). Only the instance owner, operators and administrators may send them. `mcp.tools` offers an addon's app calls as AI tools `addon_<addon>_<tool>` to AI connections with the `addon_tools` scope; tools that change something ask before every call and follow the same viewer and step-up rules as the app proxy. An update that changes app paths, MCP tool definitions, server field globs or job definitions needs a fresh approval. See [Notifications](docs/ADDONS.md#notifications-into-channels) and [AI tools](docs/ADDONS.md#ai-tools-mcptools).
- **Chains (v14.7):** an addon with the `chains.read` capability shows the [chains](#chains-live-service-chain-monitoring) of whoever opens its window: names, nodes and roles, check definitions, the latest and the confirmed values, the active scenario and the timeline. It may ask for a check now (the same limit as the *Check now* button, audited as `chain.checked` with the addon). WRM keeps checking in the background, so the window only reads; it never sees connections, host names, commands or raw output. Bridge `wrm:chains.list`, `wrm:chains.get`, `wrm:chains.check` (`wrm.chains()`, `wrm.chain(id)`, `wrm.chainCheck(id)` in `wrm-bridge.js`); API `GET /api/addons/{key}/instances/{id}/chains[/{chain}]`, `POST …/chains/{chain}/check`. `wrm -addon-dev` reads chains from the JSON file named by `WRM_ADDON_CHAINS`.
- **What a panel can do:** it runs in a sandboxed frame with no access to WRM, its cookies or other windows and (apiVersion 2) **no network of its own**. It receives the display name, the language, the theme, its instance and its stored settings, and may store settings, show short notifications (5 a minute) and ask for a window size. Addons work while their window is open: WRM runs no background jobs for them, so 24/7 alerting stays in the monitored system.
- **Writing one:** see the [addon developer guide](docs/ADDONS.md) (manifest, bridge, store, themes, error codes) or *AI addon* in the same pane for a ready prompt. The WRM assistant can write a draft that you review (**Diff**) and install.
- **Developer tools (v13.12):** *🛠 Developer tools* in the same pane (administrators, and users who may install personal addons) has **Check ZIP**, which lints an addon without installing it, and **Templates** with the four starters as ZIPs, the manifest schema and `llms.txt`. A failed install opens the lint report on its own; **Copy report** copies it for an AI. On the command line:
  - `wrm -addon-new TEMPLATE [-addon-id ID] DIR` writes a template (`blank`, `fetch-and-render`, `grafana-panel`, `wasm-hook`) into an empty folder; the panel templates include `wrm-bridge.js`, the WebAssembly one a TinyGo source and a placeholder module.
  - `wrm -addon-lint DIR|ZIP` (`-addon-lint-json` for JSON) prints errors, warnings and notes as `level file:line: message [code]` with a hint, then the permission summary; it exits with 1 when there is an error. Nothing in the addon runs.
  - `wrm -addon-dev DIR` serves the panel at `http://127.0.0.1:8790` (`-addon-dev-port`) with the real CSP, a language, theme and visibility switch, an in-memory store, web requests to the listed sites (secrets from `WRM_ADDON_SECRET_<NAME>`; private and plain-http sites only with `-addon-dev-private`), the lint result and the bridge log, and reloads it when a file changes. Options go before the folder.

### SSH terminal

- Full **xterm-256color** terminal (xterm.js 5, served by WRM itself — no CDN) with the JetBrains Mono font. Works with `nano`, `vim`, `less`, `htop`, `mc`, `tmux`, colors, mouse reporting and UTF-8 (č, ć, ž, š, đ, emoji…).
- **Correct size everywhere:** the PTY size follows the window on connect, maximize, snap, resize, sidebar toggle, font change and browser zoom.
- **Large output is safe:** binary WebSocket frames plus flow control, so there are no disconnects on big `cat`/`tail`/`journalctl` output.
- **Reconnect:**
  - **↻** button in the title bar (also while connected, e.g. when a session hangs), **Ctrl+Shift+R**, or the tab menu.
  - When a terminal is closed, a banner offers **↻ Reconnect** (or press **Enter**) and a red **✕ Close window**; **–** hides the banner and stops the automatic reconnect.
  - **Automatic reconnect** when the SSH connection or the connection to the web server drops (backoff 1 s → 30 s, up to 10 attempts), and immediately when the network comes back. It can be turned off in Settings. If the shell simply exits (`exit`), it does not reconnect automatically.
- **Keepalive:** WRM pings the browser every 25 s and the SSH server every 30 s and detects dead connections.
- **Copy on select:** selecting text copies it to the clipboard and adds it to the [Clipboard panel](#clipboard-panel). **Ctrl+Shift+C** copies too, and **Ctrl+Shift+V** / normal paste pastes.
- **Search in the scrollback:** **Ctrl+Shift+F** (Enter = next, Shift+Enter = previous).
- **Links** in the output only use `http`/`https` and ask before opening (`terminal_links`; default confirm). Remote clipboard writes (OSC 52) are blocked by default (`terminal_clipboard_write`) and inline images are ignored (`terminal_inline_images`); window titles are not rendered in the page. Replays use the same rules.
- **Browser shortcuts are blocked while a terminal is focused:** **Ctrl+W** is sent to the terminal (nano "Where Is", bash "delete word") instead of closing the browser tab. Ctrl+T, Ctrl+N and Ctrl+Q are blocked too.
- Configurable **font size** (11–18 px) and **scrollback** (5k–50k lines).
- **"Open terminal here"** from the file manager opens a new terminal and `cd`s into that folder.

### File manager (SFTP / FTP / FTPS)

**Preview** in the file context menu opens video/audio, images, PDFs or text inside WRM. Large video/audio files stream with byte-range seeking over SFTP/FTP; browser codec support still applies. Text is recognized from the content, not only from the extension: XML/SMIL/SVG, JSON, YAML, TOML, INI, shell, Python, JavaScript/TypeScript, Go, SQL, CSS/SCSS/LESS, Markdown, PowerShell, batch, Dockerfile, Makefile, C/C++/C#/Java/Rust/Ruby/PHP and similar files are syntax-highlighted by the bundled PrismJS; other textual files open as plain text. UTF-8, UTF-16 (with a BOM or a detected byte order) and single-byte text are decoded; binary files are refused with **Download**. Text previews show at most 256 KiB, with a truncation notice and Download. HTML/SVG/source files render as escaped text. Closing the viewer stops playback. Every metadata/range/content request checks the same file-read/share permissions as downloads; FTP requires SIZE and REST support for seekable playback.

In a terminal, select a single file path with the pointer and right-click for **Preview selected path** or **Download selected path**. Relative paths use the terminal's current directory; `~/` resolves the SSH file account's home. Paths are treated as filenames and never executed as shell commands.

- **Breadcrumb path bar:** click any part to jump there, or click empty space to type a path (Enter). **↑ Up** and **⟳ Refresh** (F5).
- **Columns:** name (with icons by file type, symlink marker), **Modified**, size (B … TB), type. Click a column header to sort (folders always first, natural sort).
- **Selection:**
  - click to select, **Ctrl/Cmd + click** to toggle, **Shift + click** for a range, checkbox, *select all*, **Ctrl+A**
  - keyboard: arrows, Home/End, **Enter** (open), **Backspace** (up), **Delete**, **F2** (rename), **F5**, **Ctrl+F** (search), Esc
- **Double-click:** folder opens; text file opens in the [editor](#text-editor); other files download.
- **Upload:**
  - **⬆ Upload** (many files at once), **🗂 Folder** (a whole folder with subfolders), or **drag & drop** files or folders from your computer onto the list
  - progress bar with speed, cancel button
  - existing files are detected, and you are asked whether to **overwrite** them; the old file stays until the new one is complete (over FTP, WRM keeps the upload until all of it is there, and puts the old file back when the server refuses it)
  - optional per-file size limit (Settings; administrators can enforce a limit on the server)
- **Download:** single files, or **folders as ZIP** (SFTP). **⬇ Download** downloads all selected items.
- **📁 New Folder**, **✏️ Rename** (F2), **🗑 Delete** (selected files and folders; folders recursively, with confirmation). Deleting a symbolic link removes only the link, never the folder or file it points to.
- **⚡ Transfer** sends the selection to another server (see [Server-to-server transfer](#server-to-server-transfer)).
- **⌨ Terminal** opens a terminal in the current folder (SSH/SFTP only).
- **Right-click menu:** Open, Edit, Download / Download as ZIP, Transfer to server, Open terminal here, Copy path, Rename, Delete. It works on multiple selected items.
- **Status bar:** number of folders and files, selection count and size, connection name.
- In narrow windows the toolbar switches to icons only.

### Search in files

The search box at the top of every file manager:

- **Typing filters the current folder instantly.** Wildcards work: `*.log`, `nginx*.conf`, `?`.
- **Enter** (or ⌕) searches **all subfolders** of the current folder on the server. Results stream in live with a progress indicator (folders scanned, current folder) and can be **stopped** at any time.
- Search options (▾):
  - **File names** (default) walks the tree over SFTP/FTP. Works on every server, including Windows SFTP and FTP.
  - **File contents** runs `grep` on the server over SSH: case-insensitive, fixed string, text files only. It needs a POSIX shell with `grep` (Linux/BSD/macOS servers). Not available for FTP.
  - include/skip **hidden** files; result **limit** (200 / 500 / 2000 / 5000).
- When searching from `/`, the virtual filesystems `/proc`, `/sys`, `/dev`, `/run` and `/snap` are skipped. A search stops after 3 minutes or 1,000,000 scanned entries, and tells you if it was truncated.
- Results show the file, its folder, size and date. **Double-click** a result to open its folder with the file highlighted. Results support selection, the context menu, download and delete.

### Text editor

- Opens text and config files up to **5 MB** in the browser (double-click, or right-click → *Edit*). Binary files show a warning first. Read-only shares open read-only.
- **Syntax highlighting** for about 40 languages (shell, YAML, JSON, INI and systemd units, nginx, Apache, Dockerfile, Python, Go, JavaScript, SQL …), chosen from the file name and changeable in the toolbar; it is off above 300 KB. Line numbers, the current line and column, wrap.
- **Find and replace** (`Ctrl+F`, `Ctrl+H`): literal or regex, case, all hits marked, *Replace* and *Replace all*. **Go to line** (`Ctrl+G`). `Tab` / `Shift+Tab` indent and outdent the selected lines, `Enter` keeps the indentation.
- **JSON:** *Check JSON* (with line and column of an error) and *Format JSON*; saving invalid JSON asks first.
- **Saving** (`Ctrl+S`): *Review before saving* (on by default) shows a diff of your changes first. Before writing, WRM reads the file again: if someone else, a service or the AI assistant changed it since you opened it, you choose to overwrite or to see the differences. **± Changes** shows your changes at any time and **⟲ Reload** reads the file again. Line endings (LF or CRLF) and UTF-8 are kept.
- **🤖 AI assistant:** a panel next to the file that reviews it (bugs, security problems, wrong configuration), explains it and proposes changes. Every change is a diff that waits for your approval; after it the editor reloads the file, or warns if you have unsaved changes. **Ask AI about the selection** sends the selected lines. Its chats are kept per file, with title, date and time, and can be continued.

### Chains: live service-chain monitoring

**Chains** (top bar) watches a whole working system instead of single servers. Examples are ingest → transcoding → content → CDN with a primary and a backup path, or an application with its database, storage and DNS.

A chain is built in the Chains window; JSON remains available for advanced edits. *New chain* offers **Build with AI**, **Build step by step**, templates and an advanced JSON editor. The guided editor picks nodes from your existing connections, adds checks with a form for each catalog type, connects nodes and builds states (scenarios) with a condition editor:
- **Nodes:** saved SSH connections (`kind: server`, `conn_id`), storages from [Storages](#storages-s3) (`kind: storage`, `storage_id`), or outside endpoints (`kind: external`).
- **Checks:** taken from a fixed catalog.
- **Links:** data, read, write, failover or dependency between nodes, optionally coloured by a check.
- **Scenarios:** ordered rules over the check results. The first scenario that matches is active; an empty rule `{}` is the fallback.

**Adding to a chain.** *Add to the chain* has four tabs:

- **Servers:** your saved SSH servers by folder, with search; tick several and add them. Quick connections are not listed, and a server already in the chain is greyed out.
- **Storage:** a storage node with its bucket check.
- **Outside endpoint:** a URL (HTTP and certificate checks), `host:port` (TCP, and the certificate on 443/8443) or a host name (DNS).
- **Web connections:** your saved HTTP/HTTPS connections, added as outside endpoints.

**Recognition.** After servers are added, WRM runs the fixed read-only discovery (services, Docker containers, listening ports, network mounts) and shows *Found on this server* under each server's checks. Each item is a one-click check; well-known ports carry their service name, and *Add the recommended* adds the usual set. A network mount from another server of the chain suggests a link, and a mount from a host outside the chain suggests an outside endpoint. The check dialog offers the found services, containers and mounts as targets, and **Test now** runs that one check once without saving.

**The guided builder.** Pick a server from the list (its name and host are shown), give it a role (`app`, `backup`, `database`…), add checks by choosing the type and filling the few fields it needs, add a link by choosing two nodes and a meaning, and let *Normal / Backup / Degraded* be generated or edit the states yourself. Nothing in the first flow requires JSON, and a **storage is optional**: a chain of servers is complete on its own.

WRM checks each chain in the background with the connections it already has. All checks of a server run in one SSH round trip, and nothing is installed on the server.

| Type | Runs | What it reports |
|---|---|---|
| `systemd`, `timer` | server | `systemctl is-active` of `target` |
| `docker` | server | container state (`running`, `exited`, `missing`) |
| `process` | server | number of processes matching `target` |
| `port` | server | `listening` / `closed` for `port` |
| `file` | server | `present` / `missing` / `stale` (`max_age_s`), with size and age |
| `dir_count` | server | number of files in the directory |
| `config` | server | one value: `format` `ini`, `json`, `yaml`, `env`, `kv` or `regex`, `key` such as `storage.recordings` or `a.b.0.c` |
| `mount` | server | `rw` / `ro` / `missing`, with source and file system |
| `cron` | server | a crontab line with `target` is `enabled`, `disabled` (commented out) or `missing` |
| `monitor` | server | the server's state in WRM monitoring |
| `dns` | WRM | sorted answers for `target` (`record`, optional `resolver`) |
| `tcp` | WRM | `open` / `closed` for `host:port` |
| `http` | WRM | status code, or a JSON value with `key` |
| `tls` | WRM | days until the certificate expires (`warn_days`, default 14) |
| `storage` | WRM | the bucket answers; with `prefix`, the newest object and its age |

Each check has a default meaning of "OK" (for example `active`, `running`, `listening`, HTTP 2xx/3xx). An `expect` (`{"op":"==","value":"s3"}`) can replace it.

Rules use `all`, `any`, `{"check":"id","field":"value|ok","op":"==|!=|in|contains|exists","value":"…"}` and `{"node":"id","op":"==","value":"up"}`.

A change counts only after it is seen `confirm` times in a row (default 2). Every change is kept in the timeline. Notifications go out for a scenario change (`chain.scenario_changed`), a check that turns good or bad (`chain.check_changed`), and a server that goes down or comes back (`chain.node_down`, `chain.node_up`); subscribe to them in *Settings → Notifications*.

A chain may use only its owner's connections and storages. Configuration keys that look like secrets are refused, and only the extracted values are kept.

**The live diagram.** A chain opens as a diagram (switch to *List* for cards per node):
- nodes are laid out automatically along the links; drag a node to place it (all positions are saved with the chain), or press ⟲ *Arrange automatically*;
- servers are boxes, storages buckets and outside endpoints dashed pills; the dots on a node are its checks;
- a green, moving link carries traffic, red is failing, grey dashed is idle. A link is coloured by its `check`, or else by the state of its two nodes. Give a link `"scenarios": ["primary"]` to show it idle in every other scenario, for example the backup path of a failover pair;
- drag from a node's connector dot to another node to create a link, or use *Connect to…* in the node panel (also on touch); the toolbar adds a node or a link, and the node panel adds or removes a check. Click a node for its state, checks (click a check for its definition and history), links and recent changes, and *Check now*; click a link for its details. The wheel zooms, dragging the background pans, ⤢ fits the chain into the window;
- the band below shows which scenario was active when, with markers for check and server changes, followed by the list of changes.

**Templates.** *New chain* also offers *One service* or *Primary and backup path*: choose the server for each server node and, only if you have one, a storage; an unpicked storage node is left out. Then *Create* or *Edit JSON* to adjust service names, paths and addresses first.

**The AI builder (wizard).** *New chain → Build with AI* asks for one or more of your servers (storages are optional) and, if you like, one sentence about the system. WRM then runs one fixed **read-only discovery** on each chosen server — OS, running services, Docker containers, listening ports and network/object-storage mounts (rclone, s3fs, NFS, CIFS, SSHFS) — shows the facts, and gives them to the assistant. The assistant uses those real service names, ports and mounts as check targets and writes a **chain draft**. Without an AI provider, or when the model's answer does not validate, the same facts build a deterministic starter, so the wizard always produces something usable.

Discovered network or object-storage mounts become `mount` checks on their server; when the mount source names a reachable host, the wizard adds an outside endpoint with a DNS check. WRM does **not** attach to a discovered storage, does not create a storage entry and never asks for its credentials. Storage nodes exist only for storages you already saved in WRM.

The assistant can also draft from its own chat: `chain_status` lists your chains, connections, storages and the fixed check types; `chain_draft` writes a draft from a definition that uses only catalog checks and your own connections and storages. It cannot run a command, and an invalid definition comes back with every problem to fix.

A draft is **not monitored**. It appears in the Chains window under *Drafts from the AI*, opens on the same live diagram (unchecked, with the scenario rules it suggests), and you can discard it or press **Create chain**; only then is it validated again, created and checked in the background.

**AI in the builder (v14.4.0).** The **🤖 AI** button on an open chain or draft takes one instruction, for example "add a TLS check for example.com on the CDN node" or "check why the backup path is red". The AI gets the definition, the last result of every check and the connections, storages and check types you may use, and answers with the whole new definition. That answer is always a **draft**:
- for a draft, it replaces that draft;
- for a chain, it is a draft marked *Changes for &lt;chain&gt;*. The live chain keeps running unchanged until you press **Apply changes**. The chain then keeps its id, history and on/off switch.

**Test once** on a draft runs its checks a single time and shows the results on the diagram; nothing is saved or notified. In WRM's AI panel the assistant has four tools:
- `chain_status`: chains, drafts, connections, storages and check types;
- `chain_get`: one chain or draft completely, with the last results;
- `chain_test`: run the checks once. What your saved chains already check runs at once; a new check that contacts an address asks you first (in read-only sessions and over MCP it is refused, test it in the Chains window), and a configuration file that may hold secrets is not read for the assistant;
- `chain_draft`: a new chain, a change to a chain with `chain_id`, or a replacement for a draft with `draft_id`.

The same four tools are offered to **MCP clients** that have the opt-in `chains` scope. They need no server session, read-only connections may read and test but not draft, and nothing an AI writes changes a monitored chain without your *Apply changes*.

### Storages (S3)

**Storages** (top bar) holds S3-compatible buckets next to the servers. A storage is not a connection: it never reaches the terminal, tunnels, jump hosts or the deploy code. Each storage has an endpoint, region, bucket, a **prefix** that every key is resolved inside, an access key whose secret is encrypted at rest and never returned, an optional SHA-256 certificate fingerprint for a self-signed endpoint, and switches for write, upload and delete plus a size limit. *Test connection* checks the endpoint, bucket and key before saving; the endpoint must pass the egress policy, checked again on every connection. A saved storage has a pencil and a trash button in the list (or *Edit* in the toolbar): the dialog edits it, and **Remove storage** deletes the entry without touching the bucket or its files.

The browser **loads every page of a folder**, so a listing that does not fit one S3 response is still shown completely: while it loads it reports how many objects it already has, then shows the total object and folder count and the total size, and says that every object in the folder is shown (or offers *Load more* above a 100-page safety limit). **Search** filters the complete folder, **sort** orders by name, size or date, **select all** and **bulk delete** work on the visible selection, and *Copy path* copies an object key. Downloads, image previews, video over Range requests with a sibling SRT/VTT/ASS track, folders, rename, small uploads and delete behind a confirmation work as before. Small text objects open in the editor (up to `storage_edit_kb`, default 2048 KB = 2 MB, at most 8 MB): JSON format and validation, subtitle timing check, shift and renumber; BOM and line endings are kept, and a save that would overwrite a newer object is refused (409). Every change is audited (`storage.*`), and a background check sends `storage.down` / `storage.up` notifications.

**Columns and panels (v14.5.1).** The file list has a header row: click *Name*, *Size* or *Date* to sort (again to reverse), drag a column border to change its width, and double-click the border of *Name* to fit the longest name shown; a wider name column scrolls sideways instead of cutting names. Drag the edge of the storage list or of the S3 activity panel to resize it. Like every large WRM window, the storage window can be shown over the whole screen (⤢ above its top-right corner) or resized by its bottom-right corner, and it keeps that size.

**Provider and request costs (v14.4.0).** The storage form starts with a **Provider** picker: Hetzner Object Storage, DigitalOcean Spaces, Amazon S3, Backblaze B2, Cloudflare R2, MinIO (self-hosted) or another S3-compatible service. It fills in the usual endpoint and path style, and it says whether that provider bills the S3 operations WRM sends and how much, with the provider's price page as the source. As checked on 2026-11-06:

| Provider | Request costs |
|---|---|
| Hetzner | none ("S3 API calls such as PUT, GET, or DELETE requests" are free) |
| Backblaze B2 | none (classes A, B and C listed as free) |
| MinIO | none (self-hosted) |
| DigitalOcean Spaces | no request fee in the price list, but no explicit statement that requests are free; 800 operations/s limit |
| Amazon S3 | every request except DELETE |
| Cloudflare R2 | billed in two classes, after a monthly free allowance |

The full table, with the classes and prices, is in [docs/STORAGES.md](docs/STORAGES.md#what-each-provider-bills).

**S3 activity (v14.4.0).** A panel beside the file browser lists every request WRM sends to the open storage, live:
- the operation (`HeadBucket`, `ListObjectsV2`, `GetObject`, `HeadObject`, `PutObject`, `CopyObject`, `DeleteObject`) and the key;
- the answer and how long it took;
- what caused it: you, the background check, a chain, an AI connection, or a connection check; a retry is marked.

Above the list, each operation is counted for today and since WRM started, marked free or billed for the storage's provider, with an estimated cost where the provider bills. The panel is shown by default; ✕ or the 📡 button hides it, and the choice is remembered in the browser. The counts are held in memory only and hold no secret and no object content. Storages are part of the configuration export and import (secrets only on an explicit export with secrets). The operator guide is [docs/STORAGES.md](docs/STORAGES.md).

### Server-to-server transfer

Copy files and folders **directly from one SSH/SFTP server to another**. The data flows through the WRM server, not through your browser.

- Open with **⚡ Transfer** in a file manager or from the context menu. The dual-panel dialog shows the source (with your selection) on the left and the destination connection and folder on the right.
- **If a file exists:** *Ask each time* (checks for conflicts first and asks once for all), *Overwrite all*, *Skip existing*, *Overwrite if newer*.
- Folders are copied recursively with their structure. File modification times are preserved. Up to **4 files are copied in parallel**.
- An existing file is replaced only when its copy is complete, so an interrupted transfer leaves the old one in place. Up to 16 MB the file itself stays and only its content changes (bind mounts of single files, hard links, ACLs and SELinux labels keep working); while it is written, its content from before lies next to it as `.wrm-old-…`, and stays there when the connection breaks in that moment. A larger file is written as `.wrm-part-…` first and then takes the old one's place. Such an incomplete file that a broken connection left is removed when WRM writes into that folder a day later or more. Uploads work the same way.
- Folders more than 500 levels deep, names that are no plain file name, and names with a backslash on their way to a Windows server are not copied. A folder never replaces a file of the same name: it is reported as failed.
- Live progress: per-file progress, total bytes, speed (sliding window), **ETA**, results list with errors.
- **Minimize** the dialog to a small floating progress bar (draggable, always kept on screen) and keep working. **Cancel** stops the transfer on the server too.
- A sound plays when the transfer finishes (success or error).
- FTP connections are not supported as source or destination.

### Workspace sessions

The **Sessions** panel (right by default; see [Panel layout](#panel-layout-dock-stack-float-and-lock)):

- **+ Save Session** saves **all open windows**: connection, terminal or file manager, current folder, snap slot or position (stored relative to the workspace size, so it fits other screens), minimized and focused state. The suggested name is built from the connections.
- **Click a saved session to open it.** If windows are already open, choose **Replace** (close them) or **Add** (open next to them). Saved sessions are also offered in every empty *New Window*.
- **Right-click** a session: *Open (replace)*, *Open (add)*, **Save current windows here** (update), *Rename*, *Lock/Unlock* (a locked session cannot be overwritten, and deleting it needs confirmation), *Delete*.
- Sessions belong to your account and are stored on the server, so they are available in every browser.

### Clipboard panel

The **Clipboard** panel (right by default): the last 20 texts you copied from terminals (and copied paths).

- Each entry shows its first line, the number of lines, the connection it was copied from and how long ago.
- Click an entry to copy it again. **Paste** types it into the focused terminal (or the last used one; without an open terminal it is copied instead). Several lines are sent as a bracketed paste when the shell supports it, so nothing runs before you press Enter; otherwise WRM asks first, because every line would run. Dangerous-looking commands always ask.
- **📌 Pin** keeps an entry on top; pinned entries are not pushed out by new copies and survive **Clear** (a second **Clear** removes them too). **⚡** opens *New snippet* with the text, to keep it on the server. **✕** removes one entry. With more than four entries a filter field appears.
- The history is kept per workspace session and **per user** in your browser (local storage), not on the server. Another account signing in on the same browser does not see it, and **signing out removes it**. The history, pins included, is erased after an hour without use, because copied terminal text may hold secrets.

### Sharing: members, roles & links

Share connections (or whole folders) with other WRM users or with people **without an account** — the recipients use them **with your stored credentials without ever seeing them**.

Right-click a connection → **🤝 Share**, a folder → **Share Folder**, select several connections and use **🤝 Share**, or *Shares → + New share*. The share dialog has:

- **Connections in this share:** tick connections and/or whole folders (a folder also includes connections added to it later). A share without connections is still a room for chat, voice and terminal sharing.
- **Who can open the link:**

  | Mode | Who |
  |---|---|
  | 👥 **Members only** (default) | Only the users you add as members. They sign in with their account. |
  | 🏢 **Everyone signed in** | Any user of this WRM server who has the link. |
  | 🌐 **Anyone with the link** | Also people without an account (guests). Administrators can disable this mode. |

- **Members** with an individual role each; **role for everyone else** (non-members in the other two modes); optional **password** (members never need it); optional listing under “Shared with me” for all users; **expiry** (1 h … 30 days or a custom date).
- **Roles:**

  | | Observer | Viewer | Operator | Moderator | Owner |
  |---|:-:|:-:|:-:|:-:|:-:|
  | Chat & voice call | ✔ | ✔ | ✔ | ✔ | ✔ |
  | Watch shared terminals | ✔ | ✔ | ✔ | ✔ | ✔ |
  | Browse & download files | — | ✔ | ✔ | ✔ | ✔ |
  | Open terminals | — | — | ✔ | ✔ | ✔ |
  | Upload, edit, rename, delete, transfer | — | — | ✔ | ✔ | ✔ |
  | Share own terminal, receive keyboard control | — | — | ✔ | ✔ | ✔ |
  | Change roles, mute, remove, ban people | — | — | — | ✔ | ✔ |
  | Share settings & members | — | — | — | — | ✔ |

  Roles are **enforced by the server** on every request; the UI only hides what would be refused anyway.
- **Team management** ([#192](https://github.com/vedranius/web-browser-RDM-public/issues/192)), three switches, all off by default. They apply to signed-in people with the **operator** role or higher, never to guests:
  - *Operators may add and edit connections and folders*: **Edit connection…** (name, protocol, host, user name, password, folder inside the share, notes) on a shared connection; **New connection here…**, **New folder…** and **Rename folder…** on a shared folder (right-click). New connections and folders are created in the **owner's account** inside the shared folder, so they are shared at once. Members cannot delete, cannot move anything out of the share and never see or choose the owner's stored secrets (key store keys, vault credentials, Bitwarden items, key files on the server). **Changing the host or protocol removes the saved password and key** (and a stored-secret reference), so the owner's secret is never sent to a server a member chose; the member can type a new password.
  - *Operators may start and stop tunnels*: **⇄ Tunnels…** on the share lists the tunnels the owner configured on the shared connections, with *Start* / *Stop*. The tunnels stay the owner's (the owner's tunnel policy and bind rules apply) and the member's own account must be allowed to use tunnels too, with a just-in-time grant of its own where a rule asks for one. A tunnel a member started stops when the member loses the share, the role, the grant or the sign-in.
  - *Operators may add, edit and remove tunnels* (v14.11.5): **🛠 Edit tunnels…** on a shared SSH connection (right-click) edits its tunnels: name, type (local, remote, dynamic), start mode, listen address and port, target. The tunnels stay in the owner's account. Both the owner's and the member's tunnel policies must allow each tunnel (listening beyond 127.0.0.1, remote forwarding). Independent of the start/stop switch: a member may have either one or both.
  - Every change is audited under the member's name with `share_id` and `owner`.
- **🤝 Shares** (top bar) lists your shares with mode, members, expiry and **how many people are online**. Actions: **Open room**, **Copy link**, **Edit** (everything above), **People** (everyone who ever opened the share, with last seen and IP — change a person's role or **ban** them), **New link** (the old link stops working immediately), **Pause/Resume**, **Delete**.
- **Revocation is immediate:** deleting, pausing or rotating a share, removing a member, lowering a role, banning, or disabling a user closes the affected terminals, desktops, transfers, tunnels, AI sessions and room connections at once; an expired share ends them within 30 seconds. While the **owner's** account is disabled, the owner's shares are paused for everybody, guests included, and work again when it is enabled.
- **Share listener (personal installs, v14.46.0):** when `share_listen_addr` is set, share links use `https://<share listener>/share#<token>` and the share dialog offers **Turn on share listener** when it is off (restart required). The listener is HTTPS-only and serves only share routes; the main interface stays on localhost, and an administrator cookie has no effect there beyond the share.

### Real-time collaboration

Everyone who opens the **same share link** (including you as the owner) joins its live room. The **collaboration bar** shows the share, your role, avatars of the people online (a green ring shows who is speaking) and the controls.

- **Identities are decided by the server:** signed-in users appear with their account name; guests choose a name on first visit and are marked **guest** (they cannot pose as a registered user).
- **👥 People** panel: who is in the voice call and who is online, with roles, mute/deafen state, shared terminals, raised hands, connection quality (P2P/relay, latency) and a per-person volume slider. Moderators get a **⋯** menu: *change role*, *mute for everyone* (it stays until a moderator lifts it), *stop their terminal sharing*, *lower hand*, *remove from room*, *ban from share*.
- **💬 Chat** with **history** (last messages are kept, also for people who join later), timestamps, clickable links, unread badge and notifications. **📎 File exchange** up to the policy limit (images are previewed; other files are always downloaded, never opened in the page).
- **✋ Raise hand.**
- **📡 Terminal sharing:** press 📡 in the title bar of an SSH window. Several terminals can be shared at once. Others click **👁 Watch**: the viewer gets a **snapshot of the current screen** (with colors) and then the live output, in the sharer's exact size. Terminal data is only sent to people who watch it.
- **🎮 Remote keyboard control:** a viewer clicks **Request control**; the sharer sees *Allow / Deny*. The sharer can also give control directly from the People panel and revoke it any time. Keystrokes go only to the terminal that was granted and only while it is shared. Only roles with *Operator* or higher can receive control.
- The room reconnects automatically after network interruptions and restores watching, sharing and the voice call.

### Voice calls

Join the call with **🎙 Join voice** in the collaboration bar. It works like Discord or Jitsi:

- **Mute** (🎤, **Ctrl+Shift+M**), **deafen** (🎧, **Ctrl+Shift+D**), **leave** (📞). Moderators can mute someone for everyone; that person cannot unmute themselves, also not after rejoining, until a moderator lets them speak again or the room empties.
- **Push-to-talk** with a key of your choice (e.g. F8), or voice activity.
- **Microphone and speaker selection**, live **input level meter**, test sound, **noise suppression**, **echo cancellation** and **automatic gain control** (*Settings → Voice & audio*, or ⚙ in the call).
- **Speaking indicators**, **per-person volume**, join/leave sounds, connection quality per person (good/fair/poor, P2P or relay, round-trip time).
- **Listen-only:** without a microphone (or permission) you can still join and listen.
- **Robust networking:** peer-to-peer WebRTC with automatic ICE restarts when the network changes, automatic rejoin after reconnects, and the **built-in TURN relay** (UDP and TCP) for networks where direct connections are blocked. External STUN/TURN servers (e.g. coturn on port 443/TLS for very strict networks) can be added in *Admin → Voice & network*.
- **Private:** audio is end-to-end encrypted (DTLS-SRTP); the relay cannot decrypt it.
- Browsers allow the microphone only on **HTTPS** pages (or `localhost`). Up to about 12 people per call work well (mesh); the limit is a policy.

### Audit log, session recording & file transfers

WRM keeps a complete, tamper-evident record of who did what, where and when:

- **Audit log** (*Admin panel → Audit log*): sign-ins (also failed), account and policy changes, connections, shares, room joins and moderation, terminal sessions, file transfers and changes, host keys, exports, viewing of recordings. Entries are linked to the **connection** and the **terminal session** (click **▶ #id** to open the session). Filter by text, event type, user and date range; **CSV export**; **Verify integrity**.
- **Append-only and tamper-evident:** the database refuses to change audit entries, file transfer records and recordings, and to delete anything younger than 7 days. Old entries are removed only by the retention job (`audit_retention_days`, `recording_retention_days`). Every entry contains the SHA-256 of the previous one (**hash chain**), so a changed or removed entry is detected by *Verify integrity*. Every entry is also written as an `AUDIT …` line to the server log (journald/syslog → SIEM).
- **Terminal sessions** (*Admin panel → Sessions & recordings*; every user sees their own in *Settings → Session history*): who, from which IP, which server and remote user, when, how long, how it ended (closed, connection lost, ended by an administrator, interrupted by a server restart).
- **Session recording:** the output of every SSH terminal is recorded in the open **asciinema** format (asciicast v2), compressed, with its SHA-256 stored in the database. **▶ Replay** in the browser — play/pause, seek, speed 0.5–16×, *skip idle time*; the replay window can be **resized** (drag the bottom-right corner) or shown in **fullscreen** (⛶, **Esc** leaves), and the terminal is scaled to the width so no sideways scrolling is needed — or **⬇ download** the `.cast` file and play it with `asciinema play`. The user sees *“This session is recorded”* and a **● REC** badge.
  - **No passwords in recordings:** servers do not echo passwords, so they never appear in the output. Keystrokes are recorded only when an administrator turns on *Record keystrokes*, and typing at password, passphrase and PIN prompts is masked.
  - Recording never slows the terminal (written in the background); a size limit per session stops recording (not the terminal).
  - **Who can see recordings:** administrators all; users their own sessions and sessions of other people on **their** connections (e.g. guests of a share). Viewing or downloading a recording is itself recorded in the audit log.
- **File transfers** (*Admin panel → File transfers*): every upload, download (including files opened in the editor and every file of a ZIP download) and server-to-server copy with source, destination, size, **SHA-256** and status; CSV export.

### File edit history

*Admin → Reports* (administrators and auditors) puts what WRM keeps into three reports: **Inventory** (accounts, who is signed in, who can open which connection and through which share or team, names of keys and credentials), **User activity** (one user in a period) and **Incident** (up to 200 connections in a period, also deleted ones). Each table can be downloaded as CSV, and the report printed or saved as PDF. The access list shows the present state; the rest reaches back as far as `audit_retention_days` (AI sessions: `ai_transcript_retention_days`). Every report and export is audited (`admin.report`, `admin.report_export`).

*Admin → File edits* (administrators and auditors) lists every file changed through WRM: saves from the text editor (also in shares) and changes the AI assistant made after approval. Each entry has the time, user, connection and server, path, source (*editor* or *AI*), session (the AI session or the share) and the size before and after; **View** shows the unified diff. Filters: search, user, server, connection, source, session and a time range; **CSV** exports the list (audited as `file_edit.exported`), and opening a diff is audited as `file_edit.viewed`. The audit entry of the save names the `file_edits` id.

The diff is stored **encrypted**, with secrets masked (`redactText`) before it is stored. Files larger than `file_edit_max_kb` (1024 KB) and binary files are recorded without a diff, with a note. The table is append-only like the audit log and kept for `audit_retention_days`. `file_edit_history` = `0` turns recording off.

### Settings

**⚙ Settings** in the top bar has tabs:

| Tab | What it contains |
|---|---|
| General | Language (English / Hrvatski), **install as an app**, accent color, close-window confirmation, **notifications when a server goes down**, browser-side upload limit |
| Notifications | Events × channels to receive outside the browser, your own recipient where the channel allows it, quiet hours, *Send test* |
| Terminal | Font size, scrollback, auto-reconnect |
| Security | Change password, two-factor authentication (enable/disable, new recovery codes), signed-in devices |
| Voice & audio | Microphone, speaker, level meter, noise suppression, echo cancellation, gain control, input mode / push-to-talk key, call sounds |
| Session history | Your terminal and remote desktop sessions and sessions on your connections, with replay and download |
| AI connections | The MCP address, your AI connections (revoke), a new token with servers, mode, scopes and lifetime, and setup snippets for Claude Desktop, Claude and ChatGPT connectors and other MCP clients (when MCP is on) |
| Data | Export connections (without secrets), export **with** passwords & keys (asks for your password; policy), import (also jump hosts and tunnels), **import from mRemoteNG**, **PuTTY** and **OpenSSH config** |

Personal preferences are stored per browser; everything security-related is stored on the server.

### Admin panel

*Settings → 🛡 Admin panel* (administrators only):

- **Overview:** version, uptime, users (admins, 2FA), HTTPS, voice relay status, encryption key source, **security warnings** (no HTTPS, open registration, admins without 2FA, host keys off…), **open terminals** (who, which server, from which IP — with *End*), **active SSH tunnels** (owner, connection and route, listen → target, traffic — with *Stop*), **live rooms** (participants, voice, shared terminals).
- **Users:** create users with a role (temporary password generated if you leave it empty), display name, change the role (administrator, security auditor, operator, user), **break-glass** on/off for administrators, **reset password**, **reset 2FA**, **sign out everywhere**, unlock, **disable/enable**, delete (with everything the user owns, or handed over to another account). The last active administrator cannot be removed.
- **Teams:** create teams, add members and mark team leads; see which policies and shares use a team.
- **Shares:** every share on the server — pause/resume or delete.
- **Security:** the security level (Home / Business / Enterprise), its preview, deviations and the security posture report (see [Security levels and posture](#security-levels-and-posture)).
- **Security policies:** registration, required 2FA, password length, lockout, session idle/maximum time, host-key policy, server key files, server-side upload limit, secret export, guest links, chat file size, audit log on/off and retention, session recording (on/off, keystrokes, retention, size limit), **broadcast input**, **live status** (on/off, interval, checks through jump hosts), **SSH tunnels** (on/off, who may use them, listening on network addresses, remote forwarding, idle stop), **proxies** (who may define them).
- **Notifications:** notification channels (e-mail, Telegram, Slack / Mattermost / Rocket.Chat, Teams, Discord, ntfy, Gotify, Pushover, webhook) with *Send test*, last delivery and error; notifications on/off and the minimum interval.
- **Voice & network:** voice on/off, participants per call, built-in TURN relay (port, public IP, host name, relay ports, private networks), additional STUN/TURN servers.
- **Host keys:** remembered SSH host keys and certificates (FTPS, RDP as `rdp://`, RD Gateway as `rdgw://`, BMC); forget an entry after a server was reinstalled. Entries marked *only for connections of …* were seen through that user's own jump host or proxy.
- **Audit log:** searchable and filterable (event type, user, date range), linked to sessions, **CSV export**, **Verify integrity** (hash chain).
- **AI assistant:** organisation providers, AI sessions with transcripts, replay and *Kill*, usage per user (turn the assistant off for a user), the kill switch and the AI policies.
- **AI connections:** AI apps connected over MCP (revoke one or all), registered OAuth apps and the MCP policies.
- **Sessions & recordings:** every terminal session, with replay and `.cast` download.
- **File transfers:** every transferred file with size and SHA-256, CSV export.

Any policy can also be **forced by an environment variable** (`WRM_<KEY>`), e.g. for configuration management; it is then shown locked in the admin panel.

### Security levels and posture

A **security level** sets minimums for the settings that matter. Pick it on the first-run screen (the first administrator), at install with `wrm -security-level home|business|enterprise` (kept by `-install-service`) or `WRM_INITIAL_SECURITY_LEVEL` (applied once, while no level was chosen), force it with `WRM_SECURITY_LEVEL`, or change it later in *Admin panel → Security*.

| Setting | Home | Business | Enterprise |
|---|---|---|---|
| `require_https` (sign-in only over HTTPS or from localhost) | – | on | on |
| `access_mode` (server installs) | – | `allowlist` or `proxy` | `allowlist` or `proxy` |
| `require_2fa` | (recommended: admins) | all | all |
| `password_min_length` | – | 12 | 14 |
| `session_idle_hours` / `session_max_days` | – | 12 / 7 | 8 / 1 |
| `login_max_failures` | – | 5 | 5 |
| `registration` | (recommended: closed) | closed | closed |
| `host_key_policy` | (recommended: tofu) | tofu | strict |
| `allow_server_keys`, `allow_secret_export`, `ai_full_access` | — | off | off |
| `ai_mcp_modes` | — | `read_only,ask` | `read_only,ask` |
| `ai_auto_until_grant`, `ai_mcp_elicitation`, `ai_sensitive_reads`, `ai_allow_power`, `ai_full_access_blocked` | — | `0`, `0`, `deny`, `off`, `deny` | same |
| `allow_link_shares` | – | – | off |
| `link_share_max_days` | – | 30 | 7 |
| `audit_enabled` / `audit_retention_days` | (recommended: on) | on / 365 | on / 730 |
| `session_recording` / `recording_retention_days` | – | on / – | on / 365 |
| `cli_password_reset` (v14.6.0) | – | stopped | confirm |

- **Home** is WRM's previous behaviour; existing installations start there with nothing changed.
- A higher level **raises** weaker settings and leaves stronger ones as they are. Before applying, *Preview* lists every change, settings an environment variable keeps, what blocks the change (HTTPS while this browser uses plain HTTP) and whom it affects: users who must set up 2FA at their next sign-in, sessions that end, guest links that are too long or blocked, passwords checked at the next change. *Apply* can also sign out every other session.
- **Deviations:** a setting may stay below the level only with a written reason (in the preview, or when you change a policy). The *Security* tab lists each deviation with who recorded it and when; it is audited (`security.deviation`, `security.deviation_removed`) and removed once the setting meets the level again. Choosing a level over plain HTTP on the first-run screen records the HTTPS deviation by itself, so you can turn HTTPS on afterwards.
- **Security posture:** the same tab grades the installation item by item (✅ / ⚠ / ⛔): HTTPS for this browser, installation profile and access mode (personal share listener, allowlist, access proxy and Cloudflare Access verification), every rule of the level, administrators and users without 2FA, where the encryption key lives (next to the database or separate), `WRM_ALLOW_ANY_ORIGIN`, guest links without expiry, RDP connections that accept any certificate (`rdp_any_cert`: their number; a warning from Business on), signed updates, the current version, the audit hash chain and, on Business and Enterprise, JIT coverage of production-tagged connections (`jit_production`), and with directory sign-in whether its confirmations prove a new sign-in (`sign_in_time`). Every item says why it matters and how to fix it. Plain HTTP on a non-loopback listener is critical at every level, with **Use a self-signed certificate** writing `HTTPS_SELF_SIGNED=1` to the service environment file; with `require_https` on, non-loopback plain HTTP pages redirect to HTTPS, API calls are refused (health checks stay open), and addon app dialogs warn about plain HTTP ports. *Export JSON* and *Print / PDF* produce a report for auditors.

### Installation profile and access model

WRM asks on the first start whether it runs as a **personal** installation (on your own computer) or on a **server** (multi-user). Existing installations infer the profile from `LISTEN_ADDR`: **server** when it is not loopback, otherwise **personal**. The profile, the optional share listener and the server access mode are in *Admin panel → Security policies → Access model* and on the security posture page.

| Setting | Default | Meaning |
|---|---|---|
| `install_profile` | inferred | `personal` keeps the main interface on localhost (the first-run wizard asks); `server` exposes the main listener on the chosen network |
| `share_listen_addr` | – | Personal installations: optional HTTPS-only share listener (e.g. `0.0.0.0:8443`). It serves only `/share`, guest sign-in, share WebSockets, the share file routes and the static assets they need; everything else answers 404, even with an administrator session cookie. The share dialog shows its address and offers to turn it on |
| `access_mode` | `any` | Server installations: `any` (as before), `allowlist` (only `access_allow_cidrs`; loopback always allowed; connections closed before TLS/HTTP) or `proxy` (only `WRM_TRUSTED_PROXIES`, optionally with Cloudflare Access verification) |
| `access_allow_cidrs` | – | comma-separated CIDRs/addresses for `allowlist`; changing the list asks for step-up and a list that excludes the current administrator's address is refused |
| `cf_access_team_domain` + `cf_access_aud` | – | With `access_mode=proxy`: every request must carry a valid `Cf-Access-Jwt-Assertion` JWT from the team's JWKS (`https://<team>/cdn-cgi/access/certs`), matching audience, issuer, expiry and not-before. Generic reverse proxies need neither |
| `cf_access_email_login` | `0` | Optional: a verified assertion e-mail signs in a user only when it matches an explicitly verified linked OIDC identity of an enabled provider; unverified e-mails never match |

- **Business and Enterprise** require `allowlist` or `proxy`; without a configured path WRM records an automatic deviation instead of locking administrators out.
- The share listener always uses HTTPS (configured certificate or self-signed) and is started at boot; restart WRM after changing `share_listen_addr`.

### Just-in-time access for people (plan A1)

An administrator can require an approved, time-limited request before a person may use certain connections. It is **off by default** (`jit_enabled=0`), so an upgrade changes nothing until it is turned on. Full guide: help article [Just-in-time access](remote-manager/help/en/access-requests.md) (also in Croatian).

- **Rules** (*Admin panel → Just-in-time access*): a rule covers a connection directly, a folder subtree or a tag (`env:prod`); it chooses approvers (`operators`, `admins`, `teams:<names>`), maximum/default minutes, whether a reason is required and whether the connection owner is covered too (`applies_to_owner`). The rule form lets you pick the connection or folder by name (with a search in long lists) and suggests the tags in use; it previews every connection the rule covers, and the other connections that lead to the same servers and are protected with them. No matching rule means the old behaviour; folder and tag rules match recursively / by tag.
- **A rule protects the server:** a grant is also needed for other connections to the same address and port (copies, quick connections, another spelling of the address) or with the same trusted SSH host key, for connections that go through a protected one (jump host, WRM tunnel proxy) and for connections whose BMC is a protected one. A WRM tunnel proxy runs with the access of the person who connects through it. What an ordinary user tags or files in folders binds only their own connections (and those that use their vault credential); connections of administrators, and connections a rule names directly, bind everybody. With several rules every one must be satisfied: the shortest time, a reason if any wants one, and an approver all of them allow (`operators + admins`). A grant for a tag or folder answers the rule for that tag or folder only.
- **Stored secrets and edits:** showing, exporting or rotating a vault credential or key that a protected connection uses needs access to that connection, and so does sending such a vault password to a server its host list does not name (a new connection, proxy or BMC, a Git file template); duplicating a protected connection copies its login and needs access too. An export with secrets leaves locked ones out (`secrets_left_out`). Changing the address, tags or folder of a protected connection and deleting it need access too, for its owner and for share members; administrators are exempt, and the audit entry keeps the old and new tags and folder. A grant ends with the address it was given for. When the rules cannot be read, protected connections stay closed.
- **Requests and grants:** a protected connection shows a 🔒 badge in the tree. Opening it asks for the duration, reason and optional ticket (`POST /api/access/requests`). The requester cannot approve their own request (also not administrators); approvers see waiting requests in the 🔐 inbox (top bar badge, `/?access=<id>` link, `GET /api/access/pending`) with reason, ticket, duration, scope and the requester's recent requests. A request that nobody decides expires after 7 days.
- **Approve / deny / revoke / cancel:** approve sets `starts_at`/`expires_at`, and the approver can shorten the time and add a note; deny closes the request; cancel withdraws an own pending request; revoke ends an active grant early. Approval and revocation use `requireStepUp` when step-up is on. The account menu shows the own waiting requests (to cancel) and the own active access with a countdown (`GET /api/access/grants`); the 🔐 inbox also lists the active access of others that the approver may revoke (`GET /api/access/grants?all=1`).
- **Expiry and revoke end live sessions:** a 30 s loop marks expired grants (`access.expire`) and sends a 10-minute warning notification (`access.expiring`) before expiry. Expiry and revocation close only the terminals, desktops, file sessions, tunnels, AI sessions and addon app connections opened under that grant; unrelated sessions stay open. A login that is still running at that moment opens nothing. The first use of a grant per connection is audited (`access.use`).
- **Break-glass:** a break-glass administrator may open a protected connection without a grant after confirming a reason; the bypass is audited (`access.break_glass`), raises a `security.alert` (`access_break_glass`) and notifies administrators. The client sends the reason with `X-WRM-BreakGlass-Reason` or `breakglass_reason`.
- **Lockdown:** refuses new requests and approvals.
- **Gate locations:** `authorizeConnection` (terminals, desktops, files, bookmarks, AI API, server-to-server transfer) plus interactive uses that load a connection directly (tunnels and web open, proxy test, BMC, show saved login and hostname, WinRM certificate, network tools, addon apps, Git files/runs/provision, environment plans and unlocks, chain checks that read a configuration file (when they are added or tested), Medium deploys, SSH key deploy/revoke, tests of unsaved connections). A login to a name WRM did not know is checked again when the server shows its host key, before the password is sent. Background monitoring, live status, saved chain checks and Git checks are not gated.
- **New settings:** `jit_enabled` (`0`), `jit_max_minutes` (`480`, 15–1440), `jit_default_minutes` (`60`), `jit_require_reason` (`1`). Forced with `WRM_JIT_ENABLED` etc.
- **Security posture:** `jit_production` on Business and Enterprise warns when connections tagged `env:prod` or `env:production` are not covered by any rule (shows the count).
- **Audit actions:** `access.rule_set`, `access.rule_delete`, `access.request`, `access.approve`, `access.deny`, `access.cancel`, `access.revoke`, `access.expire`, `access.use`, `access.break_glass` (neutral keys only, e.g. `grant_id`, `conn_id`). Notifications: `access.requested`, `access.decided`, `access.expiring`.

### Protected backups

Encrypted, immutable copies of the WRM database that a taken-over server can neither read nor delete. Off by default. The full guide, with bucket setup, policies and restore steps, is [Disaster recovery](docs/DISASTER-RECOVERY.md).

- **Set up** in *Admin panel → Backups*: choose an S3 storage of an administrator, paste one or more age public keys (`age1…`), turn backups on. WRM refuses a private key and never creates one.
- **What is stored:** the database and a manifest (version, time, SHA-256, end of the audit chain), compressed and encrypted. Stored passwords stay encrypted with WRM's own key, which is included only with `backup_include_key=1` (with a key store the wrapped key always is). Recordings, addon files and certificates are not part of it.
- **How it is protected:** S3 Object Lock in compliance mode for `backup_lock_days`; the storage key should only be able to write. WRM checks both when you save and once a day.
- **Restore:** `wrm -restore FILE -age-identity FILE -data-dir DIR` with WRM stopped. **Test it regularly** on another computer with `wrm -restore-test`; that computer can report the result to WRM with a token of its own.
- **Limits:** one backup can be at most 5 GB. An attacker who controls the server can stop new backups or write false ones, but the locked older ones stay.

### Copies WRM makes by itself

- **Before every upgrade:** the first start of another version copies the SQLite database, and the encryption key when it lies in the data folder, to `<database>.copies/<time>_<old>_to_<new>/`. The last three stay. If the copy fails, WRM starts anyway, says so to administrators and tries again at the next start. With PostgreSQL use its own backups.
- **Recovery file:** *Admin panel → Backups → Save the recovery file…* downloads the database and the key, encrypted with a random password of 25 characters. WRM shows it once and does not keep it. Keep the file outside this computer and the password in a password manager.
- **Restore:** `wrm -restore FILE_OR_FOLDER -data-dir DIR` with WRM stopped; a recovery file asks for its password.
- **Limits:** the copies next to the database do not help when the computer is lost, and they are as readable as the database itself. Recordings and addon files are in neither copy.

### File storage

Session recordings and addon files can live encrypted in an S3 storage instead of on the disk of the WRM server. Off by default. The guide is the help article [File storage for recordings and addons](remote-manager/help/en/file-storage.md); what goes where, key rights, standby and limits are in [File storage](docs/FILE-STORAGE.md).

- **Set up** in *Admin panel → File storage*: choose an S3 storage of an administrator and save. New recordings are uploaded after the session ends; **Move to the storage** brings the older ones, **Move back to this server** returns everything.
- **Encrypted before upload**, each file with its own key. The keys are in the WRM database, so the files can only be read with the database **and** WRM's encryption key: turn on [protected backups](#protected-backups) first.
- **Nothing is lost on the way:** a local file is removed only after the uploaded copy was read back and compared. While the storage does not answer, sessions go on and recordings wait on the server.
- **Damaged or exchanged files are refused**, for replay as for addons, with an audit entry and an alert.
- **Before you install an older version of WRM**, move the files back; it cannot read the storage.
- [Several WRM servers](#several-nodes) need it, so that every one of them can play every recording.

### PostgreSQL

WRM can keep its data in a PostgreSQL database (14 or newer) instead of a SQLite file, for example a managed one with point-in-time recovery. Off by default, and SQLite stays the right choice for most installations. The full guide, with the database account, TLS, moving and backups, is [WRM on PostgreSQL](docs/POSTGRESQL.md).

- **Turn it on** with `DB_URL=postgres://wrm@db.example.com:5432/wrm` and `DB_PASSWORD_FILE`. WRM connects only over TLS with a checked certificate, or through a Unix socket.
- **Move an existing installation** with WRM stopped: `wrm -migrate-to-postgres`. It copies everything in one transaction and compares a checksum of every table and the audit log; the SQLite file is not changed. `wrm -export-db FILE` goes the other way.
- **[Protected backups](#protected-backups)** work the same: WRM writes a copy of the PostgreSQL database into a SQLite file, encrypts it and stores it with Object Lock.
- **The Security page** checks the connection and warns when WRM's database account has more rights than it needs.
- **One WRM server at a time**, as before: a second one on the same database waits and then ends with a message. When several servers should work together, start each one as a [node](#several-nodes).

### Several nodes

Two or more WRM servers, called nodes, can work on one PostgreSQL database behind a load balancer, so that people can go on when one of them fails or is being maintained. Off by default. The full guide, with tested examples for HAProxy, nginx and Docker Compose, is [Several WRM nodes](docs/NODES.md).

- **When a node fails**, its users stay signed in and go on at another node, usually within half a minute. What ran on it ends, as after a restart of WRM: terminals, desktops, AI sessions, transfers, tunnels.
- **Turn it on** with `WRM_NODE` and `WRM_NODE_LISTEN` on every server. All of them need the same encryption key (key store or `ENCRYPTION_KEY_FILE`), the same version and the same environment, and [file storage](#file-storage) for recordings.
- **Any load balancer** that passes on WebSockets works. Sticky sessions are not required, they only save a hop between the nodes.
- **Admin panel → Nodes** shows which nodes run, what runs on each, which one leads and which variables differ. *Overview* lists the open terminals and desktops of all nodes and can end them on any of them.
- **Lockdown, disabled accounts and withdrawn access** take effect on all nodes at once.
- **Updates** need all nodes stopped: different versions do not work together.

### Encryption key and key store

Stored passwords, private keys and tokens are encrypted with one key. By default it is a file next to the database or in the service's data directory. The full guide is the help article [Key store and encryption key](remote-manager/help/en/key-store.md).

- **Key store:** set `WRM_KEYSTORE` and run `wrm -keystore-wrap`. HashiCorp Vault transit, Azure Key Vault or AWS KMS then holds the key that opens WRM's key; only a wrapped copy is on the disk, and every use is in the log of the key store. Remove the plain key afterwards (keep an offline copy).
- **Fail closed:** without the key store WRM does not start. A running WRM is not affected.
- **A missing or another key stops the start.** The database remembers which key it belongs to. When the key file is gone, empty or from another installation, WRM does not start, says where it expects the key, and never overwrites a key file. Only when the key is lost for good: `wrm -new-encryption-key` with WRM stopped goes on with another one; the stored passwords, keys and 2FA secrets are lost then.
- **Rotation:** `wrm -rotate-encryption-key` with WRM stopped. All secrets are converted in one transaction; an interrupted run finishes at the next start. Older backups need the previous key.
- **Limits:** a running WRM has the key in memory, so a key store protects copies of the disk and backups, not a server that is already taken over. Deleting the key in the key store makes the stored secrets unreadable for good.

### After an incident

- **Stop user** (*Admin → Users → ⋯*) ends everything of one account and disables it. **Lockdown** (*Admin → Security*, `wrm -lockdown on`) keeps everybody except break-glass administrators out.
- **Rotation list** (*Admin → Security → Lockdown*, `wrm -rotation-list`): when the server itself may be compromised, every stored secret has to be replaced. The list names each one with its owner, where it is valid, the connections that use it and how to replace it, as CSV or JSON. It never contains a value; keep it confidential anyway, because it is a map of your systems.
- The guide is the help article [After an incident](remote-manager/help/en/after-an-incident.md). [Disaster recovery](docs/DISASTER-RECOVERY.md) has the complete runbook and the warm standby.

### Roles, teams, step-up and break-glass

**Roles.** Every account has one role, set when it is created or later in *Admin panel → Users → ⋯*:

| Role | What it can do |
|---|---|
| **Administrator** | Everything, as before. |
| **Security auditor** | Reads the audit log, terminal sessions and recordings, file transfers and the security posture in the admin panel. Cannot change anything except the own account (password, 2FA, sessions, appearance), open connections, use the AI assistant or AI connections; WRM answers `403` with `"read_only": true`. Changing someone to auditor ends their terminals, tunnels, addon app windows and AI sessions; what they shared before stays shared until you end it. |
| **Operator** | A user who also passes policies set to `operators` (for example tunnels or Git updates for the operations staff only). |
| **User** | As before. |

**Teams.** *Admin panel → Teams* creates teams with members and optional **leads** (★). Teams are used in three places:
- **Shares:** in the share dialog (*Members only* mode) add a team with a role; every member gets that role, and people added to the team later get it too. Removing someone from the team closes what they opened through the share at once. A person in several teams gets the highest role; a direct member role that is higher wins.
- **Policies:** every *who may use it* policy (tunnels, remote forwarding, serial ports, network tools, proxies, Git checks/updates/upgrades/rollbacks/restarts/installs/Medium/transfers/merge requests, Bitwarden, AI assistant, personal AI keys, OpenCode, the OpenCode sandbox and AI connections) accepts `operators` (administrators and operators) and `teams:<name>,<name>` (administrators and members of those teams) besides `off`, `admins` and `all`. In *Policies* choose *Choose teams…*. A team named in a policy cannot be deleted or renamed until the policy changes.
- **Handover:** the lead of a leaving user's team is the suggested new owner (see below).

**Step-up confirmation.** With `require_step_up` on (required by the Business and Enterprise levels), these actions ask for your password, and your 2FA or a recovery code when the account has 2FA: changing policies, changing the security level, creating administrators or auditors, changing a role, disabling, deleting or turning break-glass on for a user, resetting a password or 2FA, revealing a stored credential password, rotating a credential, exporting a private key, using a vault password in a new connection, proxy or BMC when no host list names its address and every hop to it, installing from Git with a vault password in a file, and exporting connections with secrets. Sending a saved password or token to a changed address, rotating a credential to a password you choose, and replacing a known SSH host key ask for it also with `require_step_up` off. The confirmation lasts `step_up_minutes` (default 10) in that browser session; signing in counts as one. Wrong confirmations are counted for that session: after `login_max_failures` of them it is signed out, and a lock of the account at the sign-in page does not stop a signed-in user from confirming. Every confirmation is audited (`auth.step_up`, `auth.step_up_failed`).

**Break-glass administrator.** Mark a local administrator account as break-glass (*Admin panel → Users → ⋯*) for emergencies, for example when the directory sign-in of a later version is down. It must use 2FA (its sessions end until 2FA is set up), it can be limited to `break_glass_ips` (IP addresses or networks such as `10.0.0.0/24`), and every sign-in is audited (`auth.break_glass_login`) and sent to all other administrators as a notification.

**Handover when deleting a user.** *Delete* shows what the user owns (connections, folders, credentials, SSH keys, shares, proxies) and asks what happens to it: delete it with the account, or hand it to another active account (the team lead is suggested, administrators are listed). The receiver becomes the owner; shares keep their members and teams, so people keep their access. A folder whose name the receiver already uses gets the old owner's name added. The handover is audited (`admin.user_handover`) with the counts.

### Directory sign-in (OIDC)

Companies sign in with their directory instead of WRM passwords. *Admin panel → Directory sign-in*:

1. **Add a provider:** choose the kind (Microsoft Entra ID, ADFS, Okta, Keycloak, Google Workspace, other OpenID Connect); the editor shows where to create the client at that provider. Register the **redirect address** shown (`https://<WRM address>/api/auth/oidc/callback`; behind a reverse proxy set it in the provider, or set `ai_mcp_public_url`). Enter the **issuer** (Entra: `https://login.microsoftonline.com/<tenant ID>/v2.0`, your own tenant, not `common`), the **client ID** and the **client secret** (stored encrypted, never shown again).
2. **Test connection** checks step by step: the issuer address, the discovery document, the endpoints, the signing keys, PKCE and whether WRM can check users later (`offline_access`). A failed step says what to fix.
3. **Rules** decide who may sign in: each rule names a claim (`roles` for Entra app roles, `groups` for group IDs, `hd` for a Google Workspace domain, or any other claim), a value, a WRM role and optional teams. The strongest matched role wins (*Administrator* > *Security auditor* > *Operator* > *User*); teams of every matched rule are added. Values are compared without case. Without rules, only WRM accounts that were linked by hand may sign in.
4. **Create accounts on first sign-in** (on by default) makes an account for a person a rule matches. The username comes from `preferred_username` (or the claim you choose); a name already taken gets a number added. Such an account has no password (*signs in only through the directory*).
5. **Test sign-in** opens the provider in a new window and shows what it sent (claims), which account would be used or created, the role and teams, whether MFA was proven and whether a refresh token came back. Nothing is created.
6. **Enable** the provider: the sign-in page shows *Sign in with <name>*.

How it behaves:
- **Identity:** a person is the directory's immutable ID: Entra's tenant and object ID (`tid` + `oid`), otherwise issuer + subject (`iss` + `sub`). E-mail addresses and names are never used to find an account, so renaming someone or re-using a name in the directory does not give anyone else's account.
- **Every sign-in follows the directory:** the role and the teams added by rules (`team_members.source = 'oidc'`) are updated; teams an administrator added by hand stay. A person no rule matches any more is refused and their open sessions end. The last active administrator is never demoted by a sign-in (audited `oidc.role_kept`). Break-glass accounts stay local and cannot be linked.
- **MFA:** with *Require MFA proven by the provider* the ID token must show a second factor (`amr` such as `mfa`, `otp`, `hwk`) or one of the listed values in `acr` or Entra's `acrs` (authentication context, requested through the `claims` parameter; for other providers through `acr_values`). With **Accept only these values** (`require_context`) one of the listed values must be there and a second factor alone is refused; use it to limit WRM to managed devices, see the help article *Device trust*. Microsoft Entra v2 tokens carry no `amr`: enforce MFA there with Conditional Access and an authentication context (for example `c1`). A provider that proves MFA satisfies `require_2fa`; otherwise an account that uses WRM's own 2FA enters its code after the directory sign-in, and `require_2fa` asks other accounts to set it up.
- **Regular check:** every `oidc_revalidate_minutes` WRM uses the refresh token to ask the provider whether each signed-in person may still sign in. A refused refresh (account disabled or deleted, password reset, consent revoked) or a refreshed token that no longer matches a rule ends the person's sessions, terminals, tunnels, rooms and AI sessions (audited `oidc.access_ended`). Without a refresh token, or while the provider cannot be reached, directory sessions end after `oidc_unverified_hours` without a successful check. The list of linked accounts shows the last check and its error.
- **Step-up:** accounts without a password confirm dangerous actions through the provider (it is asked to sign the person in again); accounts with a password can use either. WRM accepts it only when the token says when the person signed in (`auth_time`). Microsoft Entra ID sends that only when you turn it on: *App registrations → your application → Token configuration → Add optional claim → ID → auth_time*. *Test sign-in* and the security posture show whether it arrives; for a provider that cannot send it there is *Accept a confirmation without a sign-in time* (on for providers added before v14.54, off for new ones).
- **Linking existing accounts:** in *Settings → Security → Organisation accounts* a signed-in user connects their directory account (the provider window must confirm the same person); afterwards they can sign in either way. An administrator can unlink accounts in the list; unlinking ends the directory sessions.
- **Password sign-in only for emergencies:** `local_login` = `break_glass` leaves the password form only to break-glass administrators (folded behind *Emergency sign-in with a local account*) and closes self-registration. It takes effect only while a provider is enabled. The Enterprise level requires it.
- Audited: `oidc.provider_saved`, `oidc.provider_deleted`, `oidc.account_created`, `oidc.identity_linked`, `oidc.identity_unlinked`, `oidc.role_synced`, `oidc.access_ended`, `oidc.test_sign_in`, `auth.oidc_refused` (with the reason) and `auth.login` with `method: oidc`.

### LDAP / Active Directory and SCIM

**LDAP / Active Directory sign-in.** *Admin panel → Directory sign-in → LDAP / Active Directory → Add directory*:

1. **Kind:** *Active Directory* or *other LDAP* (OpenLDAP, 389 Directory Server, FreeIPA and similar). The kind fills in the user filter, the sign-in attribute (`sAMAccountName` / `uid`) and the ID attribute (`objectGUID` / `entryUUID`); change them under *Advanced* if your directory differs.
2. **Server:** `ldaps://dc1.example.com` (port 636) or `ldap://dc1.example.com` (port 389, StartTLS is then mandatory). Plain LDAP without TLS is not possible. When the directory's certificate comes from an internal CA that the WRM host does not trust, paste that CA certificate (PEM).
3. **Service account:** the DN (for example `CN=svc-wrm,OU=Service,DC=example,DC=com`) and password of an account that may read users and groups. The password is stored encrypted and never shown again; changing the server address asks for it again.
4. **Base DN** where users are searched, for example `DC=example,DC=com`.
5. **Test connection** checks step by step: the address, the connection, TLS and the certificate, the service account, the base DN, whether users are found, and for a test name the account, its immutable ID and its groups. A failed step says what to fix.
6. **Rules** decide who may sign in: `group` matches a group name or DN (nested groups included, in Active Directory also the primary group, usually *Domain Users*; with a **group base** only groups under it), any other claim matches a user attribute (for example `department`). The strongest matched role wins; teams of every matched rule are added.
7. **Create accounts on first sign-in** makes an account for a person a rule matches, named after the directory's sign-in name. **Test sign-in** checks a name and password and shows the account, groups, attributes and what WRM would do, without creating anything.
8. **Enable** the directory. It can only be enabled while the service account works.

How it behaves:
- **Signing in:** on the normal sign-in page with `name`, `DOMAIN\name` or `name@domain` and the directory password. WRM finds the person with the service account and checks the password by binding as them; the password is never stored, and an empty one is refused (servers would treat it as an anonymous bind). Failed directory sign-ins count towards the same lockout as local ones.
- **Identity:** the person is the directory's immutable ID (`objectGUID`, or the chosen ID attribute), never the name.
- **When a directory does not answer** or cuts its answer off, the sign-in is refused with a message that says so and does not count as a wrong password. Other directories are still asked. Active Directory's reasons (password expired, must be changed, account expired, not at this hour) are shown only to somebody who typed the right password.
- **Refused accounts:** disabled (`userAccountControl`), locked, expired (`accountExpires`) and, on other LDAP servers, `nsAccountLock`, `loginDisabled` or `pwdAccountLockedTime` accounts cannot sign in.
- **Regular check:** every `ldap_sync_minutes` (default 15) WRM looks up every linked account with the service account. A deleted, disabled, locked or expired account, or one no rule matches any more, loses its sessions, terminals, tunnels, rooms, AI sessions and AI connections at once (audited `ldap.access_ended`); role and team changes are applied (`team_members.source = 'ldap'`). *Check now* runs it on demand. The directory card shows the last check and a ⚠ when it failed.
- **Linking existing accounts:** in *Settings → Security → Organisation accounts* a signed-in user links their directory account with its name and password (WRM asks for a fresh confirmation first). From then on the account signs in with its directory password; WRM no longer keeps a local password for it. An administrator can unlink accounts in the list; the user then needs a password reset to sign in locally.
- **Directory passwords in WRM:** such accounts cannot change their password in WRM; step-up and 2FA changes are confirmed with the directory password.
- `local_login` = `break_glass` also applies while a directory is enabled: only break-glass administrators keep a local password.
- Audited: `ldap.directory_created`, `ldap.directory_updated`, `ldap.directory_deleted`, `ldap.account_created`, `ldap.identity_linked`, `ldap.identity_unlinked`, `ldap.synced`, `ldap.access_ended`, `ldap.test_sign_in`, and `auth.login` / `auth.login_failed` with `method: ldap` (refusals with the reason).

**SCIM provisioning.** With SCIM 2.0 an identity provider (Microsoft Entra ID, Okta, …) creates, changes, disables and deletes WRM accounts and groups at once. *Admin panel → Directory sign-in → SCIM provisioning → Add provisioning client*:

1. Name the client, pick the **sign-in provider** (OIDC) at which its accounts sign in, and optionally add rules that turn group names into roles (`group` = `WRM Admins` → Administrator).
2. Copy the **token** (`wrm_scim_…`); it is shown only once and stored only as a hash. *New token* replaces it, *Revoke* stops the client.
3. In the identity provider set the **tenant URL** to the endpoint shown (`https://<WRM address>/scim/v2`) and the **secret token** to the copied token. In Entra ID: *Enterprise application → Provisioning → Automatic*. Map `externalId` to `objectId` so the person's first sign-in through [directory sign-in (OIDC)](#directory-sign-in-oidc) uses the provisioned account.

How it behaves:
- A client sees only the accounts and groups it created; local accounts and other clients' accounts are invisible to it, and names never link accounts.
- Provisioned accounts have no password; they sign in through the directory. The first OIDC sign-in links the account when it comes from the client's sign-in provider, its `externalId` equals the token's `oid` (Entra ID, tokens with `tid`) or `sub` (every other provider), and the account has no directory link yet. A client without a chosen provider uses the only one that is on; with several, or when the chosen one is off, an administrator picks one first. Until then WRM refuses the first sign-in of such a person: another provider cannot take over the account, and nobody gets a second one that provisioning would not end.
- `active: false` or deleting the user disables the account and ends its sessions, terminals, tunnels, rooms, AI sessions and AI connections; WRM keeps the account so an administrator can hand its work over. The last active administrator is never disabled or demoted: the request gets 409, nothing of it is stored (`scim.disable_refused`), and administrators get one alert a day until another account is an administrator.
- Groups become WRM teams named `<group> (SCIM)`; membership follows the group. A team made by hand is never taken over.
- The identity provider is the source of truth for the accounts it provisions: `active: true` re-enables such an account even when an administrator disabled it in WRM. To keep someone out, disable or unassign them in the identity provider.
- Supported: Users and Groups (create, read, replace, PATCH, delete), `filter=userName eq "…"`, `externalId eq "…"` or `id eq "…"` (groups: `displayName`, `externalId`, `id`), `startIndex` / `count`, `ServiceProviderConfig`, `ResourceTypes`, `Schemas`. Limits: 600 requests a minute per address, 1 MB per request.
- Audited: `scim.client_created`, `scim.client_updated`, `scim.token_rotated`, `scim.client_revoked`, `scim.user_created`, `scim.user_updated`, `scim.user_disabled`, `scim.user_deleted`, `scim.group_created`, `scim.group_renamed`, `scim.group_deleted`, `scim.team_created`.

**Ending access.** Every route that stops an account (an administrator disabling it, OIDC revalidation, the LDAP check, SCIM) ends the same things: sign-in sessions, terminals, tunnels, collaboration rooms, AI sessions and AI connections (MCP tokens).

### SIEM export, alerts and lockdown

Since v12.6.26 (`remote-manager/siem.go`, `alerts.go`, `lockdown.go`), in *Admin panel → Security*.

**SIEM export.** *SIEM export → Add destination*, choose the kind, fill in its fields and save (step-up). *Test* sends one `siem.test` event and shows the answer.

| Kind | Address | Secret | Notes |
|---|---|---|---|
| Syslog (RFC 5424 over TLS) | `host:port` (usually 6514) | private key of the client certificate (optional) | RFC 5425 octet counting; structured data `wrm@32473` with the main fields, the whole event as JSON in the message; facility `authpriv` (10) unless set; severity notice, warning for failures, critical for `security.alert` |
| JSON lines file | absolute path on the WRM host ending in `.jsonl`, `.json` or `.log` | – | one event per line, mode 0600, rotated at 100 MB keeping `.1`–`.3`; the folder must exist and the file must not be a symbolic link |
| Splunk HEC | the HEC address (`https://splunk.example.com:8088`) or the full `…/services/collector/event` | HEC token | `sourcetype` (default `wrm:audit`) and `index` optional |
| Elastic | the Elasticsearch / OpenSearch address | API key (optional) | `_bulk` into the index (default `wrm-audit`); refused documents are sent again, and one that is refused for its content five times is left out with an audit entry and an alert |
| Microsoft Sentinel | the data collection endpoint (`https://<dce>.<region>.ingest.monitor.azure.com`) | client secret of the Entra application | tenant ID, application (client) ID, the data collection rule's immutable ID and the stream (default `Custom-WRMAudit_CL`); the application needs *Monitoring Metrics Publisher* on the rule |
| Generic HTTPS | any HTTPS URL | token (optional) | POST of a JSON array of events; with a token WRM sends `Authorization: Bearer <token>` and `X-WRM-Signature: sha256=<HMAC-SHA256 of the body with the token>` |

HTTPS addresses must use HTTPS (plain HTTP only on loopback); an extra CA certificate (PEM) can be added for internal collectors. Redirects are not followed.

How it behaves:
- **Every event, in order, at least once.** Each destination keeps its own position in the audit log and sends up to 200 events at a time. A failed delivery is retried after 5 s, 10 s, 20 s … up to 5 minutes; nothing is lost while WRM keeps the audit log (`audit_retention_days`). A new destination starts with new events or, when chosen, with the whole kept audit log. *Send only these actions* limits a destination to action prefixes (for example `auth., admin., security.`).
- **Event fields:** `@timestamp`, `event` (`id`, `action`, `category`, `outcome`, `kind`), `observer` (product, version, host name), `hash` (`prev`, `this`: the audit chain, so the SIEM can prove nothing was removed), `user` (`id`, `name`, `roles`, `email`, `directory` with the provider and immutable ID for directory accounts), `source.ip`, `target`, `details` (always an object; a very long one is cut and comes as `details.text`), `connection_id`, `session_id`.
- **Status:** each destination shows *Delivering*, *Behind* (more than 1000 events waiting), *Failing* (with the last error, its time and the next try) or *Off*, with the sent and waiting counts and the last delivery.
- **Secrets** are encrypted at rest and never sent to the browser. Changing a destination's address or kind asks for the secret again, so a stored secret never goes to another server.
- Audited: `siem.destination_created`, `siem.destination_updated`, `siem.destination_deleted`, `siem.tested`, `siem.test_failed`.

**Security alerts.** Rules watch the audit log. A matching rule writes a `security.alert` entry (rule, summary, the action, user and address that caused it), which reaches the SIEM, and tells every active administrator in the Workboard inbox and through the `security.alert` notification. *Admin panel → Security* lists the recent alerts; *Policies → Security alerts* holds the rules:

| Rule | Setting | Raised when |
|---|---|---|
| Failed sign-ins | `alert_failed_signins` (10, 0 = off), `alert_failed_signins_minutes` (10) | that many failed sign-ins (password, 2FA, step-up, AI tokens) from one address or for one name within the window; once per window and key |
| Break-glass sign-in | `alert_break_glass` | a break-glass administrator signed in (SIEM only: administrators are already notified with `security.break_glass_login`) |
| New administrator | `alert_new_admin` | an account was created as, changed to, or synced from a directory as an administrator |
| Secret revealed | `alert_secret_reveal` | a stored password was shown, a private SSH key or connections with secrets were exported |
| AI full access | `alert_ai_full_access` | someone approved an AI command that WRM refuses without full access |
| Audit off | `alert_audit_off` | `audit_enabled` was turned off, or a SIEM destination was turned off or deleted; also when the database did not take audit entries (`security.audit_lost`), a SIEM refused entries for good (`siem.entries_skipped`), or a session could not be recorded or its recording reached `recording_max_mb` (`session.recording_failed`) |
| Last administrator | always on | an identity provider (SCIM) ended the last active administrator, who stays enabled; once a day |
| Server password reset | `alert_cli_reset` | `wrm -reset-password` reset a password, was refused, filed a request or got a wrong 2FA code, see [Password reset on the server](#password-reset-on-the-server) |

Security events (`security.*`) are recorded even with `audit_enabled` off.

**Stop user.** In *Admin panel → Users* → ⋯ → *Stop user* (step-up): the account is disabled and its sign-in sessions, terminals, file transfers, shared sessions, tunnels, addon app connections, AI sessions and AI connections end at once. Its shares are paused: what others have open through them ends, and nobody gets in, also not with a guest link. WRM then shows how many of each were ended. Enable the account again when it is safe; its shares then work again. Not possible for yourself or the last administrator. Audited `admin.user_stopped` with what was ended.

**Lockdown.** For an incident: only break-glass administrators can sign in or keep a session.
- **Turning it on:** *Admin panel → Security → Lockdown → Lock down WRM* with a reason everyone sees (a fresh confirmation is always asked). It is refused while there is no break-glass administrator, because nobody could sign in. On the WRM host: `wrm -lockdown on -lockdown-reason "incident 42"` (also `off` and `status`); a running WRM applies it within five seconds. `WRM_LOCKDOWN=1` forces it at start and cannot be ended in the UI.
- **What happens:** everyone except break-glass administrators is signed out, their terminals, file transfers, shared sessions, tunnels and addon app connections end; all AI sessions and AI connections end and AI is refused as with the AI kill switch; shares are refused. The response lists what was ended. Administrators who are not break-glass are signed out too.
- **During the lockdown** the sign-in page shows it with the reason, and only break-glass administrators can sign in (password and 2FA; directory sign-in is refused).
- **Ending it:** a break-glass administrator presses *End lockdown*, or `wrm -lockdown off` on the host. Accounts, shares and AI settings are as before; people sign in again.
- Audited: `security.lockdown_on`, `security.lockdown_off`, `security.lockdown_enforced` (applied at start or from the command line), and refused sign-ins with the reason `lockdown`.

### Updates & self-update

- **Update check:** once a day (and with *Check now*) WRM asks the GitHub releases API of `update_repo` (default this project) for the latest release. Only the repository path and a fixed `User-Agent` are sent: no user data, no installation ID. A proxy comes from `update_proxy` or `HTTPS_PROXY` / `HTTP_PROXY`. Air-gapped installations turn it off with `update_check` (`WRM_UPDATE_CHECK=off`).
- **Version badge:** when a newer release exists, the top bar shows **⬆ Update vX.Y.Z** (only ⬆ on narrow screens) and the sign-in page shows *update available vX.Y.Z*. The badge opens the release notes and the release page.
- **One-click update** (administrators, policy `self_update`):
  1. downloads `wrm-pro-vX.Y.Z-<os>-<arch>[.exe]` of the release next to the binary (with progress);
  2. verifies the **signature `SHA256SUMS.txt.sig`** (ed25519) of the release's `SHA256SUMS.txt` with the release key built into WRM (plus `update_signing_keys`, for example the key of your own fork), then the file's **SHA-256 against `SHA256SUMS.txt`**. It refuses the update when the signature is missing or wrong (once a key is known), or when the checksums file, its line or the hash does not match. Without any known key the dialog shows *Signature: not checked* and only the SHA-256 is verified;
  3. runs the new file with `-version`, which must answer the release's version;
  4. replaces the binary **atomically**: a rename over the old file (Linux, macOS, BSD), or on Windows a rename of the running `.exe` to `.exe.old` and the new file in its place (the `.old` file becomes the rollback copy on the next start). An antivirus scanner such as Windows Defender often keeps the freshly downloaded `.exe` open for a few seconds; WRM retries the rename for about 15 seconds and, if the file stays locked, copies its content into place instead;
  5. restarts: a service through its service manager (exit code 75: systemd, launchd, FreeBSD `daemon(8)`, Windows recovery), otherwise WRM starts itself again in place. The page waits and reconnects by itself.
  - The previous binary is kept as `<binary>.previous`: **↩ Roll back to vX.Y.Z** swaps it back and restarts.
  - Every step is audited: `system.update_check`, `system.update_started`, `system.update_downloaded`, `system.update_verified`, `system.update_installed`, `system.update_failed`, `system.update_restart`, `system.update_rollback`.
  - The database is never touched by the update itself; the new version runs its usual additive migrations, so the previous binary still starts on it.
  - The binary's folder must be writable by WRM; otherwise the dialog says so.
- **Newest binary in the folder:** copy a newer `wrm-pro-v<semver>-<os>-<arch>[.exe]` next to the running binary. A service switches to the newest valid one when it starts (it must answer `-version` with the version in its name; other platforms, older versions and files that do not answer are ignored). The update dialog offers **↻ Restart to vX.Y.Z** for it.
- **Docker:** a container never replaces itself. The badge and the release notes are shown; the dialog lists `docker pull ghcr.io/<owner>/wrm-pro:vX.Y.Z` and the compose commands instead.

### GitLab mirror

The project can be mirrored to a GitLab project by `.github/workflows/gitlab-mirror.yml` (`tools/gitlab-mirror.sh`). Pushes to `main` and `v*` tags run it immediately; other branches are mirrored by the daily run or a manual dispatch, so the GitLab token is never available to an arbitrary pushed branch. It pushes every branch and every `v*` tag to GitLab and removes branches that are gone from GitHub (the default branch is never force-pushed, so a diverging GitLab `main` makes the run fail instead of being overwritten). For every published release `build.yml` starts it with the tag, and it creates the matching GitLab release whose download links point to the signed GitHub assets (`SHA256SUMS.txt`, `SHA256SUMS.txt.sig`, binaries).

To turn it on, add under *Settings → Secrets and variables → Actions* the repository variable `GITLAB_MIRROR_URL` (`https://gitlab.com/<group>/<project>.git`) and the secret `GITLAB_MIRROR_TOKEN` (a GitLab project or personal access token with `write_repository` and `api`, role Maintainer). Without them every run ends with a notice and changes nothing. The token is sent in an HTTP header, never in a URL. Treat the GitLab project as a read-only copy: changes made only on GitLab are overwritten or fail the next run. A fork mirrors nothing unless it sets its own variable and secret and changes the owner check in the workflow.

### Mobile, responsive UI & installable app

- The top bar adapts to the available width, browser zoom and language while keeping its labels as long as it can: first the session label goes, then the less used buttons move one by one into the labelled **⋯** menu (Panels, Workboard, Keys, Storages, Chains, Tunnels, Tools, Git, Monitoring, Settings), and only then do the remaining buttons become icons. Your **avatar** opens the account menu (Settings, Appearance, Shares, Lock now, Sign out). The collaboration bar collapses its labels step by step.
- On tablets and narrow laptops (761–1024 px, also a desktop browser zoomed to 150–200 %): the Sessions/Snippets/Clipboard panel (and an AI view docked there) is a **slide-in drawer** opened with 🗂, so the work area keeps its width; the connection list stays.
- **Installable app (PWA):** *Settings → General → Install as an app* (or the install icon in the address bar; on iPhone/iPad: *Share → Add to Home Screen*) opens WRM in its own window, from the dock, start menu or home screen. The app caches only its own scripts and fonts (per version); connections and data always come live from the server, and without the server it shows an offline page. Browsers allow this only over **HTTPS with a trusted certificate** (or on `localhost`). The *Install as an app* row shows the steps for the current browser, or why installing is not possible (plain `http://`, an untrusted certificate, Firefox on the desktop); the *Install* button appears only when the browser can install right away.
- On phones (< 760 px): the connection list and the Sessions/Snippets/Clipboard panel become **slide-in drawers** (in the fixed start layout, whatever you arranged on a larger screen) (☰ and 🗂 buttons), windows open **full screen**, and a single tap opens a connection. Chat and People open as full-width panels.

---

## Keyboard shortcuts

| Where | Shortcut | Action |
|---|---|---|
| Anywhere | **Alt+N** | New window |
| Anywhere | **Esc** | Close menus / dialogs / panels |
| Voice call | **Ctrl+Shift+M** / **Ctrl+Shift+D** | Mute / deafen (also while a terminal has focus) |
| Voice call | your push-to-talk key (e.g. **F8**) | Hold to talk |
| Terminal | **Ctrl+Shift+F** | Search in terminal output |
| Terminal | **Ctrl+Shift+Space** | Snippet picker (Enter run, Shift+Enter insert) |
| Snippets panel | **Click** / **Shift+click** | Run in the focused terminal / insert without Enter |
| Terminal | **Ctrl+Shift+C** / select text | Copy |
| Terminal | **Ctrl+Shift+R** | Reconnect SSH |
| Terminal | **Enter** (when closed) | Reconnect |
| Terminal | **Ctrl+W** | Sent to the terminal (browser tab is not closed) |
| File manager | **Enter / Backspace** | Open / go up |
| File manager | **↑ ↓ Home End**, **Shift** | Move / extend selection |
| File manager | **Ctrl+A**, **Delete**, **F2**, **F5** | Select all, delete, rename, refresh |
| File manager | **Ctrl+F**, **Enter** in search | Filter, search subfolders |
| Editor | **Ctrl+S**, **Tab** | Save, insert tab |
| Window title | **Double-click** | Maximize / restore |
| Tab | **Middle-click**, **right-click** | Close, tab menu |

---

## Configuration

Medium runtime settings (introduced in v12.4.3b):

| Setting / environment override | Default | Purpose |
|---|---|---|
| `git_medium` / `WRM_GIT_MEDIUM` | `admins` | `off`, `admins`, `all`; trusted original-tool operators. Tool code imports always require administrator access. |
| `medium_host_ca` / `WRM_MEDIUM_HOST_CA` | `1` | Medium's Docker runtime also trusts the root certificates the WRM host trusts (needed behind proxies or antivirus that inspect HTTPS). |
| `medium_ca_file` / `WRM_MEDIUM_CA_FILE` | – | Path to a PEM file with extra root certificates for Medium's Docker runtime, e.g. a proxy's root CA. |
| `medium_docker_install` / `WRM_MEDIUM_DOCKER_INSTALL` | `1` | WRM may install and start Docker for Medium on its own host after an administrator allows it once in Medium step 2 (accepting Docker Desktop's licence on Windows and macOS). `0` hides **Install Docker** and stops automatic installation. |
| `medium_native` / `WRM_MEDIUM_NATIVE` | `admins` | Who may switch Medium projects to the WRM native engine and deploy, roll back and release locks with it (`off`, `admins`, `operators`, `teams:<names>`, `all`). Comparisons and dry runs only need `git_medium`. |
| `medium_default_engine` / `WRM_MEDIUM_DEFAULT_ENGINE` | `native` | Engine of Medium projects nobody chose one for: `native` (WRM deploys them for users allowed by `medium_native`; the original tool is optional) or `original`. Upgraded installations with the original tool imported start with `original`. |
| `medium_build_user` / `WRM_MEDIUM_BUILD_USER` | – | Unprivileged OS account that runs Medium builds on the WRM host (WRM must run as root on Linux/Unix). Empty: builds run with the WRM account. |
| `medium_command_timeout` / `WRM_MEDIUM_COMMAND_TIMEOUT` | `300` | Seconds one command of a native deployment may run on a server, such as `post_deploy` (30–86400). |
| `medium_transfer_timeout` / `WRM_MEDIUM_TRANSFER_TIMEOUT` | `3600` | Seconds the file transfer of one destination may take (600–86400). With the command timeout it decides when a lock left behind may be released by hand. |
| `medium_log_output` / `WRM_MEDIUM_LOG_OUTPUT` | `all` | Who sees command output in the Medium activity log: `all` (the user who ran it, administrators, everyone for the shared runtime), `admins`, `none`. Steps, results and errors are always shown. |
| `bitwarden` / `WRM_BITWARDEN` | `all` | `off`, `admins`, `all`; access to each user's own vault. |
| `bitwarden_idle_minutes` / `WRM_BITWARDEN_IDLE_MINUTES` | `15` | Unlock inactivity, 1–240 minutes. |
| `WRM_BITWARDEN_CLI` | `bw` on PATH | Official CLI executable override. |
| `WRM_BITWARDEN_NPM_REGISTRY` | `https://registry.npmjs.org` | npm registry used when the managed Bitwarden runtime is prepared (mirrors). |
| `WRM_MEDIUM_RUNTIME` | `auto` | `auto` uses Docker on Linux, macOS and Windows (a host runtime prepared earlier stays until the Docker runtime is prepared) and the host runtime elsewhere; `docker` or `native` choose explicitly. Windows always uses Docker. |
| `WRM_MEDIUM_DOCKER` | Docker on PATH/standard Desktop paths | CLI override, without shell arguments. |
| `WRM_MEDIUM_CONTAINER_IMAGE` | Pinned published WRM Linux image | Trusted custom runtime image; source is still imported privately. |
| `WRM_MEDIUM_PYTHON` | Python on PATH | Python 3.12+ executable for the private venv. |
| `WRM_MEDIUM_SSH_AUTH_SOCK` | unset | Optional SSH agent socket, restricted to users allowed server-side keys. |


**Environment variables**

At the start the log names every `WRM_*` variable that WRM does not know (for example a misspelled one) and every setting whose value it ignores.

| Variable | Default | Description |
|---|---|---|
| `PORT` | `8080` | Listening port |
| `LISTEN_ADDR` | `127.0.0.1:PORT` | Full listen address with the port, e.g. `127.0.0.1:8080` or `0.0.0.0:8080` (overrides `PORT`); set a non-loopback address to accept remote connections. In the personal installation profile the main listener is kept on loopback (same port); use the share listener for sharing |
| `DB_PATH` | `./remote_manager.db` | SQLite database file. Also with PostgreSQL the encryption key, addons and recordings are kept next to this path. |
| `DB_URL` | – | `postgres://user@host:5432/database`: use this [PostgreSQL](#postgresql) database instead of the SQLite file. TLS with a checked certificate (`sslmode=verify-full`) is required; `sslrootcert`, `sslcert`, `sslkey` and `pool_max_conns` can be added as parameters. A replica or a connection pool in transaction mode is refused. |
| `DB_PASSWORD_FILE` | – | File with the password for `DB_URL`; read again for each new connection. |
| `WRM_NODE` | – | Run as one of [several nodes](#several-nodes) on the PostgreSQL database: a name such as `node-1` (small letters, digits, hyphens), different on every server. |
| `WRM_NODE_LISTEN` | – | Address on which this node listens for the other nodes, e.g. `10.0.0.11:8444`. Only they may reach it. |
| `WRM_NODE_ADDRESS` | `WRM_NODE_LISTEN` | Where the others reach this node, when that is another address (it listens on `0.0.0.0`, or in a container). |
| `WRM_DB_INSECURE` | – | `1` = accept a database connection without a checked certificate (a serious finding on the Security page). |
| `ENCRYPTION_KEY` | – | Your own key for stored secrets (first 32 bytes are used; same derivation as v9). |
| `ENCRYPTION_KEY_FILE` | – | Read the key from a file (64 hex characters = raw 256-bit key, anything else is hashed). |
| `ENCRYPTION_KEY_DPAPI` | - | `1` = protect the generated key file with Windows machine-scope DPAPI (only readable on the same computer); plain key files are still read. |
| *(neither set)* | `<DB_PATH>.key` (system service: `<data dir>/keys/wrm.key`) | A random key is generated there on first start (mode `0600`; protected DACL on Windows). For a database that already holds encrypted values WRM never makes one: it stops and says which file is missing. |
| `WRM_KEYSTORE` | – | `vault-transit`, `azure-keyvault` or `aws-kms`: this key store wraps the key for stored secrets, and WRM does not start without it (see [Encryption key and key store](#encryption-key-and-key-store)). |
| `WRM_KEYSTORE_URL`, `WRM_KEYSTORE_KEY` | – | Address (`https://` only; not needed for AWS) and name of the key in the key store. |
| `WRM_KEYSTORE_WRAPPED_FILE` | `<DB dir>/encryption.key.wrapped` | The wrapped key. |
| `WRM_KEYSTORE_CA_FILE` | – | PEM file of a private CA for the key store. |
| `WRM_KEYSTORE_ROLE_ID`, `WRM_KEYSTORE_SECRET_ID_FILE`, `WRM_KEYSTORE_TOKEN_FILE`, `WRM_KEYSTORE_MOUNT`, `WRM_KEYSTORE_NAMESPACE` | – | Vault: AppRole or token, mount of the transit engine (default `transit`), namespace. |
| `WRM_KEYSTORE_TENANT_ID`, `WRM_KEYSTORE_CLIENT_ID`, `WRM_KEYSTORE_CLIENT_SECRET_FILE`, `WRM_KEYSTORE_AUTHORITY` | – | Azure: app registration; without a client secret the managed identity is used. |
| `WRM_KEYSTORE_REGION` | from the key ARN | AWS: region. Credentials come from the usual `AWS_*` variables or the role of the machine or container. |
| `HTTPS_CERT_FILE` + `HTTPS_KEY_FILE` | – | Serve HTTPS with this certificate and key (HSTS is sent). |
| `HTTPS_SELF_SIGNED` | – | `1` = create and use a self-signed certificate (`wrm-selfsigned.crt/.key` next to the database); the Security posture page can set this in the service environment file with one click and asks for a restart. It is valid for two years and renewed by itself 30 days before its end, with the same key. Browsers warn once, and again after a renewal; good for LANs and voice calls without a CA. |
| `HTTPS_SELF_SIGNED_HOSTS` | – | Extra host names/IPs for the self-signed certificate, comma-separated. |
| `WRM_RECORDINGS_DIR` | `<DB dir>/recordings` | Where session recordings are stored |
| `WRM_FILE_STORAGE` | `local` | `s3` keeps recordings and addon files in an S3 storage ([File storage](#file-storage)). `local` set here also stops all uploads and deletions there: use it for a test copy or a standby. |
| `WRM_FILE_STORAGE_ID`, `WRM_FILE_STORAGE_PREFIX` | `0`, `wrm-files` | Which storage (its number, shown as `#3` in the list of the *Storages* window, owned by an active administrator) and which folder in the bucket. |
| `WRM_TRUSTED_PROXIES` | – | Addresses or CIDRs of your reverse proxy (comma-separated, e.g. `127.0.0.1` or `10.0.0.5/32`). `X-Real-IP` / `X-Forwarded-For` / `X-Forwarded-Proto` / `X-Forwarded-Host` are trusted only on connections from them (client IPs in rate limits and audit, secure cookies). |
| `WRM_TRUST_PROXY` | – | `1` = old mode that trusts those headers from **every** client. Prefer `WRM_TRUSTED_PROXIES`; without a list WRM warns, and Business/Enterprise level ignores the headers. |
| `WRM_ALLOWED_ORIGINS` | – | Extra hostnames allowed as `Origin` (comma-separated), e.g. when a proxy rewrites the `Host` header |
| `WRM_ALLOW_ANY_ORIGIN` | – | `1` disables the origin check (not recommended) |
| `WRM_LOCKDOWN` | – | `1` forces a lockdown at start: only break-glass administrators can sign in, AI off, shares paused; it cannot be ended in the UI. With several nodes it counts everywhere while one node has it |
| `WRM_INITIAL_SECURITY_LEVEL` | – | `home` / `business` / `enterprise`: applied once at start while no security level was chosen (for installers); `WRM_SECURITY_LEVEL` forces and locks it |
| `WRM_<POLICY>` | – | Forces a policy from the admin panel, e.g. `WRM_REGISTRATION=open`, `WRM_REQUIRE_2FA=all`, `WRM_TURN_PUBLIC_IP=203.0.113.10`, `WRM_TURN_ENABLED=0`, `WRM_HOST_KEY_POLICY=strict`. |

**Policies** (*Admin panel*, or `WRM_<KEY>` in upper case)

| Key | Default | Meaning |
|---|---|---|
| `security_level` | `home` | `home` / `business` / `enterprise`, see [Security levels and posture](#security-levels-and-posture); changed in *Admin panel → Security*, not here |
| `require_https` | `0` | accept requests from non-loopback addresses only over HTTPS: API/MCP/WebSocket calls get 403 (except `/api/health`), browser pages redirect to `https://`, sign-in/registration/2FA are refused on plain HTTP (localhost stays available) |
| `install_profile` | inferred | `personal` (main interface on localhost, optional share listener) or `server`; inferred from `LISTEN_ADDR` until chosen in the first-run wizard or here |
| `share_listen_addr` | – | optional HTTPS-only share listener for personal installations (e.g. `0.0.0.0:8443`); serves only share routes, restart after changing |
| `access_mode` | `any` | `any`, `allowlist` (only `access_allow_cidrs`, loopback always allowed, closed before TLS/HTTP) or `proxy` (only `WRM_TRUSTED_PROXIES`, optional Cloudflare Access); Business and Enterprise require `allowlist` or `proxy` |
| `access_allow_cidrs` | – | comma-separated CIDRs/addresses for `allowlist`; changing it asks for step-up and a list that excludes the current administrator's address is refused |
| `cf_access_team_domain` | – | Cloudflare Access team domain (e.g. `team.example.test`) for `access_mode=proxy`; keys are read from `https://<team>/cdn-cgi/access/certs` |
| `cf_access_aud` | – | Cloudflare Access application audience tag; required together with the team domain to verify `Cf-Access-Jwt-Assertion` on every request |
| `cf_access_email_login` | `0` | sign in by the verified assertion e-mail only through an explicitly verified linked OIDC identity of an enabled provider |
| `require_step_up` | `0` | dangerous actions need a fresh password (and 2FA) confirmation, see [Roles, teams, step-up and break-glass](#roles-teams-step-up-and-break-glass); required by the Business and Enterprise levels |
| `step_up_minutes` | `10` | how long a step-up confirmation lasts (1–240) |
| `jit_enabled` | `0` | just-in-time access for protected connections; off keeps the old behaviour, see [Just-in-time access for people](#just-in-time-access-for-people-plan-a1) |
| `jit_max_minutes` | `480` | longest JIT grant (15–1440) |
| `jit_default_minutes` | `60` | default/suggested JIT request duration (1–1440) |
| `jit_require_reason` | `1` | every JIT request needs a written reason |
| `ssh_ca_enabled` | `0` | use WRM as SSH certificate authority for connections with login `WRM_CA`; existing logins are unchanged |
| `ssh_ca_ttl_seconds` | `300` | lifetime of a WRM-signed SSH user certificate (60-3600 s); ValidAfter is now minus 60 s, ValidBefore now plus this value |
| `ssh_ca_principals` | `{conn_user}` | comma-separated certificate principal templates: `{conn_user}`, `{wrm_user}`, `{team:<name>}` (only when the acting WRM user is in that team) and literal text such as `wrm-{wrm_user}` |
| `ssh_ca_source_address` | - | comma-separated WRM egress addresses or CIDRs written as the `source-address` critical option; empty = no restriction |
| `ssh_ca_users` | `admins` | whose connections get WRM certificates: `admins`, `operators`, `teams:<name>,…` or `all`; everyone but administrators is limited to `ssh_ca_user_principals` |
| `ssh_ca_user_principals` | - | comma-separated server accounts or patterns (`deploy, app-*`) for connections of users who are not administrators; a pattern never covers `root` |
| `backup_enabled` | `0` | protected backups of the WRM database, see [Protected backups](#protected-backups); the `backup_*` settings are changed in *Admin panel → Backups* |
| `file_storage`, `file_storage_id`, `file_storage_prefix` | `local`, `0`, `wrm-files` | where recordings and addon files are kept, see [File storage](#file-storage); changed in *Admin panel → File storage* |
| `backup_storage_id` | `0` | ID of the S3 storage for backups; it must belong to an active administrator |
| `backup_prefix` | `wrm-backups` | folder in the bucket |
| `backup_interval_minutes` | `15` | time between backups (5–1440); one daily copy is made as well |
| `backup_lock_days` | `30` | how long nobody can delete a backup (S3 Object Lock, compliance mode; 1–3650) |
| `backup_recipients` | – | age public keys (`age1…`, comma-separated) the backups are encrypted for |
| `backup_include_key` | `0` | also store WRM's encryption key inside the encrypted backup |
| `break_glass_ips` | – | IP addresses or networks (comma-separated) a break-glass administrator may sign in from; empty = anywhere |
| `local_login` | `all` | `all` / `break_glass`: who may still sign in with a password while a directory sign-in is enabled, see [Directory sign-in (OIDC)](#directory-sign-in-oidc); required `break_glass` by the Enterprise level |
| `oidc_revalidate_minutes` | `60` | how often WRM checks with the identity provider that signed-in directory users may still sign in (5–1440) |
| `oidc_unverified_hours` | `12` | directory sessions end after this long without a successful check (1–720) |
| `alert_failed_signins` | `10` | failed sign-ins from one address or for one name that raise a security alert (0 = off), see [SIEM export, alerts and lockdown](#siem-export-alerts-and-lockdown) |
| `alert_failed_signins_minutes` | `10` | the window in which failed sign-ins are counted (1–1440) |
| `alert_break_glass` / `alert_new_admin` / `alert_secret_reveal` / `alert_ai_full_access` / `alert_audit_off` / `alert_cli_reset` | `1` | the other security alert rules |
| `mail_security_notices` | `1` | security notices by e-mail to users with a confirmed address, see [E-mail](#e-mail) |
| `user_email_self` | `1` | users set their own e-mail address (confirmed by a link); off = only administrators set it |
| `password_reset_mail` | `all` | *Forgot password?* by e-mail: `all`, `users` (not administrators; required at Enterprise) or `off` |
| `registration_verify_email` | `1` | self-registered accounts start once their e-mail address is confirmed (when mail is set up) |
| `cli_password_reset` | `alert` | `alert` / `stopped` / `confirm`: how `wrm -reset-password` on the server behaves, see [Password reset on the server](#password-reset-on-the-server); required `stopped` by the Business and `confirm` by the Enterprise level |
| `ldap_sync_minutes` | `15` | how often WRM checks every account linked to an LDAP / Active Directory directory (5–1440), see [LDAP / Active Directory and SCIM](#ldap--active-directory-and-scim) |
| `registration` | `closed` | `closed` / `open` self-registration |
| `require_2fa` | `off` | `off` / `admins` / `all` |
| `passkeys` | `1` | Users may add and use passkeys. |
| `passkey_login` | `passwordless` | `passwordless` / `second_factor` (always asked after the password from users who have one) / `off` (only unlocking and step-up). |
| `passkey_synced` | `1` | `0` = only new passkeys that stay on one device (as the browser reports it). |
| `password_min_length` | `8` | 6–128 |
| `login_max_failures` | `10` | account lock (15 min) after this many wrong passwords |
| `session_idle_hours` | `168` | sign out after inactivity |
| `session_max_days` | `30` | maximum session age |
| `host_key_policy` | `tofu` | `tofu` / `strict` / `off`: SSH host keys, and the certificates of FTPS, BMC and RDP servers |
| `allow_server_keys` | `0` | allow *Key file* / *Auto* for non-admins |
| `max_upload_mb` | `0` | server-side upload limit per file (0 = unlimited) |
| `allow_secret_export` | `1` | allow users to export their secrets, export private keys of the key store and show vault passwords (after re-entering the password) |
| `allow_link_shares` | `1` | allow “anyone with the link” shares for guests |
| `link_share_max_days` | `0` | longest lifetime of a guest link in days (0 = no limit); a link without expiry is refused when set |
| `chat_file_max_mb` | `5` | file size in collaboration chat (0 = off) |
| `voice_enabled` | `1` | voice calls on/off |
| `voice_max_participants` | `12` | people per call |
| `turn_enabled` | `1` | built-in TURN relay |
| `turn_port` | `3478` | relay port (UDP + TCP) |
| `turn_bind` | `127.0.0.1` | address TURN listens on; use `0.0.0.0` when other computers must reach the relay |
| `turn_public_ip` | auto | public IPv4 of the server when behind NAT |
| `turn_host` | WRM host | host name browsers use to reach the relay |
| `turn_relay_ports` | `49152-65535` | UDP port range for relayed audio |
| `turn_allow_private` | `0` | allow relaying to private networks (never to other services of the WRM server itself) |
| `ice_servers` | Google + Cloudflare STUN | additional STUN/TURN servers (JSON) |
| `audit_enabled` | `1` | record security events (administrator actions are always recorded). Also `AUDIT_ENABLED` |
| `storages_enabled` | `1` | the Storages section and its API (kill switch) |
| `chains_enabled` | `1` | the Chains section, its API and its background checks (kill switch) |
| `chain_interval_s` | `30` | default check interval of a chain without its own `interval_s` (15–3600 s) |
| `chain_storage_check_s` | `300` | a chain's storage check asks the bucket (HEAD, or one LIST for a prefix) at most this often and reuses the answer in between; `0` asks on every poll (0–86400 s) |
| `storage_edit_kb` | `2048` | largest text object the storage editor (and the AI tools) open, in KB (1–8192) |
| `storage_check_minutes` | `15` | minutes between the background bucket checks (`HEAD`, one per storage) behind the status dots and `storage.down`/`up`; `0` turns them off (0–1440) |
| `audit_retention_days` | `365` | how long audit log, file transfers and chat history are kept (minimum 7) |
| `file_edit_history` | `1` | keep every file edit with its diff (*Admin → File edits*) |
| `file_edit_max_kb` | `1024` | larger files are recorded without a diff (16–10240) |
| `session_recording` | `1` | record terminal sessions. Also `SESSION_RECORDING_ENABLED` |
| `session_recording_input` | `0` | also record keystrokes (masked at password prompts) |
| `recording_retention_days` | `90` | how long recordings are kept (minimum 7) |
| `recording_max_mb` | `100` | size of a recording per session in MB (0 = unlimited). At the level Home the recording ends there, and the person in the session hears of it; at Business and Enterprise it goes on in the same file. Administrators get an alert in both cases |
| `tunnels_enabled` | `1` | SSH tunnels and web interfaces behind jump hosts; off stops running tunnels. Also `TUNNELS_ENABLED` |
| `tunnel_users` | `all` | `all` / `admins`: who may use tunnels (every *who may* policy also accepts `operators` and `teams:<names>`) |
| `tunnel_bind_any` | `0` | allow non-administrators to listen on network addresses (`0.0.0.0`, LAN IP) instead of `127.0.0.1` |
| `tunnel_remote_forward` | `off` | `off` / `admins` / `all`: remote port forwarding (`-R`) |
| `tunnel_idle_minutes` | `0` | stop tunnels started by hand after this many minutes without traffic (0 = never) |
| `broadcast_enabled` | `1` | broadcast input (typing into several terminals at once). Also `BROADCAST_ENABLED` |
| `terminal_clipboard_write` | `0` | allow terminal output to set the browser clipboard with OSC 52 (off by default; blocked with a one-time warning) |
| `terminal_links` | `confirm` | `off` / `confirm` / `open`: how http/https links printed in a terminal open (only http/https are ever allowed) |
| `terminal_inline_images` | `0` | inline images in terminal output (iTerm2/kitty/sixel; off by default, ignored) |
| `status_enabled` | `1` | live up/down status of connections. Also `STATUS_ENABLED` |
| `status_interval_seconds` | `60` | seconds between status rounds (15–3600) |
| `status_jump_checks` | `0` | check connections behind jump hosts by logging in to the jump host |
| `addon_personal` | `all` | who may install personal addons that only they see (`off`, `admins`, `all`); personal addons cannot carry server code |
| `addon_personal_max`, `addon_personal_mb` | `25`, `256` | how many personal addons one user may have, and how many MB they may take unpacked; installed ones stay when the numbers get smaller |
| `addon_app_ports` | `18780-18879` | ports for internal web apps (`app.proxy`), one per open instance on WRM's host: one port (`84`) or a range (`84-85`), 1-65535; a range with WRM's own port is refused; empty turns port mode off |
| `addon_app_domain` | (empty) | serve each app at `app-<instance>.<domain>` instead of a port (wildcard DNS and certificate) |
| `addon_app_local` | `admins` | `admins`: administrators may point a shared instance of an addon installed from a local offer at this computer (127.0.0.1, owner-checked); `off`: never |
| `addon_local_offers` | `ask` | addon offers from programs installed on the WRM computer: `ask` (one click), `auto` (Home level only), `off` |
| `addon_app_idle_minutes` | `30` | the SSH transport of an app closes after this long without requests (an open WebSocket keeps it) |
| `addon_servers` | `all` | who may use addons that list connections (`servers.read`: `off`, `admins`, `all`) |
| `addon_http` | `all` | who may use addons that reach web sites through WRM (`off`, `admins`, `all`); the sites still need an administrator's approval |
| `workboard_ssh_metrics` | `1` | the Workboard's *Server load* addon may read CPU, RAM, load and disks over SSH (Linux) for servers without Monitoring |
| `desktop_enabled` | `1` | RDP / VNC / Telnet in the browser. Also `REMOTE_DESKTOP_ENABLED` |
| `desktop_clipboard` | `0` | allow the remote desktop clipboard; the connection's Clipboard switch (on by default) must be on too. An upgraded installation without a stored value gets `1` once |
| `desktop_file_transfer` | `0` | allow files and PDF printing in RDP sessions; the connection's File transfer switch must be on too |
| `guacd_address` | `127.0.0.1:4822` | host:port of guacd. Also `GUACD_ADDRESS` |
| `bmc_enabled` | `1` | out-of-band management (BMC power, status, consoles). Also `BMC_ENABLED` |
| `serial_ports` | `admins` | who may use serial ports of the WRM server: `off`, `admins`, `all` |
| `network_tools` | `admins` | who may use the network tools (port check, ping, traceroute, DNS, HTTP/TLS): `off`, `admins`, `all` |
| `proxies` | `all` | who may define saved proxies: `off`, `admins`, `all` (everybody may use proxies shared with them) |
| `notifications_enabled` | `1` | send notifications through the channels of *Admin panel → Notifications*. Also `NOTIFICATIONS_ENABLED` |
| `notify_min_interval_seconds` | `60` | at most one message per user and channel in this time (0–86400); the rest goes into the next digest |
| `git_enabled` | `1` | the Git workspace (⎇ Git); off hides it completely. Also `GIT_ENABLED` |
| `git_checks` | `all` | who may run Git checks (discovery and comparison over SSH, read-only): `off`, `admins`, `all` |
| `git_check_interval_minutes` | `60` | interval of periodic Git checks for users who turned them on (0 = none, up to 10080) |
| `git_backup_words` | `bkp,backup,bak,old,…` | path segments with one of these words are treated as copies / backups by Git discovery and comparison |
| `git_check_parallel` | `8` | how many installations a Git check compares at the same time, over all servers (1–64) |
| `git_check_per_server` | `2` | how many installations of one server a Git check compares at the same time (SSH sessions on one login, 1–8) |
| `git_update` / `git_upgrade` / `git_rollback` / `git_restart` | `admins` | who may update (and stamp), upgrade, roll back installations and restart their units: `off`, `admins`, `all` |
| `git_install` / `git_transfer` | `admins` | who may install services on a new server and transfer installations between servers: `off`, `admins`, `all` |
| `git_gitignore_mr` | `admins` | who may open a .gitignore merge request (GitLab) / pull request (GitHub) from the helper: `off`, `admins`, `all` |
| `git_schedule_grace_minutes` | `30` | a scheduled Git run or restart is skipped when WRM was not running at its time for longer than this (1–1440) |
| `update_check` | `1` | check the GitHub releases of `update_repo` once a day (no user data is sent); `WRM_UPDATE_CHECK=off` for air-gapped installations |
| `update_repo` | `vedranius/web-browser-RDM-public` | GitHub repository (`owner/name`) whose releases are checked and installed |
| `update_signing_keys` | – | extra release public keys (`wrm-ed25519:…`, comma-separated) whose signature of `SHA256SUMS.txt` an update must carry, e.g. for your own fork in `update_repo`; this project's key is built in |
| `update_proxy` | – | HTTP proxy for the update check and download (e.g. `http://proxy.example.com:3128`); empty = `HTTPS_PROXY` / `HTTP_PROXY` |
| `self_update` | `admins` | who may update, roll back and restart WRM from the version badge: `off`, `admins` (never in Docker) |
| `ai_assistant` | `off` | who may use the AI assistant: `off`, `admins`, `all` |
| `ai_kill_switch` | `0` | `1` ends every AI session and blocks new ones |
| `ai_modes` | `read_only,ask` | allowed modes (`read_only`, `ask`, `auto`); mode rules can only narrow them |
| `ai_default_mode` | `read_only` | mode of a new session when allowed: `read_only`, `ask` |
| `ai_mode_rules` | `[]` | JSON rules `{"match": "tag"\|"folder"\|"connection"\|"host", "value", "modes"}`; the most restrictive matching rule wins |
| `ai_personal_keys` | `off` | who may add their own provider keys: `off`, `admins`, `all` |
| `ai_provider_kinds` | all | allowed provider types: `anthropic,openai,azure,bedrock,vertex,openai_compatible,opencode` |
| `ai_models` | – | allowed models, comma-separated patterns (`claude-*`); empty = every model of the providers |
| `ai_ollama_manage` | `0` | lets administrators install / start / pull Ollama through WRM from the provider wizard (`WRM_AI_OLLAMA_MANAGE`); off = the wizard only shows the commands |
| `ai_redact_output` | `1` | redact secrets before output is sent to the provider (transcripts and the audit are always redacted) |
| `screen_lock_mode` | `server` | how strict the screen lock is: `server` (a locked session gets `423` until unlocked), `remember` (survives a reload), `browser` (page only) |
| `screen_lock_max_minutes` | `0` | longest idle time before the screen lock users may choose; `0` = the user decides |
| `screen_lock_pin` | `1` | users may unlock the screen with a personal 4–12 digit PIN |
| `screen_lock_max_failures` | `0` | sign the browser session out after this many wrong unlock attempts; `0` = never |
| `appearance_default_theme` | `graphite` | theme for users who have not chosen one: a built-in id or `addon:<addon>:<theme>` |
| `appearance_custom_css` | `1` | users may add CSS to their own interface |
| `appearance_lock` | `0` | everyone uses the default theme's colours (accessibility, fonts and size stay per user) |
| `appearance_shared_themes` | `[]` | themes an administrator shared with everyone (JSON, set from *Settings → Appearance*) |
| `ai_show_thinking` | `1` | show the assistant's thinking (reasoning summaries) in the work log and keep it in the transcript |
| `ai_auto_titles` | `1` | give each AI chat a short title after its first answer (one small extra request without tools) |
| `ai_share_notes` | `1` | users may opt in to send their connection notes |
| `ai_windows` | `1` | AI and AI connections (MCP) on RDP connections with PowerShell remoting (WinRM) switched on |
| `winrm_require_tls` | `0` | WinRM only over HTTPS with a verified or pinned certificate; refuses plain HTTP and unverified HTTPS (forced `1` on Business and Enterprise) |
| `ai_transcript_retention_days` | `90` | AI transcripts are deleted after this time (1–3650) |
| `ai_approval_timeout_seconds` | `300` | an unanswered approval is denied (30–3600) |
| `ai_mcp_later_approval` | `run` | MCP: an approval given in WRM after the AI app stopped waiting runs the call at once (`run`) or only lets the AI repeat it (`repeat`) |
| `ai_keep_saved_sessions` | `1` | saved AI sessions (☆ in *AI sessions*) are kept beyond `ai_transcript_retention_days` |
| `ai_auto_max_minutes` / `ai_auto_max_actions` | `60` / `50` | the largest time limit and action count a user may opt into |
| `ai_auto_until_grant` | `0` | AI connections (MCP) may use automatic mode with no time or action limit, for as long as the connection is valid (opt-in) |
| `ai_allow_power` | `off` | `shutdown` / `reboot`: `off` (blocked) or `ask` (each needs an approval, never automatic) |
| `ai_blocked_commands` | – | extra command patterns refused in every mode |
| `ai_read_deny_paths` | – | extra path patterns treated as sensitive (a pattern without `/` matches the file name) |
| `ai_delegate` | `0` | the assistant may hand text jobs to helper models |
| `ai_delegate_provider` | `0` | id of the organisation provider for helper models |
| `ai_delegate_models` | – | allowed helper models, comma-separated; empty = automatic choice from the provider's catalog |
| `ai_delegate_max_kb` | `64` | the most text one delegation may send (1–1024 KiB) |
| `ai_delegate_training` | `user` | free models that may use prompts for training: `off` never, `user` each user decides (default off), `all` for everyone |
| `ai_opencode` | `all` | who may use OpenCode agents in the assistant: `off`, `admins`, `all` (the assistant permission still applies) |
| `ai_opencode_version` | `1.19.3` | the OpenCode version WRM installs |
| `ai_opencode_registry` | `https://registry.npmjs.org` | npm registry (HTTPS) WRM downloads OpenCode from |
| `ai_opencode_path` | – | absolute path of your own OpenCode binary instead of the one WRM installs |
| `ai_opencode_max_sessions` | `4` | OpenCode agents running at the same time (1–50) |
| `ai_opencode_sandbox` | `off` | OpenCode's own tools in a Docker sandbox on the WRM host, every use approved: `off`, `admins`, `all` |
| `ai_opencode_sandbox_image` | `debian:stable-slim` | Docker image of the sandbox (any image with a shell) |
| `ai_full_access` | `0` | Full access for the AI: everything WRM would refuse is asked instead (each time, never automatically); read-only stays read-only |
| `ai_full_access_mode` | `all` | Where full access applies: `all` (every AI session), `connection` (AI connections with the `full_access` scope), `user` (users who turn it on themselves) |
| `ai_full_access_blocked` | `deny` | Under full access, commands on `ai_blocked_commands` ask for approval (`ask`) or stay refused (`deny`); the core destructive class always stays refused |
| `ai_sensitive_reads` | `deny` | sensitive files: `ask` reads them after the user approves each read (secret-looking values redacted), `deny` never reads them |
| `ai_command_timeout_seconds` | `60` | a tool call is stopped after this time |
| `ai_output_max_kb` | `64` | output per tool call and the read limit for files |
| `ai_max_steps` | `25` | model requests per user message |
| `ai_idle_minutes` | `60` | an idle AI session ends |
| `ai_mcp_enabled` | `0` | serve the MCP endpoint `/mcp` and the OAuth endpoints for AI apps |
| `ai_mcp` | `admins` | who may create and use AI connections: `off`, `admins`, `all` |
| `ai_mcp_scopes` | `read_logs,run_readonly` | allowed scopes: `read_logs`, `run_readonly`, `run_with_approval`, `edit_file_with_approval`, `transfer`, `addons.manage`, the opt-in storage scopes `storage_read`, `storage_write`, `storage_delete`, the opt-in `chains` scope (read, test and draft chains) and the opt-in `addon_tools` scope (tools of addons with an internal app); the old five-scope default is narrowed to read-only on startup |
| `ai_provider_header_seconds` | `900` | provider response-header wait, 30–7200 seconds |
| `ai_provider_request_seconds` | `3600` | total provider request, 60–14400 seconds |
| `ai_provider_stream_idle_seconds` | `600` | provider stream inactivity, 30–7200 seconds |
| `ai_mcp_modes` | `read_only,ask` | allowed modes of AI connections (the mode rules narrow them per connection); automatic mode is an explicit opt-in |
| `ai_mcp_token_hours` / `ai_mcp_max_token_hours` | `168` / `720` | default and maximum lifetime of a token or OAuth approval |
| `ai_mcp_oauth` | `1` | OAuth 2.1 (PKCE, dynamic client registration) for AI apps; `0` = tokens only |
| `ai_mcp_redirect_uris` | claude.ai, claude.com, ChatGPT, `http://localhost:*` | OAuth redirect URI allowlist (`*` = any text; https, or http on loopback) |
| `ai_mcp_allowed_origins` | – | browser origins (besides WRM) allowed to call `/mcp` (CORS) |
| `ai_mcp_public_url` | – | the public address of WRM for AI apps (reverse proxy) |
| `ai_profile_default` | `policy` | AI profile of users without their own: `policy` (the AI policies in this table), `observer`, `rookie`, `operator`, `god`; a user's profile is chosen in *Admin → AI assistant* and replaces the mode, scope, elicitation and full access policies for that user |
| `ai_mcp_elicitation` | `0` | also ask ordinary approvals in the AI app (MCP elicitation); destructive rules, full-access refusals of them and addon/host changes are always approved only in WRM |
| `ai_mcp_transfer_max_mb` | `100` | the largest file of the `transfer` scope |
| `ai_mcp_max_connections` | `1000` | servers one AI connection (token or approved app) may include, 1 to 10000 |
| `desktop_tunnel_bind` | `127.0.0.1` | address of the temporary jump-host tunnels guacd connects to (keep 127.0.0.1 when guacd runs on the WRM machine) |

**Command line**

```
wrm -version                       print the version
wrm -reset-password USER           set a new temporary password (must be changed at sign-in)
wrm -reset-password USER -reset-2fa  … and turn off two-factor authentication
wrm -lockdown on|off|status        lockdown: only break-glass administrators can sign in (a running WRM applies it within 5 s)
    -lockdown-reason TEXT          the reason shown on the sign-in page (with -lockdown on)
wrm -keystore-wrap                 wrap the encryption key with the key store in WRM_KEYSTORE and check it (use -env-file of the service)
wrm -migrate-to-postgres           with WRM stopped: copy the SQLite database into the empty PostgreSQL database of DB_URL
wrm -export-db FILE                copy the PostgreSQL database of DB_URL into a new SQLite file
wrm -rotate-encryption-key         with WRM stopped: a new encryption key for every stored secret (use -env-file of the service)
wrm -new-encryption-key            with WRM stopped, when the key is lost for good: go on with another one; the stored secrets are lost
wrm -rotation-list                 list every stored secret, its owner and how to replace it, never a value (also with WRM stopped)
    -format json|csv               format of the list (default json)
wrm -restore FILE                  restore a protected backup, a recovery file or a copy from before an upgrade (WRM stopped; see docs/DISASTER-RECOVERY.md)
    -age-identity FILE             the age private key that opens the backup
    -data-dir DIR                  directory of the database to restore
    -force                         replace an existing database (the old one is kept next to it)
wrm -restore-test FILE             check a backup in a temporary directory and print a JSON report (with -age-identity)
wrm -healthcheck                   check /healthz of the local server (exit code 0 = healthy; for containers)
wrm -install-service               install WRM as a service that starts at boot, start it (see Service)
    -data-dir DIR                  data directory of a system service (default: %ProgramData%\WRM, /var/lib/wrm or /Library/Application Support/WRM)
    -security-level LEVEL          home, business or enterprise on first start (kept in the service environment)
    -service-new-settings          set the settings of an earlier installation aside instead of keeping them
wrm -uninstall-service             stop and remove the service (the data stays)
wrm -service-status                is the service installed and running?
    -service-name NAME             service name (default wrm)
    -service-scope system|user     macOS: LaunchDaemon (boot) or LaunchAgent (login)
    -service-user ACCOUNT          Unix account the service runs as (default: you, or SUDO_USER)
wrm -no-service-prompt             do not ask on the console whether to install the service
wrm -env-file FILE                 read KEY=value lines before starting (variables already set win)
wrm -workdir DIR                   change to DIR before starting
wrm -mcp-stdio -url URL -token T   stdio bridge for MCP clients to the WRM server at URL (see AI desktop apps)
    -token-file FILE               read the token from FILE (or WRM_MCP_TOKEN; the URL also from WRM_MCP_URL)
    -ca-file FILE                  trust this CA / self-signed certificate (PEM) for the WRM server
wrm -addon-new TEMPLATE DIR        write an addon template (blank, fetch-and-render, grafana-panel, wasm-hook) into an empty DIR
    -addon-id ID                   use ID as the addon id
wrm -addon-lint DIR|ZIP            check an addon (schema, files, sandbox rules, secrets, permissions); exit 1 on an error
    -addon-lint-json               print the report as JSON
wrm -addon-dev DIR                 serve the addon's panel on 127.0.0.1 with the real CSP and a WRM stand-in, reload on change
    -addon-dev-port PORT           port of the dev server (default 8790)
    -addon-dev-private             allow private-network and plain-http sites in the dev server
wrm -release-verify SHA256SUMS.txt check SHA256SUMS.txt.sig with the built-in release key, and the SHA-256 of the listed files next to it
    -release-public-key KEY        also trust this public key (wrm-ed25519:…)
wrm -release-keygen FILE           (maintainers) new release key pair: private key to FILE (0600), public key printed
wrm -release-sign FILE             (maintainers) write FILE.sig; key from WRM_RELEASE_SIGNING_KEY or -release-key-file FILE
```

`-service=…` is set by the service definitions WRM writes; it is not for interactive use.

`GET /healthz` (no sign-in) returns `{"status":"ok","version":…}` while the server and its database work, otherwise HTTP 503. It also answers 503, with `"disk":"full"` under `checks`, while the database cannot store anything because its disk is full; reading still works then, but nobody can sign in. With [several nodes](#several-nodes) that is a 200 with `"status":"degraded"`, because the nodes share the database. Use it for load balancers and monitoring. `wrm -healthcheck`, the health check of the container, accepts a full disk: a new start frees no space and would end all sessions.

---

## Docker, service, reverse proxy & firewall

### Docker

The repository contains a `Dockerfile` (static binary on Alpine, runs as an unprivileged user, data in the volume `/data`, built-in health check) and a `docker-compose.yml`:

```bash
docker compose up -d                       # build and start
WRM_TURN_PUBLIC_IP=203.0.113.10 docker compose up -d   # with voice relay: the IPv4 browsers reach this host at
```

Images of releases are also published to the GitHub Container Registry: `docker run -d -p 8080:8080 -v wrm-data:/data ghcr.io/vedranius/wrm-pro:latest`.

- `/data` holds the database, the encryption key (`remote_manager.db.key`), recordings and the self-signed certificate. Back up the volume and keep a **separate** copy of the key — or provide your own key as a Docker secret (`ENCRYPTION_KEY_FILE=/run/secrets/…`, see the comments in `docker-compose.yml`).
- The compose file enables `HTTPS_SELF_SIGNED=1`. Behind a TLS reverse proxy remove it and set `WRM_TRUSTED_PROXIES` to the proxy's address.
- Voice relay from a container needs `WRM_TURN_PUBLIC_IP` and the published relay ports (`49160-49200/udp`, matching `WRM_TURN_RELAY_PORTS`).
- `127.0.0.1` inside the container is the container. The compose file adds `extra_hosts: ["host.docker.internal:host-gateway"]`, so a [proxy](#proxies-socks--http) on the Docker host is `host.docker.internal:<port>` (it must listen on an address the container reaches, e.g. the Docker bridge). With `docker run` add `--add-host=host.docker.internal:host-gateway`.

### Service

**The easy way:** start WRM once in a terminal. It asks:

```
WRM can run as a service that starts at boot (a systemd unit).
Install it as a service now? [y]es / [n]o / [d]on't ask again (default: no):
```

*Yes* installs and starts the service and ends the console process; *No* asks again next time; *Don't ask again* is remembered in `<DB_PATH>.service.json`. The question is not asked when stdin is not a terminal, in a container, as a service, with `-no-service-prompt` or `WRM_NO_SERVICE_PROMPT=1`, or when the service already exists. Scripts and administrators use the flags directly:

```bash
sudo ./wrm-pro-v12.6.6-linux-amd64 -install-service          # systemd unit, enabled and started
./wrm-pro-v12.6.6-linux-amd64 -service-status
sudo ./wrm-pro-v12.6.6-linux-amd64 -uninstall-service        # the data stays
```

A **system service** keeps its private data in a directory of its own: `%ProgramData%\WRM` on Windows, `/var/lib/wrm` on Linux/BSD and `/Library/Application Support/WRM` on macOS (`-data-dir DIR` overrides it). A macOS **user service** (`-service-scope user`) and an interactive start keep the database folder. `-install-service` copies the database with `VACUUM INTO` (refusing while WRM still runs on it), copies the generated key to `<data dir>/keys/wrm.key`, moves `ENCRYPTION_KEY_FILE` into the data directory, writes `<data dir>/wrm.env` (mode `0600`; on Windows only SYSTEM and Administrators can access it) and leaves a `MOVED-TO-<dir>.txt` note in the old folder. Addons, recordings, the copies from before upgrades and WRM's own certificate are copied too. `PORT` / `LISTEN_ADDR`, key and certificate paths and every `WRM_*` variable are copied into that environment file. Installing again keeps the settings, the key and the database of the installed service; what the terminal sets wins, and the file as it was stays as `wrm.env.old` (`-service-new-settings` starts with new settings). With another `-data-dir` the data of the installed service comes along. The installer follows no links in these folders. On Unix the directory is `0700` and files `0600` owned by the service account; on Windows it belongs to Administrators and a protected DACL gives full control only to SYSTEM and Administrators. There the installer refuses a data folder that is a link, or that already holds files and belongs to another account, and prints the `icacls` command for a folder that is yours. If other accounts can read or change the data, WRM audits `system.insecure_service_data` and shows the critical posture item; it continues on Home and refuses to start on Business and Enterprise. New keys of a system service are stored in `keys/wrm.key`; `ENCRYPTION_KEY_DPAPI=1` protects the key file with machine-scope DPAPI on Windows.

| OS | What `-install-service` does |
|---|---|
| **Linux** | `/etc/systemd/system/wrm.service` with `EnvironmentFile=`, `WorkingDirectory=`, `User=` (you, or `SUDO_USER`; `-service-user`), `Restart=on-failure` with a restart-rate limit, and hardening (`NoNewPrivileges`, `ProtectSystem=strict` with `ReadWritePaths=` for the data and binary folders, `ProtectHome=read-only`, `PrivateTmp`, kernel and cgroup protection, `UMask=0077`; `CAP_NET_BIND_SERVICE` for ports below 1024), then enables the unit, clears previous startup failures and restarts it to apply the new binary. If startup fails, the installer prints the unit status and recent journal entries. Needs root: when you answer *Yes* as a normal user, WRM runs the installer with `sudo` (or `doas`). Without systemd it says so and prints the command for your init system. |
| **macOS** | A launchd plist `local.wrm`: a **LaunchDaemon** in `/Library/LaunchDaemons` (starts at boot, needs `sudo`; runs as you) or a **LaunchAgent** in `~/Library/LaunchAgents` (starts at login): you choose in the prompt or with `-service-scope system|user`. `KeepAlive` restarts it after a failure; the log is `<data dir>/wrm-service.log`. |
| **Windows** | A real Windows service (Service Control Manager) *Web Remote Manager PRO*, automatic (delayed) start, recovery *restart after 3 s* (also when WRM asks for a restart), log in `<data dir>\wrm-service.log`. The program is copied to `C:\Program Files\WRM` first. The page offers the same to administrators (*Admin → Backups*, and after an upgrade). Needs administrator rights: the prompt asks Windows for them (UAC); otherwise run `.\wrm-pro-….exe -install-service` in PowerShell opened with *Run as administrator*. |
| **FreeBSD** | `/usr/local/etc/rc.d/wrm` running WRM under `daemon(8) -r` (restart on exit) as your user, `sysrc wrm_enable=YES`, `service wrm start`. |
| **OpenBSD** | `/etc/rc.d/wrm` with `rc.subr` (`daemon_user`, output to syslog), `rcctl enable wrm`, `rcctl start wrm`. |
| Android (Termux), others | Not supported: WRM says so; use your init system or `tmux` / `screen`. |

`-service-name NAME` installs several instances side by side (each with its own data directory).

**By hand (systemd):** if you prefer to write the unit yourself, e.g. `/etc/systemd/system/wrm.service`:

```ini
[Unit]
Description=Web Remote Manager PRO
After=network-online.target
StartLimitIntervalSec=60
StartLimitBurst=5

[Service]
User=wrm
WorkingDirectory=/opt/wrm
Environment=LISTEN_ADDR=127.0.0.1:8080
Environment=WRM_TRUSTED_PROXIES=127.0.0.1
Environment=ENCRYPTION_KEY_FILE=/etc/wrm/encryption.key
ExecStart=/opt/wrm/wrm-pro-v12.6.6-linux-amd64 -service=systemd
Restart=on-failure
RestartForceExitStatus=75
SuccessExitStatus=75
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/opt/wrm
PrivateTmp=true

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload && sudo systemctl enable --now wrm
```

`-service=systemd` and exit code 75 let the one-click update restart WRM through systemd; `ReadWritePaths` must include the binary's folder for it.

**nginx** in front of WRM (TLS, WebSockets, streaming and big uploads):

```nginx
server {
    listen 443 ssl http2;
    server_name wrm.example.com;
    # ssl_certificate ...; ssl_certificate_key ...;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_set_header Host $host;                # required: origin check
        proxy_set_header X-Real-IP $remote_addr;    # with WRM_TRUSTED_PROXIES=127.0.0.1
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 3600s;                   # long-lived terminals
        proxy_buffering off;                        # live transfer/search progress
        client_max_body_size 0;                     # large uploads
    }
}
```

**Firewall for voice calls:** allow **UDP and TCP 3478** (TURN) and the **UDP relay range** (`49152-65535`, or narrow it with `turn_relay_ports`) to the WRM server. Behind NAT (cloud VM, home router) forward those ports and set `turn_public_ip`. The TURN port is not proxied through nginx. For networks that only allow HTTPS, run a TURN server with TLS on port 443 (e.g. coturn) and add it in *Admin → Voice & network*.

### HTTPS with Caddy

[Caddy](https://caddyserver.com/) gets and renews a certificate by itself and proxies WebSockets without extra settings — the shortest way to HTTPS, which browsers need to **install WRM as an app**, for the microphone and for secure cookies. WRM listens on `127.0.0.1:8080` with `WRM_TRUSTED_PROXIES=127.0.0.1` (as in the service above). `/etc/caddy/Caddyfile`:

```caddyfile
# A public DNS name pointing to this server (ports 80 and 443 open): a Let's Encrypt certificate.
wrm.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

Only an internal name or an IP address? Let Caddy be its own certificate authority and trust it once on every computer that opens WRM:

```caddyfile
wrm.lan.example.com, 10.0.0.10 {
    tls internal
    reverse_proxy 127.0.0.1:8080
}
```

```bash
sudo systemctl reload caddy
# root certificate of Caddy's local CA, to import into the browsers' / systems' trusted roots:
sudo cat /var/lib/caddy/.local/share/caddy/pki/authorities/local/root.crt
```

Caddy has no request body limit by default, so large imports and uploads pass. With WRM in Docker, point `reverse_proxy` at the published port and remove `HTTPS_SELF_SIGNED=1` from the compose file.

---

## Security model

See also **[SECURITY.md](SECURITY.md)** (how to report vulnerabilities, hardening checklist).

- **Accounts:** bcrypt hashes, optional/required TOTP 2FA with single-use recovery codes, closed self-registration by default, account lockout and per-IP rate limiting, constant-time responses for unknown users, forced password change after an admin reset, disable/delete accounts with immediate sign-out everywhere.
- **Sessions:** 256-bit random tokens in HttpOnly/SameSite cookies (`Secure` over HTTPS), stored hashed; idle and absolute expiry; device list and remote sign-out.
- **Secrets at rest:** AES-256-GCM with a random per-installation key (or your own) — connection passwords and keys, the SSH key store and the credentials vault. Secrets are **never sent to the browser** — not to share recipients, not to users a credential is shared with — except when their owner explicitly exports or shows them after entering the account password again (policy `allow_secret_export`, audited). The database and key files are created with mode `0600`.
- **Web security:** CSRF protection (custom request header + Origin check on every state-changing API call), WebSocket origin check, strict **Content-Security-Policy** (no external scripts, `frame-ancestors 'none'`), `X-Frame-Options`, `nosniff`, `Referrer-Policy: no-referrer` (share tokens never leak via Referer), `Permissions-Policy`, HSTS on HTTPS, request-size limits, no directory listings, all assets served locally (no CDN / supply-chain dependency at runtime).
- **SSH & FTPS:** host keys verified (TOFU/strict); FTPS and RDP certificates validated against public CAs or pinned. Server-side key files are admin-only by default.
- **WRM SSH CA:** the CA private key is generated on the server, encrypted at rest with the same key as other secrets and never returned by an API or written to the audit log or server log. Certificates are signed for an in-memory ed25519 key only, with `permit-pty` always, `permit-port-forwarding` only when tunnels are allowed for that user, and never agent/X11/user-rc forwarding. Create, rotate, retire and install need an administrator and step-up; audit records carry serial, key ID, principals, connection and validity only. A trusted old key signs only when a server refuses the certificate of the active key, and never after it was retired. The install helper checks with `sshd -t` and `sshd -T` before reloading, never replaces another CA the server trusts, and restores previous files on failure.
- **Sharing:** four roles enforced server-side on every file operation, terminal and room action; members-only / signed-in / guest modes; signed password cookies (invalidated when the password changes); expiry, pause and link rotation; bans; immediate revocation of open terminals and room connections.
- **Collaboration:** server-assigned identities, per-client send queues (a slow client cannot stall a room), message rate limits and size limits, terminal data only to watchers, keystrokes only to the granting sharer, file downloads never rendered inline.
- **Voice:** WebRTC with DTLS-SRTP; the built-in TURN relay accepts only short-lived HMAC credentials issued to room participants, limits allocations, and refuses private/loopback/link-local peers by default (no pivoting into internal networks); on the WRM server it reaches only its own relay ports.
- **Audit:** sign-ins (also failed), account and policy changes, connections, shares, room joins and moderation, terminal sessions, file transfers (with SHA-256) and changes, host keys, exports, viewing of recordings — stored **append-only** and **hash-chained** in the database (verifiable) and written as `AUDIT …` lines to the server log (journald/syslog → SIEM). Secrets in audit details are redacted.
- **Session recording:** terminal output in asciicast v2, gzip, mode `0600`, SHA-256 in the database; no keystrokes unless enabled (then masked at password prompts); visible to administrators, the session's user and the connection's owner; every view is audited. A recording that cannot be written raises an alert, and at Business and Enterprise the session does not start.
- **Folder bookmarks:** per user; the server fills in the variables and builds the shell-quoted `cd`, so a path cannot inject commands. Share participants see only the owner's bookmarks marked as shared (global, read-only), and only for connections of the share.
- **Snippets & broadcast:** snippets are per user (shared snippets only by administrators, read-only for others, never auto-run); run-on-connect snippets come from the connection's owner and are recorded in the audit log; broadcast input is client-side typing into the user's own terminals, with confirmation of dangerous commands and an audit entry for every start and stop per terminal.
- **Out-of-band management:** BMC passwords are encrypted (or come from the vault, with its host rules); Redfish certificates are pinned on first use, ipmitool gets the password in its environment (`-E`) — on a jump host through stdin, never on a command line; power actions and consoles are audited and limited to the connection's owner; serial ports are an administrator feature by default.
- **Inventory import:** files are parsed in memory (CSV, or `.xlsx` read with size limits) and never stored. NetBox is called from the WRM server over HTTP(S) with your token; redirects and pagination links to another server are refused, responses are size-limited, and a remembered token is stored encrypted and never returned to the browser.
- **SSH keys & vault:** private keys and vault passwords are encrypted at rest and used only on the server. Keys go to servers on stdin of a POSIX `sh` script (never on a command line); `authorized_keys` is changed in place, keeping other lines, permissions and SELinux contexts; WRM refuses to remove the key it logs in with. Shared credentials are usable but never readable by the people they are shared with; a host list limits where they can be sent (target and, for them, jump hosts). Rotation is all-or-nothing with a pre-flight check, verification of every new login and rollback; passwords are scrubbed from `passwd` output and never logged.
- **Remote desktop:** WRM does the guacd handshake with the stored credentials (never sent to the browser) and forwards only display and allow-listed input instructions; jump-host tunnels for guacd listen on loopback and live only as long as the session; the certificate of an RDP server is checked; sessions are audited and recorded.
- **Live status:** checks are plain TCP connections from the WRM server (no credentials, except optional checks through jump hosts with the jump host's own saved login); users only see the states of their own connections.
- **Tunnels & jump hosts:** every hop is authenticated and host-key-verified; tunnels belong to the owner of the connection (only the owner starts them; administrators can stop any); listen on `127.0.0.1` by default; ports below 1024 refused; network addresses and remote forwards only for administrators (policies); a tunnel can be turned off globally or limited to administrators; every start/stop/error is audited with the traffic. A tunnel port on a network address is **not** protected by WRM sign-in — treat it like an open port of that machine.
- **Proxies:** proxy passwords are encrypted, never sent to the browser and not shown to grantees; a proxy shared with a password is never reached through the grantee's own jump hosts; WRM tunnel proxies cannot be shared; IPMI / SOL never bypass a proxy silently (refused). Creation, changes, grants and tests are audited (`proxy.*`) and every session records its route.
- **Notifications:** channel secrets are encrypted and write-only; users only see enabled channels by name and type; messages go only to the owner of a connection or credential; configuration changes are audited as `admin.*` (always recorded).
- **Quick connect, notes & network tools:** quick connections are ordinary connections of their owner (same checks, encryption, host keys, audit) that expire; notes are only shown to the owner and rendered as escaped text; network tools only take host names or addresses (never options or shell characters), run from the WRM server or the user's own SSH connections, one at a time per user, and are audited (`nettool.run`) — limit them with `network_tools`.
- **AI assistant:** the model acts only through WRM's tools; the server-side permission engine (read-only classifier, approvals, automatic-mode limits, the always-blocked destructive list, unreadable sensitive files) decides every call, and only the user changes the mode. Server output is passed to the model as untrusted data and redacted (policy); provider keys are encrypted and never sent to the browser; every request, tool call and approval is audited and recorded. See [SECURITY.md](SECURITY.md#ai-assistant-threat-model).
- **AI desktop apps (MCP):** `/mcp` accepts only bearer tokens of AI connections (never the WRM cookie); tokens are random, stored as SHA-256, bound to a user, chosen connections, a mode, scopes and an expiry, and revocable; OAuth needs PKCE (S256), exact redirect URIs from an allowlist and the user's consent after a normal sign-in; requests from foreign browser origins are refused and CORS answers only allowed origins; every tool call goes through the same permission engine and audit as the built-in assistant. See the MCP threat model in [SECURITY.md](SECURITY.md).
- **Transport:** use HTTPS (certificate, reverse proxy, or `HTTPS_SELF_SIGNED=1`). Without it passwords and terminal traffic between browser and WRM are not encrypted and browsers block the microphone.

---

## Limitations

- Ping and traceroute use the commands of the WRM server or of the source server (`ping`, `traceroute`/`tracepath`); without them the tool says so. The app (PWA) installs only over HTTPS with a trusted certificate or on `localhost`.
- IPMI needs `ipmitool` (on the WRM server or the jump host); Serial-over-LAN on the WRM server and serial ports need WRM on Linux. Power actions go to one server at a time.
- Inventory import reads `.xlsx` and CSV, not old `.xls`; NetBox sync updates and reports, but never deletes connections.
- Password rotation works for SSH logins that may run `passwd` (Linux, BSD, macOS) — not for Windows/RDP, network devices or IPMI. *Who has access* shows `~/.ssh/authorized_keys` of the login user only.
- RDP, VNC and Telnet need **guacd** next to WRM (see [Remote desktop](#remote-desktop-rdp-vnc-telnet)); file transfer and the PDF printer of RDP are off by default.
- The AI assistant works with SSH and SSH-backed SFTP connections (not RDP / VNC / Telnet or BMC consoles), runs non-interactive commands only (no editors, pagers or password prompts), and its read-only classifier is deliberately strict: a harmless command it does not know needs an approval. Consumer chat subscriptions (Claude.ai, ChatGPT) cannot be used; desktop AI apps over MCP come with v12.1.0.
- AI connections (MCP) work with the user's **own** SSH connections (not connections shared with them); OAuth access is not refreshed — when it expires the user approves the app again. `/mcp` offers no standalone event stream (GET) and no resumption of an interrupted stream; a call interrupted while it waits for an approval is cancelled.
- No **SAML 2.0 or Kerberos/SPNEGO** yet. Directory sign-in supports OpenID Connect (Microsoft Entra ID, Okta, Keycloak, Google and other OIDC providers), LDAP / Active Directory and SCIM provisioning; local accounts support 2FA and passkeys.
- Voice calls are a **mesh**: fine up to about 12 people; larger meetings would need an SFU.
- No SSH **agent forwarding**. Jump hosts must be SSH servers (no HTTP/SOCKS proxies as jump hosts).
- Tunnel ports open on the **WRM machine**: when WRM runs on a server, a tunnel listening on `127.0.0.1` is not reachable from your PC (see [Where is the tunnel port?](#ssh-tunnels-port-forwarding)).
- Server-to-server transfer and ZIP download work with SSH/SFTP servers only (not FTP). *File contents* search needs `grep` on the server.
- The built-in TURN relay is IPv4 and not available in the Android build (use an external TURN server there).

Ideas and pull requests for any of these are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md).

---

## API reference

### Node endpoints

| Endpoint | Behavior |
|---|---|
| `GET /api/admin/nodes` | Administrators and auditors: `{enabled, postgres, node, leader, nodes}`. Each node has `name`, `address`, `version`, `state` (`running`, `silent`, `stopped`, `gone`, `foreign`), `age_s`, `started_at`, `host`, `os`, `key`, `users`, `live` (counts of what runs there) and `differs` (variables that are not the same as at the leader, without their values). One server answers `enabled: false`. |
| `DELETE /api/admin/nodes/{name}` | Administrators: remove the entry of a node that does not run (409 while it does). Needs a fresh confirmation when `require_step_up` is on; audited `cluster.node_removed`. |

### File storage endpoints

Administrators only.

| Endpoint | Behavior |
|---|---|
| `GET /api/admin/file-storage` | Settings, storages to choose from, counts, the running or last move, waiting and damaged files, posture. |
| `PUT /api/admin/file-storage` | Change `file_storage`, `file_storage_id`, `file_storage_prefix`; the storage is tested first. Always needs a fresh confirmation; audited `file_storage.config`. |
| `POST /api/admin/file-storage/check` | Write, read back and delete a test object. |
| `POST /api/admin/file-storage/confirm` | Accept the new address of a storage that was edited. Always needs a fresh confirmation. |
| `POST /api/admin/file-storage/retry` | Try waiting uploads and deletions now. |
| `POST /api/admin/file-storage/move` | Start a move: `{"direction":"up"}` to the storage, `{"direction":"down"}` back. `DELETE` stops it. |
| `GET` / `DELETE /api/admin/file-storage/leftovers` | Count or delete objects older than a day that the database does not know. |
| `DELETE /api/admin/file-storage/failed-deletes` | Give up deletions the storage refuses (their keys are already erased). |

### v14.49.0 endpoints

| Endpoint | Behavior |
|---|---|
| `GET /api/admin/backups` | Administrators: settings, storages to choose from, last runs, restore tests, target check and posture. |
| `PUT /api/admin/backups` | Change `backup_*` settings and check the target. Target, public keys and the switch always need a fresh confirmation; audited `backup.config`. |
| `POST /api/admin/backups/check` | Check Object Lock and whether the storage key can delete; audited `backup.target_checked`. |
| `POST /api/admin/backups/run` | Start one backup now (202; 409 while one is running). |
| `POST /api/admin/backups/recovery` | `{password}`: download the recovery file. Always a fresh confirmation; 403 when secrets may not be exported or are in a key store; audited `backup.recovery_file`. |
| `GET /api/admin/safety` | Administrators: the last copy before an upgrade, the last recovery file, the offered move (Windows) and old files after a move. |
| `POST /api/admin/safety/move` / `never` / `delete-old` | Move WRM into its own folders (202), do not offer it again, delete the old files after a move. |
| `POST` / `DELETE /api/admin/backups/report-token` | Create (shown once) or revoke the token for restore reports. |
| `POST /api/admin/backups/restore-report` | The JSON of `wrm -restore-test`, with `Authorization: Bearer <report token>`; the token is accepted nowhere else. |

### v14.48.0 endpoints

| Endpoint | Behavior |
|---|---|
| `GET /api/admin/ssh-ca` | Administrators: CA settings, keys (`id`, `fingerprint`, `public_key`, `state` active/trusted/retired, `created_at`, `retired_at`, `issued`) and SSH/SFTP connections for the install helper. Never returns the private key. |
| `POST /api/admin/ssh-ca` | Create a new ed25519 CA key (active); refuses while an active key exists. Administrator + step-up; audited `ssh_ca.create`. |
| `POST /api/admin/ssh-ca/rotate` | New active key, previous active key becomes `trusted` for the overlap. Administrator + step-up; audited `ssh_ca.rotate`. |
| `POST /api/admin/ssh-ca/retire` | `{id}`: retire a `trusted` old CA key (WRM stops signing with it, and the KRL revokes the key). Administrator + step-up; audited `ssh_ca.retire`. |
| `GET /api/admin/ssh-ca/trusted` | `TrustedUserCAKeys` text with the public keys of active and trusted keys. |
| `GET /api/admin/ssh-ca/krl` | OpenSSH KRL (PROTOCOL.krl) revoking the retired CA keys, every certificate they signed and explicitly revoked serials. |
| `GET /api/admin/ssh-ca/install?conn_id=` | Preview the exact commands and trusted keys for installing the CA on one connection (with the connection's current login). |
| `POST /api/admin/ssh-ca/install` | `{conn_id}`: write `/etc/ssh/wrm_user_ca.pub` and the sshd drop-in (or marked `sshd_config` block), check with `sshd -t` and `sshd -T`, reload sshd only on success and restore previous files on failure. Administrator + step-up; audited `ssh_ca.install` / `ssh_ca.install_failed`. |
| `POST /api/admin/ssh-ca/test-login` | `{conn_id}`: connect once with auth method `WRM_CA` before the connection is switched. Answers `old_key: true` when the server accepted only the certificate of a trusted old key. Administrator + step-up; audited `ssh_ca.test_login`. |
| `POST /api/admin/ssh-ca/revoke` | `{ca_id, serial}`: add a serial to the KRL. Administrator + step-up; audited `ssh_ca.revoke`. |

Connections may use `auth_method: "WRM_CA"` (SSH/SFTP and jump hosts). At dial time WRM generates an in-memory key pair and signs the certificate with the active CA key; the issued certificate is audited as `ssh_ca.issue` with `serial`, `key_id`, `principals`, `conn_id`, `conn`, `valid_after`, `valid_before`, `ca` and `user`.

### v13.14.0 endpoints

| Endpoint | Behavior |
|---|---|
| `POST /api/connections/order` | `{ids, reset}` (v14.11.1): your order of these connections (position 1 first) in their folder; with `reset: true` they are listed by name again. Every id must be one of your connections (404 otherwise). Audited as `connection.reordered` / `connection.order_reset`. |
| `GET /api/folders/sort` | `{keep_all}`: whether all your folders are kept sorted. |
| `POST /api/folders/sort` | `{folder_id, recursive, keep}`: sort the subfolders of a folder (`0` = top level) by name, at every level with `recursive`; `keep` switches automatic sorting for that folder (for `0`: all folders). Returns `{folders, keep_all, moved}`; audited as `folder.sorted`. |
| `GET /api/admin/file-edits` | File edit history (administrators, auditors): filters `q`, `user`, `source` (`editor`, `ai`), `session`, `server`, `conn`, `from`, `to`, `before_id`; `format=csv` exports. |
| `GET /api/admin/file-edits/{id}` | One edit with its diff; audited as `file_edit.viewed`. |
| `PUT /api/keys/{id}` | Also `{"certificate": "…-cert-v01@openssh.com …"}` (empty removes it); the certificate must be a user certificate for this key. `GET /api/keys` adds `cert` (type, key ID, principals, validity, CA fingerprint, `opkssh`). |
| `POST /api/remote/upload?…&edit=1` | An editor save: WRM records the change in the file edit history. |

### v13.7.0 endpoints

| Endpoint | Behavior |
|---|---|
| `GET / POST /api/auth/lock` | Lock state of this sign-in session / lock it (`{"reason": "manual"\|"idle"\|"hidden"\|"os_locked"\|"sleep"\|"shortcut"}`), audited as `auth.locked`. |
| `POST /api/auth/lock/verify` | `{"password"}` or `{"pin"}`: unlock (`auth.unlocked` / `auth.unlock_failed`); `429` after five attempts a minute, `401 {"signed_out": true}` at `screen_lock_max_failures`. |
| `PUT / DELETE /api/auth/lock/pin` | Set (`{"pin", "password"}`) or remove the unlock PIN. |
| `GET / PUT /api/me/ui/appearance`, `/api/me/ui/lock` | The user's appearance and screen lock preferences (JSON object, 256 KiB). |

While a session is locked in `server` mode every other authenticated endpoint answers `423 Locked`; `/api/auth/me` reports `screen_locked` and the `screen_lock` and `appearance` policy.

### v12.4.4–v12.4.5 endpoints

All endpoints require a WRM session and effective owner/policy access. Mutating `/api/` calls require WRM's normal CSRF header/origin.

| Endpoint | Behavior |
|---|---|
| `POST /api/git/medium/setup?confirm=1` | Combined multipart `tool`, `config`, optional `ssh` ZIPs (20 MiB each); retained background setup and automatic launch. Empty fields resume/reuse imports. |
| `GET /api/monitoring/logs?id=…` | Bounded automatic/manual root discovery; progressive UI aggregates files/roots/warnings per server. |
| `GET /api/monitoring/log?id=…&root_path=…&path=…` | Authorized historical/live chunk, optional `scan=1`, byte `offset`, date/timezone/keyword; modification/event-range/record-count metadata. |
| `GET / PUT /api/monitoring/logs/settings?id=…` | The server's log settings (scan paths, exclusions, path patterns, limits, journal, metadata sources, method) and the defaults; only the owner may save. |
| `POST /api/monitoring/logs/discover?id=…` | Discover logs now with the log settings (SSH, or SFTP as a fallback). |
| `POST /api/monitoring/logs/grep?id=…` | `{files, q, regex, case, word, context, max, from, to, timezone}`: grep discovered files on the server; hits with path, line, text and parsed time. |
| `GET /api/monitoring/logs/lines?id=…&path=…&mode=tail\|around\|since` | Lines of one discovered file: `n`, or `line`/`before`/`after`, or `bytes` (files) / `cursor` (journal) for following. |
| `POST /api/monitoring/logs/patterns?id=…` | `{files, lines, level, timezone}`: group the last lines of discovered logs into templates with count, level, first/last time, timeline, `new` and `rising`. |
| `GET /api/monitoring?enabled=1` | The same list with only the servers that are monitored (used by the panel). |
| `GET /api/monitoring?spark=1` | Monitored SSH servers with config, latest sample (state, reasons, checks, log alerts, busiest processes), the last 30 CPU/memory values and the day's availability. |
| `GET /api/monitoring/history?id=…&range=1h\|6h\|24h\|7d\|30d\|90d` | Series per metric `[time, avg, min, max]`, samples, availability and healthy share. |
| `GET /api/monitoring/events?limit=&conn_id=` | State changes and log alerts of your servers, newest first. |
| `POST /api/monitoring/bulk` | `{ids, enabled, interval}`: start or stop monitoring of up to 500 of your SSH servers. |
| `POST /api/monitoring/services/discover?id=…` | Running services, containers and listening ports of the server, as check suggestions (owner only). |
| `GET /api/git/medium` | Runtime/import/dependency status and tool SHA-256; the running `operation` (op, user, start), the caller's `steps` with times, `pending_config` / `pending_ssh`, `running_since`, `last_exit` and `output_policy`. |
| `GET /api/git/medium/activity?limit=&output=1` | Medium activity log (newest first): time, user, operation, result, duration, detail, error, steps and, per `medium_log_output`, redacted output. Users see their own and shared rows. |
| `GET /api/git/medium/log` | Live output (redacted) of the caller's running operation and original-tool process, per `medium_log_output`. |
| `POST /api/git/medium/{tool,config,ssh}?confirm=1` | Multipart ZIP in field `file`; tool is administrator-only; 20 MiB expanded limit. Tool import returns `202` and prepares the runtime in the background. Config is checked at once (`400` with the reason); config/SSH return `202` with `pending` when kept for the next start. `409` names the running operation. |
| `GET, POST /api/git/medium/settings` | Read masked / save encrypted original runtime preferences. |
| `POST /api/git/medium/docker` | Administrator: `{"accept": true, "accept_license": true}` records the consent (the licence is required for Docker Desktop) and installs, starts and waits for Docker in the background (`202`), then prepares the runtime if the tool is imported; `{"accept": false}` withdraws the consent. `GET /api/git/medium` reports `docker` (`installed`, `product`, `method`, `auto`, `allowed`, `needs_license`, `consent`, `why`, `command`, `note`) while Docker is missing. |
| `POST /api/git/medium/{start,stop,prepare}` | Start original app in the background (`202`; poll the status) / stop only when idle (`stop?force=1` stops a tool whose state cannot be read or that reports work, after a second confirmation in the UI) / administrator retry of retained tool setup. |
| `GET /api/git/medium/native/config` | Native preview: validated deploy-config summary (projects, environments, servers with their WRM connection links) or the validation errors. |
| `POST /api/git/medium/native/link` | Link a `servers.yaml` server to a saved SSH connection (`{"server","conn_id"}`, `conn_id` 0 = automatic). |
| `GET /api/git/medium/native/refs?project=` | Branches and tags of the project's WRM Git source. |
| `POST /api/git/medium/native/plan` | Start a read-only native preview (`project`, `environment`, `ref`, optional `servers`, `compare`, `excluded`). Returns the run id. |
| `GET /api/git/medium/native/plan/<id>` | Stage, per-server plans, comparison with the original tool and source check of a preview; `deployable` and `revision` for a native deployment. |
| `GET /api/git/medium/native/plan/<id>/diff?server=&path=` | One changed file of a finished plan: the server's and the branch's side (`text`, `missing`, `binary`, `too_large`, `symlink`, `dir`, CRLF), `eol_only` and the line diff. |
| `GET /api/git/medium/native/config/files` | deploy-config files (name, size, hash), whether the configuration loads, and whether the user may edit it. |
| `GET /api/git/medium/native/config/file?name=` | One deploy-config file's text and hash. |
| `POST /api/git/medium/native/config/files` | Check, save, create or delete a file (`name`, `text`, `base_hash`, `check_only`, `delete`). Saved only when the whole configuration loads; `409` when the file changed since `base_hash`. Policy `medium_native`. |
| `GET /api/git/medium/native/config/git` | deploy-config Git state: repository and source, branch, pulled commit, branch head, `behind`, local `changes`, `can_push`. |
| `POST /api/git/medium/native/config/git/pull` | Make the branch head WRM's copy of deploy-config (`{"discard":true}` drops local changes; `409` with local changes otherwise). Policy `medium_native`. |
| `POST /api/git/medium/native/config/git/push` | Validate, commit and push the local changes (`message`, optional) through the Git source's write token; `409` when a changed file moved on Git. Policy `medium_native`. |
| `POST /api/git/medium/native/config/git/stop` | Delete WRM's Git copy and use the imported deploy-config again. Policy `medium_native`. |
| `POST /api/git/medium/native/engine` | Switch a project between the Docker runtime and the native engine (`{"project","engine":"docker"\|"native"}`, policy `medium_native`). |
| `POST /api/git/medium/native/deploy` | Deploy or dry-run a finished comparison (`run_id`, `revision`, `confirm`, `dry_run`). Returns `job_id` and `deploy_id`. Step-up `medium.deploy`. |
| `GET /api/git/medium/native/history?project=&environment=` | Per destination: `current.json`, the lock, recent history entries and the rollback choice; `stale_lock_minutes`. |
| `POST /api/git/medium/native/rollback` | Roll back or dry-run a rollback (`project`, `environment`, `deploy_id`, `servers`, `confirm`, `dry_run`). Step-up `medium.rollback`. |
| `POST /api/git/medium/native/lock/release` | Release a stale lock (`project`, `environment`, `server`, `deploy_id` of the lock owner). Step-up `medium.lock_release`. |
| `GET /api/git/medium/native/jobs` · `GET /jobs/<id>?from=` · `POST /jobs/<id>/cancel` | The caller's native deployments and rollbacks: phase, outcome per destination and log lines from `from`; cancel before the next destination. |
| `/medium/*` | Original UI and native actions behind WRM authentication, policy and origin checks. |
| `GET, POST /api/git/config-profiles` | List / add reference `{name,app,path,operator,content}`. |
| `DELETE /api/git/config-profiles/{id}` | Remove owned profile. |
| `POST /api/git/config-profiles/{id}/check` | Inspect matching installs; optional `{ids:[...]}` selection. |
| `GET /api/bitwarden`, `GET /api/bitwarden/keys` | CLI/account status / native SSH item metadata only. |
| `GET /api/bitwarden/runtime` | Progress of preparing the runtime, without starting the CLI. |
| `POST /api/bitwarden/{login,unlock,sync,lock,logout}` | Account and memory-only unlock operations. Login accepts `server,email,master_password,client_id,client_secret,method,code` as appropriate. |
| `POST /api/folders/reorder` | Move `{id,parent_id,before_id}` or `{id,parent_id,after_id}` with owner/cycle/depth guards. |


All endpoints (except sign-in, `/api/auth/config`, version and share pages) need the session cookie. JSON in, JSON out, unless noted. **Every unsafe `/api` request (POST/PUT/PATCH/DELETE) must send `X-WRM-Request: 1`** (CSRF protection) and, if present, an `Origin` of this server.

**Accounts**

| Method | Endpoint | Description |
|---|---|---|
| GET | `/api/auth/config` | `{first_run, registration_open, version}`; on first run also `security_level`, `security_level_fixed`, `secure_transport`; `https_required` when sign-in needs HTTPS; with an available update also `update`, `update_url` |
| POST | `/api/auth/register` | Create account (first user = admin; afterwards only if registration is open); the first user may send `security_level`. With `registration_verify_email` and mail set up, `email` is required and the answer is `{pending_confirmation, email}` instead of a session |
| POST | `/api/auth/forgot` | `{login}` (user name or confirmed address): mails a reset link if an account may use one; always `{ok: true}` |
| GET / POST | `/api/auth/reset` | `?t=TOKEN` → `{status, kind, username, totp, min_length}` / `{token, password, code}` sets the password from a reset or invitation link (`code` = 2FA or recovery code when `totp`) |
| GET | `/api/auth/activate?t=TOKEN` | Confirms a self-registered account; redirects to `/?activated=ok\|expired\|invalid` |
| POST | `/api/auth/login` | `{username, password}` → user, or `{mfa_required, mfa_token}` |
| POST | `/api/auth/mfa` | `{mfa_token, code}` (TOTP or recovery code) |
| POST | `/api/auth/logout` | Sign out |
| GET | `/api/auth/me` | Current user, restrictions and policies; also `role`, `is_auditor`, `break_glass`, `teams` and `step_up: {required, minutes, totp}` |
| GET | `/api/auth/oidc/start?provider=<id>` | Directory sign-in: redirects to the identity provider (authorization code + PKCE) |
| POST | `/api/auth/oidc/start` | `{provider, mode}` with `link`, `stepup` or `test` (administrators) for a signed-in user: `{url, state}` to open in a new window |
| GET | `/api/auth/oidc/callback` | The provider returns here (register this address at the provider) |
| GET | `/api/auth/oidc/result?state=` | Outcome of a link / step-up / test window (`done`, `ok`, `error`, test details) |
| GET / POST | `/api/me/ldap` | Your linked directory accounts and the enabled directories / link one `{directory, username, password}` (fresh confirmation required) |
| DELETE | `/api/me/ldap/{id}` | Unlink your directory account (accounts that still have a local password) |
| * | `/scim/v2/…` | SCIM 2.0 for identity providers (`Authorization: Bearer wrm_scim_…`): `Users`, `Groups`, `ServiceProviderConfig`, `ResourceTypes`, `Schemas` |
| GET / DELETE | `/api/me/identities`, `/api/me/identities/{id}` | Your linked directory accounts and the providers you can connect / unlink one (accounts with a password only) |
| POST | `/api/auth/step-up` | `{password, code, action}` confirms this session for `step_up_minutes`; a 403 with `step_up: true` from another call means this is needed |
| GET | `/api/teams` | Teams for the share dialog `{teams: [{id, name, member_count}], mine}` |
| GET / POST / DELETE | `/api/me/events` · `/api/me/events/read` | Your in-app notifications: `GET ?limit=` (default 50, at most 200) → `{events: [{id, event, title, body, at, read}], unread}`; `POST /api/me/events/read` `{ids: […]}` or `{all: true}`; `DELETE /api/me/events` clears the list |
| GET | `/api/addons` | installed addons you can use (administrators: all organisation addons; `?personal=all` adds `personal_others`); each has `key` (`id`, or `~id` for your personal addon), `asset_base`, `apiVersion`, `permissions`, `needs_approval`, `permissions_added`; also `capabilities` and `personal_allowed` |
| POST | `/api/addons/install` | install a ZIP (body). Administrators install for the organisation unless `scope=personal`; other users install a personal addon. `allow_downgrade=1` installs an older version. Refusals carry `{error, code, hint}` |
| POST | `/api/addons/{key}/enable` · `/disable` · DELETE `/api/addons/{key}` | manage an addon: administrators for organisation addons, the owner for a personal one; enabling records the approved permission sheet |
| POST · DELETE | `/api/addons/users/{user id}/{id}/disable` · `/api/addons/users/{user id}/{id}` | administrators: turn off or remove another user's personal addon |
| GET · POST | `/api/addons/{key}/instances` | instances of an apiVersion 2 panel you can see; create `{name, shared}` (shared: administrators, organisation addons) |
| PATCH · DELETE | `/api/addons/{key}/instances/{iid}` | rename `{name}` or remove an instance with its values and windows |
| GET · PUT · DELETE | `/api/addons/{key}/instances/{iid}/store[/{k}]` | stored values: all (`{values, used, quota, writable}`), one key, write a JSON body (32 KB, quota per instance), delete |
| GET · POST | `/api/addons/{key}/instances/{iid}/export` · `/import` | the instance's values as `{"format": "wrm-addon-config", …}` and back |
| PUT · DELETE | `/api/addons/{key}/instances/{iid}/window` | your window state of the instance (JSON object, 4 KB) |
| POST | `/api/addons/{key}/instances/{iid}/http` | send a request for the panel `{method, url, headers, body, encoding, secret}` → `{ok, status, headers, body, encoding, truncated, code}`; refusals carry `E_HTTP_*` codes |
| GET | `/api/addons/{key}/instances/{iid}/http/log` | the last 50 requests of the instance (your own; administrators: all) |
| GET · PUT · DELETE | `/api/addons/{key}/instances/{iid}/secrets[/{name}]` | secret states (never values); set `{value, scope}` (`instance` or `own`); clear with `?scope=` |
| POST · DELETE | `/api/addons/{key}/http` · `/api/addons/users/{user id}/{id}/http` | administrators: approve the addon's sites `{private: [origins]}` or withdraw the approval |
| GET | `/api/addons/dev/schema.json` · `/api/addons/dev/llms.txt` | the JSON Schema of `addon.json` and the addon guide for AI assistants (signed-in users) |
| GET | `/api/addons/dev/templates` · `/api/addons/dev/templates/{name}.zip?id=` | the starter templates; one as a ZIP, with the manifest id replaced when `id` is given |
| POST | `/api/addons/dev/lint` | lint a ZIP (body) without installing it → `{ok, errors, warnings, diagnostics: [{level, code, message, file, line, hint}], permissions, summary, csp}`; administrators and users allowed personal addons (`E_PERSONAL_OFF`) |
| GET | `/api/addons/{key}/asset/{file}` | a file of an enabled addon; a file that changed since install answers 409 `E_INTEGRITY`. HTML is sent on (302) to `/api/addon-panel/{token}/{key}/{file}` |
| GET | `/api/addon-panel/{token}/{key}/{file}` | the files of an open panel, without the session cookie, which a sandboxed page does not send: the signed token opens this addon's files only, while the sign-in session lives. HTML of apiVersion 2 panels carries the full CSP |
| GET | `/api/workboard/metrics?id=` | CPU, RAM, load, uptime and disks of one of your SSH/SFTP connections: `{conn_id, at, source: zabbix\|ssh, cpu_percent, memory_percent, memory_total, load, cpu_count, uptime, disks: [{mount, percent, size_kb}], error}`; `refresh=1` skips the 25 s cache; 403 when reading over SSH is off and there is no fresh Monitoring sample |
| GET / PUT / DELETE | `/api/me/ui/{key}` | Your interface state, `key` = `layout` (panel layout), `workboard` or `ai` (my AI settings: `provider_id, model, mode, engine, thinking`): `GET` → `{value, updated_at}` (`value` null when nothing is stored), `PUT {value: {…}}` (a JSON object, at most 64 KiB), `DELETE` resets |
| POST | `/api/auth/password` | `{current_password, new_password}` |
| POST | `/api/auth/2fa/setup` · `enable` · `disable` · `recovery` | Two-factor management |
| GET | `/api/auth/passkeys` | The own passkeys, and whether this address can use them |
| POST | `/api/auth/passkeys/begin` · `finish` | Add a passkey: options for `navigator.credentials.create()`, then `{ceremony, name, credential}` |
| PATCH / DELETE | `/api/auth/passkeys/{id}` | Rename `{name}` / remove (step-up) |
| POST | `/api/auth/passkey/begin` · `finish` | Sign in with a passkey, alone or with `mfa_token` as the second step |
| POST | `/api/auth/passkey/confirm` | `{"purpose": "unlock"\|"step_up"}`: options; the answer goes to `/api/auth/lock/verify` or `/api/auth/step-up` as `{"passkey": {ceremony, credential}}` |
| GET / DELETE | `/api/auth/sessions[/{id}]` | Signed-in devices / sign out one or all others |
| GET | `/api/users?q=` | User directory (for adding members) |

**Connections, folders, sessions**

| Method | Endpoint | Description |
|---|---|---|
| GET / POST | `/api/connections` | List (without secrets) / create |
| GET / PUT / DELETE | `/api/connections/{id}` | Read / update (empty secret = keep; `clear_password`, `clear_private_key`) / delete |
| POST | `/api/connections/{id}/duplicate` | Copy on the server |
| POST | `/api/connections/{id}/secret` | `{password, purpose: "show"\|"copy"}` → `{username, password, private_key, key_path, source: connection\|vault\|key_store\|bitwarden\|server_key, source_name}` (owner; the WRM or directory password, or a fresh step-up for SSO-only accounts; `allow_secret_export`; audited) |
| GET / POST | `/api/connections/{id}/sudo` | The owner's sudo settings for this connection (needs the sudo permission): GET → `{enabled, mode, facilities, os_hint, has_password}`; POST `{enabled, mode: "current"\|"specific"\|"none", password?, facilities, os_hint}` stores them — the password is encrypted and never returned, step-up applies, audited as `connection.sudo_updated` |
| POST | `/api/connections/{id}/name-from-hostname` | Reads the server's hostname (SSH) or DNS name and renames the connection → `{name, hostname}`; an unknown host key answers `409` with `hostkey` |
| POST | `/api/connections/{id}/winrm-cert` | `{port?}` → `{pin, subject, issuer, not_after, names, trusted, trust_error, pinned, address}`: the RDP connection's WinRM HTTPS certificate, read without credentials, to pin as option `winrm_pin` |
| POST | `/api/connections/bulk` | `{action: "move"\|"delete", ids, folder_id}` |
| POST | `/api/connections/test` | Test a connection (reports host key problems) |
| POST | `/api/hostkeys/accept` | `{host, fingerprint}` accept a new/changed host key |
| GET / POST | `/api/folders` · PUT / DELETE `/api/folders/{id}` | Folders: `{name, parent_id, jump_id, proxy_id}` (owner-scoped, no cycles, max 32 levels; views add full `path`) (defaults of its connections; views add `jump_name`, `proxy_name`) |
| GET / POST | `/api/sessions` · PUT / DELETE `/api/sessions/{id}` | Workspace sessions |
| GET | `/api/config/export` | Export without secrets (with jump hosts and tunnels) |
| POST | `/api/config/export` | `{password}` export with secrets; `secrets_left_out` names connections that need just-in-time access first |
| POST | `/api/config/import` | Import → `{imported, skipped, tunnels}` |
| GET | `/api/config/import/formats` | Formats of the auto import → `[{ID, Name}]` |
| POST | `/api/config/import/auto` | `{data, name, format, folder, password, preview}`: `data` = the file in base64; detects the format from the content and `name` unless `format` is given; `preview: true` is a dry run that returns `items` (name, protocol, host, username, folder, jump, has_secret, tunnels) and writes nothing; HTTP 400 with `need_password: true` for an encrypted file |
| POST | `/api/config/import/mremoteng` | `{xml, password}` import an mRemoteNG `confCons.xml` → `{imported, folders, jump_hosts, tunnels, skipped, notes}`; HTTP 400 with `need_password: true` when a master password is needed |
| POST | `/api/config/import/sshconfig` | `{text, folder}` import an OpenSSH config |
| POST | `/api/config/import/putty` | `{data, folder}` import a PuTTY `.reg` export (`data` = the file, base64; UTF-16 or UTF-8) → also `{proxies, proxy_links}` |

Import files may be up to 20 MB (request bodies of `/api/config/import*` and `/api/inventory/*` up to 32 MB); larger ones get HTTP 413 with the size and the limit.

Connections have `jump_id` (jump host connection id or `null`) and `web_path`; lists also return `route` (e.g. `"vpn-gw → bastion-dc1"`) and `tunnels` (number of configured tunnels). A connection with sudo settings also has `sudo` (`enabled`, `mode`, `facilities`, `os_hint`; the specific password only in an export that carries secrets).

**Remote desktop**

| Endpoint | Description |
|---|---|
| `/ws/desktop?id&width&height&dpi&tz[&share_token]` | WebSocket (subprotocol `guacamole`) for an RDP/VNC/Telnet connection. WRM does the guacd handshake; the browser then exchanges Guacamole instructions (display ← / input →). First message: the tunnel id; then `wrm-session` (session id, recorded, route). `wrm-hostkey` (kind, host, type, expected, fingerprint, may accept) before an error: the certificate of the RDP server is unknown or changed, see `POST /api/hostkeys/accept` |
| `GET /api/recordings/{id}/guac[?download=1]` | Recording of a remote desktop session (Guacamole protocol stream) |

Connections of type RDP/VNC/TELNET have `options` (see [Remote desktop](#remote-desktop-rdp-vnc-telnet)); sessions in `/api/recordings` have `protocol` and `recording.format` (`asciicast-v2+gzip` or `guacamole+gzip`).

**Quick connect, notes & network tools**

| Endpoint | Description |
|---|---|
| `POST /api/connections/quick` | `{target: "user@host:port" or "rdp://…", protocol?, password?, credential_id?, key_id?, jump_id?}` → the new temporary connection (`temporary: true`) |
| `PUT /api/connections/{id}` | `{…, notes, temporary: false}` — `notes` sets the notes, `temporary: false` keeps a quick connection |
| `GET /api/connections/{id}` | Includes `notes` (lists only have `has_notes`) |
| `POST /api/nettools` | `{tool: ports\|ping\|traceroute\|dns\|http, target, ports?, source_id?}` → `{source, target, ms, ports: [{port, state: open\|closed\|filtered\|error, ms, info}] \| output \| dns: {addresses, cname, mx, txt, ptr} \| http: {status, tls, subject, issuer, not_after, days_left, names, trusted, trust_error}}` |
| `GET /manifest.webmanifest`, `GET /sw.js` | Web app manifest and service worker (installable app) |

**Out-of-band management**

| Endpoint | Description |
|---|---|
| `GET /api/connections/{id}/bmc` | `{type, power: on\|off\|unknown, health, manufacturer, model, serial, bios, cpus, cpu_model, memory_gib, bmc_model, bmc_firmware, power_watts, inlet_c, faults, actions, console}`. A changed certificate answers `502` with `hostkey` |
| `POST /api/connections/{id}/bmc` | `{action: on\|shutdown\|restart\|off\|reset\|cycle\|nmi}` |
| `/ws/ssh?id&…&console=bmc\|sol` | The serial console of the connection's server (same protocol as terminals) |

Connections have `bmc: {type: redfish|ipmi, host, username, password (write-only), credential_id, via_jump, console, ssh_port}` (`{type: ""}` removes it; views add `has_password`, `credential_name`). Protocol `SERIAL` connections have the device name as `host` and `options: {baud, data_bits, parity, stop_bits, flow}`.

**Tags & inventory**

| Endpoint | Description |
|---|---|
| `POST /api/connections/bulk` | `{action: "tag", ids, add: [tags], remove: [tags]}` → `{changed}` |
| `POST /api/inventory/parse` | `{file_name, data (base64), sheet, header}` → `{sheets, sheet, encoding, delimiter, headers, rows (preview), total, mapping}` |
| `POST /api/inventory/import` | `{file_name, data, sheet, header, mapping: {field: column}, options}` → import result. Fields: `name host port protocol username password folder tags env site rack role platform jump web_path` |
| `GET /api/inventory/netbox` | Saved NetBox address and filters (`has_token`, never the token) |
| `POST /api/inventory/netbox/preview` | `{query: {url, token, devices, vms, site, role, tenant, tag, status, host_from, env_field, insecure, remember}}` → `{rows, missing}` |
| `POST /api/inventory/netbox/import` | `{query, rows, options}` → import result (`imported`, `updated`, `skipped`, `notes`) |

`options`: `{default_protocol, username, auth: ""|credential|key, credential_id, key_id, folder_mode: column|site|role|tenant|fixed|none, folder, tags, update}`. Connections have `tags` (array; on PUT, leaving it out keeps them) and, when imported from NetBox, `source: "netbox"`.

**SSH keys & credentials vault**

| Endpoint | Description |
|---|---|
| `GET /api/keys` | Your key store (public keys, fingerprints, `used_by`, `deployed`; never private keys) |
| `POST /api/keys` | `{name, comment, generate: {type: ed25519\|rsa\|ecdsa, bits}}` or `{name, key, passphrase}` (private or public key). `400 {need_passphrase: true}` when the key is encrypted |
| `PUT / DELETE /api/keys/{id}` | Rename `{name}` / delete (`409` while in use) |
| `GET /api/keys/{id}/public` | Public key file (`.pub`) |
| `POST /api/keys/{id}/export` | `{password, passphrase}` → `{private_key}` (re-authentication, policy `allow_secret_export`) |
| `POST /api/keys/{id}/deploy` | `{conn_ids, use_key}` → `{results: [{conn_id, name, ok, already, switched, error}], ok, failed}` |
| `POST /api/keys/{id}/revoke` | `{conn_ids}` → `{results: [{conn_id, name, ok, removed, error}], ok, failed}` |
| `GET /api/connections/{id}/authorized-keys` | `{user, path, entries: [{line, key_type, bits, fingerprint, comment, options, key_id, key_name, current}], login_key}` |
| `DELETE /api/connections/{id}/authorized-keys?fingerprint=SHA256:…` | Remove that key from the server (`409` for WRM's own login key) |
| `GET /api/credentials` | Credentials you own, are granted or are shared with everybody (no secrets) |
| `POST /api/credentials` · `PUT / DELETE /api/credentials/{id}` | `{name, username, password, key_id, description, hosts, rotate_days, grants: [user ids], shared_all}`; empty `password` on PUT keeps it (owner only; another `hosts` list then needs a step-up confirmation) |
| `GET /api/credentials/{id}/usage` | Connections that use it |
| `POST /api/credentials/{id}/reveal` | `{password}` → `{password, pending_password}` (owner, re-authentication) |
| `POST /api/credentials/{id}/rotate` | `{mode: check\|rotate, new_password}` → starts a background job |
| `GET /api/credentials/{id}/rotation` | `{running, stage: preflight\|change\|rollback\|done, ok, message, hosts: [{key, connections, state, error}]}` |

**Proxies**

| Endpoint | Description |
|---|---|
| `GET /api/proxies` | `{proxies: [...], can_define, container}`: proxies you own, are granted or are shared with everybody (no secrets; `url`, `warning: docker_loopback`) |
| `POST /api/proxies` · `PUT / DELETE /api/proxies/{id}` | `{name, kind: socks5\|socks4\|http\|wrm_tunnel, host, port, username, password, credential_id, remote_dns, tunnel_id, description, grants, shared_all}`; empty `password` on PUT keeps it (owner only; policy `proxies`); DELETE is refused (409) while connections or folders use it |
| `GET / POST /api/chains` · `GET / PUT / DELETE /api/chains/{id}` | chains of the signed-in user: a list with status, or `{definition, enabled}`; an invalid definition answers 400 with `errors` (every problem with its path) |
| `POST /api/chains/{id}/check` · `GET /api/chains/{id}/timeline` · `GET /api/chains/{id}/export` | check now (the new state), the recorded changes, the definition as a JSON file |
| `POST /api/chains/validate` · `GET /api/chains/catalog` | validate a definition without saving; the check types, operators, link kinds and formats |
| `PUT /api/chains/{id}/layout` · `GET /api/chains/templates` | save diagram positions only (`{"positions":{"node-id":{"x":…,"y":…}}}` or `{"reset":true}`); the starter templates |
| `GET /api/chains/drafts` · `GET / PUT / DELETE /api/chains/drafts/{id}` · `POST /api/chains/drafts/{id}/approve` | the signed-in user's AI drafts (list, one definition, save edits); discard a draft; validate it and create the monitored chain from it |
| `POST /api/chains/ai-draft` · `POST /api/chains/discover` | build a draft from selected `conn_ids`/`storage_ids` and a description (AI or deterministic fallback); preview the read-only facts (OS, services, containers, ports, mounts) the wizard uses |
| `POST /api/chains/test` · `POST /api/chains/ai-edit` | run the checks of a definition, chain or draft once without saving; ask the AI to change the open chain or draft (`instruction`), answered with a draft (`base_chain_id` for a chain); applying such a draft (`POST /api/chains/drafts/{id}/approve`) updates the chain |
| `GET / POST /api/storages` · `GET / PUT / DELETE /api/storages/{id}` · `POST /api/storages/{id}/test` · `POST /api/storages/test` | storages (secrets never returned; policy `storages_enabled`); test a saved storage, or the unsaved form values |
| `GET /api/storages/providers` · `GET /api/storages/{id}/activity` | the provider table (request classes, prices, sources); the storage's recent S3 requests, counts per operation and estimated request cost (live updates arrive as `storage_op` WebSocket events) |
| `GET /api/storages/{id}/objects?prefix=&cursor=` · `GET / HEAD / PUT / DELETE /api/storages/{id}/object?key=` | list and objects inside the storage prefix (Range; `?inline=1` shows pictures, PDF, audio, video and plain text, every other type is downloaded); DELETE needs `allow_delete` and `X-WRM-Confirm: delete` |
| `GET / PUT /api/storages/{id}/text?key=` · `POST /api/storages/{id}/dir?prefix=` · `POST /api/storages/{id}/move` | editor `{content, etag, bom, crlf}` with `If-Match` (409 on a stale write), new folder, rename `{from, to, overwrite}` |
| `POST /api/proxies/{id}/test` | `{target?: "host:port"}` → `{ok, message, latency_ms}`: connects to the proxy (and through it to the target) |

Connections have `proxy_id` (and `jump_id`): `null` = as the folder, `-1` = none, an id otherwise. Views return the effective `jump_id` / `proxy_id`, the stored `jump_choice` / `proxy_choice`, `jump_inherited` / `proxy_inherited`, `proxy_name` and the `route`. Exports name proxies (`proxy_ref`, and a `proxies` list).

**Notifications**

| Endpoint | Description |
|---|---|
| `GET /api/notify` | `{enabled, events, channels: [{id, name, kind, user_address, address_field}], subscriptions: [{event, channel_id, address}], prefs: {quiet_enabled, quiet_start, quiet_end, tz, lang}, pending}` |
| `PUT /api/notify` | `{subscriptions: [...], prefs: {...}}` replaces your subscriptions and quiet hours |
| `POST /api/notify/test` | `{channel_id, address}` a test message to you (once every 10 s) |
| `GET / POST /api/admin/notify/channels` | channels (secret fields empty, `secrets_set`), channel types and their fields · create `{name, kind, enabled, user_address, config: {…}}` |
| `PUT / DELETE /api/admin/notify/channels/{id}` | change (empty secret fields keep the stored value; `clear: [field]` removes one) · delete |
| `POST /api/admin/notify/channels/{id}/test` | `{address?}` send a test message now (HTTP 502 with the service's error) |

Events: `status.down`, `status.up`, `credential.rotation_due`, `credential.rotation_incomplete`.

Connections with `auth_method` `KEY_REF` have `key_id`, with `CREDENTIAL` a `credential_id` (views add `key_name`, `credential_name`, `credential_user`). Exports name keys and credentials (`key_ref`, `credential_ref`) instead of containing them; an import uses your key or credential with that name.

**Snippets & status**

| Method | Endpoint | Description |
|---|---|---|
| GET / POST | `/api/snippets` | My snippets and shared snippets / create `{name, command, description, group, scope: "all"\|"folder"\|"connection", scope_id, auto_run, shared}` |
| PUT / DELETE | `/api/snippets/{id}` | Update / delete (owner; administrators also shared snippets) |
| GET / POST | `/api/bookmarks` | My folder bookmarks / create `{name, path, scope: "global"\|"folder"\|"tag"\|"connection", scope_id, tag, color, note, start_dir, shared}` |
| GET | `/api/bookmarks?conn={id}` | Bookmarks for one connection with `resolved` path and `cd` command, plus `start` (also with `share_token`: the owner's shared ones) |
| POST | `/api/bookmarks/resolve` | `{id, conns: [...]}` → `{conn_id: {path, cd}}` (a broadcast group) |
| POST | `/api/bookmarks/reorder` | `{ids: [...]}` |
| POST | `/api/bookmarks/import-winscp` | Body: a `WinSCP.ini` → `{found, imported, skipped}` |
| PUT / DELETE | `/api/bookmarks/{id}` | Update (rename, move between scopes) / delete |
| GET | `/api/status` | `{enabled, interval, jump_checks, connections: {id: {state: "up"\|"down"\|"unknown", latency_ms, since, checked_at, error, banner, via, via_state}}}` |
| POST | `/api/status/check` | `{ids: [...]}` check now, also through jump hosts (once every 3 s per user) |

Connections also have `monitor` (live status on/off). The terminal WebSocket accepts `{"type":"broadcast","on":true\|false,"peers":n}` (audit) and sends `{"type":"autorun","snippets":[…]}` after run-on-connect snippets ran.

**Git workspace**

| Method | Endpoint | Description |
|---|---|---|
| GET | `/api/git` | Workspace state: `catalog`, `settings`, `sources` (no tokens), `targets`, `installs`, `bundle_apps`, `last_check_at`, `can_check` |
| PUT | `/api/git/settings` | `{mode: "auto"\|"live"\|"bundle", source_id, bundle_id, ref_mode: "catalog"\|"default"\|"branch", ref_branch, ref_overrides: {app: ref}, history_depth, conn_ids, monitor}` |
| PUT | `/api/git/catalog` | The whole catalog (catalog JSON) |
| POST | `/api/git/catalog/import?mode=replace\|merge` | Import catalog JSON |
| GET | `/api/git/catalog/export` | Catalog JSON (download) |
| PUT / DELETE | `/api/git/catalog/apps/{name}` | Add or change / delete one service |
| POST | `/api/git/sources` | `{kind: "gitlab"\|"github"\|"gitea", name, url, token}`; `PUT` / `DELETE /api/git/sources/{id}` (an omitted `token` keeps the stored one) |
| POST | `/api/git/sources/{id}/test` | `{projects}` of the catalog's groups |
| GET | `/api/git/refs?app=` | `{project, branches, tags}` of a catalog service's project (tags newest first); the project comes from the catalog |
| POST | `/api/git/suggest` | `{project, ref}` → `{app, files}` (catalog entry from the repository tree) |
| POST | `/api/git/bundles` | Body: a bundle `.tar.gz` → `{result: {source, files, payload, warnings}, state}` |
| POST | `/api/git/bundles/export` | `{apps: [...]}` → bundle `.tar.gz` |
| POST | `/api/git/targets/refresh` | `{apps}` (empty = all): resolve refs and build targets |
| GET | `/api/git/targets/{app}` | Target with files and per-file history |
| POST | `/api/git/check` | `{conn_ids (empty = the chosen servers), discover, refresh}` → `{result: {servers, installs, targets}, state}` |
| POST | `/api/git/installs` | `{conn_id, path, app, env}` (added by hand) |
| GET / DELETE | `/api/git/installs/{id}` | Details with file states / forget |
| GET | `/api/git/installs/{id}/diff?path=` | `{lines: [{op: " "\|"-"\|"+"\|"@", a, b, s}], state, tracked, informational, reason, pattern, same, binary, too_big, missing_on_server, truncated}` (server → target; any file in the repository except protected ones) |
| GET | `/api/git/installs/{id}/configuration` | On-demand masked configuration/settings, owner and `git_checks` enforced |
| GET | `/api/git/installs/{id}/files` | Every file of the folder and of the repository: `{files: [{path, kind, size, mtime, link, outside, on_server, in_git, tracked, state, reason, pattern, diffable, viewable}], truncated, git_partial, not_compared, target}` |
| GET | `/api/git/installs/{id}/file?path=&side=server\|git` | One file for viewing: `{side, size, hash, text \| binary \| too_big}` |
| GET | `/api/git/installs/{id}/commits` | `{from, to, count, commits: [{sha, title, author, date}]}` between `VERSION.md`'s commit and the target |
| POST | `/api/git/check/jobs` | `{install_ids, conn_ids, all, discover, refresh, stale_minutes, only_never}` → a check job (one at a time) |
| GET | `/api/git/check/jobs/current?since=N` | `{job: {id, state, phase, total, done, seq, items: [{install_id, state, error}], installs}}` (installations finished after `N`) |
| POST | `/api/git/check/jobs/current/cancel` | Cancel the running check job |
| POST | `/api/git/plan` | `{kind: "update"\|"upgrade"\|"stamp", ref, install_ids}` → `{items: [{install_id, prod, units, from_version, target, current, files: [{path, state, selected, local}], removed, counts, eligible}]}` |
| GET | `/api/git/installs/{id}/backups` | Backups in `.deploy-bak` with their files, `VERSION.md` and `updates.jsonl` line (policy `git_rollback`) |
| POST | `/api/git/runs` | Start or schedule a run: `{kind: "update"\|"upgrade"\|"rollback"\|"stamp"\|"restart", ref, items: [{install_id, files, modified_ok, backup}], restart: {mode: "none"\|"now"\|"at"\|"delay", at, delay_minutes}, schedule_at, checks: {service: command}, ignore_imports, force, stamp_partial, set_ref_override, confirm: {install_id: server name}}`. Install / transfer (right away): `{kind: "install"\|"transfer", provision: {conn_id, services: [{app, ref: ""\|"bundle:<id>"\|branch\|"tag:…", path, env, files: [{path, mode: "template"\|"copy"\|"manual"\|"skip", template, values: {field id: {value} \| {cred_id, part}}, from_install, content}], unit: {kind: "systemd"\|"supervisor", name, user, command, work_dir, enable}}], source_install, path, env, unit, overwrite, confirm: server name}, restart: {mode: "none"\|"now"}, checks}` |
| POST | `/api/git/provision/prepare` | `{kind: "install", conn_id, services: [{app, ref, path}], overwrite}` → `{roots, prod, services: [{target, files, bytes, check: {exists, existing, files, version, parent, writable, free_kb, need_kb, tools, needs, errors, warnings}, slots: [{path, protected, in_repo, templates: [{path, available, fields: [{id, name, kind, default, secret}]}], copies}]}]}`; `{kind: "transfer", conn_id, source_install, path, overwrite}` → `{source: {files, bytes, excluded, excluded_list, units, version}, check}` |
| GET | `/api/git/runs` | History and scheduled runs |
| GET | `/api/git/runs/{id}` | A run with live progress: items with `state`, `step`, `log`, `written`, `deleted`, `made_backup`, `dangling`, `health` |
| GET | `/api/git/gitignore/{app}` | .gitignore helper: `{repo, project, branch, file, current, has_current, note, extra: [{path, size, servers, pattern}], stacks: [{name, detected, reason, patterns}], protected, exclude, warnings: [{path, reason, template}], can_mr, mr_note, source_kind}` |
| POST | `/api/git/gitignore/{app}/preview` | `{patterns}` → `{content, added, lines, has_current, file}` |
| POST | `/api/git/gitignore/{app}/download` | `{patterns}` → the new `.gitignore` (download) |
| POST | `/api/git/gitignore/{app}/mr` | `{patterns, confirm: project}` → `{url, branch, kind: "merge_request"\|"pull_request"}` (policy `git_gitignore_mr`, write token) |
| POST / DELETE | `/api/git/sources/{id}/hook` | Turn the webhook of a source on (→ `{hook_id, path, secret}`, the secret only now) or off |
| POST | `/api/hooks/git/{hook_id}` | Incoming webhook (no session; GitLab `X-Gitlab-Token`, GitHub `X-Hub-Signature-256`, generic `X-WRM-Token` or `X-WRM-Signature` + `X-WRM-Timestamp`) → `202 {queued, services}` |
| POST | `/api/git/feeds` | `{name, url, header_name, header_value, interval_minutes}`; `PUT` / `DELETE /api/git/feeds/{id}` |
| POST | `/api/git/feeds/{id}/fetch` | Fetch and import now → `{status: "imported"\|"unchanged", result, state}` |
| PUT / DELETE | `/api/git/pipelines/{app}` | Deploy method *CI pipeline*: `{kind: "jenkins"\|"gitlab", url, username, project, ref, token}`; `DELETE` → files over SSH again |
| POST | `/api/git/env/adopt` | Save the detected (derived) environments of one service or all to the catalog (`{app?}`, policy `git_update`, audit `git.env_adopted`): `{added, environments}` |
| GET | `/api/git/env/overview` | Services with environments (`?auto=1` also merges the environments derived from detected installs, flagged `auto`, plus `auto` count and `hosts`: connection name → hostname): `{services: [{app, envs: [{name, destinations, confirm, allowed_refs, post_deploy}]}], envs, stale_minutes}` |
| GET | `/api/git/env/cell?app=&env=` | One overview cell: `{dests: [{server, path, exists, current, version_md, commit_md, ref_md, user_md, updated_md, behind, lock, error}], drift, target}` |
| POST | `/api/git/env/plan` | `{app, env, ref}` → `{id, ref_name, target, confirm, post_deploy, excluded: {path: {by, at}}, errors, dests: [{index, server, path, state_dir, exists, current, from_version, files: [{path, state: "new"\|"changed"\|"eol"\|"same"\|"removed"\|"extra"\|"protected"\|"ignored", local, link, behind, tag, pattern}], counts, conflicts: [{path, kind, server}], fingerprint, lock, errors, warnings}]}` (kept in memory for 2 hours, applied once) |
| POST | `/api/git/runs` (environment) | Deploy: `{kind: "update", env: {app, env, plan_id, exclude: [path], delete_removed, post_deploy, dry_run, confirm: environment name}, restart: {mode: "none"\|"now"}, checks}`. Rollback: `{kind: "rollback", env: {app, env, deploy_id, dests: [index], post_deploy, dry_run, confirm}, restart}` |
| GET | `/api/git/env/history?app=&env=` | `{dests: [{server, path, current, error}], entries: [{action: "DEPLOY"\|"ROLLBACK", id, rolled_back, by, at, version, commit, branch, previous, new, changed, deleted, excluded, restored, moved_aside, skipped, counts, result, post_deploy, server, path, dest}]}` |
| POST | `/api/git/env/doctor` | `{app, env}` → `{dests: [{server, path, checks: [{name, status: "ok"\|"warn"\|"fail"\|"info", msg}]}]}` |
| POST | `/api/git/env/unlock` | `{app, env, dest, lock_id}`: remove a stale lock (checked again on the server; `409` when it changed) |
| POST | `/api/git/env/exclude` | `{app, env, path, scope: "service"\|"env"}` → `{pattern, added}` (anchored, escaped; not added when a pattern covers the file) |
| DELETE | `/api/git/env/exclusions?app=&env=[&path=]` | Clear the remembered per-run exclusions |
| GET | `/api/git/activity?app=&branch=&author=&since=&until=&refresh=1` | Pushes and commits of a service: `{app, project, provider, since, until, branches, tracked, items: [{kind: "commit"\|"push", at, author, login, branch, branches, ref_type, ref, sha, title, action, count, before, after, url}], authors: [{key, commits, pushes, branches, last}], by_branch: [{key, commits, pushes, authors, last, url}], truncated, rate_limited, rate_reset, notes, fetched_at, cached, calls}` (dates `YYYY-MM-DD`, default the last 30 days) |
| GET | `/api/git/activity/export.csv?…` | The same items as CSV |
| GET | `/api/git/history/runs?<filters>` | WRM runs of installations without environments: `{rows: [{at, action, source: "run", app, env, server, path, by, branch, version, commit, id, run_id, result, previous, counts, files, error, note, commit_url}]}` |
| GET | `/api/git/history/cell?app=&env=&<filters>&refresh=1` | `history.jsonl` of every destination of an environment (policy `git_checks`): `{app, env, rows, errors, at}` |
| GET | `/api/git/history/export.csv?<filters>` | Everything as CSV (filters: `app`, `env`, `server`, `who`, `branch`, `version`, `action` = `deploy`\|`rollback`\|`update`\|`upgrade`\|`install`\|`transfer`, `since`, `until`) |
| GET | `/api/git/where/cell?app=&env=&refresh=1` | The destinations of an environment (policy `git_checks`): `{rows: [{app, env, server, path, kind: "env", exists, branch, commit, version, by, at, deploy_id, head, behind, commit_url, compare_url, branch_url, drift, locked, error}], drift, note}` |
| GET | `/api/git/where/installs?app=&refresh=1` | Installations of a service without environment, from their last check: `{rows: [{… kind: "install", state}]}` |
| GET | `/api/git/where/export.csv?app=&env=&server=` | The matrix as CSV |
| POST | `/api/git/runs/{id}/cancel` | Cancel a scheduled run (with its waiting restart) or stop a running one after the current installation |

**Tunnels & web interfaces**

| Method | Endpoint | Description |
|---|---|---|
| PUT | `/api/connections/{id}/desktop-sandbox` | `{clipboard?, file_transfer?}`: the two sandbox switches of an RDP, VNC or Telnet connection (owner only, audited; the next session uses them) |
| GET / PUT | `/api/connections/{id}/tunnels` | Tunnels of a connection / replace them: `[{id?, name, kind: "local"\|"remote"\|"dynamic", bind_host, bind_port, target_host, target_port, open_scheme, open_path, start_mode: "manual"\|"connect"\|"always"}]` |
| GET | `/api/tunnels[?all=1]` | `{tunnels: [...], policy}` my tunnels with state (`running`, `state`, `listen`, `active`, `total`, `bytes_up`, `bytes_down`, `started_by`, …); administrators: `all=1` → every running tunnel |
| POST | `/api/tunnels/{key}/start` · `…/stop` | Start (owner) / stop (owner or administrator) |
| POST | `/api/connections/{id}/open-web` | Web interface connection → `{url, direct, route}` (opens a temporary tunnel when it has a jump host) |

**Remote files** (`id` = connection id; for shared connections add `share_token`; the role must allow the action)

| Method | Endpoint | Description |
|---|---|---|
| GET | `/api/remote/list?id&path` | List a folder |
| GET | `/api/remote/list-recursive?id&path` | All files below a path |
| GET | `/api/remote/search?id&path&q&mode=name\|content&max&hidden` | Search (NDJSON stream) |
| GET / HEAD | `/api/remote/preview?id&path` | Inline media/PDF with byte ranges; `metadata=1` returns kind/MIME/size/language, `text=1` returns bounded, content-detected text with a Prism language id |
| GET | `/api/remote/download?id&path` | Download a file |
| GET | `/api/remote/download-dir?id&path` | Download a folder as ZIP (SFTP) |
| POST | `/api/remote/upload?id&path&overwrite` | Multipart upload, streamed |
| POST | `/api/remote/mkdir?id&path` | Create folder |
| POST | `/api/remote/rename?id&old&new` | Rename / move |
| DELETE | `/api/remote/delete?id&path&dir=0\|1` | Delete file or folder |
| POST | `/api/remote/transfer` | Server-to-server transfer (NDJSON progress) |

**Sharing**

| Method | Endpoint | Description |
|---|---|---|
| GET / POST | `/api/shares` | My shares / create `{name, connection_ids, folder_ids, access_mode, guest_role, allow_edit, allow_tunnels, allow_tunnel_edit, members:[{username, role}], password, public, expires_at}` |
| GET / PUT / DELETE | `/api/shares/{id}` | Details / update (also `active`, `clear_password`) / delete |
| POST | `/api/shares/{id}/rotate` | New link |
| GET / POST | `/api/shares/{id}/members` · PUT / DELETE `…/members/{userID}` | Members and roles |
| GET | `/api/shares/{id}/participants` · PUT `…/participants/{pid}` | People history; `{role, banned}` |
| GET | `/api/share/{token}` | Share info, my role and permissions, connections |
| POST | `/api/share/{token}/unlock` · `…/profile` | Password unlock · guest name |
| GET | `/api/shared` | “Shared with me” |
| POST · GET / PUT | `/api/share-team/{share}/connections` · `…/connections/{id}` | Team management: add a connection to a shared folder · view / edit (`allow_edit`). `auth_method` is `PASSWORD` or `KEY`; `jump_id` is a connection of the share, `null` (as the folder) or `-1` (none); fields that are not sent stay |
| POST · PUT | `/api/share-team/{share}/folders` · `…/folders/{id}` | Add a folder `{name, parent_id}` · rename (`allow_edit`) |
| GET · POST | `/api/share-team/{share}/tunnels` · `…/tunnels/{key}/start\|stop` | Tunnels of the shared connections (`allow_tunnels`) |
| GET · PUT | `/api/share-team/{share}/connections/{id}/tunnels` | A shared connection's tunnels · replace them, same body as `/api/connections/{id}/tunnels` (`allow_tunnel_edit`) |

**Administration** (administrators)

| Method | Endpoint | Description |
|---|---|---|
| GET / POST | `/api/admin/users` | Users (with `role`, `break_glass`, `teams`, `email`, `activation_pending`, `sudo_access`) / create `{username, password, role, email, invite, sudo_access, …}` (`invite` mails a link to choose the password; the answer then has `invited`) |
| PUT / DELETE | `/api/admin/users/{id}` | `{role, is_admin, break_glass, disabled, display_name, sudo_access}` / delete; `?transfer_to=<id>` hands what the user owns to that account first |
| GET | `/api/admin/users/{id}/handover` | What the user owns `{owned, suggested_user_id, suggested_username, suggested_reason, teams}` |
| GET / POST | `/api/admin/oidc` | Identity providers (never the client secret), linked accounts and the redirect address / create a provider `{name, issuer, client_id, client_secret, scopes, redirect_uri, username_claim, require_mfa, mfa_values, require_context, jit, rules: [{claim, value, role, teams}], enabled}` (step-up) |
| PUT / DELETE | `/api/admin/oidc/{id}` | Change a provider (fields optional; an empty `client_secret` keeps the stored one, `clear_secret` removes it) / remove it with its links (step-up) |
| POST | `/api/admin/oidc/check` | `{issuer}` step-by-step connection test |
| POST | `/api/admin/oidc/{id}/preview` | `{claims, rules?}` the role and teams WRM would give |
| DELETE | `/api/admin/oidc/identities/{id}` | Unlink a directory account (step-up) |
| GET / POST | `/api/admin/ldap` | LDAP directories (never the service account password), linked accounts and `sync_minutes` / create a directory `{name, kind: ad\|ldap, url, ca_pem, bind_dn, bind_password, base_dn, user_filter, login_attr, id_attr, group_base, nested, jit, rules, enabled}` (step-up) |
| PUT / DELETE | `/api/admin/ldap/{id}` | Change a directory (fields optional; an empty `bind_password` keeps the stored one unless `url` changes, `clear_bind_password` removes it) / remove it with its links (step-up) |
| POST | `/api/admin/ldap/check` | `{…directory fields, directory?, username?}` step-by-step connection test (`directory` uses that directory's stored password) |
| POST | `/api/admin/ldap/{id}/test` | `{username, password}` test sign-in: account, groups, attributes and the mapping, nothing is created |
| POST | `/api/admin/ldap/{id}/sync` | Check the directory's linked accounts now: `{checked, ended, updated, error}` |
| DELETE | `/api/admin/ldap/identities/{id}` | Unlink a directory account (step-up) |
| GET / POST | `/api/admin/scim` | SCIM clients, provisioned accounts and the endpoint / create a client `{name, rules, provider_id}`: `{id, token, endpoint}`, the token is shown once (step-up) |
| PUT / DELETE | `/api/admin/scim/{id}` | Change a client's name, rules or sign-in provider / revoke it (step-up) |
| POST | `/api/admin/scim/{id}/rotate` | New token for a client (step-up) |
| GET / POST | `/api/admin/teams` | Teams with members and the policies that name them / create `{name, description, members: [{user_id, lead}]}` |
| PUT / DELETE | `/api/admin/teams/{id}` | Change (same fields, each optional) / delete; 409 while a policy names the team |
| POST | `/api/admin/users/{id}/reset-password` · `reset-2fa` · `revoke-sessions` · `unlock` | Account actions |
| POST | `/api/admin/users/{id}/stop` | Stop user: disable and end everything (step-up): `{ok, user, ended: {sessions_ended, terminals_ended, rooms_left, tunnels_stopped, transfers_ended, apps_closed, shares_paused, ai_sessions_ended, ai_connections_revoked, medium_jobs_stopped, disabled}}` |
| GET / PUT | `/api/admin/settings` | Policies; `GET` adds each setting's `required` value and `deviation`; `PUT` takes `_deviation_notes: {key: reason}`, without a reason a value below the level → 400 `{error, deviation: {key, value, required, level}}` |
| GET / PUT | `/api/admin/mail` | Mail settings `{settings: {enabled, preset, host, port, security, username, password_set, from, from_name, public_url, updated_at, updated_by}, presets, recent, notices}` (never the password) / change (step-up; empty `password` keeps the stored one unless the server or user changes, `clear_password` removes it) |
| POST | `/api/admin/mail/test` | Send a test message now to the administrator's own confirmed address, else to the sender address: `{ok, to}` |
| GET / PUT / DELETE | `/api/me/email` | Own address `{email, verified, pending, mail_ready, self_service}` / `{email}` sends a confirmation link (fresh step-up) / remove (fresh step-up) |
| GET | `/api/auth/verify-email?t=TOKEN` | The confirmation link; redirects to `/?email_verified=ok\|expired\|invalid` |
| GET | `/api/admin/cli-resets` | Password resets requested on the server: `{mode, requests: [{id, username, reset_2fa, host, created_at, status: pending\|approved\|rejected\|done, decided_by, decided_at, effective_at}]}` |
| POST | `/api/admin/cli-resets/{id}/approve` · `reject` | Decide a pending request (another administrator; approve always asks for a fresh step-up) |
| GET / POST | `/api/admin/lockdown` | Lockdown state `{on, reason, by, at, source, env, break_glass_admins}` / `{on, reason}` turn it on (reason required, fresh step-up; adds `ended` and `you_signed_out`) or off (break-glass administrators only) |
| GET | `/api/admin/rotation-list` | Every stored secret by kind, owner, place and use, never a value; `?format=csv` or `json` (administrators, always a fresh step-up; audited `security.rotation_list`) |
| GET / POST | `/api/admin/siem` | SIEM destinations with status (`state`, `sent`, `failed`, `waiting`, `last_ok_at`, `last_error`, `retry_at`; never the secret), `kinds`, recent `alerts` and `hostname` / create `{name, kind, url, config: {index, sourcetype, tenant_id, client_id, dcr_id, stream, facility, ca_pem, client_cert, actions}, secret, enabled, start_from: now\|all}` (step-up) |
| PUT / DELETE | `/api/admin/siem/{id}` | Change a destination (an empty `secret` keeps the stored one unless the address or kind changes, `clear_secret` removes it) / delete it (step-up) |
| POST | `/api/admin/siem/{id}/test` | Send a test event `{ok, error}` |
| GET | `/api/admin/security` | Security posture: `{level, level_locked, level_env, levels, rules, deviations, checks: [{id, kind, status: ok\|warn\|bad\|info, value, required, recommended, env, count, deviation}], summary, version, host, generated_at}` |
| POST | `/api/admin/security/level` | `{level, preview, keep: {key: reason}, apply_now}` → the plan `{from, to, changes, forced, kept, blockers, removed, affected}`; 409 when the level is forced or a blocker is not kept |
| GET | `/api/admin/status` | Status, open terminals, rooms, relay. With several nodes: of all of them, each entry with its `node`, and `nodes_silent` names those that did not answer |
| POST | `/api/admin/terminals/{id}/kill` | End a terminal, on whichever node it runs |
| GET | `/api/admin/shares` | All shares |
| GET / DELETE | `/api/admin/known-hosts[/{id}]` | Host keys |
| GET | `/api/admin/audit?q&action&user&conn&session&from&to&before_id&limit[&format=csv]` | Audit log |
| GET | `/api/admin/reports/options` · `…/inventory` · `…/activity?user=ID&from&to` · `…/incident?conn=1,2&from&to` `[&format=csv&section=KEY]` | Audit reports: what can be chosen · the three reports (administrators and auditors) |
| GET | `/api/admin/audit/verify` | Verify the hash chain `{ok, checked, first_id, last_id, unsigned, weak, broken_at, reason}` |
| GET | `/api/admin/transfers?q&user&conn&direction&from&to&before_id&limit[&format=csv]` | File transfers |
| GET | `/api/version` | Server version `{version}`, with `update` when a newer release is known |
| GET | `/healthz` | Health check (no sign-in) |

**Just-in-time access** (plan A1; `jit_enabled=1`; user endpoints need a signed-in user, admin rule endpoints need an administrator; approve/revoke/rules call `requireStepUp`; lockdown refuses requests and approvals)

| Method | Endpoint | Description |
|---|---|---|
| GET / POST / PUT / DELETE | `/api/admin/access-rules` | List rules (with `covered` and `covered_also` counts, `scope_name` and `owner`) / create `{scope_kind: connection\|folder\|tag, scope_value, owner_id, approvers, max_minutes, default_minutes, require_reason, applies_to_owner}` (step-up) / update (with `id`, also `PUT …/{id}`) / delete `DELETE …?id=` or `DELETE …/{id}` (step-up) |
| GET / POST | `/api/admin/access-rules/preview` | Connections a rule scope covers (`?scope_kind=&scope_value=&owner_id=` or the same JSON) → `{connections: [{id, name, host, owner_id, owner, tags}], count, also}`; `also` are other connections that lead to the same servers |
| GET | `/api/admin/access-rules/choices` | What a rule can name: `{connections: [{id, name, host, owner}], folders: [{id, name, owner}], owners: [{id, name}], tags}` |
| GET / POST | `/api/access/requests` | Own requests with enriched connection and decision fields (`{requests, jit_enabled}`) / create `{conn_id, minutes, reason, ticket}` (or scope-wide `{scope_kind, scope_value, ...}`) → pending request, notifies approvers |
| GET | `/api/access/pending` | Requests waiting for this approver, with the requester's recent requests and `max_minutes` (`{pending, active_grants, jit_enabled}`; `active_grants` counts the access of others this approver may revoke) |
| GET | `/api/access/grants` | Own active approved grants with `remaining_seconds` (`{grants, jit_enabled}`); `?all=1`: the active grants of others that the caller may revoke |
| POST | `/api/access/requests/{id}/approve` | `{minutes?, note?}` approve (not own request, even as admin; step-up; refused in lockdown) |
| POST | `/api/access/requests/{id}/deny` | `{note?}` deny a pending request |
| POST | `/api/access/requests/{id}/cancel` | Requester cancels own pending request (409 when it was decided meanwhile) |
| POST | `/api/access/requests/{id}/revoke` | Requester or approver revokes an active grant (step-up); closes sessions opened under it |

**Updates** (status for everyone; actions for administrators, policy `self_update`; never in a container)

| Method | Endpoint | Description |
|---|---|---|
| GET | `/api/update` | `{current, latest, available, name, notes, url, published_at, checked_at, check_enabled, docker}`; administrators also `{repo, error, service, platform, policy, can_update, blocked: ""\|"docker"\|"not_writable", docker_image, signature_keys (trusted release keys; 0 = signature not checked), local: {file, version}, rollback, progress: {state: "idle"\|"downloading"\|"verifying"\|"installing"\|"restarting"\|"failed", version, done, total, error}}` |
| POST | `/api/update/check` | Check the GitHub releases now → the status |
| POST | `/api/update/apply` | `{version}`: download, verify (signature `SHA256SUMS.txt.sig` once a release key is known, SHA-256 against `SHA256SUMS.txt`, `-version`), replace and restart in the background; follow `progress` |
| POST | `/api/update/rollback` | Swap back to `<binary>.previous` and restart |
| POST | `/api/update/restart` | `{local: true}`: restart with the newest valid binary in the folder (or the same one without `local`) |

**AI assistant** (signed-in users the policy allows; the connection must be their own or shared with a role that allows terminals and file changes — add `?share_token=` for shared ones)

| Method | Endpoint | Description |
|---|---|---|
| GET | `/api/ai/config` | `{enabled, reason, providers: [{id, name, kind, scope, models, default_model}], modes, default_mode, personal_keys, redact_output, kill_switch, active: [sessions]…}` — never keys |
| GET | `/api/ai/connections/{id}` | `{allowed_modes, default_mode, rules, has_notes, sees}` for a connection (most restrictive rule wins) |
| GET / POST / PUT / DELETE | `/api/ai/providers[/{id}]` | Personal providers (policy `ai_personal_keys`); secrets are write-only (`api_key`, `access_key_id`, `secret_access_key`, `session_token`, `service_account`; omitted = unchanged, `""` = removed), responses carry `has_api_key` / `has_access_key` / `has_service_account` |
| POST | `/api/ai/providers/{id}/test` | One tiny request `{model}` → `{ok, reply \| error}` |
| GET / POST | `/api/ai/sessions` | Own sessions (`?purpose=terminal\|logs\|file&conn_id=`) / start `{conn_id, provider_id, model, mode, purpose?: "logs"\|"file", file_path?, resume_from?, auto: {allow, deny, path_allow, path_deny, minutes, max_actions}, confirm_auto, share_notes, engine?: "opencode", sandbox?: true, agent?: "build"\|"plan"}` |
| GET | `/api/ai/sessions?view=all` | The AI sessions view: own sessions of every kind `?kind=assistant\|logs\|file\|opencode\|mcp\|saved\|live&q=&conn_id=&before=&limit=` → `{sessions (with saved, preview, kind, can_continue), more, keep_saved, retention_days}` |
| GET | `/api/ai/sessions/{id}` | Session and its (redacted) transcript |
| POST | `/api/ai/sessions/{id}/save` | `{saved}`: keep an own session beyond the retention |
| GET | `/api/ai/sessions/{id}/export?format=md\|json` | Download an own session's transcript |
| GET | `/api/ai/events?s=ID:SINCE,…` | One server-sent-events stream for several own sessions (at most 64): each `event: ai` carries `{"sid", "ev"}` with the session's event; a session that is not running gets one `ended`. The page uses it for every AI and MCP view, so a tab holds one connection however many sessions it shows |
| GET | `/api/ai/sessions/{id}/events?since=N` | Server-sent events: `session`, `user`, `assistant_start`, `text`, `assistant_done`, `tool_call`, `approval_required`, `approval_resolved`, `tool_result`, `mode`, `usage`, `busy`, `notice`, `error`, `thinking`, `title`, `history`, `ended` (an ended session answers with `ended` and `resumable`) |
| POST | `/api/ai/sessions/{id}/prompt` | `{text}` |
| POST | `/api/ai/sessions/{id}/title` | `{title}`: rename a chat |
| POST | `/api/ai/sessions/{id}/mode` | `{mode, auto, confirm}` |
| POST | `/api/ai/sessions/{id}/approvals/{approval}` | `{decision: "approve"\|"deny", command?, content?, note?}` (only the session's user); a request that no longer waits answers `409 {error, decided: {outcome, by, via, at}}` |
| POST | `/api/ai/sessions/{id}/stop` · `/kill` | Cancel the running request / end the session |
| GET / PUT | `/api/ai/delegate` | Helper models for the user (provider, models with data-use labels, allowed or not) / `{training: bool}` (only with `ai_delegate_training` = `user`) |
| GET | `/api/admin/opencode` | OpenCode state: installed version, binary, package for this host, running agents, install log (administrators) |
| POST | `/api/admin/opencode/install` | `{confirm: true}`: download, verify (sha512) and install OpenCode in the background (administrators) |
| POST | `/api/ai/kill-all` | End all own sessions |

**AI connections (MCP)** — the MCP endpoint takes a bearer token, the OAuth endpoints are public, the rest needs a WRM sign-in

| Method | Endpoint | Description |
|---|---|---|
| POST / DELETE | `/mcp` | MCP streamable HTTP (protocol versions `2025-11-25`, `2025-06-18`, `2025-03-26`): JSON-RPC `initialize` (answers `Mcp-Session-Id`), `ping`, `tools/list`, `tools/call` (JSON, or an event stream that can carry `elicitation/create` and `notifications/progress`), `notifications/cancelled`; DELETE ends the MCP session. `Authorization: Bearer wrm_pat_…` / `wrm_oat_…`; without one: 401 with `WWW-Authenticate: Bearer resource_metadata="…"`. Requests with a foreign `Origin` are refused (403) |
| GET | `/.well-known/oauth-protected-resource[/mcp]` | RFC 9728 metadata: resource, authorization server, scopes |
| GET | `/.well-known/oauth-authorization-server` | RFC 8414 metadata |
| POST | `/oauth/register` | RFC 7591 dynamic client registration `{client_name, redirect_uris, token_endpoint_auth_method}` (redirect URIs from `ai_mcp_redirect_uris` only) |
| GET | `/oauth/authorize` | `response_type=code`, `client_id`, `redirect_uri`, `code_challenge` + `code_challenge_method=S256` (required), `state`, `scope`, `resource` → WRM's consent dialog |
| POST | `/oauth/token` | `grant_type=authorization_code`, `code`, `redirect_uri`, `client_id`, `code_verifier` → `{access_token, token_type: "Bearer", expires_in, scope}` (no refresh tokens) |
| POST | `/oauth/revoke` | RFC 7009 `token` |
| GET | `/api/mcp/config` | What the user may choose: `{enabled, reason, connections, modes, scopes, default_hours, max_hours, url, oauth, elicitation, instructions, description, version}` |
| GET / POST | `/api/mcp/grants` | Own AI connections / create a token `{name, conn_ids, mode, scopes, hours, auto, confirm_auto}` (`auto.until_grant`: no time or action limit, since v12.6.1) → `{grant, token, url}` (the token only here) |
| DELETE | `/api/mcp/grants/{id}` | Revoke (ends its sessions) |
| POST | `/api/mcp/revoke-all` | Revoke every own AI connection |
| GET | `/api/mcp/active` | `{live: [AI connections with open sessions], pending: [approvals]}` for the indicator; decide with `/api/ai/sessions/{id}/approvals/{approval}` |
| POST | `/api/mcp/claude-desktop` | The Claude Desktop extension `wrm-pro.mcpb` for this WRM `{token}` (optional; only a `wrm_pat_…` token is accepted) → `application/zip`. Audited as `mcp.desktop_extension` |
| POST | `/api/mcp/full-access` | The user's own full access `{on}`: turning it on needs `ai_full_access` on and `ai_full_access_mode` = `user` (403 otherwise), turning it off is always allowed. Audited as `mcp.full_access` |
| GET / POST | `/api/mcp/authorize/{id}` | The consent dialog: the request (`client_name`, `redirect_host`, `scopes`) / `{decision: "approve"\|"deny", conn_ids, mode, scopes, hours}` → `{redirect}` |
| GET / DELETE | `/api/admin/mcp/grants[/{id}]`, POST `/api/admin/mcp/revoke-all` | Every AI connection; revoke one or all (administrators) |
| GET / DELETE | `/api/admin/mcp/clients[/{id}]` | Registered OAuth apps; removing one revokes its AI connections |
| GET / POST / PUT / DELETE | `/api/admin/ai/providers[/{id}]`, POST `…/{id}/test` | Organisation providers (administrators) |
| GET | `/api/admin/ai/providers/{id}/models` | The provider's own model list (`GET {base}/models`) → `{ok, models \| error}`; audited |
| GET | `/api/ai/ollama/status[?url=]` | Ollama detection `{running, version, models, binary, os, steps, can_manage, openai_base}` (`url` is admin only) |
| POST | `/api/ai/ollama/action` | `{action: install\|start\|pull, model, url, confirm: true}` → `{run_id}`; administrator + policy `ai_ollama_manage`, fixed commands, one run at a time |
| GET | `/api/ai/ollama/runs[/{id}]` | Last runs with output (administrators) |
| GET | `/api/admin/ai/sessions?user&conn&status&limit`, `/api/admin/ai/sessions/{id}` | Every AI session; a transcript (viewing is audited) |
| POST | `/api/admin/ai/sessions/{id}/kill`, `/api/admin/ai/users/{id}/kill`, `/api/admin/ai/kill-all` | Kill switch per session, per user, for everyone |
| PUT | `/api/admin/ai/users/{id}` | `{blocked}`: turn the assistant off (and end the sessions) for a user; `{profile}`: set the user's AI profile (`""` = default; AI connections beyond a narrowed profile are revoked) |
| GET | `/api/ai/profiles` | The AI profiles with what each allows, the caller's own and the default |
| GET | `/api/admin/ai/summary` | Usage per user, active sessions, the destructive rules |

**Terminal sessions & recordings** (administrators: all; users: own sessions and sessions on their connections)

| Method | Endpoint | Description |
|---|---|---|
| GET | `/api/recordings?mine&q&user&conn&host&status&from&to&before_id&limit` | Terminal sessions with recording info |
| GET | `/api/recordings/{id}` | One session and its audit entries |
| GET | `/api/recordings/{id}/cast[?download=1]` | The recording as asciicast v2 (`application/x-asciicast`) |

**WebSockets**

| Endpoint | Description |
|---|---|
| `/ws/ssh?id&cols&rows[&share_token]` | Terminal. Binary frames = terminal data; text frames = JSON control (`resize`, `pause`, `resume`, `ping`, `cwd` (the shell's working directory) → server; `cwd` with `path` or `error`, `status` (with `recording`, `session_id`), `error`, `exit`, `hostkey` ← server). Close codes: 1000 shell exited, 4001 connect failed / not allowed, 4002 SSH connection lost, 4003 access revoked |
| `/ws/events` | Live notifications for the signed-in user (`sessions_changed`, `tunnels_changed`, `snippets_changed`, `bookmarks_changed`, `status_changed`, `ai_sessions_changed`, `mcp_changed`) |
| `/ws/share/{token}` | Collaboration room. Client → server: `chat`, `file`, `set-name`, `screen` (`start/stop/data/resize/snapshot`), `watch`, `unwatch`, `control-request/grant/revoke/release`, `remote-input`, `voice-join/leave/signal/state`, `hand`, `mod` (`set-role/mute/unmute/stop-share/lower-hand/kick/ban`). Server → client: `welcome`, `participants`, `chat`, `file`, `system`, `screen`, `watch-request`, `control`, `control-request`, `remote-input`, `voice-peers/joined/left/signal`, `force-mute`, `role`, `kicked`, `closed`, `error` |

---

## Building from source & releases

Requirements: **Go** (version in `remote-manager/go.mod`). No C compiler is needed (pure-Go SQLite).

```bash
git clone https://github.com/vedranius/web-browser-RDM-public.git
cd web-browser-RDM-public/remote-manager
go test -race -count=1 -timeout 45m ./...
go build -o wrm-server .
./wrm-server
```

Cross-compile any platform, e.g. `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o wrm-linux-arm64 .`, or build all 13 targets with `bash remote-manager/build-all.sh`.

**Project structure**

```
remote-manager/
  main.go         HTTP server, routes, database schema & migrations, connections, folders, sessions, transfer
  diag_dump.go    freeze diagnostics: goroutine dumps to <DB_PATH>.diag/ on stop/restart and from the /healthz + database watchdog
  security.go     server secret, encryption key management, security headers, CSRF, self-signed TLS, validation
  users.go        sign-in, 2FA step, sessions, password change, account administration
  sudo.go         per-connection sudo access: stored settings, who may use them, sudo wrapping for scripts
  sudo_prompts.go the "needs root" messages of the terminal hint, per operating system
  totp.go         TOTP (RFC 6238), QR code, recovery codes
  passkeys.go     passkeys: adding, sign-in, second step, unlock and step-up
  webauthn_core.go  WebAuthn verification (CBOR, COSE keys, signatures) without dependencies
  settings.go     admin policies (database + WRM_<KEY> environment overrides)
  addons.go       addons: install, enable, assets; addons_panel.go: the files of a sandboxed panel; addons_v2.go: manifest v2, personal addons, instances, store, windows, CSP, integrity, permission sheets; addons_http.go: web requests for addons (allowlist, SSRF guard, secrets, approvals, log); addons_lint.go: addon lint and diagnostics; addons_dev.go: wrm -addon-dev and /api/addons/dev; addons_templates.go + addon_templates/: starter templates, wrm-bridge.js, schema, llms.txt
  audit.go        audit log (hash chain, append-only triggers), CSV export, integrity check, retention
  audit_mark.go   signed start and end of the audit log
  pending_writes.go  audit entries and session records that wait in memory while the database takes no writes
  live_access.go  what is open (terminals, desktops, transfers, tunnels, AI sessions) ends when its access ends
  netguard.go     which addresses remote desktops, network tools and addons may reach
  remote_files.go  deleting, replacing and listing files on servers safely
  child_env.go    environment and time limit of the programs WRM starts
  recording.go    terminal sessions, asciicast recorder, file transfer log, recordings & transfers API
  hostkeys.go     SSH host key verification (TOFU/strict), FTPS certificate pinning
  desktop_cert.go  certificate check of RDP servers: negotiation, pin, parameters for guacd
  shares.go       sharing model: access modes, roles, members, participants, authorization
  reports.go      audit reports: inventory, user activity, incident; CSV
  share_team.go   team management of shares: members edit connections/folders, start/stop and edit tunnels
  collab.go       collaboration rooms: presence, chat, terminal sharing, control, voice signalling, moderation
  turn.go         built-in TURN relay for voice (turn_android.go: stub for Android)
  admin.go        open-terminal registry, admin status
  ssh_ws.go       SSH terminal WebSocket (binary frames, flow control, keepalive, reconnect codes)
  termcwd.go      working directory of a terminal's shell over a separate SSH exec channel (📂 Open here)
  service.go      run as a service: prompt, env file, service files, versions, newest binary in the folder, restarts
  service_unix.go / service_windows.go  systemd, launchd, rc.d installers / Windows service (SCM)
  service_acl.go  access rules of the Windows data folder, readable on every system
  update.go       update check against GitHub releases, verified self-update, rollback, restart
  roles.go        roles, who-policies (operators, teams:), step-up, break-glass, handover
  teams.go        teams, team members, teams in shares, admin team API
  oidc.go         directory sign-in: providers, PKCE sign-in, mapping rules, identities, revalidation, admin API
  oidc_jwt.go     OIDC discovery, signing keys (JWKS) and ID token verification
  ldap.go         LDAP / Active Directory: directories, sign-in, groups and mapping, regular check, admin and self-service API
  ldap_proto.go   LDAPv3 client: BER, LDAPS and StartTLS, bind, paged search, filter compiler
  scim.go         SCIM 2.0 provisioning: Users, Groups, tokens, groups as teams, admin API
  tls_files.go    HTTPS from certificate files: read again when they change, the self-signed one renewed
  ai_dns.go       lookups of the AI that ask first: foreign DNS servers, names that may carry data
  conn_copy.go    copies of connections with their tunnels and options
  credential_uses.go  who uses a login of the vault: connections, BMCs, proxies
  import_store.go, import_ssh_config.go  storing an import as a whole, SSH client configurations
  bitwarden_cli/  the packages of the Bitwarden CLI with fixed versions
  directory.go    endUserAccess: what ends when an account is stopped by any route
  db_unknown.go   transactions and answers for when the database does not answer
  disk_full.go    a full disk of the database: what people read, /healthz, the start
  database_lock.go  one server for one SQLite database (lock file), the main listener
  env_names.go    WRM_* variables that WRM does not know are named at the start
  pg_*.go         optional PostgreSQL: opening and TLS rules, SQL translation, driver, move/export, instance lock and checks
  cluster.go      several nodes on one PostgreSQL database: nodes, heartbeat, leader (cluster_home.go: home node of a user; cluster_route.go: handing requests on; cluster_calls.go: calls between nodes over mutual TLS; cluster_orders.go: what every node does in its memory; cluster_admin.go: Admin → Nodes, lists of all nodes)
  keystore.go, keystore_providers.go  the encryption key wrapped by Vault, Azure Key Vault or AWS KMS
  keyrotation.go  a new encryption key for every stored secret; interrupted rotations
  keylost.go      wrm -new-encryption-key: go on with another key when the old one is lost
  rotation_list.go  the list of every stored secret for the time after an incident, without values
  backup.go       protected backups: snapshot, age encryption, Object Lock upload, delete probe, schedule, posture (backup_api.go: admin API and restore reports; backup_restore.go: wrm -restore and -restore-test)
  upgrade_copy.go  the copy of database and key before every upgrade
  recovery_file.go  the recovery file: database and key locked with a password; opening it with wrm -restore
  service_move.go  the move into protected folders: plan, copies, undo, old files (service_move_windows.go: Program Files, service, firewall rules)
  service_folder.go  files in the folder of the service: without links, by open file (service_data_*.go: owner and rights)
  file_storage.go  recordings and addon files in an S3 storage: list of all persisted files, table, upload with check, reading (file_storage_crypto.go: encryption; file_storage_worker.go: uploads, moves, retention, retries, posture; file_storage_addons.go: addons and drafts; file_storage_api.go: admin API)
  cluster_loops.go  several nodes: where background work runs, how a round claims it (file_storage_nodes.go: the files on the disk of each node; cluster_posture.go: checks on the security page and in wrm doctor)
  siem.go         SIEM export: destinations, event format, syslog / file / Splunk / Elastic / Sentinel / HTTPS delivery, status, admin API
  alerts.go       security alert rules on the audit log
  lockdown.go     lockdown (UI, wrm -lockdown, WRM_LOCKDOWN) and Stop user
  security_level.go  security levels: rules, preview and apply, deviations, the first-run and start-up level, HTTPS for sign-in
  security_posture.go  the security posture checks for Admin → Security
  releasesign.go  release signatures (ed25519 over SHA256SUMS.txt): verification for the self-update, -release-keygen/-sign/-verify
  cmd/release-sign/main.go  release CI signer (same ed25519 format; signs SHA256SUMS.txt from stdin without executing a release binary)
  ai_engine.go    AI sessions: tool calls through the permission engine, approvals, kill switch, transcript, recording, the agent loop
  ai_policy.go    AI modes, mode rules (most restrictive wins), automatic-mode limits, the decision
  ai_classify.go  read-only command classifier and unreadable sensitive files
  ai_readonly.go, ai_readonly_table.go, ai_readonly_git.go  what a read-only command may look like: the allowed options per command, and the check of a repository's git configuration
  ai_destructive.go  always-blocked destructive patterns
  ai_destructive_dirs.go  the same patterns after cd, in subshells, quoted scripts and behind other programs
  ai_find.go, ai_search.go  deletes that find feeds to another command, and commands that read sensitive files without naming them
  ai_shell.go     shell command parser and glob matching for the AI checks
  ai_tools.go     the AI tools (fixed read scripts, run_command, file edits with diffs)
  ai_winrm.go     AI on Windows servers: the win_* tools, run_powershell and its policy
  ai_winrm_readonly.go, ai_winrm_cmdlets.go  what a read-only PowerShell script may look like: the parser, the cmdlets with their reading parameters, the Windows programs
  winrm.go        WinRM client (WS-Management, NTLM with message encryption, HTTPS)
  ai_redact.go    redaction of secrets in AI output, transcripts and audit
  ai_llm.go       model calls: Anthropic Messages, OpenAI Chat Completions, Bedrock Converse; streaming, usage, cost
  ai_cloud.go     AWS SigV4, AWS event streams, Google service account tokens
  ai_provider.go  AI providers (organisation / personal), encrypted keys, schema
  ai_api.go       /api/ai and /api/admin/ai
  ai_events_mux.go  /api/ai/events: the events of several AI sessions over one stream (one connection per tab)
  ai_ollama.go    Ollama detection / install / start / pull (audited), provider model lists
  ai_opencode.go  OpenCode Zen provider: models.dev catalog, free models, data-use labels, API family routing
  ai_delegate.go  delegate_task: helper models chosen by kind of job, fallback, training opt-in, /api/ai/delegate
  opencode_install.go  OpenCode download from the npm registry with sha512 check, /api/admin/opencode
  opencode_agent.go    OpenCode agents: managed opencode serve per session, its config, loopback MCP, event mapping, cleanup
  ai_transfer.go  transfer_file: SFTP copy between two sessions of one AI connection
  mcp_server.go   the MCP server at /mcp: streamable HTTP, JSON-RPC, tools, elicitation, origin and CORS checks
  mcp_slots.go    MCP: how many calls of a user and of everybody work at once
  mcp_tokens.go   AI connections (hashed tokens, scopes, expiry, revoke), policies, /api/mcp and /api/admin/mcp
  mcp_oauth.go    OAuth 2.1 for MCP clients: metadata, dynamic client registration, consent, PKCE, token, revoke
  mcp_stdio.go    the stdio bridge (wrm -mcp-stdio) for clients that only start local servers
  mcp_bundle.go   the Claude Desktop extension (wrm-pro.mcpb), the plugin's bundle (buildPluginMCPB) and the setup script for all AI apps (POST /api/mcp/setup-all): manifest, the Node.js bridge in mcpb/server/index.js, the icon
  files.go        file API: list, download, ZIP, streamed upload, mkdir, rename, delete
  ftp_files.go    FTP uploads that keep the existing file until the new one is there, renaming
  search.go       recursive name / content search (NDJSON stream)
  sftp_pool.go    pooled SFTP connections with liveness checks
  conntest.go     "Test connection" endpoint
  jump.go         jump hosts: chains, dialing through hops (and their proxies), validation
  proxy.go        saved proxies: SOCKS5 / SOCKS4(a) / HTTP CONNECT clients, WRM tunnel proxies, routes, API
  secret_moves.go  confirmation when a change sends a saved password or token to another address
  jit.go          just-in-time access: rules, requests, grants, expiry; jit_scope.go: which servers a rule covers, guarded edits; jit_manage.go: access of others, names in the rule form, requests nobody decided
  auditor.go      what an auditor may call; tunnel_access.go: running tunnels and the access they need
  notify.go       notifications: channels (SMTP, chat, push, webhook), subscriptions, digests, quiet hours
  tunnels.go      SSH tunnels (local, remote, SOCKS5), manager, reconnects, tunnels API, web interfaces
  importers.go    import from mRemoteNG confCons.xml and OpenSSH config
  importers_more.go  format detection, preview and more import formats (RDM, RDCMan, .rdp, MobaXterm, WinSCP, Remmina)
  putty.go        import of PuTTY sessions (.reg) with proxies, link to mRemoteNG PuttySession
  snippets.go     snippets (saved commands), variables, run on connect
  bookmarks.go    folder bookmarks: scopes, variables, shell-quoted cd, start directory, WinSCP import
  status.go       live up/down status monitor and API
  git.go          Git workspace: storage, settings, targets, API, diff
  git_source.go   GitLab API v4 / GitHub REST client, tree and blob cache, ref resolution, suggestions
  git_bundle.go   offline bundles: import and export (bundle.json + payload)
  folders.go      nested hierarchy, owner/cycle/depth validation and import ordering
  preview.go      authenticated SFTP/FTP byte-range streaming, content-detected text previews and language hints
  git_functionality.go runtime checks, redacted logs and configuration inspection
  git_scan.go     discovery and file hashing over SSH, VERSION.md, units, comparison
  git_monitor.go  periodic Git checks and their notifications
  git_deploy.go   deploy steps over SSH: backup, atomic writes, checks, rollback, VERSION.md, updates.jsonl, dangling imports, restarts
  git_runs.go     Git runs: plan, rolling execution, scheduling, live progress, policies, notifications, API
  git_provision.go  Git install and transfer: pre-checks, staged tar transfer, units, wizard API
  git_template.go   templates of per-host files: destinations, fields, filling, slots
  git_gitignore.go  .gitignore helper: candidates, warnings, preview, merge / pull request
  git_ci.go         optional CI: webhooks, bundles from CI artifacts, CI pipeline deploy method
  git_files.go      every file of an installation: listing with reasons, view, diff of any repository file, commits behind
  git_jobs.go       check jobs: partial, streamed and cancellable checks with concurrency limits
  git_env.go        environments: validation, plans with fingerprints, locks, server-side state, overview, history, doctor, API
  git_env_run.go    environment deploy and rollback runs: dry run, staged transfer, backup, manifest, history, post_deploy
  git_activity.go   Git activity: pushes and commits per branch and author, paging with rate limits, short cache, web links, CSV
  medium_config.go  Medium native: deploy-config reader and validator (the original tool's rules)
  medium_filter.go  Medium native: rsync exclude rules, allowed_refs matching
  medium_engine.go  Medium native: rsync-compatible diff over SFTP, server state, comparison with the original plan
  medium_native.go  Medium native: WRM Git source, server ↔ connection links, background previews, API
  medium_state.go   Medium native: server state in the original format (current.json, history.jsonl, lock owner), rollback choice
  medium_host.go    Medium native: writing to a destination (SFTP with sh over SSH)
  medium_deploy.go  Medium native: deployment (lock, re-plan, backup, upload, checksum check, post_deploy, history, pruning), jobs
  medium_rollback.go  Medium native: rollback from the backup manifests
  medium_deploy_api.go  Medium native: engine per project, deploy, history, rollback, lock release and job API
  git_medium_docker.go  Medium Docker: per-OS installation (Linux packages, Docker Desktop with signature and licence), consent, -setup-docker
  git_medium_ca.go      Medium certificates: the host's trusted roots (Windows stores, macOS keychains, CA bundle) and medium_ca_file for the Docker runtime
  git_where.go      deploy history (server history + WRM runs) and the "what is where" matrix with commits behind the branch head
  bmc.go          out-of-band management: Redfish and IPMI status and power, certificate pinning
  quick.go        quick connect (temporary connections and their cleanup), connection notes
  nettools.go     network tools: port check, ping, traceroute, DNS, HTTP/TLS check, from WRM or a server
  pwa.go          web app manifest and service worker (installable app)
  console.go      terminal backends: SSH shell, BMC SSH console, IPMI Serial-over-LAN, serial ports
  tty_linux.go    pseudo terminals and serial port settings (Linux); tty_other.go elsewhere
  inventory.go    tags, CSV reader and column mapping, NetBox import and sync (inventory_xlsx.go: Excel workbooks with limits)
  keys.go         SSH key store: generate/import, deploy/revoke (authorized_keys), who has access
  credentials.go  credentials vault: sharing, host lists, password rotation
  guac.go         remote desktop: guacd handshake, relay, recording (RDP / VNC / Telnet)
  desktop_sandbox.go  clipboard and file transfer of remote desktops: effective switches, instruction filter, upgrade rule
  desktop_drive.go  deletes the files of RDP sessions on guacd's machine
  helpers.go      origin check, login rate limiting, shared helpers
  v14620_reports_test.go         audit reports: who may read them, access list compared with the rules of shares, no secrets, deleted connections
  v14630_passkeys_test.go        passkeys with a software authenticator: sign-in, second factor, unlock, step-up, directory accounts, forged answers
  v1454_signin_audit_test.go     signed ends of the audit log: removed or replaced entries, retention, an older version in between, a rotated key, two processes
  v1454_signin_confirm_test.go, v1454_signin_lock_test.go  guesses at the same time, directory confirmations with `auth_time`, screen lock on every route
  v1454_signin_register_test.go, v1454_signin_mail_test.go  first registration with an unreadable database, mail links after a change
  v1454_signin_admin_test.go, v1454_signin_secrets_test.go  administrator actions that need a confirmation, password resets that end the sessions or fail, redaction, weak ENCRYPTION_KEY
  v1454_lifetime_test.go         withdrawn access ends what it opened: sign-in sessions, stopped share owners, expired shares, a login that is still running
  v1454_lifetime_tunnel_test.go  tunnels of share members, "always" tunnels that wait for just-in-time access, a tunnel stopped while it connects
  v1454_lifetime_apps_test.go    addon app WebSockets, AI sessions through a share, downloads, server-to-server copies and Git runs end with the access
  v1454_review_access_test.go    access rules for the BMC, other spellings and new names of a server, tunnel proxies by whoever connects, "always" tunnels, grants for one tag or folder, rules read once per round and import
  v1454_review_access_secrets_test.go  a proven host key before a saved password takes another route, confirmations counted per session, status checks through a proxy, directory confirmations without a sign-in time, vault passwords in installed files, failed deletions
  v1451_device_trust_test.go    device trust: posture states, authorization request for Entra and other providers, sign-in without the required context refused
  v14633_writes_test.go  a flood of audit entries leaves room for other writes, refused origins are recorded a few times a minute
  v14632_*_test.go     low findings of the review of v14.59.0 and what its trials found: directory sign-in, imports, addons, routes, recordings, storages, remote desktops, AI lookups, transactions
  real_*_test.go       against real servers, skipped without them (see tools/real-systems)
  v14592_fixes_test.go  edited and later approvals, secrets in what an assistant reads, connections saved as a whole, restarts after Git updates, LDAP links, Excel workbooks, webhooks
  v14592_service_test.go  installing the service again, interrupted, from other folders and with links of other accounts
  ftp_files_test.go    FTP uploads and renames against a fake server that refuses at every point
  v14591_fixes_test.go  installations and files behind symbolic links, rotations that break off, the AI guard after cd, keywords and wrappers, deny lists, fuzz tests of the guard and of ignore patterns
  v1459_copies_test.go           copy before an upgrade, recovery file and its restore, moved data, API
  service_move_windows_test.go   Windows, only in CI: a real service moves into Program Files and ProgramData
  v1458_nested_queries_test.go   no query while a connection is held: reads the source with go/types, follows calls, names every place
  v1458_pool_test.go             lists, exports and saves work with one free database connection
  v1458_stop_test.go             the program ends in time also when the database gives no answer
  v1458_ssh_ca_test.go           WRM SSH CA: logins during a rotation, retired key in the KRL, install helper against ten sshd configurations
  v1457_nodes_test.go            several nodes: the list and its states, configuration compared without values, overview and ending terminals on all nodes, removing an entry, another encryption key, a frozen leader, a database outage, a restart after a crash, back to one server
  v1456_driver_test.go           PostgreSQL driver and start: large results and nested queries, a server that falls silent or resets, own old instance lock, a start during a backup, export that only reads, pooler modes, replica, long index texts
  v1457_loops_test.go            background work of several nodes: one place for each loop, mail, notifications and sign-in checks once, status, quick connections and storages at the home of the user
  v1457_loops_files_test.go      files of several nodes: uploads and moves per node, one backup, retention, sessions of a node that stopped
  v1457_loops_state_test.go      state of all nodes: alarms, lockdown, keys, setup code, homes given back, refused self-update, security page, wrm doctor
  v1455_file_storage_test.go     file storage: encryption against every kind of change, large files with little memory, crash at every step, outage, key rotation, addons on a second server, moves both ways, access
  v1452_keystore_test.go         key store (fake Vault, Azure, AWS), fail closed, key rotation with interruptions, audit chain across rotations
  v1452_keystore_backup_test.go  protected backups with a key store and after a rotation
  v1453_rotation_list_test.go    the rotation list names every kind of secret and never a value; audit entries of wrm commands
  v1454_files_test.go, v1454_files_limits_test.go  deleting links, copying onto the same file, listings and requests without an end
  v1454_review_files_test.go     names and endless folders of a hostile server, files that stay the same when their content is replaced, leftovers of broken connections, guacd updates, addon panels
  v1454_files_net_test.go, v1454_files_turn_test.go  targets of desktops and network tools, public_only addresses, TURN relay
  v1454_files_child_test.go      environment and time limits of the programs WRM starts
  v1454_files_desktop_test.go    RDP certificates against a fake server
  v1454_files_guacd_test.go      update of the guacd container, old versions, files of RDP sessions
  db_swap_test.go                helper: a test with a database of its own waits for the work of earlier tests
  v1450_desktop_sandbox_test.go  desktop clipboard and file transfer: upgrade rule, guacd parameters, refused streams, owner, member and guest sessions
  v1449_backup_test.go    protected backups: snapshot under writes, encryption round trip, tampered file and wrong identity, database in use, audit chain, Object Lock headers, delete probe, posture, schedule, report token
  v1449_ssh_ca_policy_test.go  WRM SSH CA: who gets a certificate for which server account, shared connections
  v1448_ssh_ca_test.go    WRM SSH CA: certificate signing and parsing, in-process CertChecker (WRM_CA succeeds, expired/wrong principal/retired CA fail, trusted overlap works), key IDs for people and AI, serial allocation and audit, private key never in API/logs, jump hosts with WRM_CA, install helper (files written, sshd -t failure restores), settings/migration, step-up/permissions and posture
  security_test.go  unit tests (TOTP, roles, share access, CSRF, encryption migration, settings)
  upgrade_test.go   unit tests (upgrading databases from earlier builds, old URLs, restarts that keep every table, restored addon instances)
  diag_dump_test.go unit tests (freeze diagnostics written and pruned)
  v14118_themes_test.go  shared themes (value checks, ids, limits) and the appearance lock in /api/auth/me
  v1454_ai_test.go             read-only commands: allowed options per command, files that may hold secrets, usual administration commands that stay read-only
  v1454_review_ai_shell_test.go  read-only commands: xargs, awk and sed of the BSDs, secret files; protected files for every command of the table
  v1454_review_ai_chains_test.go  chain_test: a guessed expected value does not give away a value from a protected file
  v1454_review_ai_login_test.go  checked commands run in /bin/sh for every login shell; servers without /bin/sh
  v1454_review_ai_ps_test.go   PowerShell: what runs in read-only mode, typographic quotes, shortened parameters, files with secrets
  v1454_ai_git_test.go         git counts as read-only only when the repository's configuration names no program
  v1454_ai_chains_test.go      an assistant's chain test: protected files, new addresses, redacted values
  v1454_ai_block_test.go       repeated blocked commands turn AI off for one user, three users for everybody; kept approvals and rate limits of others
  v1454_ai_collab_test.go      a participant muted by a moderator stays muted (own unmute, another tab, a new connection)
  v1454_ai_inline_test.go      addon files, previews and storage objects opened as a page run no script
  v1450_ai_events_mux_test.go  several AI sessions over one stream, positions, own sessions only, the session cap
  v1463_test.go           log discovery skips virtual environments, discovery kept alive and run again by the viewer and search (not for shares), dynamic tunnels offered as proxies
  v1462_auth_mail_test.go forgot password (same answer, one-time and expiring links, 2FA code, sessions end, notice, policy all/users/off, limit), invitations, self-registration confirmation and cleanup
  v1461_mail_test.go      mail settings (admins only, password never returned or reused for another server, header injection), test message, address confirmation (once, expiry), notices only to confirmed addresses, retries
  v1460_recovery_test.go  server password reset: AI block and masking, alerts, only while stopped, confirmation (approve, reject, own account, 1 h, 2FA code), environment only stricter
  integration_test.go  in-process SSH/SFTP server: connect → audit → recording, transfers, append-only audit
  tunnels_test.go      jump host chains, local/remote/SOCKS tunnels, policies, web interfaces
  snippets_test.go     snippets API, sharing, variables, run on connect, broadcast audit
  bookmarks_test.go    folder bookmarks: scopes, ownership, variables, cd quoting, shares, WinSCP.ini, start directory
  status_test.go       live status: up/down, banners, jump hosts, check now
  git_test.go          Git workspace: fake GitLab / GitHub / Gitea, branch-aware tags, blob cache, bundles, catalog, discovery and comparison on a fake SSH host, notifications
  git_deploy_test.go   Git deploy: VERSION.md / updates.jsonl formats, dangling imports; update, CRLF, protected files, stamp, rollback, failed check → rollback, scheduled restart (fake SSH host)
  git_gitignore_test.go  .gitignore helper: candidates from a check, preview, download, merge request only on explicit choice (fake GitLab), pull request (fake GitHub)
  folders_test.go hierarchy, cycle/owner/depth checks and config round trips
  git_functionality_test.go Supervisor group health, log/config redaction and symlink boundaries
  preview_test.go SFTP/FTP ranges, safe text preview and share permissions
  ai_availability_test.go SFTP providers without MCP and cross-window policy events
  git_files_test.go      every file of an installation (reasons, excluded file diff, symlinks, unreadable, quoting, commits) and check jobs (partial, stale, limits, cancel, last good result)
  git_ci_test.go         webhooks (GitLab token, GitHub HMAC, generic token / HMAC, replays, rate limit), artifact feed fetch and schedule, Jenkins job and GitLab pipeline runs
  git_env_test.go        environments: plan with CRLF-only files, dry run, typed confirmation, one-shot plans, fingerprint mismatch, lock contention, stale lock, own lock only, remembered and permanent exclusions, allowed_refs, nested paths, partial transfer, post_deploy failure, rollback (moved aside, symlinks skipped, removed directories, kept backups), doctor, drift
  git_activity_test.go   Git activity against fake GitLab / GitHub / Gitea: paging (X-Next-Page, Link, cursors), tracked branches, filters, author / branch summaries, links, cache, rate limits and 429, CSV escaping
  medium_deploy_test.go  Medium native engine: state format, rollback choice on the original's history, lock, deploy and rollback against real rsync with backups, plan mismatch, exclusions, post_deploy, partial deployment, pruning, deploy over SSH (fake server), API with policy, confirmation and engine checks
  medium_screens_test.go Medium file details (line diff, binary/large/CRLF), eol_only marking locally and over SSH with counts in history, the details API and the deploy-config editor (validation, stale hash, CRLF kept, create/delete, policy)
  medium_config_git_test.go deploy-config from Git with fake GitLab / GitHub / Gitea: pull, local changes, refused pull, push with conflict check and validation, discard, stop
  medium_build_user_test.go build user checks (root, missing account, readable WRM key) and a real build as nobody with a clean environment
  medium_native_test.go  Medium native: deploy-config validation, state paths, exclude rules and the diff against real rsync (fixed cases and random trees), server state, Git sources (fake GitLab / GitHub / Gitea), connection links, comparison run
  chains_test.go       Chains: script answers and value extraction (INI, JSON, YAML, env, kv, regex), rules and scenarios, change confirmation, validation (ownership, secrets, egress), the API end to end with HTTP, TCP, storage and an unreachable server, the node script in a real shell, diagram positions (saved alone, range-checked, owner only, reset) and every starter template validating
  v1440_chains_ai_test.go  v14.4.0: AI change drafts with base_chain_id applied only by the user (same chain id), chain_get/chain_test, builder ai-edit and test endpoints, MCP chain tools behind the opt-in chains scope (read-only: no draft)
  v1440_storage_activity_test.go  v14.4.0: S3 operation names, provider detection and prices, the activity view counting every request per storage and owner
  chains_drafts_test.go Chains step 3: AI drafts list/read/approve/discard, ownership, an invalid draft kept for fixing, the approval creating an enabled chain and auditing it, the `chain_status` / `chain_draft` tools (one draft per session, foreign connections and unknown fields refused, built-in assistant only)
  chains_assist_test.go Chains guided wizard: discovery output parsing (services, containers, ports, network/object-storage mounts, no local disks or SSH), the starter built from facts without any storage, mount-host extraction, four servers with dozens of checks (bounded ids and a nested all-OK rule), the AI draft with one validation repair, and the deterministic fallback with ownership checks
  v1400_storage_escape_test.go   Storages: quoted download file names
  v13152_s3stub_test.go … v1400_storage_review_test.go  Storages: S3 stub with an independent SigV4 check, CRUD, prefix confinement, capabilities, delete gate, editor (BOM/CRLF, 409), Range, status, export/import, MCP tools, listing pagination and the removed share API
  git_where_test.go      deploy history merged from two destinations and WRM runs (filters, cache, CSV with file lists, policy), what is where (commits behind the branch head, drift, installations, CSV)
  git_provision_test.go  Git install / transfer: templates, exclusions, units; install from the fake GitLab and from a bundle, vault values, overwrite refusal and backup, transfer A → B, policies
  quick_test.go        quick connect (targets, expiry, open terminals, limit), notes, network tools from WRM and through SSH, PWA endpoints
  bmc_test.go          Redfish (fake BMC, pinning, jump host, credential), IPMI with a fake ipmitool, SOL (local PTY and jump host), BMC SSH console, serial port on a PTY
  inventory_test.go    tags, CSV encodings/separators, XLSX import, NetBox import and sync (fake NetBox)
  keys_test.go         key store, deploy/revoke/who has access, vault sharing and rotation (fake SSH server with sh and passwd)
  guac_test.go         remote desktop relay against a fake guacd: handshake, filtering, recording, jump hosts
  importers_test.go    mRemoteNG (encryption formats, inheritance, master password) and OpenSSH config import
  putty_test.go        PuTTY .reg import (UTF-16 / UTF-8, defaults, proxies and their reuse, SSH proxy → jump host), link with mRemoteNG in both orders
  proxy_test.go        proxies (in-process SOCKS5 / HTTP CONNECT, with and without auth): terminal, SFTP, status, jump host + proxy, web interface, desktop relay, WRM tunnel proxy, errors, sharing, folder defaults
  v1447_jit_test.go      just-in-time access: settings defaults and migration on an old database, rules by connection/folder/tag/owner, request/approve/deny/cancel/revoke/step-up lifecycle, no self-approval, expiry and revoke closing only sessions opened under the grant, break-glass audit/alert, lockdown refusal, 10-minute warning notification and production posture check
  v1454_jit_test.go      just-in-time access protects the server for everybody a rule covers: copies, quick connections, jump hosts, tunnels, known host keys, edits by owners and share members, exports, vault, keys, rotation, vault passwords sent elsewhere, chains, Git environments, inventory updates; the strictest rule wins; closed when the rules cannot be read
  v1454_jit_secrets_test.go  where secrets may go: a shared password on every proxy, jump host, folder default, tunnel, BMC and RD Gateway of the route, saved passwords and tokens after a change of address (also by an import or a share member), host keys seen on a user's own route, names in saved sessions
  v1456_policies_test.go  a database that does not answer: backup target, file storage, server secret, security level, Git catalog, AI policy, route and options, access rules and lists are never guessed; sessions that cannot be recorded are refused; audit entries wait in order
  ../tools/check-links.js  links between the Markdown files: the file and the heading exist
  ../tools/test-help-lists.js  help panel: the steps of every article keep their numbers
  ../tools/test-nodes.js  Admin → Nodes: one server, state and notes of every node, warnings, escaping, nodes in the overview, both languages, in Node
  ../tools/real-systems/  starts real servers for the real_*_test.go: ldap.sh (OpenLDAP, Samba AD), storage.sh (MinIO, Vault, moto for AWS KMS, syslog-ng), desktop.sh (guacd, xrdp, VNC, BMC simulators, OpenSSH, PostgreSQL), winrm.ps1 (WinRM on Windows); the workflow *Real systems* runs them every week
  ../tools/test-desktop-keys.js  AltGr characters and letters in VNC, in Node
  ../tools/test-mcpb-bridge.js  the bridge of the Claude Desktop extension against a fake WRM, in Node
  ../tools/browser.js     starts the browser for the tests that need a running WRM (WRM_URL); CI runs all of them
  ../tools/test-share-picker.js  the Share dialog as a tree of folders and connections in a browser (needs WRM_URL)
  ../tools/test-dialogs.js  typed text, double clicks, Escape, hidden links and signing out in a browser (needs WRM_URL)
  ../tools/test-directory-sign-in.js  the window of an organisation sign-in in a browser (needs WRM_URL)
  ../tools/test-real-desktop.js  a remote desktop in a browser over real servers (needs tools/real-systems/desktop.sh)
  ../tools/test-admin-tabs.js  every tab of the admin panel with late, slow and missing answers (needs WRM_URL)
  ../tools/test-mcp-cards.js  approval cards and the top bar on phones (needs WRM_URL)
  ../tools/test-smoke.js  sign-in, command palette in both languages, main windows and console errors in a browser (needs WRM_URL)
  ../tools/test-safety.js        copies and location in a browser: notice, recovery file, update dialog (needs WRM_URL)
  ../tools/test-access-requests.js  JIT UI helpers (request dialog, approvals inbox, access of others, own requests, countdown, break-glass reason scoping) in Node
  review_fixes_test.go  FTP with EPSV through a proxy (fake FTP server), another user's tunnel refused as a proxy, folder defaults (own WRM tunnel, loops refused, PUT keeps choices), per-user status keys, notification fixes (recipient injection, mentions, reminders, AUTH LOGIN)
  notify_test.go       notification channels against fake HTTP endpoints and a fake SMTP server, digests, rate limit, quiet hours, status and rotation events
  import_limits_test.go  import size limits through the real middleware: multi-MB confCons.xml and CSV, HTTP 413 above the limit
  service_test.go      service files for every OS (golden files in testdata/service), env file, version comparison, newest binary in the folder
  releasesign_test.go  release signatures: round trip, tampering, wrong key or file, WRM context, key parsing, the command-line tools, self-update refusing unsigned or wrongly signed releases
  v138_ai_sessions_test.go  AI sessions view (own sessions only, filters, search, save, export, retention), personal AI settings, continuing an MCP session; MCP approvals given later run at once (and with repeat) and are checked again before they run, Deny in the app is final
  v12625_test.go       LDAP and SCIM against a fake LDAP server (LDAPS, StartTLS, AD nested groups, paging): protocol pieces and filter escaping, sign-in and mapping, refused accounts, the regular check ending access, linking, stored passwords not sent to a changed address, SCIM users, groups, PATCH and deprovisioning, the SCIM account linked on the first OIDC sign-in, disabling ends everything
  v1456_accounts_test.go  a database that does not answer: revocations, SCIM, lockdown, host keys, directory accounts, sign-in rules, shares, mail links and settings at start, with every statement failing in turn
  v1457_live_test.go   several nodes: where a request belongs, AI sessions, MCP connections, rooms and tunnels of other nodes in lists and orders, always-on tunnels that follow the home, Git runs started once, the GitLab client, recordings, addon apps, local programs, files and checks of another node, users with work or files
  v12626_test.go       lockdown (sessions, sign-in, AI, shares, CLI state, break-glass only), Stop user and what it ends, every alert rule and its settings, SIEM delivery to fake Splunk, Elastic, Sentinel (with a fake Entra token endpoint) and HTTPS collectors over TLS, syslog over TLS (RFC 5424 framing, structured data), the JSON lines file, catching up after an outage, action filters and the stored secret not sent to a changed address
  v12624_test.go       directory sign-in against a fake identity provider: ID token checks (RS256/ES256, nonce, audience, expiry, alg none/HS256, key rotation), accounts from rules, role and team sync, refusals, browser binding and replay of the callback, MFA, local 2FA after a directory sign-in, revalidation (refused refresh, removed from the group, no refresh token), password sign-in limited to break-glass, linking, step-up and test sign-in, admin API
  v12623_test.go       roles and teams: who-policy values, auditor read-only and refused connections, step-up, break-glass networks and notifications, teams in shares, handover on delete
  v12622_test.go       security levels: rule comparison, preview, blockers and deviations, apply and sign-out, env lock, HTTPS for sign-in, level at start and first run, guest link lifetime
  fuzz_test.go         fuzz targets for the import parsers (mRemoteNG, SSH config, CSV/XLSX, PuTTY, WinSCP, configuration files, deploy-config YAML); seeds run with every go test
  update_test.go       self-update against a fake GitHub releases server: success and rollback, checksum mismatch, missing checksums file or line, missing asset, wrong -version, policy, Docker, local binary, Windows rename of a file locked by a scanner (retry, then copy)
  ai_policy_test.go    read-only classifier (many cases), destructive patterns (every rule, false positives), admin patterns, globs
  ai_engine_test.go    AI sessions against a fake Anthropic / OpenAI-compatible server and the fake SSH host: approve, edit, deny, timeout, read-only, destructive in every mode, automatic-mode limits, file edits with diffs, kill switch, most restrictive policy, keys never returned, redaction, audit, transcript and recording, prompt injection, the event stream
  mcp_test.go          an MCP client harness: initialize, tools/list, tools/call, elicitation; OAuth with PKCE failure and code reuse; token scopes and expiry; revoke and kill switch; approval round trip; read-only and scope enforcement; destructive block; prompt injection; audit; transfer; the stdio bridge; origin and CORS checks
  mcp_bundle_test.go   the Claude Desktop extension: download, manifest, token checks; its Node.js bridge end to end with an approval
  v13140_test.go       server names from hostnames, log paths, folder sorting, file edit history (diff, redaction, encryption, filters, CSV), SSH user certificates against a fake SSH host that trusts a CA (expired, mismatched, pasted, key file)
  v13130_plugin_test.go  the Claude plugin: committed bridge bundle is current, no settings, no bin/; the bridge's browser sign-in (wrm_connect) end to end, saved connection, denial; the setup script for all AI apps run with sh against real config files
  v1265_test.go        Medium step by step: tool import steps with output, deploy-config checked at once and kept while preparing, failed start keeps its step, error and redacted output, activity log; 409 names the running operation and its user, visibility and medium_log_output; approve later after the AI app closed its session; grep/sed/find patterns are not taken for files
  v1266_test.go        Docker for Medium: backend choice, Linux packages after consent with steps and output, no rights shows -setup-docker, policy off, Windows and macOS Docker Desktop with download, signature and licence, permission denied, wrm -setup-docker
  ai_opencode_test.go  OpenCode Zen: catalog parsing, free and deprecated models, keyless use only of free models, API family routing, fallback without the catalog; delegation off, automatic choice, training opt-in, redaction, audit
  opencode_agent_test.go  OpenCode configuration (own tools off, WRM as MCP server), install with sha512 check against a fake registry, loopback-only tokens; with WRM_TEST_OPENCODE set, the real OpenCode binary end to end (WRM tools, approval in the chat, cleanup)
  opencode_sandbox_test.go  OpenCode sandbox: configuration (own tools on, shell/edit/web fetch ask, local provider rewritten), locked-down docker arguments without secrets, settings, a permission request becoming a WRM approval that cannot be edited (approve, deny with a note, other permissions refused); with WRM_TEST_OPENCODE and WRM_TEST_OPENCODE_SANDBOX=<image>, a real container end to end
  v12610_test.go       the canvas is wired (addon windows, floating panels on the canvas, Tools menu, top bar group and order, sessions keep addons); /api/me/ui takes 256 KiB
  addons_v2_test.go    addon platform v2: strict manifest and error codes, theme validation, personal addons (visibility, policy, no server code, admin kill switch), instances, store scopes and quota, windows, export/import, CSP with script hashes, integrity, approvals on growing updates, downgrades
  addons_http_test.go  addon web requests: http manifest validation and permission coverage, IP guard (loopback, private, metadata, CGNAT), proxy against a fake site (allowlist, approval, methods, paths, header filtering, secrets per instance and personal override, redirects, size cut, rate limit, coalescing, log), plain http and personal addons waiting for an administrator
  addons_lint_test.go  addon tools: every template lints clean and installs, lint findings with codes and lines, schema covers the manifest, llms.txt lists the codes, /api/addons/dev, the dev server (host check, token, CSP, store, web requests, env secrets, reload)
  v1269_test.go        in-app notifications (recorded without channels, per user, reminders once a day, mark read, clear, newest 200 kept, removed with the user); metrics parser; /api/workboard/metrics (own connections only, SSH error in the result, policy off, fresh and stale Monitoring sample); the page loads static/workboard.js
  v1268_test.go        /api/me/ui: per-user layout store (put, overwrite, reset, objects only, 64 KiB limit, unknown keys, signed out, removed with the user); the page loads static/layout.js and has every panel
  v1267_test.go        Medium certificates: host CA bundle and extra PEM file reach every container (mount, environment, image roots kept), expired and duplicate certificates left out, bad or missing file named
  v1264_test.go        ai_full_access_blocked: deny keeps the administrator's blocked commands refused under full access, the destructive list still asks; ask asks
  v1263_test.go        full access modes: every AI session with the switch alone (default), only connections with the scope, each user's own switch (403 when not allowed, audited)
  v1262_test.go        full access: blocked and destructive commands and secret files ask (also in automatic mode with *), policy off refuses again, read-only stays read-only
  v1261_test.go        "Allow everything": * with chains, variables and redirections, deny lists and blocked commands still apply, no time or action limit until the AI connection expires, panel sessions keep limits; approve later; approved, redacted reads of secret files
  ai_provider_test.go  SigV4 test vector, Bedrock Converse event stream, Vertex token exchange, Azure / OpenAI, Anthropic request shape, refusal, cancel, cost
  termcwd_test.go      the shell's working directory over SSH against the fake SSH host (a real sh on a PTY): start directory, after cd, a foreground job
  static/index.html          the entire web UI (embedded into the binary)
  static/git.js              the Git workspace (loaded when it is opened)
  static/ai.js               the AI assistant panel and the admin AI tab (loaded when used)
  static/mcp.js              AI connections (MCP): settings, indicator, approval cards, OAuth consent, admin tab (loaded when used)
  static/aisessions.js       the AI sessions panel and viewer; shared handling of decisions on requests that no longer wait
  static/layout.js           panel layout: dock zones, tab groups, splitters, floating windows, lock, Panels menu, per-user storage
  static/addons.js           Settings → Addons, addon panels and the v2 bridge (instances, store, watchdog, permission sheet, web requests, secrets)
  static/workboard.js        the Workboard: addon windows on the canvas, addon catalog, settings, docking addons as panels, canvas menu (grid, arrange, saved layouts, export/import)
  static/nodes.js            Admin → Nodes, and the node of each entry in the overview
  static/brand/              logo, favicon and app icons
  static/vendor/             xterm.js + addons and fonts (served locally, see THIRD-PARTY-LICENSES.txt)
  mcpb/server/index.js       the Node.js bridge of the Claude Desktop extension, the Claude plugin and the setup script for all AI apps (embedded; mcp_bundle.go): forwarding, wrm_connect sign-in, --setup
.claude-plugin/marketplace.json  Claude Code plugin marketplace of this repository
packaging/claude-plugin/wrm-pro/  the WRM PRO plugin for the Claude app and Claude Code: server/wrm.mcpb (the bridge, built by buildPluginMCPB), skills (wrm, wrm-safe-operator, linux-incident-triage), /wrm-pro:connect
.github/workflows/build.yml  CI: vet, gofmt, tests (race), JS syntax check, builds all platforms, Docker image (with a vulnerability scan), releases on tags
.github/workflows/security.yml  security checks: govulncheck, staticcheck, gosec (new findings only), gitleaks, actionlint and zizmor, dependency review
.github/workflows/codeql.yml  CodeQL code scanning (Go and JavaScript)
.github/workflows/scorecard.yml  OpenSSF Scorecard
.github/workflows/claude-security-review.yml  Claude security review of pull requests (needs the ANTHROPIC_API_KEY secret)
.github/workflows/nightly.yml  nightly fuzzing of the import parsers and an OWASP ZAP scan (signed out and as an administrator)
.github/security/            gosec baseline and the WRM checklist for the Claude review
.github/dependabot.yml       weekly Go module, GitHub Actions and Docker updates
.gitleaks.toml, remote-manager/staticcheck.conf  scanner settings
tools/gosec-baseline.js      compares a gosec report with the reviewed baseline
.claude/skills/wrm-security-review/  the security review every Claude Code session runs before a push
Dockerfile, docker-compose.yml  container image and one-command deployment
ARCHITECTURE.md              how WRM is built; extension plan status and touch points
docs/brand/                  logo kit (SVG + PNG: mark, lockup, app icons, favicon, social preview)
```

**CI/CD:** every push builds all 13 targets and the Docker image and runs the [security checks](SECURITY.md#continuous-security-checks). Pull requests and branch builds use read-only tokens. Pushing a tag `v*` creates a GitHub Release with all binaries, a macOS universal binary, Linux x86_64 / ARM64 AppImages, `SHA256SUMS.txt` signed in a separate job by the small `cmd/release-sign` tool built from source (repository secret `RELEASE_SIGNING_KEY`; the workflow never executes a downloaded release binary with the key in its environment), a CycloneDX SBOM and GitHub build provenance. The container image is pushed with an SBOM, carries a registry provenance attestation, and its immutable digest is recorded in `container-digest.txt`; the release is published only after assets, signature and digest are ready.

---

## Troubleshooting

For v12.4.4, **AI missing/unavailable** is diagnosed in Settings → AI assistant; check account policy/kill switch, provider availability and SSH/SFTP context. **Functionality unverified** means the remote account cannot inspect a service manager, no unit/probe is configured, or a check is incomplete; inspect its status message and configure the service's health endpoint if needed. **Media cannot play** can mean missing browser codec support or an FTP server without SIZE/REST; use Download. **Same-named servers** can be distinguished by full folder paths; choose Parent folder to build client/site nesting.

| Problem | Fix |
|---|---|
| Before v14.5.0: the WRM page stops responding while an AI app works through MCP, but other browsers and the AI app still get answers | The browser ran out of connections: the MCP live view held one per session, and over plain HTTP a browser has six per server for all tabs. Update to v14.5.0, which uses one per tab. On an older version close the live views you do not need (✕), turn off *Open the live view when an AI app starts working on a server*, or use HTTPS (HTTP/2 has no such limit) |
| WRM stops answering (browser or AI apps wait forever) | Restart the service (Windows: `sc stop wrm` and `sc start wrm`, or *Services*). WRM writes what every part of it was doing at the stop to `<DB_PATH>.diag/stop-<time>.txt` (its own watchdog writes `hang-<time>.txt` when it notices first). Send the newest file with the issue: it holds code locations only, no passwords or command output |
| Start ends with *another WRM (process …) is running with the database …* or *WRM cannot listen on …* | WRM already runs, usually as a service: open its page instead of starting it by hand. For a second, separate WRM give `DB_PATH` another file and `PORT` another number. Neither start changes anything in the database of the running one |
| Addons empty after a restart (v13.9.0–v13.14.0) | Update to v13.14.1: it keeps addon instances and restores the most recent ones from `addon_instances_old_*` |
| Claude app: *Failed to add marketplace* | Type the repository in lowercase, `vedranius/web-browser-rdm-public`: the Claude app names the marketplace after the repository, and GitHub accepts the name in any case. Remove a marketplace with the same name that is already under *Customize → Plugins*. The real reason is in the app's log (Windows `%APPDATA%\Claude\logs\claude.ai-web.log`, macOS `~/Library/Logs/Claude/claude.ai-web.log`, lines with `MARKETPLACE_ERROR` or `REMOTE_SYNC_FAILED`). *Add → Upload plugin* with `claude-plugin-wrm-pro.zip` from the release installs the same plugin without a marketplace |
| Medium native deploy: *locked by … since …* | Another deployment (WRM or the original tool) holds the destination. Wait for it; a lock left behind by a crash can be released in *History and rollback* once it is older than the time shown (from `medium_command_timeout` and `medium_transfer_timeout`) |
| Medium native deploy: *the plan changed since you reviewed it* / *plan changed* | The server or the deploy-config changed after the comparison. Compare again, review the new plan and deploy that |
| Medium native deploy: *Deploy* is disabled | Switch the project to *WRM native* (Engine), check the `medium_native` policy and `allowed_refs`; for a project with a build step, choose a build location (WRM host, Linux build server or none) before previewing |
| Directory sign-in: *Sign-in refused: your directory account is not assigned to WRM* | No rule matches the token. Use *Test sign-in* with that person's account to see the claims; assign the app role or group in the directory, or add a rule. Entra sends `groups` only when the app registration's token configuration adds them, and replaces them by an overage note for people in many groups: map app roles instead |
| Directory sign-in: the provider says the redirect address does not match | Register exactly the address shown in *Admin panel → Directory sign-in*; behind a reverse proxy set the provider's redirect address (or `ai_mcp_public_url`) to the public address |
| Directory sign-in: *the ID token has expired* / *issued in the future* | The WRM host's clock is wrong; sync it (NTP) |
| LDAP: *Test connection* fails at *TLS* | The certificate is not trusted by the WRM host or does not name the address you entered: paste the directory's CA certificate (PEM), and use the name in the certificate (not the IP address) |
| LDAP: *Test connection* fails at *Connect* on port 389 | The server does not offer StartTLS: enable LDAPS or StartTLS on the directory (Active Directory needs a server certificate), or use `ldaps://` on port 636 |
| LDAP: *Your directory account is not in a group that may use WRM* | No rule matches: use *Test sign-in* with that account to see its groups and attributes, then add the person to a mapped group or add a rule |
| SIEM destination *Failing* with *x509* or *certificate* | The collector's certificate is not trusted by the WRM host: paste its CA certificate (PEM) into the destination |
| Sentinel: *403* or *Forbidden* | The Entra application needs the role *Monitoring Metrics Publisher* on the data collection rule; check the rule's immutable ID and the stream name |
| Everyone is signed out and cannot sign in | WRM is in lockdown (the sign-in page says so): a break-glass administrator ends it in *Admin panel → Security*, or run `wrm -lockdown off` on the host; with `WRM_LOCKDOWN=1` remove the variable and restart |
| SCIM: Entra reports *401* or *Unauthorized* | The secret token is wrong, rotated or revoked: create a new token in *SCIM provisioning* and paste it into the provisioning settings |
| Directory users are signed out every few hours | The provider gives no refresh token: add `offline_access` to the scopes (and allow it for the client), or raise `oidc_unverified_hours` |
| A panel is gone, or tabs cannot be dragged | *Panels* (▦ in the top bar, or in its ⋯ menu) shows and hides every panel; 🔒 on that button means the layout is locked: unlock it there. *Reset the layout* puts every panel back where it started |
| Medium: pip fails with *certificate verify failed: self-signed certificate in certificate chain* | A proxy or antivirus inspects HTTPS. Keep `medium_host_ca` on (default) and press *Prepare runtime* again; if its root certificate is not in the WRM host's store, export it as PEM and set `medium_ca_file` |
| *Request blocked by CSRF protection* / terminals do not connect behind a proxy | Pass the `Host` header (`proxy_set_header Host $host;`) and WebSocket upgrade headers, or set `WRM_ALLOWED_ORIGINS` |
| AI: no **AI** button on a terminal | The assistant is off (`ai_assistant`), not for your account, the kill switch is on, the connection is not SSH, or your share role does not allow terminals and file changes |
| AI: *the policy does not allow the AI assistant on this connection* | A mode rule for its tag, folder, host or id leaves no mode; ask an administrator (*Admin panel → AI assistant → Mode rules*) |
| AI: a harmless command needs an approval in read-only mode | The read-only classifier only accepts commands it knows are read-only (no redirections, substitutions or variables). Use a read tool, approve it in *ask* mode, or add it to the automatic-mode allow list |
| AI: *the provider answered HTTP 401/403/404* | Check the key, the model name (Bedrock: `anthropic.…` IDs or inference profiles; Vertex: the region offers the model) and the base URL; *Test* in the provider list sends one small request |
| AI: *HTTP 503* (*high demand*) or *429* | Temporary provider overload: since v12.2.0 WRM retries up to three times (3, 8 and 15 seconds) before it shows the error; try again later or choose another model |
| AI: *HTTP 413* / *request too large* (Groq and other providers with token-per-minute limits) | Since v12.2.0 WRM shortens the long command output of the conversation and retries; if the provider's limit is still too small for the system prompt and tools, pick a model with a larger limit |
| AI: Gemini answers *missing a thought_signature* | Fixed in v12.2.0: WRM sends the provider's `extra_content` of tool calls back unchanged. Update WRM |
| AI: a Claude.ai / ChatGPT subscription does not work | Consumer chat subscriptions cannot be used by other applications: use an API key or your company's gateway — or connect the chat app to WRM over MCP ([AI desktop apps](#ai-desktop-apps-mcp)) |
| MCP: Claude Desktop shows no WRM tools; `claude_desktop_config.json` has an empty `mcpServers` | Claude Desktop does not read HTTP entries from that file, and a custom connector connects from Anthropic's cloud, which cannot reach a WRM on your network. Install the WRM PRO extension instead (*Settings → AI connections → Claude Desktop*); extensions are listed under *Claude → Settings → Extensions*, not in `mcpServers` |
| Claude Code: *claude.ai connectors are disabled because ANTHROPIC_API_KEY or another auth source is set* after adding WRM | Not caused by WRM: the WRM plugin, `claude mcp add` and the setup scripts only pass the WRM token in the MCP server's own `Authorization` header and never set Claude's sign-in. Something on the computer sets `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN` or an `apiKeyHelper` (`/status` in Claude Code shows the auth source). Remove it from the environment (Windows: `[Environment]::SetEnvironmentVariable('ANTHROPIC_API_KEY', $null, 'User')`) and from the `env` / `apiKeyHelper` of `~/.claude/settings.json`, then restart the terminal and Claude |
| MCP: *The user denied this action* or *Not run* although the AI connection is automatic with `*` | Before v12.6.1 a long session fell back to asking after its time limit, and commands with variables asked even with `*`; when the app declined that question the command was refused. Upgrade, edit the AI connection and press **Allow everything** (no time or action limit). The refusal now names the rule that asked |
| MCP: *Not run yet … WRM keeps the request open* | Nobody approved in time or the app declined the question. Approve the card in WRM (or the live panel), then tell the AI to continue: it repeats the call and it runs once |
| MCP: no *AI connections* tab in Settings | MCP is off (`ai_mcp_enabled`); the tab says why when the policy `ai_mcp` does not include you or the kill switch is on |
| MCP: claude.ai / ChatGPT cannot connect (*couldn't reach the server*, timeout) | Hosted connectors connect from the provider's cloud: WRM must be reachable from the internet over HTTPS with a trusted certificate. Behind a reverse proxy pass `/mcp`, `/oauth/` and `/.well-known/` through, turn off response buffering for `/mcp` (server-sent events) and set `ai_mcp_public_url` |
| MCP: *the redirect URI … is not allowed* | The app's OAuth callback is not in `ai_mcp_redirect_uris`; an administrator adds it (*Admin panel → AI connections*) |
| MCP: HTTP 401 *the token has expired* / *was revoked* | Create a new token, or let the app connect again (OAuth); tokens live `ai_mcp_token_hours` (at most `ai_mcp_max_token_hours`) |
| MCP: HTTP 403 *origin not allowed* | A browser-based client on another origin: add it to `ai_mcp_allowed_origins` |
| MCP: a change is *Denied by WRM … run_readonly* | The AI connection has no `run_with_approval` scope; create one with it (if the policy allows) |
| MCP: the app waits and nothing happens | An approval is pending: answer it on the card in WRM (or in the app); unanswered approvals are denied after `ai_approval_timeout_seconds` |
| MCP: "already approved / denied" when deciding | Somebody (you in the AI app, or in another WRM tab) decided it first; the message says who and where. "The AI stopped waiting": ask the AI to repeat the call |
| MCP stdio bridge: *certificate signed by unknown authority* | Start the bridge with `-ca-file` pointing to the WRM certificate or your CA (PEM) |
| *HOST KEY VERIFICATION FAILED* | The server's SSH key changed. If you know why (reinstall), click *Trust this key* in the terminal (connection owner/admin) or forget the host in *Admin → Host keys* |
| Just-in-time access: 🔒 on a connection or *Just-in-time access is required* | The connection is covered by an access rule, or it reaches a server that one protects (the same address, or a protected jump host). Request access (duration, reason, optional ticket), then open it after an approver approves it; if you are a break-glass administrator, confirm a reason in the break-glass dialog. Active grants and their countdown are in the account menu |
| Just-in-time access: no approval inbox / *nobody can approve* | Put a team or role in the rule's *Approvers* that has active members; approvers see waiting requests via the 🔐 top-bar badge, *Access approvals*, or `/?access=<id>`. Nobody can approve their own request, also not an administrator |
| *Microphone requires HTTPS* / no microphone | Use HTTPS (certificate, reverse proxy or `HTTPS_SELF_SIGNED=1`) and allow the microphone in the browser; you can also join as a listener |
| Voice: *Connecting…* forever or *Connection problem* | Open UDP+TCP 3478 and the relay port range on the WRM server; behind NAT set `turn_public_ip` and forward the ports; in very strict networks add a TURN server on 443/TLS (*Admin → Voice & network*) |
| Environment deploy: *the server or the repository changed since the plan was reviewed* | Something changed between the compare and the deploy (a file on the server, another deploy, a new target). Compare again, review the new plan and deploy it |
| Environment deploy: *locked by … from …* | Another deploy holds the lock of that destination. Wait for it; a lock older than max(30 min, the transfer timeout) is *stale* and the plan offers to remove it — only do so when no deploy is running there |
| Environment rollback *incomplete* | A file or directory of the rollback is a symlink on the server, so it was skipped. Fix the server (replace the symlink) and roll back the same deploy again |
| Activity: *the API rate limit was reached* / the list is incomplete | The Git server limits API calls per token. Wait until the time shown, narrow the dates or choose one branch; results are cached for 3 minutes |
| Activity on GitHub shows commits but no pushes | The token cannot read the repository activity (it needs read access to the repository's metadata); commits are listed anyway |
| What is where: *behind* shows — | The branch head or the compare could not be read (no API source, a branch that no longer exists, or the commit is not in the repository) |
| Registration tab missing | Self-registration is closed (default). An administrator creates accounts, or opens registration in *Security policies* |
| The service does not start / *-install-service* fails | `wrm -service-status`; Linux: `journalctl -u wrm`, macOS / Windows / BSD: `<data dir>/wrm-service.log`. Installing needs root (`sudo`) or administrator rights (Windows). Settings of the service are in `<data dir>/wrm.env` |
| Something is broken and you need a quick diagnosis | Run `wrm doctor` (or `wrm -doctor -doctor-json`) next to the installation; it checks the database, key, directory, server, HTTPS and guacd and names a fix without printing secrets |
| *Update refused: … SHA256SUMS.txt …* | The release has no checksums file, no line for this platform's file, or the download does not match it. WRM does not install unverified files; wait for a complete release or replace the binary by hand |
| *WRM cannot write to the folder of its binary* | The one-click update writes next to the binary. Give the service account write access to that folder (systemd units with `ProtectSystem=strict` need it in `ReadWritePaths`) or update by hand |
| No update badge in an air-gapped network | Expected: the check cannot reach GitHub. Turn it off with `WRM_UPDATE_CHECK=off`, or set `update_proxy` |
| 📂 *Open here*: *directory not found* | The shell was not found among the server's processes (a non-OpenSSH server, no `/proc` / `ps`) or its directory cannot be read (e.g. a root shell after `sudo -i`). Let the shell report its directory with OSC 7 (see [Windows, tabs & snapping](#windows-tabs--snapping)) or open home or `/` |
| A test mail fails with *SMTP login* | Gmail and Outlook.com need an app password, not the account password; in Microsoft 365 the tenant must allow SMTP AUTH for the mailbox, or use the organisation's relay |
| Users get no mail | *Admin → E-mail → Recent messages* shows the error. Only a confirmed address gets mail: the user opens the link sent to it (valid 24 hours) |
| The sign-in page has no *Forgot password?* | It needs *Admin → E-mail* turned on with WRM's address for links, and the policy `password_reset_mail` not `off`; it is hidden during a lockdown. The user also needs a confirmed address, else no mail is sent (the page says the same either way); the reason is in the audit log as `auth.reset_link_refused` |
| A self-registered user cannot sign in: *Confirm your e-mail address first* | The user opens the link mailed at registration (valid 24 hours). If it expired, an administrator enables the account in *Admin → Users*, or the user registers again after a week, when the unconfirmed account is removed |
| Locked out as administrator | `wrm -reset-password <user>` (add `-reset-2fa` if needed). It says *WRM is running*: the level asks for a stopped service, stop it first. It says a request was filed: another administrator approves it in Admin → Security, or add `-reset-code` with the user's 2FA code, or run it again after one hour |
| *Connection failed: unable to authenticate* | Check user/password/key with **Test connection**; for *Key file*/*Auto* the key must exist on the **WRM server** and the account must be an administrator (or the policy allows it) |
| *The WRM node for this request does not answer* | One of [several nodes](#several-nodes) has just failed; another one takes over in less than a minute. If it lasts, look at *Admin panel → Nodes* and at [the messages in the log](docs/NODES.md#messages-in-the-log) |
| Backups: *the address, bucket or prefix of the backup storage was changed* | Somebody edited the storage after it was confirmed as the backup target. Check it and save again in *Admin panel → Backups* |
| Backups: *upload: … Access Denied* | The storage key needs `s3:PutObject` and `s3:PutObjectRetention`, and the bucket needs Object Lock, see [Disaster recovery](docs/DISASTER-RECOVERY.md) |
| WRM CA: *there is no active WRM SSH CA key* or *the WRM SSH certificate authority is turned off* | Create a CA key in *Admin panel → SSH CA* and turn on `ssh_ca_enabled`; then install the helper on the server and test the WRM CA login before switching the connection |
| WRM CA: *certificate signed by unrecognized authority* / login refused after installing the helper | Run **Install helper** again (or compare `/api/admin/ssh-ca/trusted` with `TrustedUserCAKeys` on the server): the server knows neither the active key nor a trusted old one, for example because the only key it lists was retired. The helper needs a login that still works, such as the password or key of the connection |
| WRM CA: install helper fails with *WRM_CA_OTHER_CA* | The server already trusts another SSH CA, and sshd uses only one `TrustedUserCAKeys` file. WRM changed nothing: add the keys of **Download trusted keys** to the file named in the message and reload sshd |
| WRM CA: install helper fails with *WRM_CA_NOT_USED* | sshd would not use the file that WRM wrote, because an earlier line of its configuration wins (`sshd -T \| grep -i trustedusercakeys` shows it). The previous files are back; remove that line, or add WRM's keys to the file it names |
| WRM CA: install helper fails with *WRM_CA_NEED_ROOT* | The SSH login of the connection needs root or passwordless `sudo -n` on the server; use such a login (or run the shown commands by hand) |
| WRM CA: *sshd -t* fails in the install helper | The server rejected the sshd configuration; the helper restored the previous files. Fix the server's `sshd_config` (or its `Include` of `sshd_config.d`) and install again |
| No *● REC* badge / no recordings | *Admin panel → Security policies → Session recording* is off, or forced off by `WRM_SESSION_RECORDING` / `SESSION_RECORDING_ENABLED`. Check the server log for `recording:` errors (e.g. the recordings folder is not writable) |
| *This session cannot be recorded* | The disk of the WRM server is full, or the account of WRM may not write to the recordings folder (`WRM_RECORDINGS_DIR`, by default `recordings` next to the database; after a restore or a copy with `sudo` it may belong to root). Free space or correct the owner. At Business and Enterprise nobody but a break-glass administrator gets a session until then |
| Recordings take too much disk space | Lower `recording_retention_days` or `recording_max_mb`, move them with `WRM_RECORDINGS_DIR`, or keep them in an S3 storage (*Admin panel → File storage*) |
| *Verify integrity* reports a broken chain | An audit entry was changed or removed outside WRM (directly in the database). Restore the database from a backup and investigate who had access to the server |
| Some stored passwords do not work, and the log says `stored secret(s) cannot be decrypted with the current key` | They were saved with an earlier encryption key (before v14.58.0 WRM could start with another one). Put the earlier key back if you still have it, or enter those passwords again |
| WRM does not start: `Refusing to start without the encryption key` | The key file is missing, empty, belongs to another account, or is the key of another installation; the message names the file. Put your copy there, owned by the account WRM runs as. After restoring a database the key may belong to another time, and the message names the kept key that matches. With a key store: the address, the login or the permission is wrong, or the variables are missing in this environment; `wrm doctor` names the reason. If the key is lost for good: `wrm -new-encryption-key` (the stored secrets are lost then) |
| *bastion cannot reach 10.0.0.21:22* (or *jump host "…": …*) | The jump host cannot open a connection to the next hop: check the host:port as seen **from the jump host**, its firewall, and `AllowTcpForwarding yes` in its `sshd_config` |
| Tunnel shows 🔴 *Error* / *administratively prohibited* | The SSH server refuses forwarding (`AllowTcpForwarding`, `PermitOpen`, `GatewayPorts` for remote listeners on other addresses than loopback), or the target is not reachable from the server |
| *address already in use* when starting a tunnel | Another program (or tunnel) uses that port on the WRM machine. Choose another port or leave it empty (automatic) |
| A snippet does not appear in the ⚡ picker | Its scope is a folder or connection other than the terminal's. The panel shows all snippets (others dimmed) |
| Run on connect does not run | It runs only for the owner's snippets that apply to that connection and have no `{{?…}}` prompts; check the audit log for `terminal.auto_run` |
| A bookmark does not appear under ★ | Its scope is another connection, folder or tag. In a share you see only bookmarks the owner shared (global ones) |
| *the directory … does not exist on this server* | The bookmark's path (after `{name}`, `{host}`, `$USER` are filled in) is not there or not readable on that server. Edit the path or use a narrower scope |
| Broadcast did not ask before a dangerous command | The check sees what you typed during the broadcast, not a command recalled from the shell history (↑) |
| All connections stay grey (no status dot) | Live status is off (`status_enabled`), or the connection has *Monitor up/down status* unticked. Serial connections never have a dot. VNC connections have one only with *Check its up/down status regularly* in their remote desktop options: some VNC servers, such as TigerVNC, count a check as a failed sign-in and then refuse the address of WRM. The first round starts a few seconds after WRM starts |
| A server shows 🔴 but SSH works | The port in the connection differs from the real one, or a firewall allows SSH only from some addresses (not from the WRM server). Behind a jump host use a jump host instead of a direct connection |
| BMC: *refused the login* / *the BMC user may not do this* | Check the BMC user and password (or the vault credential); the user needs the *Operator* or *Administrator* role on the BMC for power actions |
| BMC: *not reachable* | The management network is often only reachable from a bastion: set the jump host on the connection and tick *Through the jump host* |
| IPMI: *ipmitool is not installed* | `apt install ipmitool` on the WRM server, or on the jump host when the BMC is reached through it. IPMI over LAN must be enabled on the BMC |
| Serial console shows nothing | Press Enter. iDRAC: the console needs *Serial communication → Redirection* in the BIOS; IPMI SOL: enable SOL on the BMC and the serial console in the OS (`console=ttyS1,115200`) |
| Serial port: *permission denied* | Run WRM as a user in the `dialout` group (or give it access to the device) |
| No *Install* button / *Install as an app* only shows steps or a reason | The button appears only when the browser offers to install right away; otherwise the row shows the steps for your browser (Chrome/Edge/Brave: the icon in the address bar or the menu; Safari on macOS: *File → Add to Dock*; iPhone/iPad: *Share → Add to Home Screen*; Android: menu → *Install app*). *Not possible here* means: plain `http://` to an address other than `localhost` (use HTTPS with a **trusted** certificate, e.g. [Caddy](#https-with-caddy)), an untrusted certificate (`HTTPS_SELF_SIGNED=1`: trust it first, or use Caddy's `tls internal` CA), or Firefox on the desktop (use Chrome, Edge, Brave or Safari) |
| Import: *The file is too large (… MB): the import limit is 20.0 MB* | Import files may be up to 20 MB. Split the file (e.g. export mRemoteNG folders separately, or split the CSV) and import the parts — existing connections are skipped. Behind a reverse proxy allow bodies of at least 32 MB (nginx `client_max_body_size`) |
| `proxy socks5://…: not reachable` | WRM cannot open a TCP connection to the proxy: check its address and port, and with a jump host that the **jump host** can reach it. In Docker `127.0.0.1` is the container: use `host.docker.internal` |
| `proxy …: authentication required` / `authentication failed` / HTTP `407` | Set or correct the proxy's user name and password (or its vault credential) in *🌐 Proxies* |
| `proxy … cannot reach host:port: … (SOCKS5 reply 5)` / HTTP `502` | The proxy works but the target refused or is unreachable from the proxy. Check the host:port as seen **from the proxy**; turn off *DNS at the proxy* if the proxy cannot resolve internal names |
| *IPMI and Serial-over-LAN use UDP: they cannot go through the proxy* | Use Redfish for that BMC, or untick *Through the jump host* (ipmitool then runs on the WRM server) |
| *proxy … is shared with a password: it cannot be reached through your own jump hosts* | Ask the owner for a proxy without a password for this route, or define your own proxy |
| A connection suddenly goes through a jump host / proxy | Its folder has a default (*Folder settings…*, ⤳ after the folder name). Choose *no jump host / no proxy (not the folder's)* in the connection |
| Git: an installation is not found | Check *Settings → Catalog settings → Server roots* (searched to depth 3), the service's fingerprint files (relative to the installation root, all must exist) and whether the path looks like a backup (`git_backup_words`, `ignore_dirs`). Installations can be added by hand |
| Git: every file is *modified* | The *subdirectory* of the service must be the part of the repository that is the installation root (e.g. `linux`). The server needs `sha256sum`, `shasum` or `openssl` |
| Git: a run stops with *dangling imports* | Another file imports a name the new module no longer defines: update that file in the same run (tick it), fix the repository, or tick *Skip the check for dangling Python imports* if the import is not used |
| Git: *… was changed on the server since the check* | Someone edited the file after the last check. Check again, review the diff, and tick the file explicitly if it should be overwritten (it stays in the backup) |
| Git: a webhook does nothing | *Settings → Git sources → Webhook…* shows the last delivery. Check the audit log for `git.webhook_rejected` (bad token or signature, replay, too old timestamp). The event's project must be the catalog project of a service; the owner needs the `git_checks` policy. Behind a reverse proxy, forward `/api/hooks/git/` |
| Git: *Create merge request* is greyed out | The Git source needs a write token (*Edit* the source), and the policy `git_gitignore_mr` must allow it for you. The download always works |
| Git: a CI pipeline run fails right away | Jenkins: the job must have the parameters `server`, `install_path`, `version` and the user / API token must be allowed to build it. GitLab: check the trigger token; without a read token for that GitLab the status cannot be followed (the run then says so) |
| Git: the restart fails or the unit is not *active* | The SSH user must be root or allowed `sudo -n systemctl restart …` / `supervisorctl` without a password. The run shows the output of `systemctl is-active` / `supervisorctl status` |
| Git: an install or transfer stops at *Pre-checks* | The message names the problem: free space (`df`), a directory the SSH user cannot write (use a writable root or a user with rights), `tar` missing, or an existing installation (tick *Replace it* and type the server name) |
| Git: *the unit … exists already* or *cannot write* the unit | WRM never overwrites a unit file: choose another name. Writing units needs root or `sudo -n tee` without a password. The files of the installation stay installed |
| Git: the file list says *only the catalog's files of the repository are known* | The target was computed by an earlier version or comes from a bundle: *Refresh targets* (bundles only contain the catalog's files) |
| Git: *A check is already running* | One check per user runs at a time (also the periodic one and webhook checks). Wait for it or press *Cancel* in the check bar |
| Git: a template field is not offered | Fields are placeholders (`{{ name }}`, `${NAME}`, `__NAME__`, `@NAME@`, `<NAME>`) and simple `key = value` / `key: value` lines; nested YAML / JSON values are not fields — type the file or copy it from another installation instead |
| Git: a scheduled run was *skipped* | WRM was not running at its time for longer than `git_schedule_grace_minutes`, the update it waited for failed, or the action is no longer allowed for the account |
| Git: `HTTP 401` / `403` from the Git server | Check the token (read access to the API and repositories) in *Settings → Git sources*; 403 can also be the API rate limit |
| Notifications: nothing arrives | Check *Admin panel → Notifications* (channel enabled, last error, *Send test*), *Settings → Notifications* (events ticked, quiet hours) and the policy `notifications_enabled`. Messages of one round arrive together after a few seconds, at most one per `notify_min_interval_seconds` |
| Workboard: *Server load* shows an error | *SSH: …*: WRM could not log in with the connection's credentials (check the connection itself). *needs Linux*: set up Monitoring (📊 in the top bar, Zabbix agent) for that server. *turned off by the administrator*: the policy `workboard_ssh_metrics` is off; only servers with Monitoring show values |
| Workboard: *Recent commits* shows an error | The Git workspace needs a GitLab, GitHub or Gitea source for the service (*Git → Sources*); the message is the Git server's answer |
| Notifications: *SMTP login: … unencrypted connection* | Go's SMTP client sends a password only over TLS (or to localhost): choose STARTTLS or TLS |
| Network tools: *ping is not installed* | Install `iputils-ping` / `traceroute` on the WRM server (or on the source server), or use the port check — it needs nothing |
| A quick connection disappeared | Quick connections are deleted 24 hours after their last use. Save the ones you need (💾) |
| CSV import: wrong letters (`Ä�`, `?` instead of `č`) | WRM reads UTF-8, UTF-16 and Windows-1250. For other encodings save the file from Excel as *CSV UTF-8* or as `.xlsx` |
| NetBox: *refused the token* / *API not found* | Use the base address (`https://netbox.example.com`, without `/api`), a token of a user that can view devices and VMs; for a self-signed certificate tick *Accept a self-signed certificate* |
| Deploy SSH key: *cannot write ~/.ssh/authorized_keys* | The login user's home is read-only or its shell is not POSIX (network devices): add the key there by hand. A key that is not accepted afterwards: check `AuthorizedKeysFile` and `PubkeyAcceptedAlgorithms` (old servers may need RSA) in `sshd_config` |
| Rotation: *the stored password does not work on …* | Nothing was changed. Fix the login (or the password with *Edit*) and check again |
| Rotation: *passwd failed* / *rejected by its password rules* | The server's password policy (length, classes, history, minimum age) refused the new password: try your own password, or wait for the minimum age. The other servers got the old password back |
| *rotation incomplete* | Some servers have the new password and could not be changed back: *Show* reveals both; set the servers to one of them, then save it with *Edit* |
| *credential … is shared for hosts matching …: the jump host … does not match* | The credential's owner limited it to some hosts: the jump hosts of your connection must match the list too (ask the owner to add the bastion) |
| Remote desktop: *guacd … is not reachable* | Install and start guacd on the WRM machine (`apt install guacd` or the Docker image) or set `guacd_address`. *Admin panel → Overview* shows its state |
| RDP: *login failed* / black screen and disconnect | Check user, password and **domain**; try *Security: NLA* or *TLS*; older servers need *RDP* |
| RDP: *Server certificate changed* / *cannot read the certificate* / *cannot reach … to check its certificate* | Windows makes a new certificate when its own expires: compare the fingerprint (the command is in Help → *Remote desktop*) and let an administrator accept it. If only guacd reaches the server, or several servers share the name, turn on *Accept any certificate* in the remote desktop options |
| RDP: wrong characters when typing | Set the **keyboard layout** to the server's layout (or *Unicode*) |
| Remote desktop stays on "Connecting…" or says guacd does not answer | guacd must be running: with Docker Desktop, check that Docker is running and **not paused**. If guacd answers but the target does not, check from where guacd runs: `docker run --rm busybox nc -zv -w 3 <host> 3389`; a host name that only Windows resolves (hosts file, NetBIOS) is unknown inside the container, use the IP |
| RDP: "Server refused connection" / "server unreachable" | guacd could not open the RDP session: check address and firewall, that Remote Desktop is on, and try another *Security* mode (NLA, TLS, RDP) in the connection's remote desktop options |
| Remote desktop behind a jump host does not connect | guacd must reach the temporary tunnel on `desktop_tunnel_bind` (127.0.0.1): run guacd on the WRM machine or in the same network namespace (compose file) |
| fail2ban bans the WRM server | Add WRM's IP to `ignoreip`, raise `status_interval_seconds`, or untick monitoring for those hosts |
| Tunnel runs but the page does not open from my PC | The tunnel listens on `127.0.0.1` of the **WRM machine**. See [Where is the tunnel port?](#ssh-tunnels-port-forwarding) |
| No *🔀 Tunnels* button / *not allowed* | Tunnels are off or limited to administrators (*Admin panel → Security policies → SSH tunnels*, or `WRM_TUNNELS_ENABLED` / `WRM_TUNNEL_USERS`) |
| mRemoteNG import: *wrong master password* | Enter the master password the file was protected with in mRemoteNG. Files without a master password are opened automatically |
| *File contents* search fails | The server needs `grep` and a POSIX shell; use *File names* search instead |
| Uploads fail at a certain size | The administrator's upload limit (`max_upload_mb`) or nginx `client_max_body_size` |
| Transfer/search progress appears only at the end | Disable proxy buffering (`proxy_buffering off;`) |

---

## Contributing

Bug reports, ideas, translations and pull requests are welcome! Please read **[CONTRIBUTING.md](CONTRIBUTING.md)**. It explains how to build, test and submit changes, and the contributor terms.

Security researchers, auditors and companies that use WRM are especially welcome: see **[WRM Pro for organisations](docs/WRM-FOR-ORGANISATIONS.md#help-wanted-contributors-auditors-and-companies)** for how audits, findings and real-world requirements help make WRM secure and reliable for everyone.

If WRM is useful to you, consider supporting it on **[Ko-fi](https://ko-fi.com/vedranius)** ☕.

---

<sub>Web Remote Manager PRO · © 2026 vedranius · [PolyForm Noncommercial 1.0.0 or PolyForm Internal Use 1.0.0](LICENSE) · hosting, reselling & bundling: [COMMERCIAL-LICENSE.md](COMMERCIAL-LICENSE.md)</sub>

### Building Linux AppImages locally

On x86_64 Linux with Go, curl and sha256sum installed:

```bash
bash tools/build-appimage.sh v12.4.4 amd64
bash tools/build-appimage.sh v12.4.4 arm64
```

Outputs go to `dist/`. The script verifies pinned upstream AppImage tooling and runtimes, uses the existing WRM icon, and needs no FUSE during the build. GitHub releases remain drafts until all 16 packages and their checksums are verified and the Docker publication succeeds.

## v12.4.4 runtime troubleshooting and source map

- **Medium: Docker missing or not starting:** step 2 says what WRM can do. Press **Install Docker** (administrator, once); if WRM has no administrator rights, run the command step 2 shows (`sudo wrm -setup-docker -service-user <account>`) and press **Prepare runtime / retry**. *Permission denied* means Docker runs but WRM's account is not in the `docker` group: the same command fixes it. On Windows finish the WSL prompt or restart if asked; on a Mac without administrator rights confirm Docker Desktop's first-start window once.
- **Medium setup unavailable:** use the combined Prepare and run button to resume retained imports. Complete any Docker/WSL/license/restart prompt on the WRM host; Windows-container mode requires an explicit switch. Advanced Prepare runtime remains available; on Linux install native tools or select the managed Docker runtime. Dependency installation needs access to the original requirements' package registry. The import status reports failure without exposing arbitrary installer output.
- **Medium SSH/Git fails:** check the private SSH profile, known hosts, Git identity, host reachability, native repository permissions, build dependencies and OS user privileges. WRM's own connection credentials are separate from this original engine's SSH configuration.
- **Bitwarden login fails:** verify official CLI/server compatibility, HTTPS reachability, account credentials and MFA. Use personal API credentials with master password when interactive bot challenges prevent email login. Unlock again after inactivity/restart; no private key is returned by the key-list API.
- **Config profile missing/unparsed:** verify the catalog service and relative path, remote read permissions and supported static syntax. A source expression is not its evaluated runtime value.

Implementation: `remote-manager/git_medium.go`, embedded `medium_wrapper.py`, `git_config_profiles.go`, `bitwarden.go` and folder reorder code in `folders.go`. Regression coverage: `v1243_test.go`, native SSH/rsync helper in `keys_test.go` and `python3 tools/test-medium-wrapper.py`, alongside the full Go race suite, UI/translation check and existing Node tests. Private source/config archives and runtime state are excluded from Git/Docker build context.

## v12.4.4 workspaces, API and regression coverage

See [the v12.4.5 guide](docs/V12.4.5_GUIDE.md) for one-click Medium setup, automatic discovery, cross-log time/keyword search and sticky/filter changes. See [the v12.4.4 operation guide](docs/V12.4.4_GUIDE.md) for Monitoring/Zabbix transports, log roots/search/live panels, client GitLab cache/companion, MCP app setup and commands, editable grant scopes, selected AI context, terminal directory startup, visual labels, import routing and their exact API/bounds. [Validation and platform limits](docs/RELEASE_SUMMARY_v12.4.4.md) distinguish actual agents/browser/local-provider checks from fixtures and cross-compilation.

New backend modules: `monitoring.go`, `monitoring_zabbix.go`, `monitoring_logs.go`, `git_relay.go`, `git_relay_client.go`, `git_review.go`, `mcp_edit.go`, `mcp_prompts.go`, `mcp_picker.go`, `ai_inventory.go`, `ai_context.go`, `ai_idle.go`, `terminal_directory.go`, `visual_labels.go`. On-demand UI modules: `static/monitoring.js` and `static/git_client.js`.

`v1250_test.go` covers v12.5.0 scan UTF-8 handling, Medium SSH ZIP duplicates/replaced profiles and the partial-stamp note; `git_deploy_test.go` covers partial stamps over SSH. `v1244_test.go`, `v1244_extra_test.go` and `git_relay_test.go` cover grant edits/session invalidation, inventories, labels/ownership/import, provider HTTP cancellation/idle/header limits, Zabbix framing/API TLS/items, log roots/symlinks/timestamps/rotation, literal terminal paths, client-cache token/scope/failure/generation isolation and reviewed targets surviving a changed/failed refresh. Run the full race/vet/format/UI/Node/Python checks described in CONTRIBUTING.
