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

## Included from v14.63.8 - the security audit, published

v14.63.7 was never published, so this is the first version with its fixes. They are listed below.

#### Upgrade

Use WRM's update action or replace the executable/container with the matching [v14.63.8](https://github.com/vedranius/web-browser-RDM-public/releases/tag/v14.63.8) download. Two new database columns, no new settings. **If you use shared Git sources, LDAP or single sign-on, read [UPGRADING](docs/UPGRADING.md) first.**

[Full changelog](CHANGELOG.md)

## Included from v14.63.7 - fixes of the security audit for accounts, Git, tunnels and shares

#### Security

- **Shared Git sources** must be accepted and chosen in your Git settings before a deployment uses them. **Members: do this after the update.**
- **Deployments to production** (`env:prod`) need the typed environment name in all Git and Medium ways.
- **LDAP or OIDC turned off** ends the access of the people who can sign in only through it. WRM refuses changes that leave no administrator who can sign in.
- **New recovery codes** need the second factor, not only the password.
- **Tunnels:** requests WRM makes itself no longer enter the local tunnel of another user.
- **Recordings** that were changed afterwards are refused.

## Included from v14.63.6 - the AI guard closes gaps in read-only mode

#### Security

- **AI assistant and MCP:** in read-only and ask mode some commands that run a program or change something went without an approval (for example `tar If "program" x.tar -t` or `docker --version rm -f web`). **Update if you use the AI assistant or MCP.**
- Variables and environments of processes that may hold secrets are no longer shown without a question.
- The profile *AI rookie* refuses deleting commands however they are written.
- In automatic mode, `cd /srv/app && make build` asks although `make build` is allowed: use `make -C /srv/app build`.

## Included from v14.63.5 - a first start that fails cleanly

#### Fixed

- **First start:** the administrator account and the chosen limits (who may reach WRM, security level) are stored together or not at all. Before, a database error could leave WRM open to every address although an allowlist had been chosen. If you installed WRM while its database had trouble, check *Admin panel → Security*.
- When only the sign-in after it fails, WRM says that the account exists. There is no need to install again.
- The first password must be as long as the chosen security level asks.

## Included from v14.63.4 - the Share dialog as a tree

#### Changed

- **Share dialog:** folders and connections are one tree, sorted by name. Open the folder you need and choose all of it, a subfolder or single connections (#209).

#### Fixed

- Notices that a recording passed its size limit once more reach the audit log in their order.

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

Earlier versions are in the [full changelog](CHANGELOG.md).
