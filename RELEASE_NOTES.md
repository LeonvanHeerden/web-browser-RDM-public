## Web Remote Manager PRO v14.65.0 - sudo access, stored per connection

### Added

- **Sudo access.** An administrator can give an account the *sudo access* permission; administrators always have it. On connections an account owns, the connection dialog then shows a **Sudo** box where the account stores a sudo password — the connection's login password, a specific one encrypted on the server, or none — and chooses which facilities may use it: AI assistant commands, the terminal (which shows a hint when a command needs root), security checks, software installations, system changes and monitoring checks.
- **The operating system family** (Linux, macOS, FreeBSD, Windows, or Auto) tells the terminal hint which "needs root" messages to recognise; with Auto, WRM reads it from the server. WRM never types the stored password into a terminal. On Windows sudo is never used.
- The file manager uses the stored data for privileged file operations, like `chmod` on a file the user does not own.
- Sudo settings travel with a connection in exports and imports: the specific password only in an export that carries secrets for a connection that is not locked, and an import restores them only for an importer that has sudo access.
- Help article *Sudo access* in English and Croatian.

### Fixed

- A stop that runs over its time limit is always written to the log. When the last steps ended at once while the first ones were stuck, the line was sometimes missing.

### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.65.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.65.0) download. The database gains one table and one column at the first start, both additive; the previous version still starts on it. The new permission is off for everyone except administrators until an administrator turns it on, and nothing changes on a server until its sudo box is filled in.

[Full changelog](CHANGELOG.md)

## Included from v14.63.4 - the Share dialog as a tree

#### Changed

- **Share dialog:** folders and connections are one tree, sorted by name. Open the folder you need and choose all of it, a subfolder or single connections (#209).

#### Fixed

- Notices that a recording passed its size limit once more reach the audit log in their order.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.63.4](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.63.4) download. No database change and no new settings. **With LDAP and a version before v14.63.3, read [UPGRADING](docs/UPGRADING.md) first:** groups outside the group base no longer count.

[Full changelog](CHANGELOG.md)

## Included from v14.63.3 - the third part of the review, tried on real servers

#### Fixed

- **Saving at the same moment**, or while many audit entries are written, no longer ends with "database is locked".
- **LDAP and Active Directory:** a directory that is down or slow is not a wrong password any more, "Domain Users" counts for the rules, and people with the right password read why they cannot sign in, for example because it has expired.
- **Remote desktops:** `@`, `€` and other AltGr characters arrive on Windows, `č` and `ž` in VNC. TigerVNC no longer locks WRM out because of the status check.
- **Git deployment** of several hundred files works, and a broken connection still rolls back.
- **Dialogs** keep what you typed: Escape asks first, and a double click saves once.
- **Imports** are stored completely or not at all, and name what they could not take.
- **Self-signed HTTPS certificates** are renewed before they expire.

#### Security

- **An assistant in read-only or ask mode could change a server** with `find -- … -exec …`, without a question. Affected are v14.54.0 to v14.63.1 when AI or MCP is on. Please update.
- On Windows servers, assistants no longer read a file through a link further up in its path, which hid the name of the real file from the checks.
- Assistants ask before they delete what `find` finds in folders of applications and users, and are refused in system folders.
- Assistants ask before lookups that could carry data out: a foreign DNS server, or an unusually long name.
- With *allow everything*, assistants also ask when `find`, `grep -r` or `sh -c` would read private keys, `.env` and other sensitive files.
- The approval of an addon shows what it may do and counts only for that version.
- Bitwarden's command line tool is installed from a fixed list of packages.
- With MCP on, somebody without an account can no longer fill the audit log through the sign-in addresses for AI apps.

#### Tests

- Every week WRM is tried against real servers: OpenLDAP, Active Directory (Samba), S3, Vault, syslog, RDP, VNC, WinRM on Windows and others.

## Included from v14.63.1 - the second part of the review

#### Fixed

- **Approvals:** the command you edited is the one that runs, and WRM checks your change by the same rules. Output of a command approved later is not lost.
- **Installing the service again** keeps its settings, its key and its database. Before, `wrm.env` was replaced.
- **FTP uploads** that fail leave the existing file as it was.
- **Git updates with a planned restart:** the server restarts only after a successful update.
- **LDAP:** linking an account cannot lock out an administrator any more, and `wrm -reset-password` brings a linked account back.
- **Connections** are saved completely or not at all, always with an audit entry.
- **Admin panel:** a slow tab no longer covers the one you opened after it.

#### Security

- More secrets are hidden from assistants and from the audit log, and more files with secrets ask first.
- The service installer no longer follows links in folders that other accounts can write to.
- A small Excel file can no longer fill the memory, and neither can requests to unknown webhooks.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.63.1](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.63.1) download. No database change. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.63.0 - passkeys

#### Added

- **Sign in with a passkey:** fingerprint, face, a phone next to the computer, a password manager or a security key, without typing a password.
- Use it as the second step after the password, to unlock the screen lock and to confirm sensitive actions.
- Administrators choose under *Admin → Policies → Passkeys* whether passkeys are allowed, what they may do at sign-in, and whether synced ones are accepted.

#### Changed

- *Reset two-factor* also removes the passkeys of the account.

#### Security

- Fingerprint, face and PIN stay on the device. A PIN alone never signs in.
- Somebody who knows only the password can no longer add a second factor next to one that the owner has just set up.

#### Good to know

- Passkeys need HTTPS on a host name (or `localhost`). They do not work when WRM is opened by its IP address.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.63.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.63.0) download. Two new tables. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.62.0 - reports for audits

#### Added

- **Admin → Reports** for administrators and security auditors:
  - **Inventory:** who has an account, who is signed in, and who can open which server.
  - **User activity:** servers, time, files and changes of one user in a period.
  - **Incident:** everything about chosen servers in a period, also when they were deleted since.
- Print a report, save it as PDF, or download each table as CSV. Reports never contain passwords or keys.

#### Security

- Opening a web interface no longer writes the part of its address after `?` to the audit log, because it can hold a token.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.62.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.62.0) download. No database change. See [UPGRADING](docs/UPGRADING.md).

## Included from v14.61.0 - shared connections in the full dialog

#### Added

- **The same dialog for shared connections:** people whom you let edit your shared connections get the dialog you use, with colours, tags, jump hosts, notes and the full tunnel editor.
- Your saved passwords and keys stay hidden. Members enter a password or key of their own, and can only choose jump hosts from the same share.

#### Changed

- When a member's change leads a connection elsewhere, WRM removes the saved login and says so.

#### Security

- Passwords of proxies and management controllers are now protected too when a jump host in front of them changes.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.61.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.61.0) download. No database change. See [UPGRADING](docs/UPGRADING.md).

## Included from v14.60.1 - fixes from a new review of the whole code

#### Fixed

- **Git updates and symbolic links:** an installation folder that is a symbolic link was read as empty, so an update replaced its files without a backup. WRM now reads it, and never replaces linked files.
- **Password rotation:** the new password is stored in the vault before the first server gets it. A crash, a full disk or a broken connection can no longer lose it.
- **Command palette (Ctrl+K):** it lists its entries again.
- A key path of `~`, a wrong ignore pattern of Medium or an incomplete command from an assistant can no longer end WRM.

#### Security

- **AI in automatic mode with `*`:** the guard against destructive commands also looks behind `if`, `then` and `do`, into quoted scripts, and follows `cd`. Deletes that depend on the current directory, and commands that take the network down, ask you first.
- *Files it must not change* also covers deleting, moving and changing the rights of a file.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.60.1](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.60.1) download. No database change. Assistants in automatic mode ask a little more often than before; see [UPGRADING](docs/UPGRADING.md).

## Included from v14.60.0 - monitoring for many servers

#### Added

- **Monitoring by folder:** filter by folder and *Monitored only*, with server lists grouped by folder.
- **Map:** folders, connections and the jump hosts and proxies they go through, at a glance.
- **Monitoring panel:** the monitored servers stay visible next to your terminals.
- **Monitoring in the connection dialog:** turn it on per connection and choose how often, from 30 seconds to once a day. It is off until you turn it on.
- Shared connections show the owner's icons and a mark when they have tunnels you may use.

#### Changed

- Lists of connections and folders are sorted by the text you see.
- The folders of a share start closed, and *Tunnels…* on a shared connection shows only its own tunnels.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.60.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.60.0) download. No database change. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.59.0 - WRM makes its own copies

#### Added

- **A copy before every upgrade, by itself:** before a new version changes anything, WRM copies its database and encryption key. The last three copies stay next to the database. This upgrade already does it.
- **A copy outside the computer with one button:** *Admin → Backups → Save the recovery file…* downloads the database and the key in one file, locked with a password that is shown once. `wrm -restore FILE` brings everything back.
- **Windows: WRM moves to a safe place.** When it runs from a folder such as *Downloads*, it tells you where it will be installed and does it after your confirmation: the program in `C:\Program Files\WRM`, the data in `C:\ProgramData\WRM`, which only Windows and administrators can open. If something fails, WRM goes on in the old place.

#### Changed

- `-install-service` also takes addons and session recordings along to the new data folder.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.59.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.59.0) download. The copy needs free space of about the size of the database. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.58.0 - fixes from the final independent audit

#### Fixed

- **Stability:** many requests at the same moment could stop the whole WRM for good (SQLite). Fixed at every place, and a test now finds such code in the source.
- **SSH CA:** after *Rotate key*, logins with WRM certificates stopped working on servers that knew only the old key. WRM offers both until the old key is retired. The install helper now asks sshd whether the setting is really used.
- **Restore:** after a restore onto an installed service WRM could start with the wrong encryption key. WRM now knows which key its database needs and does not start with another one.
- Files that were being moved between storages could be lost when the connection to PostgreSQL broke at the wrong moment. A second WRM on the same SQLite database does not start any more.

#### Security

- **Auditors can only read**, on every API path. Their own account settings stay open to them.
- **Business and Enterprise refuse sessions that cannot be recorded.** A break-glass administrator gets in, with an alert.
- Addon apps, chain discovery, tunnels and the SSH CA respect just-in-time access to protected servers.
- Accounts made by provisioning belong to one sign-in provider, and running tunnels end when their user loses the right to them.
- Backups are only written as new objects, and self-update installs only the release that was asked for.

#### Added

- **Just-in-time access:** approvers see and end the active access of others, approve for a shorter time and add a note. Rules are made by choosing connections, folders and tags by name.
- `wrm -new-encryption-key` for an installation whose key is lost for good.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.58.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.58.0) download. Read [UPGRADING](docs/UPGRADING.md) first if you use the SSH CA, session recording at Business or Enterprise, provisioning (SCIM) or auditors.

[Full changelog](CHANGELOG.md)

## Included from v14.57.0 - several WRM servers

#### Added

- **Several WRM servers, if you need them:** two or more WRM nodes share one PostgreSQL database behind a load balancer. When one stops or fails, its users stay signed in and go on at another one. One server stays the default and the right choice for most installations.
- **Admin panel → Nodes** shows which nodes run, which one leads and what runs on each. The overview lists the sessions of all nodes and ends them wherever they run.
- **The same rules on every node:** lockdown, sign-outs, withdrawn rights and failed sign-ins hold everywhere, and an order for a node that does not answer is repeated until it arrives.

#### Changed

- When WRM stops for an update, open terminals and rooms connect again by themselves as soon as it is back.
- Notifications are not sent twice after a database outage, and Medium jobs of a disabled user stop within 30 seconds.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.57.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.57.0) download. Nothing changes until you set `WRM_NODE`. See [UPGRADING](docs/UPGRADING.md) and [Several WRM servers](docs/NODES.md).

[Full changelog](CHANGELOG.md)

## Included from v14.56.0 - an optional PostgreSQL database

#### Added

- **PostgreSQL, if you want it:** WRM can keep its data in a PostgreSQL database (14 or newer) instead of its SQLite file, for example a managed one with point-in-time recovery. SQLite stays the default and the right choice for most installations.
- **Moving is one command:** `wrm -migrate-to-postgres` copies everything, compares every table and the audit log, and leaves the old file as it was. `wrm -export-db` brings the data back into a file.
- **Safe by default:** WRM connects only over TLS with a checked certificate, and the Security page warns when the connection or the rights of its database account are weaker than they should be.
- **Protected backups work the same** with both databases.

#### Changed

- A database that does not answer for a moment no longer signs people out. The page says that WRM is trying again.
- While the database is away, WRM keeps what runs, opens nothing that it could not check or record, and stores the missed audit entries afterwards. This also helps with SQLite, for example when a disk is full.
- If taking away access could not be stored, WRM now says so, and you can repeat it. Open sessions end either way.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.56.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.56.0) download. Nothing changes until you set `DB_URL`. See [UPGRADING](docs/UPGRADING.md) and [WRM on PostgreSQL](docs/POSTGRESQL.md).

[Full changelog](CHANGELOG.md)

## Included from v14.55.0 - recordings and addons in an S3 storage

#### Added

- **File storage:** session recordings, addons and addon drafts can live in an S3-compatible storage instead of on the disk of the WRM server. Turn it on under **Admin → File storage**. WRM encrypts every file before it leaves the server, so the storage provider cannot read it.
- **Nothing is lost on the way:** a local file goes only after its copy in the storage was read back and compared. When the storage does not answer, sessions go on and the files wait on the server.
- **Move existing files** to the storage and back whenever you want. The move shows its progress and continues after a restart.
- **Changed files are noticed:** a file somebody changed or exchanged in the storage is refused, and administrators get an alert.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.55.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.55.0) download. Nothing changes until you turn file storage on. Before that, set up protected backups and keep the encryption key in a safe place: without the database and the key nobody can open the files. See [UPGRADING](docs/UPGRADING.md) and [File storage](docs/FILE-STORAGE.md).

[Full changelog](CHANGELOG.md)

## Included from v14.54.0 - fixes from two security audits of the whole code

#### Why update

Two audits went through the whole code, and two reviews went through the fixes. This version closes everything they found that could give somebody more than they should have. Please update soon if several people use your WRM, if you use just-in-time access or shared credentials, or if the AI assistant works on your servers.

#### Security

- **Stopping somebody stops everything.** When you stop a user, reset a password or take back a share, every terminal, desktop, transfer, tunnel and AI session of that access ends at once. Guest links of a stopped user pause.
- **Access rules protect the server itself.** Another connection to the same server, a copy, its management controller or a way through its jump host needs the same approval.
- **Saved passwords stay with their address.** When you change the host, port or route of a connection, WRM asks for your WRM password once. Shared credentials reach only the servers on their list, including every jump host and proxy on the way.
- **Read-only AI is stricter.** It runs only commands and options WRM knows to be reading, on Windows servers too; anything else asks you.
- **Remote desktop checks who it talks to.** New RDP connections remember the server's certificate and warn when it changes, like SSH does. guacd 1.6.0 closes a known vulnerability.
- **The audit log notices missing entries,** also when the newest ones were removed.

#### Fixed

- **Files are safe when something goes wrong.** Deleting a link leaves the folder alone, and an interrupted copy or upload keeps the old file.
- **Upload a configuration file and the container sees it.** Up to 16 MB WRM changes the content and keeps the file.
- **Share members can start tunnels** when you allow it on the share, and **addon panels** load their own style sheets, scripts and pictures.

#### After the update

- **Docker Compose:** take the new `docker-compose.yml`, then run `docker compose pull && docker compose up -d` to get guacd 1.6.0. On Linux with WRM's own container run `wrm -setup-guacd`.
- **Sign-in through Microsoft Entra ID or another directory:** the Security page may show that the provider does not say when a user signed in. The help article *Directory sign-in* shows how to turn that on.
- **AI on servers asks more often** in read-only and automatic mode. Commands on your allow list still run.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.54.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.54.0) download. The database gets four new columns; a previous version still starts on it. See [UPGRADING](docs/UPGRADING.md) for every change in behaviour.

[Full changelog](CHANGELOG.md)

## Included from v14.53.0 - what to do after an incident, and the list of every stored secret

#### Added

- **Rotation list:** when the WRM server may be compromised, every secret it stored has to be replaced. The list names each one, its owner, where it is valid, which connections use it and how to replace it. It never contains the values. Download it as CSV or JSON under **Admin → Security → Lockdown**, or run `wrm -rotation-list` on the server.
- **After an incident:** a step-by-step guide in the app (English and Croatian), linked from the lockdown. The complete runbook with commands is in [Disaster recovery](docs/DISASTER-RECOVERY.md).
- **Warm standby:** the same document explains how to keep a second server ready and how to switch to it.

#### Fixed

- **False tampering alarm:** `wrm -lockdown` on the server now signs its audit entry with the key of the installation, and the entries older versions wrote wrongly are recognised, so *Verify integrity* no longer reports a change nobody made.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.53.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.53.0) download. No settings or database changes. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.52.0 - the encryption key in Vault, Azure Key Vault or AWS KMS, and key rotation

#### Added

- **Key store:** the key that encrypts stored passwords and private keys no longer has to be on the server. HashiCorp Vault (transit), Azure Key Vault or AWS KMS wraps it, and WRM asks for it when it starts. A stolen disk, virtual machine image or backup is then useless without access to the key store. Move an installation with `wrm -keystore-wrap`; nothing is encrypted again.
- **Key rotation:** `wrm -rotate-encryption-key` replaces the key and encrypts every stored secret with the new one, completely or not at all. It works with and without a key store. The audit log stays verifiable.
- **Backups:** protected backups carry the wrapped key, and a restore opens it with the key store.
- **Help:** *Key store and encryption key* in English and Croatian, with ready-made policies.

#### Good to know

- With a key store WRM does **not** start when the key store cannot be reached or refuses. A running WRM is not affected.
- Never delete the key in the key store while WRM or a backup needs it.
- A running WRM has the key in memory. A key store protects copies of the disk and backups, not a server that somebody already controls.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.52.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.52.0) download. See [UPGRADING](docs/UPGRADING.md): nothing changes until you set `WRM_KEYSTORE` or rotate the key. On the Enterprise level the Security page now shows a warning while the key is stored on the server.

[Full changelog](CHANGELOG.md)

## Included from v14.51.0 - Device trust: only managed devices may sign in

#### Added

- **Accept only these values:** an OpenID Connect provider can now require its authentication context instead of accepting any second factor. With Microsoft Entra, a Conditional Access policy on that context can demand a compliant device, so that only managed devices sign in to WRM. If you already list an authentication context to limit devices, **turn this option on**. Without it WRM also accepts a second factor in place of the context, when the provider reports one (Microsoft Entra v2.0 tokens normally do not).
- **Security posture `device_trust`:** shows whether directory sign-in is limited this way or WRM is reachable only through its access proxy. A hint on Home and Business, a warning on Enterprise.
- **Help:** *Device trust (managed devices only)* in English and Croatian, with the Microsoft Entra steps and the zero-trust proxy alternative.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.51.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.51.0) download. See [UPGRADING](docs/UPGRADING.md): additive column `oidc_providers.require_context` (default 0), so existing providers accept the same sign-ins as before until you turn the option on.

[Full changelog](CHANGELOG.md)

## Included from v14.50.0 - Clipboard and file transfer switches for remote desktops

#### Added

- **Clipboard switch per connection:** RDP, VNC and Telnet connections have a Clipboard switch in the connection dialog and in the desktop toolbar. The clipboard works when both the administrator's setting and the connection's switch are on.
- **File transfer over RDP:** with `desktop_file_transfer` and the connection's *File transfer* option on, the session gets a drive for files and a PDF printer. Transfers are logged with size and SHA-256.

#### Changed

- **Upgraded installations get their clipboard back.** Since v14.24.0 the desktop clipboard was off unless an administrator turned it on. The first start of this version turns it on once when the database already has connections and nobody stored a value. Business and Enterprise levels, a stored value and `WRM_DESKTOP_CLIPBOARD` are respected. New installations start with it off.
- **The server enforces both switches** in both directions, for owners, team members and share guests, also when a modified browser sends the data anyway.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.50.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.50.0) download. See [UPGRADING](docs/UPGRADING.md) for who keeps the clipboard. To keep it off, set `WRM_DESKTOP_CLIPBOARD=0` before the upgrade or turn it off in Security policies afterwards. No schema change.

[Full changelog](CHANGELOG.md)

## Included from v14.49.0 - Protected backups

#### Added

- **Encrypted, immutable copies of the WRM database (access platform A3a):** **Admin panel → Backups** stores a copy every 15 minutes (5–1440) and once a day in an S3-compatible bucket. Copies are encrypted with [age](https://github.com/FiloSottile/age) for a public key you enter; the private key never touches WRM, so whoever takes over the WRM server cannot read old backups. They are written with S3 Object Lock in compliance mode, so nobody can delete them before their date.
- **WRM checks its own limits:** it tries to delete a probe object when you save and once a day, and reads the bucket's Object Lock configuration. A storage key that can delete or hide backups shows up on the Security page.
- **Restore and restore test on the command line:** `wrm -restore` and `wrm -restore-test` verify the checksum, the database and the audit log. There is no restore over the web. An isolated computer can report its restore tests back with a token that can do nothing else.
- **Security posture:** missing backups, deletable backups, a bucket without Object Lock and no successful restore test for 35 days. Two failed backups in a row raise a security alert.
- **Guide:** [Disaster recovery](docs/DISASTER-RECOVERY.md) with bucket setup, ready-made policies and restore steps; help article *Protected backups and restore* in English and Croatian.

#### Security

- **Install this update before you use WRM SSH certificates.** With `ssh_ca_enabled=1` (off by default, new in v14.48.0) any user who may create a connection could get a certificate for any account, `root` included, on servers that trust the WRM CA. Certificates are now limited to connections of administrators; **Admin panel → SSH CA** can open them to other users (`ssh_ca_users`) for a list of server accounts (`ssh_ca_user_principals`).

#### Fixed

- The audit log no longer reports tampering after `wrm -lockdown` or `wrm -reset-password` ran next to a running WRM.
- Desktop recordings no longer end up corrupt when a session ends while guacd is still sending.
- Sessions open at shutdown are stored as ended instead of staying "active"; a terminal ended by an administrator is stored as "killed", not "lost".

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.49.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.49.0) download. See [UPGRADING](docs/UPGRADING.md): additive tables `backup_runs` and `backup_restore_tests`; `backup_enabled=0`, so nothing is copied anywhere until you set it up.

[Full changelog](CHANGELOG.md)

## Included from v14.48.0 - WRM as SSH certificate authority (WRM CA)

#### Added

- **WRM as SSH certificate authority (access platform A2):** **Admin panel → SSH CA** creates an ed25519 CA key on the server (private key encrypted at rest with the WRM key, never returned by an API or written to logs), rotates it with overlap (new active key, previous one stays trusted), retires old trusted keys, and returns the `TrustedUserCAKeys` text for active and trusted keys and an OpenSSH KRL that revokes every serial issued by retired keys plus explicitly revoked serials. Create, rotate, retire, revoke, install and test login require an administrator and step-up.
- **Short-lived SSH certificates (`WRM_CA`):** connections and jump hosts using login **WRM SSH certificate (WRM CA)** keep no static password or key. At dial time WRM generates an ed25519 key pair in memory and signs an OpenSSH user certificate with the active CA key: KeyId `wrm:<username>:<session or job id>` for people and `wrm-ai:<username>:<session id>` for AI/MCP, principals expanded from `ssh_ca_principals`, `permit-pty` always, `permit-port-forwarding` only when tunnels are allowed for that user, never agent/X11/user-rc forwarding, optional `source-address` critical option. Existing password, key, external certificate and opkssh logins keep working unchanged.
- **Settings (safe defaults):** `ssh_ca_enabled` (`0`), `ssh_ca_ttl_seconds` (`300`, 60–3600), `ssh_ca_principals` (`{conn_user}`; templates `{conn_user}`, `{wrm_user}`, `{team:<name>}` and literal text), `ssh_ca_source_address` (empty). Forced with `WRM_<KEY>`.
- **Install helper and test login:** previews the exact commands, writes `/etc/ssh/wrm_user_ca.pub` and the `/etc/ssh/sshd_config.d/50-wrm-ca.conf` drop-in (or a marked block in `/etc/ssh/sshd_config` when there is no `Include`), runs `sshd -t` and only then reloads sshd; on failure it restores the previous files. **Test login with WRM CA** connects once with `WRM_CA` before the connection is switched.
- **Audit, posture and help:** audit actions `ssh_ca.create`, `ssh_ca.rotate`, `ssh_ca.retire`, `ssh_ca.issue` (serial, key ID, principals, connection, validity, CA fingerprint), `ssh_ca.install`/`_failed`, `ssh_ca.test_login`/`_failed`, `ssh_ca.revoke`. Posture `ssh_static_secrets` counts SSH/SFTP connections that still use a static login when the CA is enabled (Business and Enterprise). Admin → SSH CA tab and connection dialog option in English and Croatian; help article *SSH certificate authority (WRM CA)* (en/hr), README, SECURITY.md, ARCHITECTURE.md and docs/UPGRADING.md.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.48.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.48.0) download. See [UPGRADING](docs/UPGRADING.md): additive tables `ssh_ca_keys` and `ssh_ca_revocations`; `ssh_ca_enabled=0` and no CA key exists after upgrade, so all existing logins keep working until a CA key is created and a connection is switched to `WRM_CA`.

[Full changelog](CHANGELOG.md)

## Included from v14.47.0 - Just-in-time access for people

#### Added

- **Access rules (`jit_enabled=0` by default):** an administrator defines rules on a connection, a folder subtree or a tag (`env:prod`). A rule chooses approvers (`operators`, `admins` or `teams:<names>`), maximum/default minutes (15–1440 / 1–1440), whether a reason is required and whether the connection owner is covered too (`applies_to_owner`). **Admin panel → Just-in-time access** edits rules and previews every covered connection. Off by default, so an upgrade changes nothing.
- **Requests, grants and approvals:** protected connections show a lock in the tree. A person requests access with duration, reason and an optional ticket; approvers see waiting requests in the inbox (top-bar badge, `/?access=<id>`, `GET /api/access/pending`) with the requester's recent requests and approve, deny or revoke. Requesters can cancel a pending request or revoke their active grant. Nobody can approve their own request, also not an administrator. Approval, revocation and rule changes require step-up when it is on. Active grants show in the account menu with a countdown.
- **Expiry and revoke end live sessions:** a 30-second loop marks expired grants (`access.expire`), sends a 10-minute warning (`access.expiring`) and closes only the terminals, desktops, file pools, tunnels and AI sessions recorded with that grant's `grant_id`; revocation closes them immediately. The first use of a grant per connection is audited (`access.use`). Unrelated sessions of the same connection stay open.
- **Break-glass and lockdown:** a break-glass administrator may open a protected connection only after confirming a reason; the bypass is audited (`access.break_glass`), raises a `security.alert` (`access_break_glass`) and notifies administrators. Lockdown refuses new requests and approvals.
- **Posture, notifications and help:** on Business and Enterprise the posture check `jit_production` counts connections tagged `env:prod` or `env:production` not covered by a rule. Notifications `access.requested`, `access.decided`, `access.expiring`; audit actions `access.rule_set`, `access.rule_delete`, `access.request`, `access.approve`, `access.deny`, `access.cancel`, `access.revoke`, `access.expire`, `access.use`, `access.break_glass`. Help article `access-requests` (English and Croatian).

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.47.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.47.0) download. See [UPGRADING](docs/UPGRADING.md): additive tables `access_rules` and `access_requests`, additive column `terminal_sessions.grant_id` (default 0); `jit_enabled` defaults to `0`, so nothing changes until an administrator turns JIT on and adds rules.

[Full changelog](CHANGELOG.md)

## Included from v14.46.0 - Access model: personal installs and server access modes

#### Added

- **Installation profile (`install_profile`):** the first-run wizard asks **personal** or **server**; existing installations infer server when `LISTEN_ADDR` is not loopback, otherwise personal. A personal profile keeps the main interface on localhost (same port).
- **Personal share listener (`share_listen_addr`):** optional HTTPS-only listener that serves only share routes (share page, guest sign-in, share WebSockets, share file routes and the static files they need) and answers 404 for everything else, even with an administrator session cookie. The share dialog shows its address and offers to turn it on.
- **Server access modes (`access_mode`):** `any` (as before), `allowlist` (`access_allow_cidrs`; connections from other addresses are closed before TLS/HTTP, loopback always allowed) or `proxy` (only `WRM_TRUSTED_PROXIES`, never trust-any). Changing the list or mode always asks for step-up and refuses a list that excludes your current address.
- **Cloudflare Access verification:** in proxy mode with `cf_access_team_domain` and `cf_access_aud`, every request must carry a valid `Cf-Access-Jwt-Assertion` signed by the team's JWKS (`https://<team>/cdn-cgi/access/certs`) with matching audience, issuer, expiry and not-before; tokens are never logged or echoed. Optional `cf_access_email_login` signs in only through an explicitly verified linked OIDC identity, never an unverified e-mail.
- **Security posture:** new checks for installation profile, share listener, access mode, allowlist, proxy access and Cloudflare Access verification. Business and Enterprise require allowlist or proxy for server installs; an unconfigured path is recorded as a deviation instead of locking administrators out.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.46.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.46.0) download. See [UPGRADING](docs/UPGRADING.md): defaults are unchanged; existing installations infer their profile and keep `access_mode=any` until you choose a mode. Additive database column `user_identities.email_verified`.

[Full changelog](CHANGELOG.md)

## Included from v14.45.0 - Private service data directory

#### Added

- **System services keep their data in a private directory:** Windows `%ProgramData%\WRM`, Linux/BSD `/var/lib/wrm`, macOS `/Library/Application Support/WRM`; new `-data-dir DIR` overrides it.
- **Migration with `-install-service`:** copies the database (`VACUUM INTO`), the encryption key to `<data dir>/keys/wrm.key` and `ENCRYPTION_KEY_FILE`, writes the environment file into the new directory and leaves a `MOVED-TO-<dir>.txt` note; refuses while WRM is still running on the old database.
- **Permissions and posture:** Windows protected DACL (`SYSTEM` + Administrators only), Unix `0700`/`0600` owned by the service account; insecure service data is audited and shown as a critical posture item, and refused at startup on Business and Enterprise.
- **Key protection:** new system-service keys live in `keys/wrm.key`; Windows `ENCRYPTION_KEY_DPAPI=1` protects the key file with machine-scope DPAPI. Existing keys and `ENCRYPTION_KEY` / `ENCRYPTION_KEY_FILE` keep working.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.45.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.45.0) download. See [UPGRADING](docs/UPGRADING.md): **system services** whose data is still in an older folder should be moved with `-install-service` (stop WRM first); on Business and Enterprise the new version refuses to start until the data is private.

[Full changelog](CHANGELOG.md)

## Included from v14.44.0 - HTTPS posture and enforcement

#### Added

- **One-click self-signed HTTPS:** **Admin → Security → Security posture** now marks plain HTTP on a non-loopback listener as critical at every level. **Use a self-signed certificate** writes `HTTPS_SELF_SIGNED=1` and the current host into the service environment file, audits it and asks for a restart; existing service variables are kept.
- **First-run HTTPS offer:** when WRM is first opened over plain HTTP on a non-loopback listener, the first-run screen offers to serve HTTPS with a self-signed certificate.
- **`require_https` covers every request:** plain HTTP from non-loopback addresses gets a redirect page to HTTPS for browser pages and a JSON 403 for API, MCP, OAuth and WebSocket calls; `/api/health` and `/healthz` remain available. Loopback and trusted HTTPS proxies keep working.
- **Addon apps:** the app dialog warns when an app runs on its own port over plain HTTP and recommends HTTPS or App domain behind an HTTPS reverse proxy.
- No database migration or new setting; existing `HTTPS_CERT_FILE` / `HTTPS_KEY_FILE` setups are unchanged.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.44.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.44.0) download. See [UPGRADING](docs/UPGRADING.md): if WRM listens on a non-loopback address over plain HTTP, the posture page shows a critical item with a one-click self-signed fix (restart required).

[Full changelog](CHANGELOG.md)

## Included from v14.43.0 - Addon App ports below 1024 and a single port

#### Added

- **One port or a range from 1 to 65535:** `addon_app_ports` and `WRM_ADDON_APP_PORTS` now accept a single port (for example `84`, the same as `84-84`) or a range (`84-85`). The default `18780-18879` and empty (port mode off) are unchanged; other port-range settings still accept only 1024-65535.
- **Clear answers when a port cannot be used:** a range or single port containing WRM's own listener port is refused with that port named. If a port cannot be opened, the app instance shows which port and why (for example `Port 84 is not available: WRM does not have permission to use ports below 1024 (CAP_NET_BIND_SERVICE)` or `... already in use`), and WRM keeps running. A range still tries its other ports.
- Each open app instance uses one port; local app instances never dial target ports below 1024. On Linux, a service that uses ports below 1024 needs `AmbientCapabilities=CAP_NET_BIND_SERVICE`; browsers block some low ports (for example 87 and 95).
- No database migration or setting change; UI text, help and documentation updated.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.43.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.43.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.42.0 - WinRM only to a verified server

#### Added

- **Pin the WinRM certificate:** in an RDP connection with PowerShell remoting, choose **HTTPS 5986**, save, and press **🔐 Fetch certificate**. WRM shows the listener's certificate and SHA-256 fingerprint without logging in; **Pin this certificate** and save. WRM then talks only to a server that presents this key. Pin changes are audited.
- **WinRM only over verified HTTPS** (Admin → AI, `winrm_require_tls`): refuses plain HTTP and HTTPS whose certificate is neither verified nor pinned. Off by default on Home, always on at Business and Enterprise.
- **Security posture:** counts WinRM connections without a verified server, and how many use a domain account.

#### Changed

- **HTTPS is the recommended WinRM transport.** Choosing HTTPS turns on certificate verification; HTTP is marked for labs and local accounts, with a red warning when a domain account would use it. Existing connections keep working unchanged while `winrm_require_tls` is off.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.42.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.42.0) download. See [UPGRADING](docs/UPGRADING.md): on Business or Enterprise, WinRM connections over HTTP or unverified HTTPS stop until they are switched to HTTPS and verified or pinned.

[Full changelog](CHANGELOG.md)

## Included from v14.41.0 - Hardening: proxies, updates, Zabbix, shares

#### Added

- **Trusted proxy list:** `WRM_TRUSTED_PROXIES` names your reverse proxy (for example `127.0.0.1` or `10.0.0.5/32`). WRM believes `X-Forwarded-For`, `X-Real-IP` and `X-Forwarded-Proto` only from those addresses, so a client cannot fake its IP or pretend to use HTTPS.
- **Allow unsigned updates** (Policies → Updates, `update_allow_unsigned`): only for your own fork without a signing key. Off by default and always off on Business and Enterprise.

#### Changed

- **Self-update without a release key is refused.** An update from a repository with no trusted key used to check only the SHA-256; now it stops unless an administrator allows unsigned updates, and each such update is audited.
- **`WRM_TRUST_PROXY=1` without a list** still works on Home but warns at start and on the security posture page; on Business and Enterprise the headers are ignored until the list is set.
- **Zabbix monitoring** connects directly (agent or API) only through the egress guard: cloud metadata and link-local are refused, private targets follow the egress policy. A changed Zabbix API host needs the API token again, and changing the address or token asks for your password when step-up is on.

#### Fixed

- **Shared terminals** no longer run the owner's (or the member's) auto-run snippets and start directory.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.41.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.41.0) download. See [UPGRADING](docs/UPGRADING.md): behind a reverse proxy add `WRM_TRUSTED_PROXIES`; with your own `update_repo` add its key or allow unsigned updates.


## Included from v14.40.1 - Review fixes

#### Fixed

- **Bitwarden runtime progress:** the progress and error card in **Keys & credentials → Bitwarden** showed `ReferenceError: tf is not defined` instead of the steps and log; it now renders.
- **Settings → Addons with an installed addon:** the page stayed on `…` instead of listing addons because `static/addon_health.js` called a global `tf()` that does not exist; it now renders.
- **Phone top bar:** at phone width the search, Activity and AI activity buttons now move into the **⋯** menu as a last resort, so **🔒 Lock** and **＋ New window** stay on screen and no longer overlap (since v14.32.0 Lock was pushed off a 390 px screen).

#### Changed

- **Advanced is the default interface mode:** a user who never chose a mode gets Advanced, so upgrading hides no tabs. Simple stays one click away (Settings → General, account menu, command palette), and the administrator lock still forces it.
- **Activity icon:** the Activity panel and top-bar button use 🧾 instead of 🗂, which stays the Sessions icon.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.40.1](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.40.1) download. See [UPGRADING](docs/UPGRADING.md). No database or setting changes.

[Full changelog](CHANGELOG.md)

## Included from v14.40.0 - Bitwarden runtime consent and clear progress

#### Changed

- **Explicit consent:** opening **Keys & credentials → Bitwarden** no longer starts an install by itself. Administrators see a consent card explaining the one-time official Node.js + Bitwarden CLI download (several tens of MB, typically 1–3 minutes) and click **Prepare runtime**; nothing happens before that click.
- **Always-visible progress:** while preparing, the panel shows the current phase with steps (download → verify checksum → extract → install CLI → verify CLI), start and elapsed time, download progress in MB when known, and an always-visible log; the progress block no longer collapses between polls. Failures show the reason and **Try again**.
- No database migration or setting change; `GET /api/bitwarden` adds runtime `phase`, `started_at`, `finished_at`, `done_bytes` and `total_bytes`; the existing admin-only install endpoint, pinned versions, checksum verification and key handling are unchanged.
- **Sign-in feedback:** Bitwarden CLI errors (including “two-step login required”) are now shown inline in the panel instead of failing silently; the **Two-step code (authenticator app)** field is in the main form with instructions, personal API credentials are optional and collapsed, Enter submits, the request times out cleanly after ~100 s, and server/email are remembered in this browser (`localStorage` `wrm_bw_login`, no secrets).

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.40.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.40.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.39.0 - Seamless Bitwarden runtime

#### Added

- **Automatic managed Bitwarden runtime:** on native builds the first administrator who opens **Keys & credentials → Bitwarden** no longer installs anything manually: WRM downloads the pinned official Node.js archive (SHA-256 verified), extracts only node and npm, installs `@bitwarden/cli@2026.9.1` with lifecycle scripts disabled, verifies the CLI starts and keeps the private runtime in `<DB>.bitwarden/runtime`; the tab shows progress and then the normal vault login.
- **Status and API:** `GET /api/bitwarden` includes `runtime` (supported, installed, installing, error, log); admin-only `POST /api/bitwarden/runtime/install` starts preparation once and is audited. `WRM_BITWARDEN_CLI` and a system `bw` still win; Docker images already include the CLI; `WRM_BITWARDEN_NPM_REGISTRY` selects an npm mirror.
- SSH keys remain only in Bitwarden and are fetched on demand for connections; the cache stays sealed with the WRM key and unlock sessions stay in memory.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.39.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.39.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.38.0 - Addon health, trust and permissions

#### Added

- **Addon health and trust summary:** **Settings → Addons** for administrators shows counts of OK, disabled, awaiting approval, warning and error addons, plus addons that need attention with a short reason (last background-check error, paused checks or an update asking for more permissions).
- **Per addon card:** install source badge (Local program offer, Community library or Uploaded archive), status pill (OK, Disabled, Needs approval, Warning, Error), plain-language capability tooltips, a collapsible **Permissions** list in words, and background-check health (passing jobs, last run, last error) where the addon declares jobs.
- Read-only over the existing addon list and `instances/{id}/jobs` endpoint; no new endpoint, permission, migration or secret. Install, enable, disable, remove, approval sheets and job controls are unchanged.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.38.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.38.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.37.0 - Git deployment confidence

#### Added

- **Deployment confidence:** the Git workspace Simple mode opens with summary chips (up to date, update available, needs review/drift, missing, error, unknown, locked), the last check time and a **What runs where** matrix (service, environment, status, deployed version(s), target version/commit, lock owner, drift; **Show** scrolls to the environment card).
- **Risk summary before a deploy or rollback:** the review modal sums added, changed and removed files across the selected destinations, files excluded by you, warnings/errors, typed confirmation and enabled options (post-deploy command, service restart) live as you change them.
- Read-only views over the existing environment, plan and history endpoints: no new permission, endpoint or secret; every existing confirmation, lock, backup and rollback rule stays in force.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.37.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.37.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.36.0 - Simple and Advanced interface mode

#### Added

- **Simple / Advanced interface mode:** Simple (default) keeps daily work — terminals, files, deploys, logs, monitoring, Home and Activity — and hides advanced Settings and Admin tabs, raw audit filters and the Git workspace mode switcher; Advanced shows everything. Switch in **Settings → General → Interface mode**, the account menu or the command palette. Nothing is removed: hidden screens are only progressively disclosed.
- **Per-user preference:** stored on the server (`/api/me/ui/prefs`, key `prefs`) and cached in this browser; no secrets.
- **Administrator lock:** **Admin → Policies → Appearance → Lock Simple interface mode** (`ui_mode_lock`) forces Simple for everyone and disables the switch; it is a user-experience control, not a security boundary.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.36.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.36.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.35.0 - Apps on the WRM computer add themselves

#### Added

- **Addon offers from installed programs:** a program installed by an administrator of the WRM computer offers its own addon; administrators see it in **Settings → Addons** and in a banner and add it with one click (**Add to WRM**): the addon is installed and enabled with the shown permission sheet and the shared instance *This computer* is created and paired, with no SSH. Offers that others than administrators can change, outside Program Files (`/opt`, `/usr`), with a wrong version or a link on the way are refused with the reason.
- **Target "This computer (WRM, 127.0.0.1)":** WRM sends nothing to the app until it has checked that the port is held only by the offered program, run by the recorded OS user; reserved ports (WRM, App ports, tunnels, TURN, guacd, below 1024) are refused.
- Policies *Addon offers from installed programs* (`addon_local_offers`: ask / automatic / off; Business and Enterprise force ask) and *Apps on this computer* (`addon_app_local`). Home-level updates with the same permissions install by themselves; uninstalling leaves the addon offline with *Remove addon*.
- WRM records its local address for installers (registry `Url` or `/etc/wrm/url`); `…/#addons` opens Settings → Addons.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.35.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.35.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.34.0 - AI profiles and simpler approvals

#### Added

- **AI profiles:** give each user AI observer, AI rookie, AI operator or AI god (or keep "By the AI policies", the unchanged default) in *Admin → AI assistant*; the profile sets modes, scopes, deletes, full access and whether approvals can be answered in the AI app;
- **One-click approval links:** the AI shows a link that opens exactly the waiting request in WRM, for the destructive and addon changes that only WRM may decide;

#### Changed

- **No more typing lists:** allowed modes, scopes and provider kinds are checkboxes; mode rules are added row by row;
- **Cleanup of files in /:** `find / -maxdepth 1 -type f -name '…' -delete` asks for an approval instead of being refused; recursive deletes of / and system trees stay refused, and the AI no longer suggests full access for them.
- **No more false alarms on filters:** an `awk`/`grep` pattern such as `/(bash|sh)$/` is no longer taken for piping into a shell, and the same refused command on many servers counts once toward the AI kill switch.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.34.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.34.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.33.0 - Home dashboard and setup checklist

#### Added

- **Home dashboard:** new **Home** panel (first tab in the right panel and in the command palette): saved servers and up/down counts, pending approvals, running work (AI sessions, connected AI apps, Git check), security posture for administrators, pinned connections with one-click opening and quick actions (new connection, quick connect, monitoring, logs, Git workspace, Activity Center).
- **Setup checklist for administrators:** six steps with a one-sentence risk and a direct link to the right screen or help article; HTTPS, extra accounts and a connected AI app are detected automatically, other steps can be ticked manually. State stays per user in this browser only, with no secrets; hiding the list never disables anything.
- No new server endpoint, database migration or permission.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.33.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.33.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.32.0 - Activity Center

#### Added

- **Activity Center:** new **Activity** panel and top-bar button with badge: **Running now** (AI sessions, connected AI apps, running Git check, file transfer), **Needs attention** (waiting approvals, failed AI sessions, Git checks with errors) and **History** (recent AI sessions, Git checks and transfers with kind filter). **Open** goes to the normal session, transcript, approval inbox, Git workspace or AI live view.
- The Activity Center never starts, cancels or retries background work by itself; Git check and transfer history stay per user in this browser only.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.32.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.32.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.31.0 - Pinned and recent connections in the sidebar

#### Added

- **Pinned connections:** click the star on a connection or right-click → **Pin to top** / **Unpin**; pinned connections stay in a **Pinned** section at the top of the sidebar.
- **Recent connections:** the **Recent** section lists the last connections you opened, including openings from the command palette. Both lists follow the active search/tag/status filters and are kept per user in this browser only (no secrets).

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.31.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.31.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.30.0 - Window switcher and panel launcher in the command palette

#### Added

- **Window switcher:** `Ctrl/Cmd+K` lists every open window (terminal, files, desktop, web, addon) with mode, connection state and focus marker; Enter focuses the chosen window.
- **Panel launcher:** the palette lists the layout panels with their place and shows or activates the chosen panel, even when hidden.
- Palette groups **Open windows** and **Panels** with en/hr strings.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.30.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.30.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.29.0 - Plan mode for the AI assistant

#### Added

- **Plan mode:** tick **Plan first** when starting the assistant (on by default) and the assistant first proposes a plan: a summary and numbered steps with target, expected effect and risk class. Approve, edit or deny the plan in the chat card; an approved plan is executed step by step through the normal tools, where changes still need approval and destructive rules stay in force.
- **Plan API:** `POST /api/ai/sessions/{id}/plan`, events `plan_required` / `plan_resolved`, session view fields `plan_mode`, `plan_state` and `plan`; audited plan lifecycle.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.29.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.29.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.28.0 - Admin diagnostics and readiness

#### Added

- **Admin panel → Diagnostics:** runs the read-only `wrm doctor` checks inside WRM (data directory, database quick_check, encryption key, web server, HTTPS, guacd) with status, details and a fix for every warning or failure, plus uptime, database size, data directory, Go version and goroutines. **Run checks again** and **Copy JSON**; secrets are never included.
- **`/healthz` readiness:** reports `ready` and `checks` for database, encryption key and data directory next to `status` and `version`; a missing key or data directory answers 503 with `ready:false`.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.28.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.28.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.27.0 - Connection diagnostics

#### Added

- **Connection diagnostics:** right-click a connection → **Diagnose connection**, or press **Test connection** in the connection dialog, to see each stage with status, latency, a safe error and a fix: Route → DNS → TCP → SSH handshake → Host key → Authentication → Session (shell/PTY or SFTP).
- **Route and login source:** route chips show direct, jump hosts (`via bastion`), proxy or WRM tunnel; the login source shows password, key, key store key (with last use) or vault credential (with rotation state). Secrets are never shown.
- **Actions:** Retry, Edit connection, Copy diagnostics, Trust this key for a pending host key, and links to the key store, credential vault or Host keys.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.27.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.27.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.26.0 - AI activity rail and approval inbox

#### Added

- **AI activity rail:** a panel with **Now** (running sessions and connected AI apps), **Needs you** (pending approvals across all sessions) and **History** (recent sessions and their last steps). It follows the panel layout (dock, stack, float, hide, lock) and opens automatically on a new approval without stealing keyboard focus.
- **Approval inbox and risk cards:** the top-bar activity button with a pending badge opens every waiting approval across all sessions, with the exact command or diff, reason, why WRM asks, expiry, Approve once, Deny, Edit where allowed, Copy, Transcript and bulk Deny. Risk chips show read, change, destructive or opaque; kept-for-later requests stay available until they expire.
- **Display-only risk fields:** approvals include `risk`, `rule` and `editable` for the UI; the permission engine still decides.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.26.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.26.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.25.0 - Command palette and wrm doctor

#### Added

- **Command palette:** `Ctrl/Cmd+K` or the top-bar search button finds connections, common actions, help articles and recent items. It reuses the normal open actions and permissions.
- **`wrm doctor` / `wrm -doctor`:** read-only diagnostics for the data directory, database quick_check, encryption key, server health, HTTPS and guacd with a fix for each problem; `-doctor-json` for scripts. Secrets are never printed.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.25.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.25.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.24.0 - Connection sandbox Phase 0/A

#### Security

- **Terminal:** OSC 52 clipboard writes are off by default (blocked with a one-time warning); terminal links are http/https only and ask before opening (`terminal_links`, default confirm); inline image sequences are ignored; titles never reach the page; replay uses the same handlers. New settings: `terminal_clipboard_write`, `terminal_links`, `terminal_inline_images`.
- **Remote desktop:** clipboard needs both the administrator setting `desktop_clipboard` and the connection's own opt-in; audio defaults off; browser file/put/get streams need `desktop_file_transfer`. The browser only reads/writes local clipboard when allowed.
- **Guacd and forwarding:** managed guacd drops all capabilities, disables privilege escalation and limits processes; `tunnel_remote_forward` defaults to `off`.
- **Security levels:** Business and Enterprise force the safe terminal/desktop values; deviations are audited as usual.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.24.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.24.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.23.1 - Documentation housekeeping

#### Fixed

- Reconciled the roadmap with delivered addon and Medium work.
- Repaired the v14.15.8 changelog heading.
- Corrected the README limitations for directory sign-in, LDAP/AD, SCIM and remaining identity gaps.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.23.1](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.23.1) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.23.0 - Addon security hardening

#### Security

- **MCP addon tools:** the viewer and step-up gates of the app proxy now apply to addon tools too.
- **Addon notifications:** owner/operator/admin only, per-user and per-instance caps, audit entries, hidden route addresses for non-managers, safer titles and Teams cards.
- **Permission changes:** updates that move app paths, MCP tools, server field globs/push or job definitions are installed disabled until approved again.
- **App isolation:** all app cookies are prefixed `a<instance>_`, app sessions follow expiry/idle/screen lock, and encoded traversal/backslash paths are refused.
- **Legacy and community:** v1 panels receive no connection inventory, toasts are limited, and production refuses loopback HTTP community indexes.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.23.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.23.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.22.0 - Session, host-key and integration hardening

#### Security

- **Host keys:** pending keys are bound to the requesting user, and replacing a trusted key is administrator-only.
- **Screen lock:** locked sessions receive 423 on password changes, session revocation, step-up, OIDC start and connection authorization (terminal, desktop, files, shares, API), not only on REST helpers.
- **Integrations:** notification channel and AI provider changes need step-up; changing an endpoint/base URL requires re-entering the stored secret.
- **Admin e-mail changes** now need step-up like other privileged account changes.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.22.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.22.0) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.21.1 - Release upload fix

#### Fixed

- **Automatic releases publish again.** The release job uploads all binaries and AppImages once; passing both `wrm-pro-*` and `*.AppImage` matched every AppImage twice and GitHub rejected the duplicate with HTTP 422, leaving v14.20.0 and v14.21.0 as unpublished drafts.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.21.1](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.21.1) download. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.21.0 - A stronger destructive guard and safer defaults

#### Security

- **The destructive guard now covers the bypasses:** protected data trees, wildcards and substitutions, `xargs`/`find`/`busybox`, `docker exec`/`ssh` remote commands, interpreters, disk wipers and encryption, cloud and volume destroy commands, log anti-forensics, PowerShell/cmd deletion loops, encoded scripts and shadow-copy deletion.
- **Full access cannot override the core destructive class**, and the administrator's blocked-command list stays denied by default under full access.
- **Repeated blocked destructive attempts** alert administrators and turn on the AI kill switch; each blocked attempt is audited as `ai.destructive_blocked`.
- **Safer fresh-install defaults:** read-only MCP modes and scopes, no unlimited automatic grant, sensitive reads denied, network tools for administrators, loopback-only WRM/TURN/addon listeners. Business and Enterprise force the safe AI settings.
- **Proxy-safe setup and origin checks:** the setup code is still required behind a wildcard listener; `WRM_ALLOW_ANY_ORIGIN` cannot disable WebSocket origin checks; BMC and network tools follow the egress policy; local folder binaries must match a signed checksum; the Windows service installs into `Program Files\WRM`.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.21.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.21.0) download. Remote access now needs `LISTEN_ADDR=0.0.0.0:8080` (or a specific address); containers already set it. See [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.20.0 - Safer AI approvals and MCP budgets

#### Security

- **AI apps cannot approve destructive or addon changes.** Those approvals must be decided in WRM itself; an app's elicitation answer only covers ordinary commands, edits, transfers and sensitive reads. MCP elicitation is off by default, and an app answering "approve" for a destructive or addon action keeps the request open in WRM.
- **Every approval matches the exact call.** Addon and host approvals include the complete input (instance, parameters, request body, files, draft, input) instead of only the tool name, and the approval shows the body.
- **Kept approvals end with the access they came from.** Revocation, editing the AI connection, the kill switch, lockdown and policy changes discard requests kept for later; stored approvals are tied to the connection, mode and permission policy and recheck access before use.
- **Storage changes follow the automatic budget.** MCP storage writes and deletes need a matching automatic-mode allow list and consume the connection's shared action budget. New AI connections start read-only (`read_logs,run_readonly`).
- **Automatic limits are counted on the server** across parallel calls and sessions, and callers cannot set their own counters or extend the window.
- **Chains stay inside the granted servers**, and creating a token, approving OAuth consent or turning on full access needs step-up. A password change or reset revokes the account's AI connections.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.20.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.20.0) download. Check the AI connection policies before upgrading: see [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.19.2 - A safer release chain

#### Security

- **Release checksums are signed without executing a downloaded binary.** A separate `sign-release` job runs the small `cmd/release-sign` tool built from the repository source, checks the signing key against the built-in public key, and signs `SHA256SUMS.txt`; the release is published only after the signature and container digest exist.
- **Pull requests build with read-only tokens.** Release binaries pass to the tag-only finalize job through short-lived workflow artifacts; Docker publishing is a tag-only job with the package and provenance permissions it needs.
- **Pinned container bases and attested images.** Both Dockerfile base images are pinned by digest; release images are pushed with an SBOM, carry a GitHub/Sigstore provenance attestation in the registry, and their immutable digest is recorded in `container-digest.txt`.
- **GitLab mirror token is only available on trusted refs.** Pushes to `main` and `v*` tags run the mirror immediately; other branches are covered by the daily or manual run.
- **Secrets are scanned in test files again.** gitleaks now allowlists only the documented invented fixture literals instead of all `_test.go` files.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.19.2](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.19.2) download. No database or setting changes; see [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.19.1 - A stricter AI command check

#### Fixed

- **Commands WRM cannot read are never read-only**: `$'…'` quoting, `$"…"`, `$[…]` and brace expansion such as `shado{w,}` hide what a command reads or runs. Such commands always ask, also in automatic mode with every command allowed, and so does `cat < /etc/shadow`.
- **Blocked commands cannot be dressed up**: the administrator's blocked commands also match after `sudo -n`, `env`, `timeout`, `sh -c`, quotes and extra spaces.
- **Only commands can be edited in an approval**: a read, transfer or addon call is approved or refused exactly as shown.
- **Safer AI file writes and transfers**: a symbolic link swapped in after the check, or a folder that now leads elsewhere, stops the write.
- **Windows file reads**: disguised paths (data streams, short names, links and junctions) are refused, and folder searches skip files that may hold secrets.
- **Git deploys**: a repository or rollback record with a path that would leave the application folder is refused.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.19.1](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.19.1) download. No database or setting changes; see [UPGRADING](docs/UPGRADING.md).

[Full changelog](CHANGELOG.md)

## Included from v14.19.0 — Monitoring without an agent, log patterns

#### Added

- **Monitoring without an agent**: tick servers and click **Start monitoring**. WRM reads them over SSH every minute with read-only commands, nothing is installed, and each card says why a server needs attention (*Disk /var 91 % full*, *Check failed: nginx*).
- **Your limits, checks and log alerts**: warning and problem limits per server, checks for services, containers, URLs, ports, processes and certificates that run on the server itself, and alerts when new log lines contain a text.
- **History and events**: charts from 1 hour to 90 days with availability, and an **Events** tab with every state change and log alert.
- **Log patterns**: Logs → **Patterns** groups thousands of lines into a short list of messages with counts and trends; turn one into an alert or ask the AI about it.

## Included from v14.18.0 — Addon notifications and AI tools

#### Added

- **Addon notifications by e-mail, webhook or chat**: an administrator can send an addon's messages and the state changes of its background checks to WRM's notification channels, with a minimum level, at most 30 a minute and no repeats within 5 minutes.
- **AI tools from addons**: an addon with an internal app can offer tools to AI apps connected over MCP (scope *addon_tools*). Reading tools run in every mode; tools that change something ask you before each call, and the app sees who asked and through which AI connection.



## Included from v14.17.0 — Server lists and background checks for addons

#### Added

- **Server lists for addons**: an addon can list your connections with chosen tags (name, host, tags, folder and its own fields; never passwords). The connection menu has **Addon fields…** for such fields and for named secrets, which WRM sends only to the addon's app on the server, never to the browser.
- **Background checks**: an addon with an internal app can let WRM check that app every few seconds or minutes, also with no window open. WRM keeps 24 hours of history and the state changes of its items, backs off when the app fails and pauses a check after 10 failures in a row.
- **One panel for all instances**: a panel can show every instance of an app with its state, history and a few read-only values.

## Included from v14.16.0 — Internal web apps as addons

#### Added

- **Internal web apps in WRM windows**: an addon can show a web UI that runs on one of your servers at `127.0.0.1` only. An administrator picks the server per instance (**⚙ Server** in Settings → Addons); WRM reaches it over SSH and shows it on its own port or host name, with live views over WebSocket.
- **Used only through WRM**: the app opens only with your WRM sign-in, learns your user name and role (viewer, operator, admin) together with a per-instance key, can ask for a fresh password and 2FA confirmation before changes, and every change is in WRM's audit log.
- **Private addons**: `"distribution": "private"` keeps an addon out of the community registry. The addon checker knows the new fields.

## Included from v14.15.9 — Double-click opens connections again

#### Fixed

- **Double-click on a connection opens it again**: a click in the connection tree redrew the tree, so in some browsers the double-click got lost. Single click, Ctrl+click selection and touch screens work as before.

## Included from v14.15.8 — Fewer rough edges under load and in shared rooms

#### Fixed

- **Clear error messages**: no internal database details in the browser; a duplicate name says it already exists, a busy database asks you to try again.
- **No stalls under load**: lists that looked up names while still reading from the database could stall WRM when many users opened them at once.
- **Shared rooms** keep their participant limit and never split newcomers into a separate empty room.
- **Remote desktop**: moving the mouse over a desktop no longer triggers the browser's paste prompt; the clipboard is sent when you click into it and before Ctrl+V.

## Included from v14.15.7 — A sturdier server

#### Fixed

- **One error no longer stops WRM**: an unexpected error in a background job or in one session is logged and the job restarts, instead of ending every user's terminals and desktops.
- **Vanished browsers free their desktops**: a remote desktop whose browser went away (sleep, network loss) is closed after a few minutes instead of a quarter of an hour.
- **Faster lockdown and clean stops**: ending many sessions at once no longer waits for each one in turn, and stopping WRM closes sessions and recordings cleanly.
- Smaller fixes: no crash when the database is busy in five admin actions, a timeout for Serial-over-LAN start-up, a limit on upload form fields.

## Included from v14.15.6 — Croatian everywhere, policies and confirmations

#### Fixed

- **Croatian everywhere**: the server-to-server transfer, conflict and close dialogs, the connection form, the guest share password page, file manager messages and many tooltips are translated; a few Croatian texts that were still English are fixed.
- **No offers that fail later**: with remote desktop or network tools switched off for you, RDP/VNC/Telnet and *Tools from here* are hidden; the Tools button stays while serial or proxies are allowed.
- **Asks before it is too late**: deleting a locked session, clearing an addon secret and removing the screen-lock PIN ask first; new recovery codes say that the old ones stopped working.

## Included from v14.15.5 — Interface size, terminal selection and remote desktop fixes

#### Fixed

- **Selecting text in an SSH terminal picks the right lines again** at every *Interface size* (Settings → Appearance) and in scaled Workboard tiles. Before, a drag near the bottom of a tall or docked terminal selected lines further down, often empty ones.
- **No more page jumps while working in a remote desktop**, and no cut-off or empty strip at the bottom of the window when the interface size is not 100 %.
- **Dialogs, menus and drags follow the pointer at every interface size**: dialogs and their ▁ ⤢ ↺ buttons stay on the screen; windows, panels and the sidebar move exactly as far as the mouse.
- **Remote desktop keyboard**: Alt and Ctrl no longer stay pressed after Alt+Tab; Esc and Alt+N go to the remote desktop only; clicking a desktop's tab lets you type right away.
- **WRM asks before closing** a window or the browser tab with an open remote desktop, as it already did for SSH.

## Included from v14.15.4 — No false "sign in to WRM again"

#### Fixed

- **AI apps no longer ask you to sign in to WRM while WRM works.** Another entry called `wrm` (an old Claude Code server or a claude.ai connector to a LAN address) shows *needs authentication*, and the AI took that for WRM. WRM and the Claude plugin 1.2.7 now tell the AI to check with WRM's own tools first and to ask for a sign-in only when WRM itself refuses the access. Remove such old `wrm` entries if you have them (claude.ai → Settings → Connectors, or `claude mcp remove wrm -s user`).

## Included from v14.15.3 — AI apps keep their WRM connection through pauses and restarts

#### Fixed

- **No more new sign-in after a pause**: an AI app that worked in cycles an hour or more apart found its WRM connection gone (*session not found*) and asked you to sign in again. WRM now keeps an idle AI connection's session for 24 hours and simply continues it after a restart, as long as the approved access is valid. Update the Claude plugin to 1.2.6 as well.

## Included from v14.15.2 — Long PowerShell scripts on Windows servers

#### Fixed

- **Long PowerShell scripts**: on Windows servers the AI's `run_powershell` accepted only about 2400 characters, although its description says 8000. WRM now sends the script over the WinRM input stream, so scripts up to 8000 characters run.

## Included from v14.15.1 — AI apps stay connected, and more servers per AI connection

#### Fixed

- **No more "Reconnect" in AI apps while the sign-in is still valid**: when WRM did not answer while the app started the WRM plugin (WRM restarting, the computer just woke up), the plugin offered only its sign-in tool and the app asked you to reconnect. It now keeps offering the WRM tools, connects on the next call and does not ask you to sign in again. Update the Claude plugin to 1.2.5 (or download the Claude Desktop extension again).

#### Changed

- **Up to 1000 servers per AI connection** instead of 50. Administrators can change the limit in the AI connection settings (*Servers per AI connection*).

## Included from v14.15.0 — The AI assistant and MCP on Windows servers

#### Added

- **AI on Windows servers**: switch on *PowerShell remoting for AI (WinRM)* on an existing RDP connection and the AI assistant (AI button on the RDP window) and your AI connections (MCP) work on that Windows server, with the RDP connection's login. HTTP 5985 with NTLM and encrypted messages, or HTTPS 5986.
- **What it can do there**: Event Log, services, disks, processes, network, log folders such as `C:\IR` (list, last lines, text search), a **security and patch review** (build, updates and missing updates, local administrators, firewall, open ports, SMBv1, TLS, RDP NLA, antivirus …) and PowerShell.
- **Same approvals as on SSH**: reading runs directly; anything that changes the server shows you the exact script and runs only after you approve it; destructive scripts are refused.

## Included from v14.14.1 — A wiki with a screenshot of every feature

#### Added

- **[Wiki](https://github.com/vedranius/web-browser-RDM-public/wiki)** in English and Croatian: every help article as a page with a screenshot of the feature it explains, a home page per language, a keyword index, What's new, the comparison with other tools and the quick start. It is rebuilt automatically, screenshots included, whenever the help or the interface changes.

#### Fixed

- *Open it* in Help for an administration tab sometimes showed *Overview* instead of the tab.
- The audit log no longer shows a script error when you switch tabs while it loads.

## Included from v14.14.0 — Built-in help in two languages, and AI that is easier to set up

#### Added

- **Help** (**?** in the top bar, **F1**, or the account menu on phones): 34 articles in English and Croatian, search with or without Croatian letters, the article about the open dialog first, links to the same pages on GitHub.
- **⌖ Pick** a button, dialog, window or area of the screen to see the articles about it and ask the help AI about it.
- **Help AI**: answers from the articles; when you ask it to do something it offers buttons that say exactly what they do, and nothing happens until you press one. Error messages get a **?** that asks Help about the error.
- **🧭 Set up AI**: one page with a light for every step and a button for what is missing.
- **Adding an AI service adds all its models**: after a passing test WRM lists the models the service offers (installed models for Ollama) and adds them; **⟳ Models** refreshes the list later.
- **wrm_help** for AI apps connected over MCP: they read the same help.

## Included from v14.13.0 — One import with a preview for every tool

#### Added

- **Import from another tool** in *Settings → Data*: one dialog for mRemoteNG (XML or CSV), Remote Desktop Manager CSV, RDCMan (`.rdg`), `.rdp` files, MobaXterm, WinSCP, Remmina, OpenSSH config and PuTTY. WRM recognises the file and shows what it would create before anything is saved.
- **Old encrypted mRemoteNG files** (before 2.6) and the Twofish engine are read.

#### Changed

- The same server in two folders of the source is imported into both folders; importing the same file again still creates nothing new.
- A storage rename that overwrites the target sends one S3 request less. The storage guide lists every request and what it costs per provider.

## Included from v14.12.0 — Branch and tag list for Git upgrades, serial and USB devices in the browser

#### Added

- **Git *Upgrade…* lists the branches and tags** of the service's project (tags newest first), so you pick the target instead of typing it; *Enter a custom ref…* still takes any branch or `tag:…`.
- **Serial / USB devices** in *Tools*: connect to an Arduino, ESP32, STM32, Raspberry Pi Pico or a USB-serial adapter plugged into your own computer, with a terminal, saved settings per device and AI prompt helpers. Works in Chrome, Edge and other Chromium browsers over HTTPS or localhost; the data stays in the browser.


## Included from v14.11.9 — Remote desktops no longer hang on "Connecting"

#### Added

- **Copy and paste with the remote desktop like in an RDP client**: copy locally and press Ctrl+V in the remote desktop, or copy there and paste locally. The browser asks once for clipboard permission (HTTPS or localhost).

#### Fixed

- **Remote desktop stuck on "Connecting…"**: when the connection to WRM failed, timed out or closed before the first picture, the window now shows the error with **↻ Reconnect**.
- **guacd that does not answer** (Docker Desktop paused) is reported after 8 seconds, with a hint to resume Docker.
- **A target that never shows a picture** ends after 45 seconds with the address guacd tried, logged as a failed session.
- **Remote desktop pointer in the right place** with a UI size other than 100 % (*Settings → Appearance → Size*), and a sharp picture at that size.

#### Changed

- guacd's errors name the target address WRM used, so a wrong host is visible at once.
- RDP errors such as *Server refused connection* explain what to check: address, firewall, Remote Desktop on, *Security* mode.


## Included from v14.11.8 — One look for the whole team

#### Added

- **📢 Share with everyone**: an administrator publishes a theme from *Settings → Appearance*; every user sees it under *From your organisation*, and it can be made the default.
- **Lock colours to the default theme** (`appearance_lock`, Admin → Policies → Appearance). Accessibility options, fonts and size stay with each user; administrators are not locked.
- **💾 Save changes to this theme** for your own themes.
- **Contrast check** next to the preview with WCAG ratios for text, accent and terminal colours.

#### Changed

- Themes with only some colours fill the rest from Graphite or Daylight.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.8](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.8) asset. Preserve the database and encryption key; nothing is migrated. New settings `appearance_lock` (off) and `appearance_shared_themes` (empty).

[Full changelog](CHANGELOG.md)

## Included from v14.11.7 — Lock now is back in the top bar

#### Fixed

- **🔒 Lock now** is again a one-click icon in the top bar, next to *New Window*, on every screen width. It is still in the account menu too.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.7](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.7) asset. Preserve the database and encryption key; nothing is migrated.

[Full changelog](CHANGELOG.md)

## Included from v14.11.6 — Clipboard and snippets for daily terminal work

#### Added

- **Clipboard entries say where and when**: source connection, age and number of lines.
- **📌 Pin** an entry: it stays on top, is not pushed out by new copies and survives the first *Clear*.
- **⚡ Save as snippet** keeps a copied command on the server; **✕** removes one entry; a filter appears with more than four entries.
- **★ Recently used** snippets on top of the Snippets panel.

#### Changed

- **Paste** types into the focused or last used terminal. Several lines use bracketed paste when the shell supports it, otherwise WRM asks first; dangerous-looking commands always ask.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.6](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.6) asset. Preserve the database and encryption key; nothing is migrated.


## Included from v14.11.5 — Separate permissions for adding and switching tunnels

#### Added

- **Share switch "Operators may add, edit and remove tunnels"** ([#192](https://github.com/vedranius/web-browser-RDM-public/issues/192)), off by default: members with the operator role or higher get **🛠 Edit tunnels…** on a shared SSH connection and may add, change and remove its tunnels. The tunnels stay in the owner's account and must be allowed by the tunnel policies of both the owner and the member.

#### Changed

- The existing switch now reads *Operators may enable and disable (start and stop) tunnels*; its meaning is unchanged. The two switches are independent, so some people can only switch tunnels on and off while others can also add and edit them. Existing shares keep what they allowed.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.5](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.5) asset. Preserve the database and encryption key. One column is added (`share_links.allow_tunnel_edit`, off); an older binary still starts on the database.

[Full changelog](CHANGELOG.md)

## Included from v14.11.4 — AI apps wait for your approval

#### Added

- **AI apps wait for your decision**: when Claude Code, Codex or another AI app stops waiting for a tool call (its own timeout), WRM tells it the request still waits and gives it `wait_for_approval`, so it waits until you approve or deny instead of going on without the step.
- **Approval requests on the desktop**: the WRM PRO plugin shows each approval request as a Windows, macOS or Linux notification, also when no WRM tab is open; a click opens WRM.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.4](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.4) asset. Preserve the database and encryption key; nothing is migrated. Update the WRM PRO Claude plugin to 1.2.4 (or download the Claude Desktop extension again).

[Full changelog](CHANGELOG.md)

## Included from v14.11.3 — AI apps keep their approved access

#### Fixed

- **No early re-approval of AI connections**: the WRM PRO Claude plugin and the Claude Desktop extension asked for a new approval whenever WRM did not answer for a moment (restarting, updating, hanging, or the computer off the network), although the chosen lifetime had not passed. Now only a token WRM refuses leads to a new sign-in; otherwise the AI app is told WRM is unreachable and the bridge reconnects by itself with the saved access.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.3](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.3) asset. Preserve the database and encryption key; nothing is migrated. Update the WRM PRO Claude plugin to 1.2.3 (or download the Claude Desktop extension again); the saved connection stays, so no new sign-in is needed.

[Full changelog](CHANGELOG.md)

## Included from v14.11.2 — Workboard and panels in one place

#### Changed

- **One menu for panels and addons**: the ▤ Workboard menu lists every panel with where it is, so you show, hide, lock and reset the layout where you add addons and arrange the canvas.
- **Tidier top bar**: the separate ▦ Panels button is gone while the Workboard is available, and a locked layout shows 🔒 on the Workboard button.
- **Add to the Workboard** lists the panels next to the addons; a hidden panel comes back with *Show*.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.2](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.2) asset. Preserve the database and encryption key; nothing is migrated.

[Full changelog](CHANGELOG.md)

## Included from v14.11.1 — Your own order in the connection tree

#### Added

- **Drag connections into your order**: drop a connection above or below another one to put it there, or on a connection in another folder to move it into that folder at that place. Each user keeps their own order.
- **Move connection up / down** and **Sort connections here A–Z** in the connection menu, **Sort connections in this folder A–Z** in the folder menu.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.1](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.1) asset. Preserve the database and encryption key; one table (`connection_order`) is added and a previous version still starts on the database.

## Included from v14.11.0 — An interface for every screen

#### Added

- **Account menu** on your avatar: your name and role, *Settings*, *Appearance*, *Shares*, *Lock now* and *Sign out* in one place.
- **Minimise dialogs**: the ▁ button above a big dialog turns it into a chip at the bottom of the screen; click the chip to continue where you left off.
- **Grouped notifications**: repeated messages show a ×N counter and older ones fold into one *more notifications* toast.
- **Tablets get the work area back**: between 761 and 1024 px (a tablet, a narrow laptop or a zoomed-in browser) *Sessions*, *Clipboard*, *Snippets* and the docked AI view slide in from the 🗂 button.

#### Changed

- **The top bar keeps its labels.** Instead of turning every button into a bare icon as soon as one label did not fit, WRM now moves the less used buttons into the labelled **⋯** menu first. A 1920 px screen shows every button with its name again, and a laptop keeps the names of the ones you use most.

#### Fixed

- Top bar buttons no longer overlap on phones.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.11.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.11.0) asset. Preserve the database and encryption key; nothing is migrated.

[Full changelog](CHANGELOG.md)

## Included from v14.7.2 — Shares a team can manage together

#### Added

- **Team management of shares** ([#192](https://github.com/vedranius/web-browser-RDM-public/issues/192)): the share dialog has two new switches, both off by default. *Operators may add and edit connections and folders* lets signed-in members with the operator role or higher edit shared connections and add connections and folders inside the shared folders (right-click a shared connection or folder). *Operators may start and stop tunnels* adds **⇄ Tunnels…** to the share, with *Start* / *Stop* for the tunnels you configured. Guests never get these rights.

#### Security

- Everything members add stays in your account. Members never see or pick your saved secrets, and changing a connection's host or protocol removes its saved password, so it is never sent to a server a member chose. Every change is audited under the member's name.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.7.2](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.7.2) asset. Preserve the database and encryption key; two columns are added to `share_links` and an older binary still starts on the database.

## Included from v14.7.1 — Security fixes, tunnels behind HSTS

#### Added

- **Setup code for a new installation**: until the first account exists, creating the administrator from another computer needs a one-time code that WRM prints to its console/log and writes to `first-admin-setup-code.txt` next to its database. On the WRM host itself (localhost) no code is needed. Before, whoever reached a fresh server first became its administrator.
- **Tunnels behind HSTS** ([#190](https://github.com/vedranius/web-browser-RDM-public/issues/190)): a tunnel on 0.0.0.0 can be opened through an IP address of the WRM host, and *Admin → Policies* can turn HSTS off, so a self-signed web interface behind a tunnel opens in the browser.
- **Security overview** warns about tunnels open to the network; a SOCKS tunnel on 0.0.0.0 is marked as a failure.

#### Fixed

- Two simultaneous first registrations can no longer both become administrators.
- The origin check compares the port, so another service on the WRM host is not trusted as WRM.
- One AI client closing a shared AI session no longer stops the others; `~` in AI paths is expanded reliably under parallel calls.
- Built with Go 1.27.4 (net/http fix GO-2026-6859).

## Included from v14.7.0 — Addons that show your chains

#### Added

- **`chains.read` for addons**: an addon window can now read your [chains](README.md#chains-live-service-chain-monitoring): the checked values, the active scenario and what changed when. WRM keeps checking the chains in the background, so an addon can present a whole system the way your team needs it (a table per environment, a report, an update of a wiki page) without SSH, commands or secrets of its own.
- **Check now** from the addon window, with the same limit as in the Chains window, recorded in the audit log.
- The permission sheet says exactly what the addon may read. Every viewer sees only their own chains, also in a shared instance.
- For addon authors: `wrm.chains()`, `wrm.chain(id)` and `wrm.chainCheck(id)` in `wrm-bridge.js`, and sample chains in `wrm -addon-dev` through `WRM_ADDON_CHAINS`.

## Included from v14.6.3 — Proxies from SSH tunnels, a steady lock screen, log discovery that keeps going

#### Fixed

- **SSH tunnels as proxies** ([#188](https://github.com/vedranius/web-browser-RDM-public/issues/188)): a dynamic tunnel (`-D`) of your connection now shows up in the connection's and folder's **Proxy** list and under *Proxies*. Pick it and WRM makes it a proxy, also when its port is *auto*.
- **Lock screen keeps the keyboard** ([#137](https://github.com/vedranius/web-browser-RDM-public/issues/137)): a terminal reconnecting behind the lock, a click on the page or returning to the tab no longer takes the cursor away from the password field.
- **Log discovery keeps going**: Python virtual environments (also renamed ones such as `venv.bak.2026-07-16`) are skipped, an unreadable or silent folder is skipped with a note, and an open log no longer fails with *Find logs first* after an hour: WRM finds the logs again by itself.

## Included from v14.6.2 — Forgot password and activation by e-mail

#### Forgot password

- **Forgot password?** on the sign-in page: enter your user name or confirmed e-mail address and WRM mails a link that works once, for one hour. The page says the same whether or not an account matched, so it does not reveal who has an account.
- On the link you choose a new password. With two-factor authentication you also enter a code (or a recovery code), so someone who only got into your mailbox cannot change it. Your other sign-ins end and you get a notice by mail.
- Directory and single sign-on accounts never get a link, and nobody does during a lockdown. At the **Enterprise** level administrators cannot use it at all (policy `password_reset_mail`); they reset each other's passwords instead.

#### New accounts

- **Invitations**: when creating a user, enter an e-mail address and tick *Send an invitation*. The user chooses the password through the link (valid three days), which also confirms the address. No more passing temporary passwords around.
- **Open registration with confirmation**: a new account asks for an e-mail address and starts once the link sent to it is opened. Accounts never confirmed are removed after a week.

## Included from v14.6.1 — WRM sends mail

#### Set it up once

- **Admin → E-mail**: pick **Gmail**, **Outlook.com**, **Microsoft 365** or another SMTP server, enter the user name and an app password, the sender and WRM's address, and press *Send a test message*. WRM says what each provider needs (an app password; for Microsoft 365, SMTP AUTH allowed for the mailbox). It works the same for WRM on your own computer and on a server, as long as that machine can reach the mail server.
- The password is stored encrypted and never shown again. Mail waits in a queue and is retried, so a slow mail server never slows WRM down.

#### For every user

- **E-mail address with confirmation**: *Settings → Security → E-mail address* sends a link; the address counts once you open it. Administrators can set addresses in *Admin → Users*, still confirmed by the user.
- **Security notices**: you get a mail when your password is changed or reset (by you, an administrator or on the server), when two-factor authentication is turned on or off, and when a new address is set. Each message is in English and Croatian.

## Included from v14.6.0 — Password reset on the server, protected

Until now anyone who could run WRM on its server could reset any password, the administrator's included, with `wrm -reset-password`, and nobody was told. That is still possible for a person who really needs it, but it can no longer happen quietly.

#### How it is protected

- **By security level** (Admin → Policies → Accounts → *Password reset on the server*):
  - **Alert administrators** (Home): the reset happens at once and every administrator gets a security alert.
  - **Only while WRM is stopped** (Business): the command refuses while WRM is running, so a takeover means a visible outage.
  - **Confirmation** (Enterprise): the command files a request. Another administrator approves it in Admin → Security, or the user confirms it with their own 2FA code (`-reset-code 123456`), or it can be run again after one hour if nobody rejected it.
- **Every reset is reported.** Resets, refused attempts, requests and wrong codes go to every administrator's inbox and notification channels, the audit log and SIEM.
- **AI can't do it.** An AI or MCP session can never run `wrm -reset-password`, `-reset-2fa` or `-lockdown` on a server, even with full access, and a temporary password in its output is masked.

## Included from v14.5.1 — Resizable windows and storage columns

#### Windows

- **Full screen and any size.** The big windows opened from the menus (storages, chains, admin, settings, monitoring and other large dialogs) have a small bar above their top-right corner: ⤢ for full screen, ⤡ back, ↺ for the default size. Drag the bottom-right corner to resize. Each window keeps its size in your browser.

#### Storage browser

- **Columns like a file manager.** Click *Name*, *Size* or *Date* to sort, drag a column border to widen it, and double-click the *Name* border to fit the longest file name. Long names scroll sideways instead of being cut. The storage list and the S3 activity panel can be resized by dragging their edges.
- The search field and the sort list follow the dark theme, and the sort direction arrow shows the real direction.

## Included from v14.5.0 — Chains that recognise your servers

#### A server list that makes sense

- **Servers by folder, with search.** The Chains builder, the AI wizard and the templates list your saved SSH servers by folder with their host and tags. Search by name, host, folder or tag, tick several and add them at once. Quick connections are not listed, a server already in the chain cannot be added twice, and two servers with the same name in different folders are marked.

#### Recognition and suggestions

- **What runs on a server becomes a check with one click.** Right after adding servers, WRM looks at them read-only (services, Docker containers, listening ports and network mounts) and suggests checks. Ports carry their service name, e.g. PostgreSQL (5432). *Add the recommended* takes the usual set.
- **Suggested links.** A network mount from another server of the chain suggests the link between the two. A mount from a host outside the chain suggests adding that host as an outside endpoint.
- **Smart outside endpoints.** Type a URL, `host:port` or a host name, and WRM adds the fitting checks (HTTP and certificate, TCP port, or DNS). Saved HTTP/HTTPS connections can be added from *Web connections*.
- **Test now** in the check dialog runs only that check once, without saving.

#### Fixes

- **WRM no longer freezes while an AI works through MCP.** Every MCP session's live view held its own connection, and over plain HTTP a browser has only six per server for all tabs; at six sessions the page stopped responding. All AI views of a tab now share one connection.
- The builder's fields follow the dark theme, the Croatian confirm count is grammatical, the automatic states are named in your language, and the fields explain themselves.
- The lock button follows a language change. Monitoring cards show the server's name as the title, and the doubled gear icon on *Settings* is gone.

## Included from v14.4.0 — S3 activity and costs, AI in the Chains builder

#### S3 requests you can see

- **Live S3 activity panel** beside the storage browser. It lists every request WRM sends to the bucket, as it happens: the operation, key, answer and duration, and what caused it (you, the background check, a chain, an AI connection). Each operation is counted for today and in total. The panel is shown by default; ✕ or 📡 hides it.
- **Provider picker with request costs** in the storage form: Hetzner, DigitalOcean Spaces, Amazon S3, Backblaze B2, Cloudflare R2, MinIO and Other. Picking one shows whether, in which class and for how much the provider bills each S3 operation WRM uses, quoting and linking the provider's own price page:
  - Hetzner and Backblaze B2 bill none of them;
  - DigitalOcean's price list has no request fee;
  - Amazon S3 bills every request except DELETE;
  - Cloudflare R2 bills two classes after a monthly free allowance.

  The full table is in [docs/STORAGES.md](https://github.com/vedranius/web-browser-RDM-public/blob/v14.4.0/docs/STORAGES.md#what-each-provider-bills).

#### AI in the Chains builder

- **🤖 AI on a chain or draft.** Say what to add, change or check. The AI reads the chain and its last results and writes a draft. A change to a chain waits as *Changes for …* until you press **Apply changes**; the chain keeps its id and history.
- **Test once** runs a draft's checks a single time and shows the results on the diagram, without saving.
- **New tools.** WRM's AI panel gets `chain_get` and `chain_test`, and `chain_draft` can change an existing chain. MCP clients get the same four tools behind the new opt-in **`chains`** scope: an administrator adds it to the allowed scopes, then a user enables it on an AI connection.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.4.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.4.0) asset. Preserve the database and encryption key. Two columns are added (`storages.provider`, `chain_drafts.base_chain_id`); an older binary still starts on the database.

[Full changelog](CHANGELOG.md)

## Included from v14.3.2 — Edit and remove storages, fewer S3 requests

A bug-fix release for the storage section: a saved storage can be edited and removed again, and WRM sends fewer background requests to the bucket.

#### Fixed

- **Edit and remove a storage.** Each storage in the list has a ✎ (edit) and a 🗑 (remove) button, and the open storage has *Edit* in the toolbar. The storage form also has *Remove storage*. Before this release the form could only be opened for a new storage. After saving, the open storage uses its new permissions straight away, and on a phone the list sits above the files.

#### Changed

- **Fewer background S3 requests.** The background bucket check (one `HEAD` per storage) runs every 15 minutes instead of 5; `storage_check_minutes` changes it and `0` turns it off. A chain's storage check asks the bucket at most every 5 minutes (`chain_storage_check_s`) instead of on every 30-second poll.
- **Renaming a storage or changing its permissions sends no S3 request**, so it works while the endpoint is down. Changes to the endpoint, region, bucket, prefix or keys are still checked against the bucket.
- [docs/STORAGES.md](docs/STORAGES.md) lists every S3 request WRM sends per action. Hetzner Object Storage and DigitalOcean Spaces Standard do not bill API requests.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.3.2](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.3.2) asset. Preserve the database and encryption key. No database change; two new settings, `storage_check_minutes` and `chain_storage_check_s`.

[Full changelog](CHANGELOG.md)

## Included from v14.3.1 — Log reads and MCP responsiveness

A small bug-fix release for two problems seen in daily use: the AI refusing an ordinary log file, and WRM becoming unreachable while Claude's MCP connection works in parallel with several browser tabs.

#### Fixed

- **A log glob is not a private key.** `follower.log*` (and other ordinary log globs) was refused as a PuTTY private key because it could theoretically expand to `follower.log.ppk`. Extension-only rules now apply to explicit paths; `server.ppk`, `.key`, `.p12` and `.pfx` files are still refused.
- **WRM stays reachable with parallel MCP calls and several tabs.** The database pool grew from 8 to 32 connections with idle expiry, and connection/folder lists load their labels in one query instead of one per row. Eight MCP tool calls plus browser tabs could previously hold every connection in a nested lookup, leaving the UI waiting until a service restart; closing tabs is no longer needed.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.3.1](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.3.1) asset. Preserve the database and encryption key. No database or setting change.

[Full changelog](CHANGELOG.md)

## Included from v14.3.0 — Complete storage folders, no share links, and the Chains fix

A storage folder is now loaded and counted completely, the browser gets search, sorting and bulk actions, the public S3 share links are removed for security, and the Chains wizard no longer fails with four or more servers.

#### Storage browser

- **The whole folder, not the first page.** The window follows every S3 continuation token, shows the running count while loading, then the total object and folder count and size with "all objects in this folder are shown"; above a 100-page safety limit it offers *Load more*.
- **Search, sort, select.** Search filters the complete folder ("showing X of Y"), sort by name, size or date ascending/descending, select-all and bulk delete work on the visible selection, and *Copy path* copies an object key.
- **Test connection before saving** checks the endpoint, bucket and keys from the add form (`POST /api/storages/test`); it no longer needs a saved storage.

#### Removed: S3 share links

- The `Share` button, `GET/POST /api/storages/{id}/shares`, `DELETE .../shares/{id}` and the public `/s3/{token}` page are gone. Links created by an older version stop working; storage access always needs a signed-in account with the storage's permissions. The unused `storage_shares` table may remain and can be dropped.

#### Fixed

- **Chains wizard with four or more servers** no longer fails with "check id must be 1-40 characters" or "too many rules in one list": ids are shortened with a collision suffix, and a large all-checks-OK state is nested in groups of 20.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.3.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.3.0) asset. Preserve the database and encryption key. No database or setting change; existing storages and chains are unchanged, but old share links no longer work.

[Full changelog](CHANGELOG.md)

## Included from v14.2.0 — Chains you can build, with an AI that reads the servers

Chains leaves JSON behind: a guided builder, a workflow-like diagram and a wizard that inspects the chosen servers before the assistant drafts anything. A storage is no longer required.

#### New: the guided builder

- *New chain* offers **Build with AI**, **Build step by step**, templates and advanced JSON. The guided editor picks servers, storages and outside services from the saved connections, adds checks with a form for each catalog type, connects nodes and edits states (scenarios) with a condition editor; *Normal / Backup / Degraded* can be generated.
- Drag from a node's connector dot to another node to create a link, or use *Connect to…* in the node panel (also on touch). The toolbar adds a node or a link; the node panel adds/removes checks; nodes and links can be deleted in place. The same works on AI drafts before approval.
- Scenario rules are shown as sentences, not JSON, and custom rules are preserved when the editor opens.

#### The AI wizard discovers the system first

- Pick servers (storages optional) and, if you want, describe the system. WRM runs one fixed, read-only discovery per server: OS, running non-system services, Docker containers, listening ports and network/object-storage mounts (rclone, s3fs, NFS, CIFS, SSHFS). The facts are shown in the wizard and given to the assistant, which uses real service names, ports and mounts as check targets.
- No AI provider, or an answer that fails validation, is not a dead end: the same facts build a deterministic starter.
- `POST /api/chains/ai-draft` and `POST /api/chains/discover` are the new endpoints; drafts can be edited with `PUT /api/chains/drafts/{id}`.

#### No storage required, nothing attached

- A chain of servers is complete on its own. Templates leave an unpicked storage node out, and the wizard accepts zero storages.
- A discovered network/object-storage mount becomes a `mount` check on its server; when the source names a reachable host, an outside endpoint with a DNS check is added. WRM does not mount it, does not create a storage entry, never asks for its credentials and never uses a `storage_id` for it. Storage nodes remain only for storages you already saved.

#### Security

- Discovery is fixed text over the selected connections, read-only and bounded: names, ports and mount points only — no file contents, environment variables or credentials.
- Every node must use a connection or storage the caller owns; the AI answer passes the same `validateChain` and facts are treated as untrusted data in the prompt.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.2.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.2.0) asset. Preserve the database and encryption key. No database or setting change; existing chains and the v14.1.0 tables are unchanged.

[Full changelog](CHANGELOG.md)

## Included from v14.1.0 — Chains: live monitoring, a live diagram and an AI builder

Chains is a new core section: WRM watches a whole working system instead of single servers, draws it as a live diagram, and the built-in assistant can draft the chain from your description. Everything is additive; upgrading from v14.0.0 keeps the database and the encryption key.

#### New: Chains

- **A chain** is the set of servers, storages and outside endpoints that form one system (for example ingest → transcoding → content → CDN, with a primary and a backup path). It holds nodes (saved SSH connections, storages, outside endpoints), checks per node from a fixed catalog, links (data, read, write, failover, dependency) and scenarios: ordered rules over the results, the first match being the active path.
- **Read-only checks, nothing installed:** systemd unit and timer, Docker container, process count, listening port, file and its age, file count in a directory, one configuration value (INI, JSON, YAML, env, `key = value` or a regular expression), mount (rw/ro), crontab line and WRM's monitoring state — all in one SSH round trip per server. From WRM: DNS (optional resolver), TCP, HTTP(S) status or a JSON value, TLS expiry, and a storage's bucket or its newest object under a prefix.
- **Background checks** every `interval_s` (default 30 s, minimum 15 s) using the same slots as monitoring. A change counts only after `confirm` sightings, so flapping does not notify; up to 2000 changes are kept per chain.
- **Live diagram:** automatic layout with positions saved when you drag a node; servers as boxes, storages as buckets, outside endpoints as pills; animated flows coloured by a check or node; a link's `scenarios` list shows the backup path idle; a scenario band over time; node and link details with check history; zoom, fit and pan; *Check now*.
- **Starter templates:** one service, and a primary + backup path with a bucket and a CDN.
- **Notifications:** `chain.scenario_changed`, `chain.check_changed`, `chain.node_down` and `chain.node_up` through the existing channels and Workboard; `chain_changed` refreshes an open window.
- **AI builder:** describe the system in WRM's assistant. `chain_status` shows your chains, connections, storages and the check catalog; `chain_draft` writes a validated draft using catalog checks and only your own connections and storages. A draft is not monitored and starts nothing: it appears under *Drafts from the AI* in Chains, opens on the same diagram, and you approve it with *Create chain* (or discard it). One draft per assistant session, audited as `chain.drafted`.

#### Security

- Nothing is installed on a server and a chain can never run a command: the check script is fixed text and parameters reach it as data.
- A chain can use only its owner's connections and storages, configuration keys that look like secrets are refused, and only extracted values are kept.
- A draft is validated again when it is approved, and a draft cannot add a check type, a foreign connection or a command. The builder tools are available only in WRM's built-in assistant.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.1.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.1.0) asset. Preserve the database and encryption key. Three tables are added (`chains`, `chain_samples`, `chain_drafts`); an older binary still starts on the database. The **Chains** button appears in the top bar (kill switch `chains_enabled`, default interval `chain_interval_s`). AI connection scopes do not change.

[Full changelog](CHANGELOG.md)

## Included from v14.0.0 — Storages, and everything since v13.14.10

One combined release of the parallel work: a new product area, its release review, and the security and reliability work of v13.14.11.

#### New: Storages (S3)

- S3-compatible object storage (Hetzner Object Storage, DigitalOcean Spaces, Amazon S3, MinIO, Backblaze B2) as a section of its own, next to the servers. Each storage is confined to a prefix; its secret is encrypted at rest and never returned; a self-signed endpoint is trusted only by its pinned SHA-256 fingerprint.
- Browse, download, preview images and play video with a subtitle track; edit small text objects (JSON, configuration, subtitles up to 2 MB) with BOM and line endings kept and a conflict check.
- Write, upload and delete are allowed per storage; a delete needs an explicit confirmation and step-up where the security level asks for it. Every change is audited.
- Read-only, expiring, revocable share links to one prefix; `storage.down` / `storage.up` notifications; export and import.
- AI connections reach storages only through the opt-in scopes `storage_read`, `storage_write` and `storage_delete`; changes need the automatic mode.

#### Fixed in the release review

- Test connection on a saved storage, saving a storage with a prefix-scoped key, renaming objects and server-side encryption on AWS, and the 2 MB editor limit.
- The storage share page, download names, egress checks and the kill switch were hardened, and an AI connection in the ask mode can no longer change a storage without an approval.

#### Security and reliability (from v13.14.11)

- Share links keep bearer tokens out of URLs (HttpOnly cookie per share) and are validated before collaboration mode opens.
- Saved connection credentials stay bound to their destination; AI approvals are rechecked before they run; MFA checks are atomic; MCP OAuth consent needs an explicit start, and grant edits need step-up.
- Outbound requests and addon channels are tighter; Windows recursive-delete bypasses are blocked for the AI; network tool audit entries no longer hold credentials.
- Claude MCP reconnects after a WRM restart, AI access lists have *Select all*, pending AI approvals raise desktop notifications, and file, tunnel, session and folder actions report failures.

#### Maintenance

- `pkg/sftp` 1.13.12, `modernc.org/sqlite` 1.61.0, updated CI actions, container base `node:26-alpine3.22`; the nightly ZAP scan signs in again.

#### Next

- **Chains**: live monitoring of a whole service chain (servers, storage, configuration and the active path) with an interactive diagram and notifications, built from a workflow described to WRM's AI. Accepted in the roadmap; not part of this release.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.0.0](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.0.0) asset. Preserve the existing database and encryption key. Two tables are added (an older binary still starts on the database). To let an AI connection use a storage, add the storage scopes to `ai_mcp_scopes` and then to that connection.

[Full changelog](CHANGELOG.md)

## Included from v13.14.11 — secure shares and reliable AI connections

- Claude MCP reconnects after a WRM service restart, preserving its saved authorization and server selections.
- AI connection consent lists include Select all, with individual server deselection.
- Share links keep bearer tokens out of request URLs, use per-share HttpOnly cookies, and validate access before entering collaboration mode.
- Security hardening covers saved credentials in connection tests, approval rechecks, MFA, MCP OAuth consent, outbound requests, addon channels, Windows destructive commands, and network audit logs.
- Pending AI approvals raise desktop notifications that link to the matching approval.
- File, tunnel, session, and folder actions report request failures clearly.
