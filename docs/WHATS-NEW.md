# What's new in earlier versions

The [README](../README.md) shows the five latest versions. Earlier highlights are kept here, newest first; every change is in the [changelog](../CHANGELOG.md), and upgrade notes per version are in [UPGRADING.md](UPGRADING.md).

## What's new in v14.63.4

- **Share dialog:** folders and connections are one tree, sorted by name. Open the folder you need and choose all of it, a subfolder or single connections (#209).

## What's new in v14.63.3

**Tried on real servers.** WRM was run against OpenLDAP, Active Directory, S3, Vault, syslog, RDP, VNC and others, and this is now repeated every week. What that showed is fixed: saving at the same moment, or during a flood of audit entries, no longer ends with "database is locked", a directory that is down is not a wrong password, `@` and `€` arrive in remote desktops, and large Git updates work. Dialogs keep what you typed, imports are complete or not stored at all, self-signed certificates renew themselves, and assistants ask before a lookup that could carry data out. It also closes a gap in the AI guard: `find -- …` could change a server in read-only mode. With LDAP, read [Upgrading](UPGRADING.md) first.

## What's new in v14.63.1

**The second part of the review.** When you edit a command before you approve it, the edited one runs, checked by the same rules. Installing the service again keeps its settings, key and database. A failed FTP upload leaves the existing file alone, a planned restart waits for its Git update, and linking an account to LDAP cannot lock out an administrator. More secrets are hidden from assistants, and a small Excel file can no longer fill the memory. Details: [changelog](../CHANGELOG.md).

## What's new in v14.63.0

**Passkeys.** Sign in with your fingerprint, your face or a security key: Windows Hello, Touch ID, Face ID, Android, a phone next to the computer or a password manager. A passkey can replace the password, be the second step after it, unlock the screen lock and confirm sensitive actions. Fingerprint, face and PIN never leave your device, a PIN alone never signs in, and a fake page cannot use your passkey. Administrators choose what passkeys may do. Needs HTTPS on a host name.

## What's new in v14.62.0

**Reports for audits.** *Admin → Reports* gives administrators and security auditors three reports: an inventory of accounts and who can open which server, the activity of one user, and everything recorded about chosen servers for an incident. Print them, save them as PDF or download each table as CSV. They never contain passwords or keys.

## What's new in v14.61.0

**Shared connections in the full dialog.** People whom you let edit a share now get the same connection dialog and tunnel editor as you: folder, colour and icon, tags, jump host, login, notes and tunnel templates. Your saved passwords and keys stay hidden; members enter a login of their own and choose jump hosts only from the same share. When a change leads a connection elsewhere, WRM removes the saved login and says so.

## What's new in v14.60.1

**Fixes from a new review of the whole code.** Git updates read installations that are symbolic links and never replace a linked file. A rotated password is stored in the vault before the first server gets it, so a crash or a broken connection cannot lose it. In automatic mode with `*`, the AI's destructive-command guard also looks behind `if`, `then` and `do`, into quoted scripts, and follows `cd`: `cd /etc && rm -rf nginx` is refused, and deletes that depend on the current directory ask. The command palette lists its entries again, and every release is now tested in a real browser against a running WRM. Read [Upgrading](UPGRADING.md) for what asks or is refused now.

## What's new in v14.60.0

**Monitoring for many servers.** *📊 Monitoring* filters by folder (with its subfolders) and by *Monitored only*, and its server list is grouped by folder. The new **Map** tab draws the folders with their connections and shows which ones are reached through a jump host or a proxy. **Show as panel** keeps the monitored servers visible next to your terminals. The connection dialog has a **Monitoring** section: on or off, and how often, from 30 seconds to once a day. Lists of connections and folders are sorted by the text you see, and the folders of a share start closed, with the owner's icons and colours.

## What's new in v14.59.0

**WRM makes its own copies.** Before a new version changes anything, WRM copies its database and encryption key; the last three copies stay. *Admin panel → Backups → Save the recovery file…* downloads both in one file, locked with a password that is shown once, for a place outside the computer. On Windows, WRM that runs from a folder such as *Downloads* says where it will be installed and moves there after a confirmation: the program to `C:\Program Files\WRM`, the data to `C:\ProgramData\WRM`, which only Windows and administrators can open. If something fails, it goes on in the old place.

## What's new in v14.58.0

**Fixes from the final independent audit.** The whole code was reviewed once more, by reviewers who had not written it: nothing critical, 3 high, 13 medium and 25 low findings, all handled. Many requests at the same moment can no longer stop WRM on SQLite, *Rotate key* of the SSH CA no longer locks out servers that know only the old key, and a restore cannot start with the wrong encryption key. Auditors can only read, and Business and Enterprise refuse sessions that cannot be recorded. Approvers of just-in-time access see and end the active access of others, and rules are made by choosing names instead of typing patterns. See [CHANGELOG.md](../CHANGELOG.md) for the list and [docs/UPGRADING.md](UPGRADING.md) for what changes.

## What's new in v14.57.0

**Several WRM servers (access platform plan A5b, optional).** Two or more WRM nodes share one PostgreSQL database behind a load balancer. When a node stops or fails, its users stay signed in and go on at another one. *Admin panel → Nodes* shows which nodes run and what runs on each, and the overview lists and ends the sessions of all of them. Lockdown, sign-outs, withdrawn rights and failed sign-ins hold on every node, and a node that loses the database ends its sessions instead of going on without checks. One server on SQLite stays the default. Read [docs/NODES.md](NODES.md) first.

## What's new in v14.56.0

**Optional PostgreSQL (access platform plan A5a).** With `DB_URL` WRM keeps its data in a PostgreSQL database (14 or newer) instead of the SQLite file, for example a managed one with point-in-time recovery. `wrm -migrate-to-postgres` moves an existing installation in one transaction and compares every table and the audit log; `wrm -export-db` goes back. WRM connects only over TLS with a checked certificate, and the Security page checks the connection and the rights of the database account. Protected backups work the same way. SQLite stays the default, and WRM still runs on one server at a time. Read [POSTGRESQL.md](POSTGRESQL.md) first.

## What's new in v14.55.0

**File storage (access platform plan A5c).** Session recordings, addons and addon drafts can live in an S3-compatible storage instead of on the disk of the WRM server (*Admin → File storage*, off by default). WRM encrypts every file with a key of its own before the upload, removes the local file only after the copy was read back and compared, and refuses and reports a file that was changed in the storage. Sessions never wait for the storage. Existing files move there and back with progress. Read the help article *File storage* and [docs/FILE-STORAGE.md](FILE-STORAGE.md) first.

## What's new in v14.54.0

**Fixes from two security audits of the whole code.** Withdrawn access (stop user, password reset, sign-out, an ended share or grant) ends every terminal, desktop, transfer, tunnel and AI session it opened. Just-in-time access rules protect the server itself, also through copies, other names, its BMC and jump hosts. Saved passwords follow a changed address or route only after a confirmation, and shared credentials reach only the hosts on their list. Read-only AI runs only commands and options known to be reading, in PowerShell too. New RDP connections check the server's certificate, and guacd is 1.6.0. The audit log notices removed entries at its end. Uploads over a file keep the file, interrupted copies keep the old one, and deleting a link leaves its target alone. Read [Upgrading](UPGRADING.md) for the changes in behaviour.

## What's new in v14.53.0

**After an incident (access platform plan A3c).** When the WRM server may be compromised, every secret it stored must be replaced. The **rotation list** (*Admin → Security → Lockdown*, or `wrm -rotation-list`) names each one, its owner, where it is valid, which connections use it and how to replace it, and never contains a value. The new help article *After an incident* and [Disaster recovery](DISASTER-RECOVERY.md) lead through containment, a clean server, the replacement of secrets and a warm standby. Fixed: `wrm -lockdown` and `wrm -reset-password` on the server no longer make the audit log look tampered with.

## What's new in v14.52.0

**The encryption key outside the server (access platform plan A3b).** With `WRM_KEYSTORE` the key for stored passwords and private keys is wrapped by HashiCorp Vault, Azure Key Vault or AWS KMS and unwrapped into memory only when WRM starts; move an installation with `wrm -keystore-wrap`. `wrm -rotate-encryption-key` replaces the key and encrypts every stored secret again, with or without a key store, and the audit log stays verifiable. Protected backups carry the wrapped key. Off until you configure it; the help article *Key store and encryption key* has the steps and policies.

## What's new in v14.51.0

**Device trust (access platform plan A4).** An OpenID Connect provider has a new option **Accept only these values**: the token must carry one of the listed authentication contexts, and a second factor alone is no longer enough. With Microsoft Entra, a Conditional Access policy on that context can require a compliant device, so only managed devices sign in to WRM. If you already use an authentication context for this, turn the option on. The security posture page shows `device_trust` (a hint on Home and Business, a warning on Enterprise), and the help article *Device trust* has the Entra steps and the alternative with a zero-trust proxy.

## What's new in v14.50.0

**Clipboard and file transfer switches for remote desktops.** Every RDP, VNC and Telnet connection has its own **Clipboard** switch, in the connection dialog and in the desktop toolbar; it works together with the administrator's setting, and both must be on. Installations that already have connections and never stored a choice get the desktop clipboard back with this upgrade (it was turned off for everyone in v14.24.0), except on the Business and Enterprise levels; new installations start with it off. RDP connections can also turn on **File transfer**, a drive for files and a PDF printer, when the administrator allows it; transfers are logged with size and SHA-256. The server enforces both switches in both directions, for owners, team members and share guests. See [Upgrading](UPGRADING.md).

## What's new in v14.49.0

**Protected backups (access platform plan A3a).** **Admin panel → Backups** copies the WRM database to an S3-compatible bucket every 15 minutes and once a day. Each copy is encrypted with [age](https://github.com/FiloSottile/age) for your public key, and the private key never touches WRM, so somebody who takes over the server cannot read old backups. S3 Object Lock in compliance mode keeps anyone from deleting them before their date. WRM regularly tries to delete a probe object, so you see whether its storage key is really write-only. `wrm -restore` and `wrm -restore-test` check the checksum, the database and the audit log before anything is replaced. Off until you set it up; the steps are in [Disaster recovery](DISASTER-RECOVERY.md). This version also fixes desktop recordings that could end up corrupt and sessions that stayed "active" after WRM was stopped.

## What's new in v14.48.0

**WRM as SSH certificate authority (access platform plan A2).** **Admin panel → SSH CA** creates an ed25519 CA key on the server (private key encrypted at rest, never returned by an API or logs), rotates it with overlap, retires old trusted keys, and hands out the `TrustedUserCAKeys` text and an OpenSSH KRL. A connection or jump host with login **WRM SSH certificate (WRM CA)** no longer stores a static secret: at dial time WRM generates a fresh ed25519 key pair in memory and signs a short-lived OpenSSH user certificate whose key ID names the acting WRM user and session (AI/MCP certificates use `wrm-ai:<username>:<session>`) and whose principals expand `ssh_ca_principals` (`{conn_user}`, `{wrm_user}`, `{team:<name>}`). Certificates always allow a PTY, allow port forwarding only when tunnels are allowed for that user, never allow agent/X11/user-rc forwarding, and can carry a `source-address` critical option. An install helper previews the exact commands, writes `/etc/ssh/wrm_user_ca.pub` and the sshd drop-in (or a marked `sshd_config` block), checks `sshd -t` before reloading and restores previous files on failure; **Test login with WRM CA** tries the new login first. Off by default (`ssh_ca_enabled=0`), so existing password, key, external certificate and opkssh logins keep working; Business and Enterprise posture adds `ssh_static_secrets` (SSH connections that still use a static login when the CA is enabled).

## What's new in v14.47.0

**Just-in-time access for people (access platform plan A1).** An administrator can require an approved, time-limited request before a person uses chosen connections: rules cover a connection, a folder subtree or a tag (such as `env:prod`), choose approvers (operators, administrators or teams), maximum and default minutes, whether a reason is required and whether the connection owner is covered too. **Off by default** (`jit_enabled=0`), so an upgrade changes nothing until it is turned on. Protected connections show a lock in the tree; requesting access asks for duration, reason and an optional ticket. Approvers see waiting requests in the approvals inbox (`/?access=<id>`), with the requester's recent requests; nobody can approve their own request, also not an administrator, and approval, revocation and rule changes use step-up when it is enabled. Active grants show a countdown in the account menu. A 30-second loop expires grants, warns 10 minutes before and closes only the terminals, desktops, file sessions, tunnels and AI sessions opened under that grant; revocation closes them at once. A break-glass administrator may bypass a protected connection only with a reason, audited as `access.break_glass` with a security alert and administrator notification. Lockdown refuses new requests and approvals. Business and Enterprise posture adds `jit_production` (production-tagged connections not covered by a rule).

## What's new in v14.46.0

**Access model: personal installs and server access modes.** The first-run wizard now asks whether WRM runs on **your computer** (personal) or as a **server**. Personal keeps the main interface on localhost and can open an optional HTTPS-only **share listener** that serves only share links (all other paths answer 404, even with an administrator cookie); the share dialog shows its address and offers to turn it on. Servers choose how they are reached: **from any address**, only from an **address allowlist** (connections from other addresses are closed before TLS/HTTP; localhost stays reachable), or only through an **access proxy** (`WRM_TRUSTED_PROXIES`). With Cloudflare Access, setting `cf_access_team_domain` and `cf_access_aud` verifies the `Cf-Access-Jwt-Assertion` JWT on every request, and optional `cf_access_email_login` signs in only through explicitly verified linked OIDC identities. Business and Enterprise require allowlist or proxy for server installs.

## What's new in v14.45.0

**Private service data directory.** System services now keep the database, encryption key, environment file and logs in a directory only they can access: `%ProgramData%\WRM` on Windows, `/var/lib/wrm` on Linux/BSD and `/Library/Application Support/WRM` on macOS (override with `-data-dir DIR`). Running `-install-service` again moves an existing installation safely: consistent SQLite copy, key to `keys/wrm.key`, `ENCRYPTION_KEY_FILE` copied too, new environment file and a `MOVED-TO-<dir>.txt` note in the old folder; it refuses while WRM is still running. Windows uses a protected DACL (SYSTEM and Administrators only), Unix `0700`/`0600` owned by the service account. Insecure data is audited, shown as a critical posture item and refused at startup on Business and Enterprise. Windows `ENCRYPTION_KEY_DPAPI=1` protects the generated key file with DPAPI. See [Upgrading](UPGRADING.md).

## What's new in v14.44.0

**HTTPS posture and enforcement.** **Admin → Security** now marks plain HTTP on a non-loopback listener as critical at every level, with a one-click **Use a self-signed certificate** fix that writes `HTTPS_SELF_SIGNED=1` and the current host to the service environment file and asks for a restart. The first-run screen offers the same when WRM is first opened over plain HTTP on a non-loopback address. With `require_https` on (forced at Business and Enterprise), plain HTTP from other computers gets a redirect page for browser pages and a JSON 403 for API, MCP, OAuth and WebSocket calls, while health checks and localhost stay available. Addon app dialogs warn when an app runs on its own port over plain HTTP and recommend HTTPS or App domain.

## What's new in v14.43.0

**Addon App ports below 1024 and a single port.** `addon_app_ports` and `WRM_ADDON_APP_PORTS` now accept a single port (for example `84`, the same as `84-84`) or a range (`84-85`) from 1 to 65535; the default and empty behavior are unchanged. A range containing WRM's own listener port is refused with that port named. If a port cannot be opened, the app instance shows which port and why (for example no permission below 1024 on Linux or already in use) while WRM keeps running; Linux services need `AmbientCapabilities=CAP_NET_BIND_SERVICE` for ports below 1024, each open instance uses one port, and browsers block some low ports (such as 87 and 95). Local addons still never dial target ports below 1024.

## What's new in v14.42.0

**WinRM only to a verified server.** PowerShell remoting for AI and MCP on Windows now recommends **HTTPS 5986**: verify the certificate against a trusted CA, or press **🔐 Fetch certificate** in the RDP connection and pin its SHA-256 key (trust on first use, audited). Plain HTTP and unverified HTTPS still work for existing connections, with a red warning for domain accounts, and **WinRM only over verified HTTPS** (`winrm_require_tls`, forced at Business and Enterprise) refuses them so an NTLM answer never goes to an impostor. The security posture page counts the connections that still use an unverified transport.

## What's new in v14.41.0
Hardening from the security plan: **`WRM_TRUSTED_PROXIES`** limits reverse-proxy headers to your proxy's address, a **self-update without a trusted release key is refused** (unless an administrator allows unsigned updates, never on Business/Enterprise), **Zabbix monitoring** connects only through the egress guard and asks for the API token again when its host changes, and **shared terminals** no longer run auto-run snippets.

## What's new in v14.40.1

**Review fixes.** On phones 🔒 Lock and ＋ New window stay on screen again (search, Activity and AI activity move into ⋯). Users who never picked an interface mode start in Advanced, so nothing is hidden after an upgrade. Activity has its own 🧾 icon, the Bitwarden runtime progress card renders instead of an error, and **Settings → Addons** no longer stays empty when an addon is installed.

## What's new in v14.40.0

**Bitwarden runtime: explicit consent, clear progress and sign-in feedback.** Opening **Keys & credentials → Bitwarden** no longer starts an installation by itself: an administrator clicks **Prepare runtime** after a short consent card explains the one-time download. While preparing, the panel stays open and shows each step (download, checksum, extract, install CLI, verify CLI), the start and elapsed time, download progress in MB and an always-visible log until the runtime is ready or an error with **Try again** appears. Sign-in now shows real errors inline (for example two-step login required, wrong master password, invalid API key or unreachable server), keeps the **Two-step code (authenticator app)** field visible in the main form with instructions, collapses the optional personal API key, submits on Enter and times out cleanly instead of staying silent.

## What's new in v14.39.0

**Seamless Bitwarden runtime.** Native builds no longer ask you to install the Bitwarden CLI: when an administrator opens **Keys & credentials → Bitwarden**, WRM automatically downloads the pinned official Node.js runtime and `@bitwarden/cli`, verifies the archive checksum, installs with scripts disabled, and shows the normal vault login — no terminal, SSH or manual installation. Docker images already include the CLI; `WRM_BITWARDEN_CLI` and a system `bw` still take precedence. The SSH key stays only in Bitwarden and is fetched on demand for connections.

## What's new in v14.38.0

**Addon health, trust and permissions.** **Settings → Addons** shows administrators an **Addon health and trust** summary: counts by state (OK, warning, error, disabled, awaiting approval), addons needing attention with a short reason (last background-check error, paused checks, update asking for more permissions), and per addon a source badge (Local program offer, Community library or Uploaded archive), health pill, plain-language capability tooltips, a collapsible **Permissions** list in words and background-check health (passing jobs, last run, last error). Read-only over existing endpoints; install, enable and approval rules stay unchanged.

## What's new in v14.37.0

**Git deployment confidence.** The Git workspace Simple mode opens with a **Deployment confidence** card: summary chips for environments by state (up to date, update available, needs review or drift, missing, error, unknown, locked), the last check time and a **What runs where** matrix with service, environment, status, deployed version(s), target version/commit, lock owner and drift; **Show** scrolls to the environment card. Each deploy review now starts with a live **Risk summary** (files added, changed and removed on the selected destinations, exclusions, warnings, typed confirmation and enabled options). All existing compare, confirmation, lock, backup and rollback rules stay in force; no new endpoint or permission.

## What's new in v14.36.0

**Simple and Advanced interface mode.** Simple (default) keeps daily work — terminals, files, deploys, logs, monitoring, Home and Activity — and hides advanced Settings and Admin tabs, raw audit filters and the Git workspace mode switcher; Advanced shows everything again. Switch in **Settings → General → Interface mode**, the account menu or the command palette; nothing is removed, only progressively disclosed. The choice follows your user on the server (`prefs`, cached in this browser), and administrators can lock Simple with `ui_mode_lock` in **Admin → Policies → Appearance** (a user-experience control, not a security boundary).

## What's new in v14.35.0

**Apps installed on the WRM computer add themselves.** A program that an administrator installs on the WRM computer can offer its own addon (Windows: `HKLM\SOFTWARE\WRM PRO\AddonOffers\<id>`; Linux: `/etc/wrm/addon-offers.d/<id>.json`). Administrators see it on top of **Settings → Addons** and in a banner: **Add to WRM** shows the permission sheet, installs and enables the addon and creates the shared instance *This computer* — no OpenSSH, no SSH connection, no manual instance. WRM refuses offers whose folder, files, program or parent folders others than administrators can change, that lie outside Program Files (`/opt`, `/usr`), whose version does not match, or that have a link or junction on the way. The new target *This computer (WRM, 127.0.0.1)* sends nothing until it has checked that the port is held only by the offered program, run by the OS user recorded at the first connection. Same-permission updates install by themselves on the Home level, uninstalling leaves the addon offline with a *Remove addon* button, and WRM records its address for local installers (`Url` in the registry, `/etc/wrm/url`); `…/#addons` opens the page. See [Addons](../remote-manager/help/en/addons.md).

## What's new in v14.34.0

**AI profiles instead of hand-typed permissions.** Administrators give each user one AI profile — **AI observer** (reads only), **AI rookie** (changes with approval, never deletes), **AI operator** (everything but full access, automatic mode allowed) or **AI god** (every permission including full access, every change still asks) — or keep **By the AI policies**, the default that changes nothing on upgrade. Ordinary approvals can be answered right in the AI app (Claude …) per profile; destructive ones stay in WRM but open with one click from a link the AI shows. Allowed modes, scopes and provider kinds are ticked from a list, mode rules are added row by row, and a bounded `find / -maxdepth 1 -type f -name … -delete` cleanup now asks for an approval instead of being refused. See [AI profiles and approvals](../remote-manager/help/en/ai-profiles.md).

## What's new in v14.33.0

**Home dashboard and setup checklist.** A new **Home** panel (first tab in the right panel and in the command palette) gives the daily overview: saved servers and up/down counts, pending approvals, running work (AI sessions, connected AI apps and a Git check), security posture for administrators, pinned connections that open like the sidebar and quick actions (new connection, quick connect, monitoring, logs, Git workspace and Activity Center). Administrators also get a six-step setup checklist with a one-sentence risk and a direct link to the right screen or help article; manual ticks and the hide/show choice stay per user in this browser only, with no secrets.

## What's new in v14.32.0

**Activity Center.** A new **Activity** panel and top-bar button collect background work in one view: **Running now** (active AI sessions, connected AI apps, a running Git check, a file transfer), **Needs attention** (waiting approvals, failed AI sessions, Git checks that finished with errors) and **History** (recent AI sessions, Git checks and transfers with a kind filter). **Open** jumps to the normal session, transcript, approval inbox, Git workspace or AI live view; the Activity Center never starts, cancels or retries work on its own, and Git check/transfer history stays per user in this browser.

## What's new in v14.31.0

**Pinned and recent connections.** Click the star on a connection (or right-click → **Pin to top**) to keep it in a **Pinned** section at the top of the sidebar, and the **Recent** section lists the connections you opened last, including those opened from the command palette. Both follow the active search, tag and down-only filters and are remembered per user in this browser only.

## What's new in v14.30.0

**Window switcher and panel launcher in the command palette.** `Ctrl/Cmd+K` now also lists every open window — terminal, files, remote desktop, web and addon windows — with its mode, connection state (connected, connecting, reconnecting, disconnected, error) and focus marker; Enter brings it to the front. The palette lists the layout panels with their place too and choosing one activates it or shows it when it was hidden. Recent items remember windows and panels just like actions and connections.

## What's new in v14.29.0

**Plan mode for the AI assistant.** Tick **Plan first** in the assistant setup (on by default) and the assistant first proposes a structured plan — summary and numbered steps with target, expected effect and a risk class — without calling any tool. The plan appears as a card in the chat: **Approve plan**, **Deny** or **Edit plan** the summary and steps. After approval the assistant executes the plan step by step through the normal tools; every change still follows the session mode and asks for approval, and destructive rules and step-up stay in force. Plan approval never auto-approves a tool call. Plan mode works in the assistant panel, with `POST /api/ai/sessions/{id}/plan` and `plan_required` / `plan_resolved` events.

## What's new in v14.28.0

**Installation diagnostics in the Admin panel and readiness checks.** **Admin panel → Diagnostics** runs the same read-only checks as `wrm doctor` inside the running server — data directory, database `quick_check`, encryption key, web server, HTTPS and guacd — with status, details and a concrete **Fix** for every warning or failure, plus uptime, database size, data directory, Go version and goroutines. **Copy JSON** copies the report without secrets. `/healthz` also reports readiness (`ready` plus `checks` for database, encryption key and data directory) and answers 503 when the key or data directory is missing.

## What's new in v14.27.0

**Connection diagnostics that explain failures.** **Test connection** and the new **Diagnose connection** action (right-click a connection) show the route (direct, jump host, proxy or tunnel), where the login comes from (inline password/key, key file, key store or vault credential, with rotation and last use) and a timeline: Route → DNS → TCP → SSH handshake → Host key → Authentication → Session (shell/PTY or SFTP). Each stage shows OK, Failed, Warning or Skipped with latency, a safe error and a concrete fix; a pending host key offers **Trust this key**. Secrets are never shown.

## What's new in v14.26.0

**An AI activity rail and approval inbox.** A new layout panel keeps AI work in view: **Now** shows your running sessions and connected AI apps with mode, provider/model, elapsed time, tokens and cost, plus Stop and End; **Needs you** shows every waiting approval across all sessions as a risk card with the exact command or diff, the model's reason, why WRM asks and Approve once / Deny / Edit where allowed; **History** lists recent sessions with their last tool calls, decisions and results. The new top-bar activity button shows how many approvals wait and opens the inbox for all sessions, including bulk Deny and kept-for-later requests. Risk classes (read, change, destructive, opaque) are display-only; the permission engine still decides.

## What's new in v14.25.0

**Faster navigation and easier diagnostics.** `Ctrl/Cmd+K` or the search icon in the top bar opens a command palette for connections, common actions, help articles and recent items, with keyboard navigation and the usual permissions. `wrm doctor` (or `wrm -doctor`, `-doctor-json`) checks the database, encryption key, data directory, web server, HTTPS and guacd read-only and gives a concrete fix for each problem without printing secrets.

## What's new in v14.24.0

**Connection sandbox, Phase 0/A.** Terminal output is treated as untrusted: OSC 52 clipboard writes are blocked by default, terminal links are http/https only and ask before opening, inline images are ignored, and replay terminals use the same rules. Remote desktop clipboard needs both the administrator policy and the connection's opt-in; audio defaults off and file streams are off unless `desktop_file_transfer` is enabled. Managed guacd drops capabilities, disables privilege escalation and limits processes. Remote port forwarding now defaults to `off`, and Business/Enterprise enforce the safe terminal and desktop values.

## What's new in v14.23.1

**Clearer documentation.** The roadmap now reflects delivered addon and Medium work, the malformed v14.15.8 changelog heading is repaired, and the README limitations correctly describe OIDC, LDAP / Active Directory and SCIM support alongside the remaining SAML, Kerberos and passkey gaps.

## What's new in v14.23.0

**Harder addons.** Addon MCP tools now enforce the same viewer and step-up rules as the browser proxy. Addon notifications are limited to the instance owner, operators and administrators, capped per user and instance, audited, and cannot push real alerts out of an administrator's queue; Teams cards escape Markdown. Addon updates that change app paths, `readPaths`, `stepUpPaths`, MCP tool paths/params/descriptions, server field globs/push or job definitions need fresh approval. App cookies are isolated per instance (all prefixed `a<instance>_`), app sessions follow expiry, idle timeout and screen lock, encoded path traversal is refused, legacy v1 panels no longer receive the connection inventory, and production refuses loopback plain-HTTP community indexes.

## What's new in v14.22.0

**Harder sessions, host keys and integrations.** Screen lock now blocks password changes, session revocation, step-up, OIDC start and connection authorization (terminals, desktops, files, shares, API) with HTTP 423, while `/api/auth/me` stays available. Pending SSH/TLS host keys are bound to the requesting user and only administrators can replace an already trusted key. Changing a notification endpoint or an AI provider base URL/kind requires re-entering its stored secret; notification/provider changes and admin e-mail changes need step-up when `require_step_up` is on.

## What's new in v14.21.1

**Automatic releases publish again.** The release job passed both `wrm-pro-*` and `*.AppImage` to `gh release upload`; every AppImage matched both globs and GitHub rejected the duplicate, leaving v14.20.0 and v14.21.0 as drafts. It now uploads the single `wrm-pro-*` set once, then signs and publishes the release.

## What's new in v14.21.0

**A stronger destructive guard and safer defaults.** The always-blocked guard now covers recursive deletes of protected data trees, wildcards, variables and substitutions, `find -delete/-exec`, `xargs`-fed deletion, `busybox`/`toybox`, `docker exec`, remote `ssh` commands, disk wipers and disk encryption, cloud and volume destroy commands, log and backup destruction, and PowerShell/cmd loops, encoded scripts and recovery deletion. Full access no longer overrides the core destructive class. Repeated blocked destructive attempts across servers raise an administrator alert and turn on the AI kill switch. New installations start with read-only MCP modes and scopes, no unlimited automatic grant, denied sensitive reads, owners-only network tools, and loopback-only WRM, TURN and addon listeners; the Business and Enterprise levels enforce those AI settings. BMC and network tools go through the egress policy; the setup code is still required behind a wildcard listener; `WRM_ALLOW_ANY_ORIGIN` no longer weakens WebSocket origin checks; local folder binary switching requires a signed checksum; and the Windows service installs into `Program Files\WRM`.

## What's new in v14.20.0

**Safer AI approvals and MCP connections.** AI apps cannot approve destructive commands or addon changes themselves: those approvals happen only in WRM, and MCP elicitation is off by default. Every approval is bound to the exact call, including addon parameters and request bodies. Kept-for-later approvals survive only a normal app close or idle session, and are discarded by revocation, editing, kill switch or policy changes. MCP storage writes and deletes obey the automatic-mode allow list and action budget; the budget is counted on the server and shared across parallel calls and sessions. New AI connections start read-only (`read_logs,run_readonly`), automatic limits cannot be supplied by the client, and chains can use only the connections granted to the AI connection. Creating a token, approving OAuth consent and turning on full access need step-up; changing or resetting a password revokes the account's AI connections.

## What's new in v14.19.2

**A safer release chain.** Release checksums are now signed in a separate job by a small tool built from the repository source, never by executing a downloaded release binary while the signing key is present. Pull-request builds run with read-only tokens, container base images are pinned by digest, release images are pushed with an SBOM, provenance attestation and a recorded digest, and the GitLab mirror token is only available to trusted refs. Test files are scanned for secrets again, with only the invented fixture values allowlisted.

## What's new in v14.19.1

**A stricter AI command check.** Commands WRM cannot read with certainty, such as `$'…'` quoting that hides a path in escapes or brace expansion like `shado{w,}`, are never treated as read-only and always ask, even in automatic mode with every command allowed; so does `cat < /etc/shadow`. The administrator's blocked commands also match after `sudo -n`, `sh -c`, quotes and extra spaces. Only commands, PowerShell scripts and file contents can be edited in an approval. AI file writes refuse a symbolic link swapped in after the check, Windows file reads refuse disguised paths and skip secret files in searches, and Git deploys refuse repositories or rollback records with paths that would leave the application folder.

## What's new in v14.19.0

**Monitoring without an agent, and log patterns.** Tick servers and click *Start monitoring*: WRM reads them over SSH with read-only commands, and each card says why a server needs attention. Set your own limits, checks (services, containers, URLs, ports, processes, certificates) and log alerts, see history from 1 hour to 90 days and every event in one list. Logs → *Patterns* turns thousands of lines into a short list of messages with counts and trends; one click makes an alert from a pattern or asks the AI about it.

## What's new in v14.18.0

**Addon notifications and AI tools.** Addons can now send their messages and the state changes of their background checks to WRM's notification channels (e-mail, webhook, chat), routed per instance by an administrator. An addon with an internal app can also offer tools to AI apps connected over MCP: reads run directly, and every tool that changes something asks you first.

## What's new in v14.17.0

**Server lists and background checks for addons.** An addon can now list your connections with chosen tags, together with its own fields per connection (connection menu *Addon fields*) and named secrets that only its app on the server receives. An addon with an internal app can also let WRM check that app in the background, keep 24 hours of history and state changes, and show all its instances on one panel.

## What's new in v14.16.0

**Internal web apps as addons.** An addon can now show a web UI that runs on one of your servers and listens only on `127.0.0.1` there, and you use it only through WRM: WRM sign-in and 2FA, WRM users, roles and audit. An administrator picks the server per instance; WRM reaches the app over that SSH connection and shows it in a normal WRM window on its own origin, with live views over WebSocket. The app learns who you are and your role (viewer, operator, admin), changes can require a fresh confirmation, and a private addon never reaches the community registry.

## What's new in v14.15.9

**Double-click opens a connection again.** A click in the connection tree redrew the whole tree, so in some browsers the second click of a double-click landed on a new element and nothing opened. The tree now opens a connection on the second click itself and redraws only when the selection changes.

## What's new in v14.15.8

**Fewer rough edges under load and in shared rooms.** Error messages no longer show internal database details: a duplicate name answers *already exists*, a busy database asks you to try again. Several lists no longer hold two database connections at once, so many users at the same time cannot stall WRM. A shared room can no longer take more people than its limit or split newcomers into a room nobody else sees, and moving the mouse over a remote desktop no longer triggers the browser's paste prompt.

## What's new in v14.15.7

**A sturdier server.** An unexpected error in a background job (monitoring, chains, notifications, mail, SIEM export) or in one session no longer stops WRM and every other user's terminals and desktops; the job restarts and the error is logged. A remote desktop whose browser vanished (laptop asleep, network gone) is closed after a few minutes instead of holding the server connection for a quarter of an hour, ending many sessions at once (lockdown, revocation) no longer waits for each one in turn, and stopping WRM closes sessions and their recordings cleanly.

## What's new in v14.15.6

**WRM speaks Croatian everywhere, and hides what your policy does not allow.** The server-to-server transfer, file conflict and close dialogs, the connection form's protocol and sign-in choices, the guest share password page, file manager messages and many tooltips were still English in Croatian; they are translated now. With remote desktop or network tools switched off for you, WRM no longer offers RDP/VNC or *Tools from here* only to fail later, and the Tools button stays when serial or proxies are still allowed. Deleting a locked session, clearing an addon secret and removing the screen-lock PIN now ask first.

## What's new in v14.15.5

**Interface size no longer breaks the mouse.** With *Settings → Appearance → Interface size* other than 100 % (or a scaled Workboard tile), selecting text in an SSH terminal picked the wrong lines, often empty ones near the bottom; windows, panels and the sidebar moved faster than the pointer; dialogs and their ▁ ⤢ buttons ran off the screen; and the page could shift up and down while working in a remote desktop. All of this now follows the pointer at every size. Remote desktops also release held keys when you switch away, keep Esc and Alt+N for the remote side, and WRM warns before closing a tab with an open desktop.

## What's new in v14.15.4

**No false "sign in to WRM again".** When another entry called `wrm` (an old Claude Code server or a claude.ai connector to a LAN address) showed *needs authentication*, AI apps told you to sign in to WRM although WRM worked. WRM and the Claude plugin 1.2.7 now have the AI check with WRM's own tools first and ask for a sign-in only when WRM itself refuses the access.

## What's new in v14.15.3

**AI apps keep their WRM connection through pauses and restarts.** WRM used to forget an AI app's MCP session after an hour without requests and on every restart, so an AI working in hourly cycles got *session not found* and asked you to sign in again. Idle sessions now last 24 hours, and WRM continues a forgotten session as long as the approved access is still valid.

## What's new in v14.15.2

**Long PowerShell scripts on Windows servers.** `run_powershell` now accepts scripts up to 8000 characters, as its description says, instead of stopping at about 2400. WRM sends the script to the server over the WinRM input stream, so the PowerShell command line stays short.

## What's new in v14.15.1

**AI apps stay connected, and one AI connection can include up to 1000 servers.** When WRM did not answer while an AI app started the WRM plugin, the plugin offered only its sign-in tool and the app asked you to *Reconnect* although the sign-in was valid for days. It now keeps offering the WRM tools and connects on the next call. The fixed limit of 50 servers per AI connection is now a policy, *Servers per AI connection* (`ai_mcp_max_connections`, default 1000).

## What's new in v14.15.0

**The AI assistant and MCP on Windows servers.** Switch on *PowerShell remoting for AI (WinRM)* on an RDP connection you already have, and the AI button on its window (and your AI connections) can read the Event Log, services, disks, processes, the network and log folders such as `C:\IR`, run a **security and patch review** with a search for missing updates, and run PowerShell. WRM logs in with the RDP connection's user over WinRM (HTTP 5985 with NTLM-encrypted messages, or HTTPS 5986). Reading runs directly; every change shows you the exact script and waits for your approval, exactly as on SSH. See [AI and MCP on Windows servers](../remote-manager/help/en/ai-windows.md).

## What's new in v14.14.1

**A wiki with a screenshot of every feature, in English and Croatian.** The [wiki](https://github.com/vedranius/web-browser-RDM-public/wiki) has a page for every help article with a picture of the feature it explains, a home page per language, a keyword index, what's new, the comparison with other tools and the quick start. It is rebuilt automatically, screenshots included, whenever the help or the interface changes, so it always matches the current version. *Open it* in Help now always opens the requested administration tab.

## What's new in v14.14.0

**Help is built in, in English and Croatian, and it can show you or do it for you.** **?** in the top bar (or **F1**; on phones in the account menu) opens Help on the side: 34 articles, one per feature, searchable with or without č, ć, š, ž, đ, and the article about the dialog you have open comes first. **⌖ Pick** lets you click any button, dialog or window (or drag a frame around an area) to see the articles about it and ask the **help AI** what it does. The help AI answers from the articles and never runs anything: when you ask it to do something it offers buttons such as *Open New connection (filled in)* or *Open app-01 with the AI assistant*, each saying exactly what it does. Error messages get a **?** that opens Help with the error. **🧭 Set up AI** is one page with a light per step (AI on, an AI service, help AI, AI apps). Adding an AI service now **connects to it and adds every model it offers** (every installed model for Ollama), and **⟳ Models** refreshes the list later. AI apps connected over MCP get the **wrm_help** tool to read the same help. The articles are also on GitHub: [docs/HELP.md](HELP.md).

## What's new in v14.13.0

**One import with a preview for every tool you come from.** *Settings → Data → Import from another tool* takes a file from **mRemoteNG** (XML or CSV, also old fully encrypted files), **Remote Desktop Manager** (CSV), **RDCMan** (`.rdg`), a Windows **`.rdp`** file, **MobaXterm**, **WinSCP** (with stored passwords), **Remmina**, an **OpenSSH config** or **PuTTY**. WRM recognises the format and shows every connection it would create, with folder and jump host, and what it would skip, before anything is saved. The same server in two folders comes over into both, and importing the same file again creates nothing new. See [Import from other tools](../README.md#import-from-other-tools).

## What's new in v14.12.0

**Pick the branch or tag for a Git upgrade from a list, and talk to serial and USB devices from the browser.** *Upgrade…* in the Git workspace now lists the branches and tags (newest first) of the service's project, with *Enter a custom ref…* for anything else. *Tools → Serial / USB devices…* opens a terminal to an Arduino, ESP32, STM32, Raspberry Pi Pico or USB-serial adapter plugged into your own computer, recognises the board by its USB ID, suggests port settings, keeps profiles per device and copies prompts for the AI assistant. It uses Web Serial (Chromium browsers, HTTPS or localhost); serial data stays in the browser.

## What's new in v14.11.9

**Remote desktops no longer hang on "Connecting…", and the pointer lands where the mouse is.** When the WebSocket to WRM failed, timed out or closed before the first picture, the window used to keep showing *Connecting…*; now it shows what went wrong with **↻ Reconnect**. A guacd that accepts the connection but never answers (Docker Desktop paused) is reported after 8 seconds, and a session whose target never shows a picture ends after 45 seconds with the address guacd tried. guacd's errors now name the target address, and RDP errors such as *Server refused connection* come with a hint about the address, firewall and Security mode. With a UI size other than 100 % (*Settings → Appearance → Size*) the remote pointer used to land centimetres away from the mouse; it is now exact and the picture stays sharp. **Copy and paste works both ways like in an RDP client**: copy on your computer and press Ctrl+V in the remote desktop, or copy there and paste locally. See [Troubleshooting](../README.md#troubleshooting).

## What's new in v14.11.8

**One look for the whole team, and better tools for making it.** An administrator can **📢 share a saved theme with everyone** from *Settings → Appearance*; it appears for all users under *From your organisation* and can be the default. **Lock colours to the default theme** (`appearance_lock`, Admin → Policies → Appearance) gives everyone the same colours, while accessibility options, fonts and size stay with each user. The editor can now **💾 save changes into one of your themes** instead of only saving a copy, and a **contrast check** next to the preview shows the WCAG ratio of text, accent and terminal colours while you edit. See [Appearance, themes and accessibility](../README.md#appearance-themes-and-accessibility).

## What's new in v14.11.7

**🔒 Lock now is back in the top bar.** Since v14.11.0 it was only in the account menu (click your name); now it is a one-click lock icon next to *New Window* again, on every screen width, and it stays in the account menu too. See [Screen lock](../README.md#screen-lock).

## What's new in v14.11.6

**A clipboard and snippets made for daily terminal work.** Clipboard entries show where they were copied from and when, can be **📌 pinned** (stay on top, not pushed out of the 20-entry list), filtered, removed one by one and **⚡ saved as a snippet** on the server. **Paste** types into the focused or last used terminal; several lines use bracketed paste or ask first, and dangerous commands always ask. Snippets get a **★ Recently used** group. See [Clipboard panel](../README.md#clipboard-panel) and [Snippets & run on connect](../README.md#snippets--run-on-connect).

## What's new in v14.11.5

**Separate permissions for adding and for switching tunnels** ([#192](https://github.com/vedranius/web-browser-RDM-public/issues/192)). A share now has two tunnel switches instead of one: *Operators may enable and disable (start and stop) tunnels* (the existing switch, unchanged) and the new *Operators may add, edit and remove tunnels*. Give some people only the on/off switch and others both. With the new switch a member right-clicks a shared SSH connection, **🛠 Edit tunnels…**, and adds, changes or removes its tunnels; they stay in the owner's account and must pass the tunnel policies of both the owner and the member.

## What's new in v14.11.4

**AI apps wait for your approval, and you see it on the desktop.** Claude Code, Codex and other AI apps stop waiting for a tool call after their own timeout (Codex after 60 seconds), and then used to carry on without the step. Now WRM tells the AI that the request still waits in WRM and gives it a new tool, `wait_for_approval`, which it calls again and again until you approve or deny; only then does it go on. The WRM PRO plugin (and every AI app set up with *All AI apps at once*) also shows each approval request as a **notification of the operating system** (a Windows notification, macOS Notification Center, `notify-send` on Linux), also when no WRM tab is open or in front; a click opens WRM. Update the plugin to 1.2.4. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v14.11.3

**AI apps stop asking for a new approval too early.** The WRM PRO Claude plugin (and the Claude Desktop extension, which share one bridge) asked you to approve the AI connection again whenever WRM did not answer for a moment, for example while WRM restarted, updated or hung, or while your computer was off the network, although the access you chose (say 7 days) was still valid. Now only a token that WRM refuses (expired or revoked) leads to a new sign-in: otherwise the AI app is told that WRM is unreachable, the bridge reconnects by itself with the saved access, and `wrm_connect` does not start a new sign-in while that access is valid. Update the plugin to 1.2.3 (or download the Claude Desktop extension again) to get it. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v14.11.2

**Workboard and panels in one place.** The **▤ Workboard** menu now lists every panel (*Connections*, *Sessions*, *AI sessions*, *Snippets*, *Clipboard*, the AI view and docked addons) with where it is, so you show, hide, lock and reset the layout from the same menu where you add addons and arrange the canvas. The separate ▦ *Panels* button is gone from the top bar, which leaves room for the other buttons; **＋ Add to the Workboard** lists the panels next to the addons, so a hidden panel comes back with *Show*. A locked layout shows 🔒 on the Workboard button. See [Workboard: the shared canvas and addons](../README.md#workboard-the-shared-canvas-and-addons).

## What's new in v14.11.1

**Your own order in the connection tree.** Drag a connection above or below another one to put it there; drop it on a connection in another folder to move it into that folder at that place. The order is yours alone: other users keep theirs. Right-click a connection for **Move connection up / down** and **Sort connections here A–Z**, or a folder for **Sort connections in this folder A–Z**. See [Sorting folders and connections](../README.md#connections--folders).

## What's new in v14.11.0

**An interface for every screen.** The top bar keeps its labels: less used buttons move into the labelled **⋯** menu first, so a 1920 px screen shows every button with its name again and a laptop keeps the ones you use most. Your avatar opens an **account menu** with *Settings*, *Appearance*, *Shares*, *Lock now* and *Sign out*. On tablets and narrow laptops (761–1024 px, also a zoomed-in browser) the right panel with *Sessions*, *Clipboard* and *Snippets* slides in from the 🗂 button, so the work area keeps its width. Big dialogs can be **minimised** to a chip at the bottom of the screen (▁), and **notifications are grouped**: repeats get a ×N counter and older ones fold into one *more notifications* toast. See [Screen sizes, zoom and touch](../README.md#mobile-responsive-ui--installable-app).

## What's new in v14.7.2

**Shares a team can manage together** ([#192](https://github.com/vedranius/web-browser-RDM-public/issues/192)). Two new switches in the share dialog, both off by default: *Operators may add and edit connections and folders* and *Operators may start and stop tunnels*. Signed-in members with the operator role or higher then get **Edit connection…** on a shared connection, **New connection here… / New folder… / Rename folder…** on a shared folder and **Tunnels…** on the share. Everything stays in the owner's account, members never see or pick the owner's saved secrets, and changing a connection's host or protocol removes its saved password. See [Sharing: members, roles & links](../README.md#sharing-members-roles--links).

## What's new in v14.7.1

**Security fixes and the tunnel/HSTS bug.** On a fresh install the administrator account can only be created from the network with a one-time **setup code** that WRM prints to its console/log and writes to `first-admin-setup-code.txt` next to its database (not needed on the WRM host itself), so nobody else on the network can claim a new server first. A tunnel on 0.0.0.0 can be opened through an IP address of the WRM host, and *Admin → Policies* has an HSTS switch, so a self-signed web interface behind a tunnel opens in the browser ([#190](https://github.com/vedranius/web-browser-RDM-public/issues/190)). The security overview warns about tunnels open to the network, the origin check compares the port, and one AI client closing a shared AI session no longer stops the others.

## What's new in v14.7.0

**Addons can show your chains.** A new addon capability, `chains.read`, lets an addon window read the [chains](../README.md#chains-live-service-chain-monitoring) of whoever opens it: the checked values, the active scenario and the timeline of changes, and ask for a check now. WRM keeps checking in the background as before, so an addon can show the state of a whole system the way your team needs it (a table per environment, a report, a sync to a wiki) without SSH, commands or secrets of its own. The permission sheet names the new right, and `wrm -addon-dev` can feed sample chains from a JSON file. See [Addons](../README.md#addons).

## What's new in v14.6.3

**Fixes for proxies, the screen lock and log discovery.** A dynamic SSH tunnel (`-D`) of your connection now appears in every proxy list (connection, folder, *Proxies*) and becomes a proxy when picked, also with an automatic port ([#188](https://github.com/vedranius/web-browser-RDM-public/issues/188)). The lock screen keeps the keyboard on its password field even when a terminal reconnects behind it ([#137](https://github.com/vedranius/web-browser-RDM-public/issues/137)). Log discovery skips Python virtual environments (also renamed copies such as `venv.bak.2026-07-16`) and folders that do not answer instead of stopping, and an open log viewer or search finds the logs again by itself when the discovery expired instead of failing with *Find logs first*.

## What's new in v14.6.2

**Forgot password and account activation by e-mail.** The sign-in page offers *Forgot password?*: WRM mails a one-time link (valid one hour) to the account's confirmed address, and an account with 2FA also needs a code. Administrators can create a user with an e-mail address and *Send an invitation*, so the user chooses the password through a link instead of being given one. With open registration, a new account starts once its e-mail address is confirmed. At the Enterprise level administrators cannot use *Forgot password*. See [Forgot password, invitations and registration](../README.md#forgot-password-invitations-and-registration).

## What's new in v14.6.1

**WRM sends mail.** *Admin → E-mail* sets up one account with presets for Gmail, Outlook.com and Microsoft 365 (or any SMTP server) and a test button. Users confirm their e-mail address with a link and get a mail when their password is changed or reset, or two-factor authentication is turned on or off. See [E-mail](../README.md#e-mail).

## What's new in v14.6.0

**A password reset on the server is no longer a quiet way in.** `wrm -reset-password` now tells every administrator, and how strict it is follows the security level: *Alert* (Home) resets at once, *Only while WRM is stopped* (Business) refuses while WRM runs, and *Confirmation* (Enterprise) files a request that another administrator approves in Admin → Security, that the user confirms with their own 2FA code, or that can be completed after one hour if nobody rejected it. An AI working through WRM can never run it. See [Password reset on the server](../README.md#password-reset-on-the-server).

## What's new in v14.5.1

**Resizable windows and storage columns.** The big windows opened from the menus can be shown over the whole screen (⤢ above their top-right corner) or resized by their bottom-right corner, and keep their size. The storage browser sorts by clicking the column headers, widens columns by dragging their borders (double-click fits the longest name), and its side panels can be resized. See [Storages](../README.md#storages-s3).

## What's new in v14.5.0

**Chains recognise your servers.** The builder lists servers by folder with search and adds several at once, without quick connections and without adding a server twice. Right after adding them, WRM looks at the servers read-only and turns their services, containers, named ports (PostgreSQL (5432), HTTPS (443) …) and network mounts into one-click check suggestions. Mounts between servers suggest the links. A URL, `host:port` or host name becomes an outside endpoint with the fitting checks, and **Test now** tries one check without saving. See [Chains](../README.md#chains-live-service-chain-monitoring).

**No more freezing while an AI works through MCP.** The MCP live view used one connection per session, and over plain HTTP a browser has only six per server for all its tabs, so WRM stopped responding once an AI app had opened six sessions. All AI and MCP views of a tab now share one stream.

## What's new in v14.4.0

**See every S3 request, and what it costs.** The storage window has a live **📡 S3 activity** panel beside the file browser, shown by default and hidden with one button. It lists every request WRM sends to the bucket as it happens (operation, key, answer, time, and whether you, the background check, a chain or an AI connection caused it) and counts each operation for today and in total. The storage form has a **Provider** picker (Hetzner, DigitalOcean Spaces, Amazon S3, Backblaze B2, Cloudflare R2, MinIO, other). It says whether that provider bills the requests WRM uses, and how much, quoting the provider's price page. The activity panel prices the counted requests the same way.

**The AI works inside the Chains builder.** The 🤖 AI button on a chain or draft takes one instruction ("add a TLS check for example.com", "why is the backup path red?"). The AI reads the chain and its last results and writes a draft. A draft that changes an existing chain says so, and the chain changes only when you press **Apply changes**; it keeps its id and history. **Test once** runs a draft's checks a single time and shows the results on the diagram, without saving anything. WRM's AI panel gets `chain_get` and `chain_test`, and `chain_draft` can now change a chain. The same four tools are available to MCP clients (Claude Desktop, Claude Code and others) behind the new opt-in **`chains`** scope.

## What's new in v14.3.2

**A storage can be edited and removed again.** Each storage in the list has a ✎ (edit) and a 🗑 (remove) button, and the open storage has *Edit* in the toolbar; the form also has *Remove storage*. Renaming or changing permissions no longer contacts the bucket, so it also works while the endpoint is down. The background bucket check runs every 15 minutes instead of 5 (`storage_check_minutes`, `0` turns it off), a chain's storage check asks the bucket at most every 5 minutes instead of on every 30-second poll (`chain_storage_check_s`), and [docs/STORAGES.md](STORAGES.md) lists every S3 request WRM sends.

## What's new in v14.3.1

**Log reads and WRM responsiveness with Claude/MCP.** A log glob such as `follower.log*` is no longer mistaken for a PuTTY private key; explicit `.ppk` files are still refused. The database pool now has headroom for parallel MCP calls and several browser tabs, and connection/folder lists load their labels in one query instead of one per row, so WRM no longer becomes unreachable until a restart.

## What's new in v14.3.0

**Storage folders are shown completely.** The browser follows every S3 continuation token instead of stopping at the first page: it reports the running count while loading, then the total object and folder count and size with a clear "all objects in this folder are shown" line (and *Load more* above a 100-page safety limit). Search filters the whole folder, sort goes by name/size/date, and select-all, bulk delete and copy-path are available. **Test connection** now checks the values in the add form before saving.

**The S3 share links are gone for security.** The Share button, its API and the public `/s3/` page were removed; links created by an older version stop working, and storage access always needs a signed-in account with the storage's permissions.

**The Chains wizard works with four or more servers.** Check ids are kept inside the 40-character limit and a large "all checks OK" state is nested instead of exceeding the rule limit.

## What's new in v14.2.0

**Chains are now built, not typed.** A new guided builder picks servers from your saved connections, adds checks with a form, connects nodes (or drag from a node's connector dot, like a workflow canvas) and edits states (scenarios) without JSON. Templates and the advanced JSON editor are still there, but nothing has to start as JSON.

**The AI wizard looks at the servers first.** Pick servers, optionally describe the system, and WRM reads the OS, running services, Docker containers, listening ports and network/object-storage mounts (rclone, s3fs, NFS, CIFS, SSHFS) with fixed read-only checks; the assistant then drafts a chain from real service names and ports instead of invented ones. Without an AI provider the same facts build a deterministic starter.

**No storage required.** A chain of servers is complete on its own; discovered mounts become `mount` checks and, when the source names a host, an outside endpoint with a DNS check. WRM never attaches to a discovered storage, never asks for its credentials and never creates a storage entry for it.

## What's new in v14.1.0

**Chains: a whole system watched as one.** WRM now links the servers, storages and outside endpoints that form one working system (for example ingest → transcoding → content → CDN with a primary and a backup path), checks them in the background with read-only checks over the SSH connections it already has, and shows the chain as a live diagram whose links animate with traffic and turn red when something fails. Scenarios decide the active path (primary, backup, degraded), and every change is kept in a timeline and notified. **Describe the system to WRM's AI assistant**: `chain_status` and `chain_draft` let it write a draft with catalog checks only; you review that draft on the same diagram and approve it before any monitoring starts. Nothing is installed on a server, and a chain can never run a command. See [Chains](../README.md#chains-live-service-chain-monitoring).

## What's new in v14.0.0

**One combined release: Storages, its release review, and the security work of v13.14.11.** Everything below arrives together when you upgrade from v13.14.10 or older; from v13.14.11 the new part is Storages. Next on the [roadmap](../ROADMAP.md) is **Chains**, live monitoring of a whole service chain.

**Storages: S3-compatible object storage as a section of its own.** Add a Hetzner, DigitalOcean Spaces, Amazon S3, MinIO or Backblaze B2 bucket (confined to a prefix), browse it, preview images, play video with a sibling subtitle track, download, and edit small text objects (JSON, configuration, subtitles) with BOM/CRLF kept and a conflict check. Uploads, writes and deletes are allowed per storage; a delete needs an explicit confirmation. A background check notifies `storage.down` / `storage.up`, and AI connections get `storage_list/read/write/delete` behind the opt-in scopes `storage_read`, `storage_write` and `storage_delete` (changes only in the automatic mode). See [Storages (S3)](../README.md#storages-s3) and [docs/STORAGES.md](STORAGES.md).

## What's new in v13.14.11

**AI connections survive WRM restarts.** Claude's bridge recovers its in-memory MCP session with the saved grant, and the server list stays selected. Grant creation and OAuth consent also have **Select all** controls.

**Share links and security checks are stronger.** New share links keep bearer tokens out of request URLs; saved credentials stay bound to their connection destination; AI approvals are rechecked before execution; outbound requests and addon messages are constrained.

**Pending AI approvals are harder to miss.** WRM can show desktop notifications that focus the related approval.

## What's new in v13.14.10

**Self-update works on Windows when an antivirus scanner holds the new file.** WRM waits for the lock for about 15 seconds and copies the file into place if it stays locked, instead of stopping with *being used by another process*.

## What's new in v13.14.9

**The original deploy tool's Git section is explained, and locks name the right computer.** The original tool shows its *Git* section (pull, commit and push of deploy-config) only when deploy-config is a Git clone; a deploy-config imported as a ZIP has no Git history. Medium step 3 now says so and points to `DEPLOY_CONFIG_REPO` in *Original runtime settings*, whose fields show in grey what an empty field means. In the managed Docker runtime `DEPLOY_HOSTNAME` now defaults to the WRM computer's name instead of the container ID, so locks and deploy history name a real computer.

## What's new in v13.14.1

**Addon settings survive restarts, and a frozen WRM leaves a record.** Since v13.9.0 every start of WRM set the addon instances aside (for example a Grafana panel's configurations), so addons came back empty after a restart or an update; v13.14.1 keeps them and restores the most recent ones with their settings and window positions. WRM also writes what it was doing to `remote_manager.db.diag/` next to the database whenever it is stopped or restarted and when its own watchdog sees that it no longer answers (see [Troubleshooting](../README.md#troubleshooting)).

## What's new in v13.14.0

**The Git workspace checks only what Git tracks, folders sort themselves, and every file edit is on record.** The Git overview names servers by their hostname or connection name instead of an IP. A check compares only the files the catalog tracks: logs and other files outside the check are listed as *outside the check* and never compared, and the .gitignore helper has a **Logs** group. Every Git filter can narrow to a **folder on the servers** (a tree with counts, like the log viewer's folder filter), and the connection-folder filter includes subfolders. Right-click a folder to **sort its subfolders A–Z** or **keep them sorted** ([#134](https://github.com/vedranius/web-browser-RDM-public/issues/134)). *Admin → File edits* keeps **every file edit with its diff**, from the editor and from the AI, filterable by user, server, session and AI ([#129](https://github.com/vedranius/web-browser-RDM-public/issues/129)). SSH keys can log in with an **OpenSSH user certificate**, also the short-lived ones from **opkssh** ([#119](https://github.com/vedranius/web-browser-RDM-public/issues/119)). See [Connections & folders](../README.md#connections--folders), [SSH user certificates and opkssh](../README.md#ssh-user-certificates-and-opkssh), [File edit history](../README.md#file-edit-history) and [Git workspace: every file and partial checks](../README.md#git-workspace-every-file-and-partial-checks).

## What's new in v13.13.1

**Adding the WRM PRO marketplace in the Claude app.** Enter the repository in lowercase, `vedranius/web-browser-rdm-public`: the Claude app names the marketplace after the repository, and GitHub accepts the name in any case. If the app still says only *Failed to add marketplace*, [Troubleshooting](../README.md#troubleshooting) says what to check and where its log keeps the reason; *Upload plugin* with `claude-plugin-wrm-pro.zip` from the release installs the same plugin.

## What's new in v13.13.0

**The WRM PRO plugin installs from the Claude app with one pick, and one script connects every AI app.** The plugin needs no settings any more: it carries the WRM bridge, and the first `/wrm-pro:wrm` asks for the WRM address and opens WRM in the browser, where you sign in and approve; the token goes straight to your computer, never into the chat. `/wrm-pro:wrm` then lists your servers and everything WRM can do. Before, the plugin depended on settings the Claude app cannot ask for, and its HTTP connector would have connected from the cloud, which cannot reach a WRM on your own network. *Settings → AI connections → 🧰 All AI apps at once* downloads one script (Windows or Linux/macOS) that signs in once and adds WRM to Claude Code, the Claude app, Codex, Gemini CLI, VS Code, Cursor, Windsurf and OpenCode. Releases carry `claude-plugin-wrm-pro.zip` for *Customize → Plugins → Upload plugin*. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v13.12.0

**Tools for writing addons, also with an AI.** `wrm -addon-lint ./my-addon` checks an addon before you install it: the manifest against its schema, every file, and the code for what the sandbox would refuse (remote scripts, inline handlers, `eval`, `fetch`, `localStorage`, tokens in the ZIP, sites missing from `http.origins`, a panel that never says *ready*). Every finding has a code, the file, the line and a hint, so an AI can fix its own addon; `-addon-lint-json` gives the same as JSON, and a failed install in *Settings → Addons* opens the report by itself. `wrm -addon-new grafana-panel ./my-addon` starts from one of four templates (blank, fetch-and-render, grafana-panel, wasm-hook) that come with `wrm-bridge.js`, a small helper for the bridge. `wrm -addon-dev ./my-addon` opens the panel on your computer with the real sandbox and CSP, a stand-in for WRM (settings, web requests, secrets from environment variables) and a reload whenever a file changes. WRM also serves the manifest schema and an `llms.txt` guide for AI assistants. See [Addons](../README.md#addons) and the [addon developer guide](ADDONS.md#tools-for-writing-addons).

## What's new in v13.11.0

**Addons can reach web sites, through WRM and only where an administrator said yes.** An addon now lists the sites it needs in `addon.json` (for example `https://grafana.example.com`, with the methods and paths it uses). WRM makes the request on the panel's behalf, so the panel itself still has no network: anything not listed is refused, every name is resolved by WRM and private or local addresses are blocked unless the administrator ticked *private network* for that site, and redirects are checked again. API keys and passwords for those sites are **secrets** that you type into WRM (🔑 *Secrets* on the instance): per instance, with your own value in a shared instance if you need one. They are stored encrypted, added to the request by WRM and never shown to the panel. A personal addon's sites wait for an administrator's approval. Recent requests are listed in the window's diagnostics. See [Addons](../README.md#addons) and the [addon developer guide](ADDONS.md).

## What's new in v13.10.0

**Saved logins on demand, hostname names and a calmer top bar.** *Edit connection* has **👁 Show saved login**: after you confirm with your WRM password (or your domain password), WRM shows what the connection logs in with. Right-click a connection for **Copy username**, **Copy password** (same confirmation) and **Copy IP address**. A new connection can take its **name from the server's hostname**. Tabs show just the connection's name, the version next to the logo stays visible, the user name no longer jumps every 5 seconds, and the Git workspace server filter has no blank entries any more. See [Connections & folders](../README.md#connections--folders).

## What's new in v13.9.0

**Addon platform v2: your own addons, several windows each, and settings that stay.** Every user can now install **personal addons** that only they see (an administrator decides who may with `addon_personal` and can turn any of them off). An addon with a panel opens as **instances**, each with its own settings and window, for example two dashboards side by side; administrators can set up shared instances for everybody. Settings are kept **on the WRM server** with export and import, and windows come back where you left them after a reload or on another device. Addon **themes** appear in *Settings → Appearance* for whoever picks them. Before an addon is enabled WRM shows a **permission sheet** generated from `addon.json`; an update that asks for more waits for approval again. apiVersion 2 panels run without any network of their own, every file is pinned by SHA-256, and a watchdog offers *Reload* when a panel hangs. See [Addons](../README.md#addons) and the [addon developer guide](ADDONS.md).

## What's new in v13.8.0

**AI sessions, your own AI settings and approvals that do what they say.** The new **🧠 AI sessions** panel lists every AI session you had, from the assistant, the log and file assistants, OpenCode agents and AI apps over MCP, with search (also in the conversation), filters, a transcript viewer, **Continue** (also an MCP session, whose steps become the earlier context), **Save** (kept beyond the transcript retention) and export to Markdown or JSON. Everybody sees only their own sessions. *⚙ My AI settings* in the assistant keep your own default provider (your own key, e.g. your OpenAI or Anthropic account), model, mode, engine and whether you see the model's thinking. Over MCP an approval given in WRM after the AI app stopped waiting now **runs the call at once** (`ai_mcp_later_approval`), *Deny* in the AI app is final, an app's open question is closed when you decide in WRM, and deciding a request that is no longer waiting says who decided it and where. The work log keeps the whole thinking text instead of its last lines. See [AI sessions](../README.md#ai-sessions) and [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v13.7.0

**Themes, accessibility and a screen lock you can rely on.** *Settings → Appearance* offers eleven themes (dark, OLED black, Fjord, Solar, Forest, Ember, light Daylight, Paper, Solar light and two high-contrast themes), follows the system's light/dark setting if you want, and lets you change every colour, the fonts, the interface size, corners and spacing, save your own themes, export and import them, and add your own CSS. Themes from addons are picked there per user instead of being forced on everyone. For colour vision deficiency (deuteranopia, protanopia, tritanopia, achromatopsia) WRM switches status colours, diffs and optionally the terminal palette to colours you can tell apart, can add ✓ ✕ ! signs and shapes so nothing relies on colour alone, and offers more contrast, a terminal minimum contrast, reduced motion and transparency and a strong focus outline. *Settings → Security → Screen lock* sets when WRM locks (inactivity with a warning, a hidden window, the computer locking or sleeping, on every start, a keyboard shortcut) and how the lock screen looks; **Lock now** locks at once while terminals, transfers, tunnels, AI and MCP keep running. The lock is now kept by the server: a reload or a new tab stays locked, directory (LDAP) accounts can unlock, and a personal PIN can unlock instead of the password. See [Appearance, themes and accessibility](../README.md#appearance-themes-and-accessibility) and [Screen lock](../README.md#screen-lock).

## What's new in v13.6.0

**Log folders, a folder tree and smarter operators.** *Monitoring → Logs* can show the logs as a **folder tree** under their main folders (`/var/log`, `/home/scripts` …) and has a **Folder** filter for one folder and everything below it; *Log settings* take your own **main folders**. Operators are recognised from words that repeat in folder and service names (`nova`, `NOVA2`, `novatv` → one operator group), and every log says whether it sits in a log folder or an app folder. A log folder and a script folder with the same name (different case) no longer hide each other's logs. See [Logs: viewer, search and log settings](../README.md#logs-viewer-search-and-log-settings).

## What's new in v13.5.0

**A professional log viewer, a smart editor and an AI that shows its work.** *Monitoring → Logs* lists every log of a server in about a second (one read-only SSH command), sortable and filterable by operator and service, and never lists scripts such as `.py`. Logs open in tabs with level colours, smart highlighting, find, level filters and **Follow**; the **Search** tab greps all selected logs on the server for a From/To range in the EU date format and sorts the hits on a timeline. *Log settings* are now separate from Zabbix. The file manager's editor highlights syntax, finds and replaces, shows your changes before saving, warns when the file changed on the server and has an **AI assistant** that reviews and edits the open file with your approval. The log viewer has an AI log assistant (`search_logs`). The AI work log shows the assistant's thinking and each step, chats get a short title with date and time, and an ended chat can be **continued**. See [Logs: viewer, search and log settings](../README.md#logs-viewer-search-and-log-settings), [Text editor](../README.md#text-editor) and [AI assistant](../README.md#ai-assistant).

v13.0.0 to v13.4.4 (log engine, addons, screen lock, OpenCode Go, Claude quick start, Claude Desktop and Claude Code setup) are described in the [changelog](../CHANGELOG.md).

## What's new in v12.9.1

**Medium runs without the original tool.** The WRM engine is now the default for projects nobody chose an engine for, its card comes first on the Medium page, and the original deploy tool with its Docker runtime is folded away as optional. Upgraded installations that already use the original tool keep it as their default until an administrator switches **Medium: default engine** to `native`. The deploy-config editor can now pull the configuration from its Git repository, show your local changes and **Commit and push** them through the WRM Git source, after checking that the whole configuration loads. WRM-host builds can run as an unprivileged account (`medium_build_user`) with a clean environment.

## What's new in v12.9.0

**Medium shows what changes in each file and lets you edit deploy-config.** In the WRM engine's plan, **Details** opens the server's version of a changed file against the branch, line by line. Files that differ only in CRLF/LF are marked *line endings only* and counted separately, as in the original tool. *Edit deploy-config* edits `servers.yaml`, `environments.yaml` and the project files in WRM: a file is saved only when the whole configuration still loads, and comments, layout and line endings stay as you wrote them.

## What's new in v12.8.1

**Security update without a database change.** The build toolchain is now Go 1.27.3, which fixes **GO-2026-6809 / CVE-2026-111943**: `crypto/x509` now rejects known compromised intermediate certificates that an older system trust store may still contain. The gosec G702 finding in the OpenCode Docker sandbox was reviewed and accepted as a false positive: the Docker path is operator-configured and the container name is generated by WRM, both passed as separate arguments without a shell. See the [release notes](../RELEASE_NOTES.md) for the provenance of both findings.

## What's new in v12.8.0

**Folders now behave like a proper remote manager.** Deleting a folder removes its subfolders and every connection inside in one step, without moving anything to the root first. Folders and connections can be moved from the context menu or dragged, including several selected connections at once, and the new position is saved. Shared and collaboration trees keep their nested folder structure; connection names sort case-insensitively, while folders keep their manual order.

**Every reported detail is covered.** The Settings window opens at the size of the Admin window and wide tab rows have scroll arrows. Terminal windows have **Edit** and **Tunnels** buttons in the title bar. The file manager can change permissions (including recursively and with an optional sudo password), and the transfer destination can create a folder. Additional uploads can be queued while one is running. Tunnels can be filtered by port, description or host, with an active-only switch, and proxy settings are reachable from **Tools** and the Tunnels panel. Save buttons show progress and reject a second click, and **+ Connection** on a folder is pre-filled with that folder and its defaults.

## What's new in v12.7.4

**RDP works on Windows without preparing guacd by hand.** When guacd does not answer and its address is local (`127.0.0.1:4822`), WRM starts the official `guacamole/guacd:1.5.5` container in Docker Desktop, publishes it on loopback only, and keeps it running with Docker (`wrm-guacd`, `unless-stopped`). The first RDP/VNC/Telnet connection can start it; later starts happen with WRM. *Admin → Overview* shows the state and has **Start guacd**, `-setup-guacd` does the same from the command line, and the desktop window explains when Docker Desktop is missing or stopped. A custom guacd on another machine is never touched. Linux keeps using its system guacd or the `docker-compose.yml` service.

**Every text file previews with its formatting.** Preview now detects text from the file content, so shell/Python scripts, XML/SMIL, JSON, YAML, configuration files and extensionless files open as text instead of being refused. A bundled offline PrismJS highlighter colors the formats it knows; binary files still get the clear answer to download them. The 256 KiB preview limit and escaped-text safety policy are unchanged.

## What's new in v12.7.3

**Medium builds where you choose.** Projects with a build step can now deploy with the **WRM native** engine. For each project, choose where the build runs: on the WRM host, on a chosen Linux build server over SSH, or not at all. The plan shows the place and the build's platform and architecture before anything runs; a destination with a different platform or architecture is refused with the reason. A build server receives only the prepared source in a temporary directory (no Git metadata and no SSH keys), and the directory is removed afterwards.

**Monitoring → Logs finds every service.** Service logs are now discovered under `/home/<operator>/<operator>/<service>/log` and `/logs`, with the correct Service and Operator labels. Non-compressed service logs, including FTP `.txt` files, are listed; virtual environments, build/archive directories and old backups are skipped. Discovery and listing have larger time budgets, so large hosts no longer show incomplete results.

## What's new in v12.7.2

**The version is read from the code.** The Git workspace no longer trusts `VERSION.md` to say what is deployed. It compares every tracked file on the server with the repository tree at the target and at the earlier tags: all files matching one version show that version, a consistent older version is named exactly from its commit tree, and a mix or a hand-edited file shows **Mixed / modified** with the per-file details. A new checkbox next to *Check now* (off by default) also checks `VERSION.md` and warns when it disagrees. See [Git workspace: every file and partial checks](../README.md#git-workspace-every-file-and-partial-checks).

## What's new in v12.7.1

**Medium: per-environment server lists.** `environments.yaml` now accepts the original deploy tool's `servers: [name, ...]` key, so an environment can be limited to chosen servers. A project target in that environment cannot deploy to any other server; an unknown, duplicate or empty list is refused with the file and key named. Existing configs without the key keep every server. See [Medium native engine](../README.md#medium-native-engine).

## What's new in v12.7.0

**Medium deploys natively.** Switch a Medium project to the **WRM native** engine and WRM deploys it itself, from your WRM Git source to every server of the environment through your saved WRM connections, without Docker and without the original tool. Each server gets a lock, a backup of everything that changes, a SHA-256 check of every uploaded file, `post_deploy` and a history entry, all in the original tool's format, so both engines can take turns on the same servers and roll back each other's deployments. A **dry run** compares again under the lock and changes nothing; changes can be **left out** of a deployment; **History and rollback** shows what runs where, rolls back the last deployment and releases a lock someone left behind. Projects with a build step gained native builds in v12.7.3. See [Medium native engine](../README.md#medium-native-engine).

## What's new in v12.6.26

**SIEM export, security alerts and lockdown.** WRM sends every audit entry to your **SIEM**: syslog over TLS (RFC 5424), a JSON lines file, Splunk HEC, Elastic, Microsoft Sentinel or any HTTPS collector, with user, role, directory identity, source address and the audit hash chain, and catches up after an outage. The admin sees per destination whether it delivers and what is waiting. **Security alerts** tell administrators about repeated failed sign-ins, break-glass sign-ins, new administrators, revealed secrets, AI full-access approvals and the audit being turned off. **Stop user** ends everything an account has open in one click, and **lockdown** keeps everyone except break-glass administrators out, switches AI off and pauses shares, from the UI, `wrm -lockdown` or `WRM_LOCKDOWN=1`. See [SIEM export, alerts and lockdown](../README.md#siem-export-alerts-and-lockdown).

## What's new in v12.6.25

**Active Directory, LDAP and SCIM.** People sign in with their **Active Directory or LDAP** name and password on the normal sign-in page; WRM checks the password with the directory over LDAPS or StartTLS and never stores it. Rules turn directory groups (nested AD groups included) into WRM roles and teams, and WRM **checks every linked account regularly**: someone deleted, disabled, locked or removed from the WRM groups loses access at once. **SCIM 2.0** lets Microsoft Entra ID or Okta create, change and disable WRM accounts and groups immediately. Whichever way an account is stopped, WRM ends its sessions, terminals, tunnels, rooms, AI sessions and AI connections. See [LDAP / Active Directory and SCIM](../README.md#ldap--active-directory-and-scim).

## What's new in v12.6.24

**Sign in with your organisation's account.** WRM now signs people in through **Microsoft Entra ID, ADFS, Okta, Keycloak, Google Workspace or any OpenID Connect provider** (authorization code with PKCE). In *Admin panel → Directory sign-in* you add the provider, test the connection step by step, and write rules: an Entra **app role** or a **group ID** gives a WRM role and teams. Accounts are created on the first sign-in only for people a rule matches; everyone else is refused with a message that says why. People are recognised by their immutable directory ID, never by their name, so a renamed or re-used name cannot take over an account. A provider can require **MFA proven by the token**. WRM **checks regularly** with the provider that each signed-in user may still sign in: someone disabled or removed from the WRM group loses their sessions and terminals. Password sign-in can be limited to the **break-glass** administrators (the Enterprise level requires it once a directory sign-in is on). **Test sign-in** shows what the provider sends and what WRM would do, without creating anything. See [Directory sign-in (OIDC)](../README.md#directory-sign-in-oidc).

## What's new in v12.6.23

**Roles, teams and a second confirmation for risky actions.** Every account now has a role: *Administrator*, *Security auditor* (reads the audit log, terminal sessions, recordings, file transfers and the security posture, and changes nothing), *Operator* or *User*. Administrators create **teams** in *Admin panel → Teams*; a share can include a whole team with one role, and policies that say who may use a feature accept `operators` and `teams:<names>` besides `off / admins / all`. With **step-up** on (required from the Business level), changing policies, roles, the security level, deleting or disabling users, resetting passwords or 2FA and revealing stored secrets ask for your password (and 2FA code) again. A **break-glass** administrator account must use 2FA, can be limited to chosen networks, and every sign-in is audited and sent to the other administrators. When you delete a user, their connections, folders, credentials, keys, shares and proxies can **pass to their team lead or another account** instead of being deleted. See [Roles, teams, step-up and break-glass](../README.md#roles-teams-step-up-and-break-glass).

## What's new in v12.6.22

**Security levels: Home, Business, Enterprise.** Pick how strict WRM is on the first-run screen, at install (`-security-level`, `WRM_INITIAL_SECURITY_LEVEL`, forced with `WRM_SECURITY_LEVEL`) or later in **Admin panel → Security**. A level sets minimums for HTTPS, two-factor authentication, passwords, sessions, registration, host keys, secret export, guest links, AI full access, audit and session recording. Before you switch, a preview shows every change, what blocks it and whom it affects; a setting you keep below the level is a **deviation** with a written reason, on record and audited. The **security posture** page grades the installation item by item with the exact fix, and exports a report for auditors (JSON or PDF). See [Security levels and posture](../README.md#security-levels-and-posture).

## What's new in v12.6.21

**Signed releases.** Every release from now on carries an ed25519 signature of its `SHA256SUMS.txt`, a software bill of materials (CycloneDX) and GitHub build provenance. Once the project's public key is built in, the one-click update refuses a release whose signature is missing or wrong, so a changed file on the release page cannot be installed. `wrm -release-verify SHA256SUMS.txt` checks a download by hand. Every night, fuzz tests feed random input to the import parsers (mRemoteNG, SSH config, CSV/XLSX, PuTTY, WinSCP, configuration files, deploy-config YAML) and OWASP ZAP scans a running WRM, signed out and as an administrator. The fuzz tests already found and fixed a crash in the PuTTY import.

## What's new in v12.6.20

**Security checked on every change.** WRM is now built with a supported Go release (1.27) and up-to-date libraries, and every push and pull request runs automatic security checks: known vulnerabilities in Go and the libraries WRM uses (govulncheck), GitHub CodeQL for the server and the web UI, gosec and staticcheck, secret scanning (gitleaks), checks of the build workflows themselves, a dependency review, a vulnerability scan of the Docker image and the OpenSSF Scorecard. Dependabot proposes library updates every week, and Claude can review pull requests for security problems. The Medium proxy uses Go's safer `Rewrite` hook. No change for users; see [Continuous security checks](../SECURITY.md#continuous-security-checks) and the [security roadmap](../ROADMAP.md) (signed releases, security levels for home, business and enterprise, roles and teams, sign-in with Microsoft Entra ID / AD, LDAP and SCIM, SIEM export).

## What's new in v12.6.11

**OpenCode inside WRM.** Add the **OpenCode Zen** provider and use OpenCode's free models in the AI assistant without an account, or paste an OpenCode account's Zen key for all its models. A **Go subscription** has its own **OpenCode Go** provider, so a Go key is sent to Go's endpoints instead of Zen. Choose **OpenCode agent** as the assistant's engine (agents *build* and *plan*): WRM downloads OpenCode itself after one click by an administrator (sha512 checked) and runs it on the WRM host with its own shell, file and web tools switched off, so it works on your servers only through WRM and every command still waits for your approval. The assistant can also hand text jobs to **helper models**, picked automatically by the kind of job (free first), each labelled with how it treats your data; models that may train on prompts stay off until you switch them on. See [OpenCode Zen, Go, agents and helper models](../README.md#opencode-zen-go-agents-and-helper-models).

## What's new in v12.6.10

**One canvas, arranged your way.** The window area is one canvas: terminals, file managers, desktops, Workboard addons and panels share it. Addons are windows you move, resize, snap, pin or dock; panels can be placed anywhere on the canvas, not only at the edges. The **▤ Workboard** menu adds addons and holds the canvas tools: grid, tile and cascade, lock, saved layouts (optionally with your terminals) and export / import. New addons: links, saved sessions and a timer. The top bar is tidier: *Broadcast* is in **🧰 Tools**, *Shares* is an icon, and **Settings · Panels · Workboard** sit together. A closed terminal's banner has a **✕ Close window** button. See [Workboard: the shared canvas and addons](../README.md#workboard-the-shared-canvas-and-addons).

## What's new in v12.6.9

**Workboard: what matters, at a glance.** **▤ Workboard** in the top bar opens a page of tiles you put together yourself from an addon catalog, so nothing appears until you add it: server status, CPU / RAM / disk bars of chosen servers (from Monitoring, or read over SSH), WRM's notifications inside WRM, clocks for your time zones, the last commits of a Git service, running tunnels, quick connect buttons and notes. Any tile can be pulled out into a panel and docked, stacked or floated like the other panels. See [Workboard and addons](../README.md#workboard-the-shared-canvas-and-addons).

## What's new in v12.6.8

**Your panels, where you want them.** *Connections*, *Sessions*, *Snippets*, *Clipboard* and the AI live view are panels with a tab you can drag: onto another panel's tab bar to stack them as tabs, onto the top or bottom part of a panel to split the column, onto an edge strip to dock it left, right or under the windows, or anywhere else to let it float. **Panels** (▦) in the top bar shows and hides them, and **Lock the layout** keeps everything in place. The layout is stored for your account on the server, so it follows you to every browser. See [Panel layout](../README.md#panel-layout-dock-stack-float-and-lock).

## What's new in v12.6.7

**A top bar that fits and an AI panel that docks.** The top bar now fits at any width and browser zoom: labels go first, then less used buttons move into a **⋯** menu, so nothing overlaps. The AI live view (what an AI app runs on your servers, with approvals and output) no longer covers your windows: it is a **🤖 AI** tab next to *Sessions* and *Snippets*, a dock under the windows, a floating window, or hidden, chosen with its title bar buttons or by dragging it to an edge, and remembered per user. Approval cards still always pop up. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp). Every text on the page can be selected and copied again, and Medium's Docker runtime trusts your computer's certificates, so it works behind proxies and antivirus that inspect HTTPS (see [Docker for Medium](../README.md#docker-for-medium-installed-by-wrm)).

## What's new in v12.6.6

**Docker everywhere, installed by WRM.** The original deploy tool now runs in WRM's managed Docker runtime on Linux, macOS and Windows alike, and WRM installs Docker itself when it is missing: an administrator presses **Install Docker** in Medium step 2 once (accepting Docker Desktop's licence on Windows and macOS), and WRM installs Docker Engine from the Linux distribution's packages or Docker Desktop from docker.com (signature checked), starts it, waits for it and prepares the runtime, every step with its output in the activity log. Afterwards a tool ZIP import does all of it by itself. Where WRM has no administrator rights it shows the one command to run, `sudo wrm -setup-docker`. See [Docker for Medium](../README.md#docker-for-medium-installed-by-wrm).

## What's new in v12.6.5

**Medium tells you what it is doing.** The Medium view now has a numbered **step-by-step guide** for the original deploy tool (1 import the tool ZIP, 2 prepare its runtime, 3 your deploy-config, 4 your SSH profile, 5 start/stop), each with a light, what it waits for and what to do when it fails. While something runs you see **what runs, who started it, since when and every step with its time**, with the output of Docker, pip and the original tool (secrets redacted). A deploy-config ZIP is checked by WRM at once and kept for the next start while the runtime is still being prepared, so you no longer wait to upload it. A new **activity log** lists every Medium action with its result, duration, steps and output, and WRM's console logs each step. The read-only WRM preview is a separate, clearly labelled panel. See [Medium step by step](../README.md#medium-step-by-step-status-and-activity-log).

## What's new in v12.6.4

**Your blocked commands, your choice.** With full access on, the administrator now decides whether their own list of blocked commands (`ai_blocked_commands`) asks for approval like everything else (default) or stays blocked even with full access (`ai_full_access_blocked`, *Admin panel → AI connections*). See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v12.6.3

**Full access with one switch.** The administrator now chooses how full access applies (`ai_full_access_mode`): by default the **Full access for the AI** switch alone opens it for every AI session; it can instead apply only to AI connections with the **⚠ Full access** scope, or to users who turn it on for themselves in *Settings → AI connections*. Claude still asks before anything WRM would otherwise refuse. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v12.6.2

**Full access, but Claude still asks.** When an administrator allows it (`ai_full_access`), an AI connection can get the **⚠ Full access** scope. WRM then refuses nothing outright: destructive and blocked commands, deny lists, shutdown and secret files come to you as an approval marked *FULL ACCESS*, every time and never automatically. Read-only connections stay read-only. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v12.6.1

**"Allow everything" now means everything.** In an AI connection's automatic mode, **Allow everything** fills in `*` for commands and `/**` for files, and **No time or action limit** keeps the connection automatic for as long as it is valid. Chains with `&&`, variables and redirections no longer stop at an approval when `*` is allowed; blocked commands, your deny lists and sensitive files still do. When WRM does ask and nobody answers in time (or the app declines the question), the request stays in WRM to **approve later**, and the AI repeats it once you have. Files that may hold secrets are read after your approval, with secrets redacted. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v12.6.0

**Medium's native engine, first step.** The Medium view has a read-only *Native engine* panel: WRM reads your `deploy-config` as it is, matches its servers to your saved WRM connections, prepares the chosen branch or tag from your WRM Git source and shows what a deployment would change on each server, without Docker and without writing anything. **Compare with the original tool** runs the original comparison next to it and shows whether both give the same result. Deploying natively and rollback followed in v12.7.0. See [Medium native engine](../README.md#medium-native-engine).

## What's new in v12.5.1

**Claude Desktop and Claude Code in one step.** *Settings → AI connections → Claude Desktop* now downloads a **WRM PRO extension** (`wrm-pro.mcpb`) with your WRM address and token already filled in: open it, press **Install**, done. It works with a WRM on your own network and over plain HTTP, because Claude Desktop talks to WRM from your computer (a claude.ai custom connector connects from Anthropic's cloud and needs a public HTTPS address). For Claude Code there is a **WRM PRO plugin**: `claude plugin install wrm-pro --marketplace vedranius/web-browser-RDM-public --config wrm_url=… --config wrm_token=…`. Token lifetimes are entered in hours or days and default to 7 days (at most 30), so you are not asked to approve again every day. While an AI app works on a server, a **live panel** in WRM shows each command, the approval buttons and the output; after a denial the AI asks you how to go on. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).

## What's new in v12.5.0

**Stamp as it is:** the Stamp dialog shows which files differ and why an installation cannot be stamped. Tick **Also stamp installations that are not up to date** to write VERSION.md with each file's actual version and a note that the installation is partial.

**Back in dialogs:** dialogs opened from another dialog (for example Details → Update → confirmation) have **← Back** (Alt+←) and keep what you ticked or typed. A code review of the v12.4.x features fixed production confirmations, Medium start/stop/settings and imports, log search with non-UTF-8 bytes and special characters, and the client GitLab cache. The next versions run Medium without Docker on WRM's own engine ([roadmap](../ROADMAP.md)).

## What's new in v12.4.5

**Medium:** select the trusted tool/config ZIPs and click **Prepare and run**. WRM retains the imports, starts Docker, prepares the original dependencies, validates config, synchronizes the private profile and opens the unchanged original tool. First Windows setup can invoke the signed official Docker installer; OS/vendor prompts and required restarts remain visible. Existing custom configuration Git settings are replaced by the explicitly uploaded local config ZIP.

**Monitoring → Logs:** discovery starts automatically and streams results by server. Service log folders and Supervisor paths supplement manual roots. Filter by server/operator/service and event time, then search a keyword across all matching files from their beginning. Results show file modification time, matching event range, highlighted excerpts and open/follow actions. Progress, permission errors and partial searches remain visible; continue a bounded scan when necessary. Host metrics, service checks and SSH logs have separate setup requirements.

Overview/Installations keep filters, check controls and actions together while scrolling. Environments adds combined search/service/environment/server filters.

[Operation and limits](V12.4.5_GUIDE.md) · [Validation](RELEASE_SUMMARY_v12.4.5.md).

## What's new in v12.4.4

Monitoring with Zabbix metrics/history and service Functionality, multi-window logs, client GitLab token access with persistent snapshots, easier MCP setup and editable grants, structured configuration inventory, terminal selection-to-AI/Open terminal here, visual folder/connection labels, longer provider timeouts, sticky filters and replay/import fixes.

[Operation and limits](V12.4.4_GUIDE.md) · [Release validation](RELEASE_SUMMARY_v12.4.4.md) · [Original Medium tool parity](MEDIUM_PARITY_v12.4.3.md). General configuration import now recognizes mRemoteNG XML and PuTTY registry files ([#5](https://github.com/vedranius/web-browser-RDM-public/issues/5)).
