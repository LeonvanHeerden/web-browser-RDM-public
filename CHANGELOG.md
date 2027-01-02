## [14.65.0] - 2027-01-02

Sudo access, stored per connection and granted per account.

### Added

- **Sudo access.** An administrator can give an account the *sudo access* permission (Users → 🔑 Sudo access, or the field when creating or editing the account); administrators always have it. On connections an account owns, the connection dialog then shows a **Sudo** box:
  - **Sudo password:** the connection's *current password* (login+password connections), a *specific password* encrypted at rest and never sent to the browser, or *no password* for servers whose sudo does not ask (`NOPASSWD`).
  - **Facilities that may use sudo**, each on or off: AI assistant commands, the terminal (shows a hint when a command says it needs root), security checks (the WRM SSH CA helper), software installations (systemd units during a Git workspace install), system changes (service restarts after a Git deploy) and monitoring checks.
  - **Operating system family** (Linux, macOS, FreeBSD, Windows, or Auto): the terminal hint recognises the "needs root" messages of that family, including the localized "a password is required" message of `sudo`. With Auto, WRM reads the family from the server when the terminal connects. On Windows sudo is never used.
  The file manager uses the stored data for privileged file operations (like `chmod` on a file the user does not own) while sudo is on. The server re-checks the permission on every request, audits every change and every use, and the specific password leaves the server only in an export that carries secrets for a connection that is not locked at that moment; an import restores sudo settings only for an importer that has sudo access and skips invalid ones.
- Help article *Sudo access* in English and Croatian, and a `sudo` flag in the session payload the UI reads.

### Security

- The stored sudo password is never typed into a terminal. The terminal no longer answers password prompts, so a program on the server that prints a sudo-like prompt cannot make WRM send the password.
- WRM's own sudo flows send the password to `sudo` alone, and only when `sudo` asks for it. A script no longer receives the password on its standard input when sudo needs no password (NOPASSWD or a cached ticket).

### Fixed

- A stop that runs over its time limit is always written to the log. When the last steps ended at once while the first ones were stuck, the line was sometimes missing.

### Database

- New table `connection_sudo` (one row per connection, removed with the connection) and new column `users.sudo_access`. Additive only; the previous version still starts on the new database.

## [14.63.8] - 2027-01-02

v14.63.7 has a tag but no download: its release notes were longer than GitHub accepts. This version brings everything of v14.63.7, without another change to WRM.

### Changed

- `RELEASE_NOTES.md` holds the latest versions only; all versions are in this changelog. CI checks the length before a merge.

### Database

- As v14.63.7: two new columns, added at the first start. No new settings.

## [14.63.7] - 2027-01-02

The second part of the security audit: sign-in, tunnels, Git, shares, recordings and the release itself. The first part is v14.63.6.

### Security

- **Git, shared sources:** whoever shared a Git source with you decided what your next deployment from it ran, without you agreeing. A shared source now has to be accepted first, and is used only when your Git settings name it. Another address asks again. **Members of shared sources: accept the source and choose it in the Git settings.**
- **Git, production:** environment and Medium deployments, upgrades and rollbacks to servers tagged `env:prod` need the typed environment name, also when the environment has another name.
- **Git on servers:** temporary files have names nobody can guess and are never opened through a link that another user of the server made. Bundles have a limit for the unpacked size (1 GB, 200,000 entries). Copying a file from another installation does not follow links.
- **Second factor:** new recovery codes need a code from the authenticator app, an unused recovery code or a passkey, not only the password. A sign-in that waits for its second factor ends when the access of the account ends. A break-glass account cannot turn off its last second factor.
- **LDAP or OIDC turned off or removed:** the people who can sign in only through it lose their access, including AI connections. Before, sessions from LDAP went on.
- **No lockout:** WRM refuses a change after which no administrator could sign in: turning a provider off or on, the policy for local sign-in, making an account break-glass that has no WRM password, and disabling, demoting, stopping or deleting the last one.
- **Tunnels:** requests WRM makes itself (chain checks, storages, NetBox, Git servers and CI, network tools, BMC, Zabbix, AI providers, addons) no longer enter the local tunnel of another user.
- **First start:** a web page that points its own host name at this computer (DNS rebinding) cannot register the first administrator without the setup code.
- **Recordings** that were changed after the session are refused, with the audit entry `recording.integrity_failed`.
- **Shares:** a role given earlier in a room no longer outlives the role a member gets later. The list shows the role each person really has. Letting more people use a saved credential needs a confirmation. Subfolders made by members follow the depth limit.
- **Guests** cannot use the name of an account without the mark `(guest)`, or hide characters in their name.
- **Accounts:** the link in a confirmation mail no longer opens an account that an administrator stopped. SCIM refuses an `active` it cannot read, and keeps the state when it is left out.
- **Password reset on the server:** a request (`confirm`) is used once and ends after 24 hours.
- **Addons:** a personal addon that an administrator turns off stays off when its owner updates it at the same moment. Paths with `..;` are refused. Only real WebSocket connections are without the limits of a request.
- **Other:** artifact feeds stop with the account. The owner of a session sees only their own audit entries of it. Cells of CSV exports cannot start a formula through an address, and `WRM_TRUST_PROXY=1` takes only real addresses from the headers.
- **Releases:** a release is built only from a version on `main`, and the signed checksums come from the run that built the files.

### Database

- Two new columns (`git_relay_members.accepted`, `users.access_epoch`), added at the first start. No new settings. The previous version still starts on the database.
- Tests: `v14637_auth_test.go`, `v14637_git_test.go`, `v14637_net_test.go`, `v14637_share_test.go` and others.

## [14.63.6] - 2027-01-02

The first part of a new security audit: what the AI assistant and MCP clients may run without a question.

### Security

- **AI and MCP, read-only and ask mode:** some commands that run a program or change something counted as reading and ran without an approval, because an option that only reads stood next to them. **Update if you use the AI assistant or MCP.**
  - `tar If "program" x.tar -t` ran the program.
  - `docker --version rm -f web` (also podman and nerdctl) ran the command after `--version`.
  - `ip netns add x -V`, `ip route del … -V` and others changed the network, with a root login.
  - `awk` with a function called by name (`@f()`, gawk) split over two lines could run a program.
  - `unzip a.zip -x -l` unpacked the archive.
  - `"$\` with `(command)"` on the next line ran the command: the shell joins the two lines before it reads them.
  - `uniq a 12>/dev/null` wrote a file `12`, and `date … 010112002030>/dev/null` could set the clock: only one digit before `>` is a descriptor for every shell.
  - A wildcard in the value of an option (`awk -v x=*`, `sed -e s,a*,b,`) could bring in a program from the names of files that somebody had prepared.
  - `uniq` and `xxd` with a wildcard, and `xxd file -p`, could write a file.
  - `kubectl -A events delete …` and `zypper -p … install`: the options before the subcommand hid what runs.
- **Secrets:** no longer shown without a question are environments of processes (`ps -ax -ue`), single variables by value (`awk` ENVIRON, `jq`/`yq` env, `Get-Content env:`, templates of `docker inspect` and `kubectl`), secret files whose name is hidden by `$[…]` inside double quotes, by a quote in `[…]`, by a line break or by a control character, files such as `.env` that `grep .*` reads, files that `bzgrep` takes from the value of an option, and the words of a file that `rpm -qp` cannot read.
- `docker compose -f` with a file on another machine, the network files of gawk (`/inet/tcp/…`) and `Win32_PingStatus` ask first.
- A command with control characters is refused in every mode, because neither WRM nor the person who approves it sees what runs.
- **Redaction** also finds a secret whose name and value stand apart: `name: DB_PASSWORD` with `value: …` below it (Kubernetes), JSON, CSV and the table of `Get-ChildItem env:`.
- **Automatic mode:** after a `cd`, a command that runs what the folder holds (`./deploy.sh`, `make build`) asks, because the allow list meant another folder. Use a full path such as `make -C /srv/app build`. A pattern that allows every argument (`docker *`) works as before, except for programs of the folder itself (`./tool.sh *`).
- **AI rookie profile:** "never deletes" also holds for quoted words and for options before the verb (`kubectl -n prod delete`).

### Changed

- `docker inspect` and `systemctl show` without named properties ask when their output goes to `awk`, `sed` or `cut`, because that can show a variable without its name. `docker inspect -f`, `jq '.[0].State'` and `systemctl show -p` need no question.
- The AI asks for a few harmless spellings too: options of `kubectl` and `zypper` other than the namespace, context and similar ones belong after the subcommand (`kubectl get pods -A`), options of `xxd` before the file, and `awk` and `sed` scripts and values of options with a wildcard need quotes.

### Database

- No schema change and no new settings.
- Tests: `v14636_ai_test.go`.

## [14.63.5] - 2027-01-01

The first start of WRM when the database fails.

### Fixed

- **First start:** the administrator account, the installation profile, the access mode with its allowlist and the security level are stored in one transaction. Before, the account came first and errors of the rest were ignored: WRM answered that all was well, but could be reachable from every address at the level *Home* although an allowlist and *Business* had been chosen. Now nothing is stored when something fails, and the same form with the same setup code can be sent again.
- When the answer of the database to the last step is lost, WRM looks whether the account was stored and then applies the limits, in the background if it has to. What the administrator has changed meanwhile stays.
- When the account was created and only the sign-in after it failed, the first-run screen says so and offers the sign-in. Before, it showed "Server error", and another attempt ended with "Registration is disabled", as if WRM had to be installed again.
- The first password must be as long as the chosen security level asks (12 characters at *Business*, 14 at *Enterprise*).
- An unknown security level or an allowlist that is too long is refused with the reason.
- A sign-in that fails because the session cannot be stored answers 503 with the reason instead of "Server error".
- A stop that runs over its time limit is always written to the log. When the last steps ended at once while the first ones were stuck, the line was sometimes missing.

### Database

- No schema change and no new settings.
- Tests: `v14635_first_admin_test.go`, `tools/test-first-run.js`.

## [14.63.4] - 2026-12-25

The last part of the changes for shares (#209).

### Changed

- **Share dialog:** folders and connections are one tree with the folder icons, sorted as in the other lists, instead of all folders and then all connections. Folders start closed, except those that hold something chosen. A chosen folder shows that everything in it, also its subfolders, is part of the share; a folder with something chosen in it has a half-ticked box.

### Fixed

- Escape in the Share dialog asks before it throws away ticked folders and connections.
- The Share dialog follows folders and connections that change while it is open.
- Notices that a recording passed its size limit once more reach the audit log in their order.

### Database

- No schema change and no new settings.
- Tests: `tools/test-share-picker.js`.

## [14.63.3] - 2026-12-25

v14.63.2 was tagged but never published: its last tests found the fault below. Everything in its section comes with this version.

### Fixed

- **"Database is locked" during a flood of audit entries, with SQLite.** Entries that were written one after the other took the write lock back at once, and a setting, a sign-in or a backup could wait for ten seconds and then fail. There is now a short break after every 0.3 seconds of such writing, so that other writes get their turn. No entry is left out, and the entries keep their order.

### Security

- **MCP:** requests from a foreign web page (`Origin`) to the registration and token addresses are recorded at most five times a minute for each address, as at `/mcp`. Without an account anybody could fill the audit log there when MCP is on.

### Tests

- Tests that write audit entries in the background stop with their test, also when it fails.

## [14.63.2] - 2026-12-25 (not published)

The low findings of the review of v14.59.0, its open suspicions (all eight were real), and what trials against real servers and three more reviews found.

### Added

- **Trials against real servers**, repeated every week and in pull requests that touch those parts (workflow *Real systems*): OpenLDAP, Samba Active Directory, MinIO, Vault, an AWS KMS emulator, syslog-ng, xrdp, VNC, Telnet, Redfish and IPMI simulators, OpenSSH, guacd 1.6, three WRM nodes on PostgreSQL, and WinRM on Windows Server.
- **Limits for personal addons:** `addon_personal_max` (25 for each user) and `addon_personal_mb` (256 MB for each user).
- **Active Directory:** the primary group of an account ("Domain Users") counts for the rules. Somebody whose password is right but has expired, or whose account is disabled, has expired or may not sign in at this hour, reads that reason.
- **VNC:** *Clipboard text* (character set) and *Check its up/down status regularly* in the remote desktop options.
- **Storages:** an empty folder can be deleted.
- **Vault:** *Used by* names also the BMCs and proxies that use a login. Such a login can no longer be deleted or rotated by mistake.
- An alert when an identity provider ends the last active administrator, and when a recording reaches its size limit.
- `HTTP_PROXY`, `HTTPS_PROXY` and `NO_PROXY` reach the Bitwarden CLI. A runtime that an earlier version of WRM prepared goes on working; an administrator sees **Prepare again**.

### Changed

- **VNC servers are not checked for their status** unless the connection asks for it. TigerVNC counts a check as a failed sign-in and after five of them refuses everybody from the address of WRM.
- **LDAP group base:** groups outside of it give no roles or teams any more, also when they come from `memberOf`. They still count as the way to a group inside. A directory that cuts its answer off at a size limit refuses the sign-in instead of leaving groups out.
- **Recordings at `recording_max_mb`:** at the level Home the recording ends, and the person in the session and the administrators hear of it. At Business and Enterprise it goes on in the same file, with an alert.
- **SCIM** answers 409 when a request would leave no active administrator, instead of reporting success.
- **Imports** of connections are stored completely or not at all. Before the first write WRM checks the limits (20,000 connections), and it names what it could not take.
- **Self-signed certificate:** valid for two years and renewed by itself 30 days before its end. Own certificate files are read again when they change, without a restart.
- Copying a connection makes the copy at the server in one step, with its tunnels and options.

### Fixed

- **"Database is locked" with SQLite** when several people saved at the same moment. Transactions now wait for each other.
- **Directory sign-in:** a wrong password of the service account, a server that is down or an answer that breaks off no longer counts as a wrong password of the person. One directory that is down does not stop the others, and one slow answer does not stop the regular check of all accounts after it. Groups with a comma in their name, POSIX groups next to `memberOf`, and an account name that was given to a new person work.
- **Remote desktops:** `@`, `€`, `[` and other AltGr characters arrive on Windows, letters such as `č` and `ž` arrive in VNC, a closed window ends the session in guacd, and errors say what went wrong.
- **Git deployment:** updates of several hundred files no longer stop at the backup, files whose names begin with a dash are copied, and when the connection breaks in the middle, WRM signs in again for the rollback.
- **Downloads from storages** that break off are not taken for whole files, gzip objects arrive as they are stored, and copies of large objects may take their time.
- **Audit export:** a syslog server that ends the connection at a long message no longer hides the loss of what follows. The JSON file keeps no half line after a full disk. Sentinel and Elasticsearch get smaller packages when they refuse a large one.
- **Tunnels** pass on the rest of the data after one side has finished sending. *Running* is shown only while the tunnel listens, and saving tunnels reports what was not stored.
- **File work** follows a changed jump host or proxy at once.
- **AI on Windows servers:** *Stop* also ends the command on the server. Commands at the same moment share one SSH login and wait when the server is at its `MaxSessions`. Text files without a byte order mark are read as what they are, UTF-8 or the ANSI code page of the server: letters such as č, ć, š, đ and ž came out as wrong characters. Warnings, verbose messages and what a program writes to its error output are part of the answer. The error text and the help name the rights an account needs: a local administrator, or *Read* and *Execute* from `winrm configSDDL default`; the group *Remote Management Users* is not enough.
- **Lists that could not be loaded** no longer look empty: the access inbox and the steps of an AI session say so and try again.
- **AI in automatic mode with `*`:** a sensitive file (private keys, `.env`, `/etc/wireguard` …) also asks when `find`, `grep -r`, `rg`, `xargs`, `sh -c` or `$(…)` reads it. Until now only a command that named it directly asked.
- **AI:** `find … -exec` with a program that only reads (`grep`, `cat`, `ls`, checksums) is no longer refused as destructive in folders such as `/etc`, nor a plain `find … -exec chmod` or `chown` below `/srv`, `/opt`, `/home` and `/var/www`. The rest of the line may then only read.
- **Bitwarden:** the sign-in form keeps what you typed while the runtime is prepared, and says when its state cannot be read.
- **Unsaved text:** pressing **Copy** in a dialog no longer counts as saving it.
- **AI answers** that a provider cut off are not run as commands, and refusals are shown as such.
- **Typed text** in dialogs is not lost: Escape and a click next to the dialog ask first. A double click on **Save** saves once. Escape in the password question means **Cancel**, and **Save** works again afterwards.
- **Sign-out** without a connection says that you are still signed in. The window of an organisation sign-in closes by itself.
- **Imports:** SSH configurations with several names in a line, `ProxyJump` and comments; mRemoteNG files with quotation marks; PuTTY proxies. The import of a WRM export names connections that were stored without their proxy, and keeps monitoring switched off where it was.
- **Tables (CSV, Excel)** with more than 20,000 rows are refused with a message. Before, the rest was left out without a word.
- **Addons:** removed addons that a local program offers do not come back by themselves; changes to an app's settings do not overwrite each other; a database error no longer empties the server list of an app; the history of checks shows the newest points; a new port of an app counts at once.
- **Notifications:** Slack, Teams and Discord channels can be edited without entering their address again.
- **Chains, Medium, OIDC:** a draft that changed since you saw it is not approved; a file that cannot be read is not shown as deleted; a manually chosen connection that leads to another server stops the deployment until you confirm it; a new OIDC token that could not be stored is stored later.

### Security

- **AI on Windows servers could read a file through a link.** `win_files` refuses a path that goes through a symbolic link or junction, but looked only at the file and the folder it is in: a link further up passed, and a search in a folder read files that are links themselves. The checks for sensitive files saw only the name in front of them. The whole path counts now. Somebody must have been able to make such a link on the server. Up to v14.63.1.
- **AI in read-only and ask mode could change a server with `find -- …`.** WRM took what follows `--` for file names, but `find` still reads actions there. `find -- . -exec <program> \;` and `find -- . -fprint <file>` therefore counted as reading and ran without a question; deletes were refused by another check. Affected are v14.54.0 to v14.63.1 when AI or MCP is on. Such a command is no longer taken for a read: read-only mode refuses it, ask mode asks.
- **AI deletes that `find` feeds** (`find … | xargs rm`, `rm $(find …)`, loops over what `find` prints, also inside `sh -c` and `ssh`) are refused in system folders, in `/var/log` and in a whole home folder, as `find … -delete` is. In the folders of applications and users (`/srv`, `/opt`, `/home`, `/var/www`) and in a folder that WRM cannot tell they ask, also with `*`. In `/tmp` they run.
- **AI and unusual commands:** checking a command of a few thousand characters full of wildcards, brackets or `-exec` could keep WRM busy for minutes. It takes about a second now. WRM asks when there is too much to check, and refuses more than 24 actions of `find` in one line.
- **AI lookups:** `dig`, `nslookup`, `host`, `ping`, `Resolve-DnsName`, `openssl s_client` and similar commands ask first when they name a DNS server outside your network, or a name that is unusually long or looks encoded: a name can carry data out. So do `openssl`, `dnf`, `yum` and `docker search` when they would fetch from an address.
- **AI and storages:** what an assistant reads from a storage has its secrets hidden, like files on servers.
- **Addons:** the approval for an assistant shows what the addon may do and counts only for that version. An addon app cannot open a raw connection through WRM's proxy. An invalid path in a manifest could end WRM. An archive from the community index must be the addon that the index names. A draft that changed since you looked at it is not installed.
- **Import of a WRM export** asks for the password confirmation when its proxies use logins of the vault, like the proxy dialog.
- **Two administrators** who remove each other at the same moment: one of them stays.
- **Memory:** small LDAP answers and YAML files with aliases can no longer fill it.
- **Hidden links in terminals** ask before they open, and stay closed where links are not allowed.
- **NetBox:** the token is sent only over HTTPS or inside your network, and not to another address of a page list.
- **Bitwarden CLI** is installed from a list of packages with fixed versions and checksums.
- **Community addons** can be downloaded from the new address of GitHub releases.

### Removed

- `handover.md`, `docs/SECURITY-PLAN-2026-12.md` and `docs/ROADMAP-FIXES.md`: everything in them is done. ROADMAP.md has what is agreed and not built yet.

### Database

- New table `addon_blocks`; new columns `addon_http_grants.scope`, `addons_personal.size`, `medium_server_links.leads_to`. The previous version still starts on the database.
- New settings `addon_personal_max` and `addon_personal_mb`.
- API: `GET /api/bitwarden/runtime` (state of the runtime, without starting the CLI).
- Tests: `v14632_*_test.go`, `real_*_test.go` with `tools/real-systems/`, `tools/test-dialogs.js`, `tools/test-directory-sign-in.js`, `tools/test-desktop-keys.js`, `tools/test-real-desktop.js`, `tools/test-mcpb-bridge.js`.

## [14.63.1] - 2026-12-24

The medium findings of the review of v14.59.0 (approvals, secrets, the service installer, FTP, Git runs, sign-in, Excel, the admin panel), and what seven further reviews of the fixes found.

### Fixed

- **An edited approval ran the original command** when the request had passed to "later" while it was being edited. What you approve is what runs. A changed command or file is checked again by the same rules as one that the assistant wrote; what WRM blocks is refused and the request stays open.
- **The output of a command approved later is kept** when the AI app stopped waiting while it ran, so the assistant does not ask for the same command again. An approved command also runs when the app stops waiting within five seconds of the approval; it is not cut off, and the app finds the output when it repeats the call.
- **MCP calls that wait for an approval** no longer take the places of other calls. Each user has 8 calls that work at once and 32 with those that wait; everybody together 32.
- **`-install-service` over an installed service** replaced `wrm.env` and lost `ENCRYPTION_KEY`, `DB_URL`, HTTPS and `WRM_*` settings. They stay now, together with what the terminal sets, and the earlier file is kept as `wrm.env.old`. A trial database in the current folder does not take the place of the one of the service. With another `-data-dir` the data of the installed service comes along. An interrupted installation can be repeated. While WRM still runs on the database, the installer refuses, also when that WRM does nothing at the moment. It also refuses when a link leads to a disk that is not mounted, instead of installing an empty WRM, and does not mix old change files next to a link into the database.
- **Delete the old copies** deletes only what was copied, and not, for example, recordings that were already at the new place.
- **FTP and FTPS uploads:** a file that is too large, refused or cut off no longer deletes the file that was there. Renaming does not replace another file. An upload goes on when the server had closed the connection meanwhile.
- **Git updates with a restart at a set time:** the restart runs only after its update has succeeded, waits for one that takes longer, and is skipped when the update changed nothing.
- **Linking an account to an LDAP directory** is refused when the rules of the directory would shut the account out or take its administrator role. `wrm -reset-password` also removes the link, so the new password works.
- **Saving a connection** stores all of it or nothing. A change that ended with an error (for example notes that were too long) could already have changed the address, without an audit entry.
- **Admin panel:** a tab whose answer comes late no longer covers the one opened after it, and every tab says when WRM does not answer.
- **Sign-in page:** the cursor no longer jumps to the user name while somebody already types the password, so Enter signs in.
- **Phones:** the ✦ AI button no longer pushes *New window* over the lock, and approval cards no longer cover the approval inbox.
- **Excel import:** a formula that makes a text such as `007` keeps it.
- A data race when an AI session was ended during a request.

### Security

- **Approval inside an AI app:** a change that is too long for the app's question (over 6000 characters) can only be approved in WRM, where all of it is shown. Before, the rest was cut off without a note.
- **Secrets in what an assistant reads:** `printenv NAME` of a secret, `settings.xml` of Maven, `gradle.properties`, `wpa_supplicant.conf`, `sssd.conf` and similar files ask first. Hidden in output and in the audit log now also: `SMTP_PWD=` and similar names, values split by colours, passwords in XML and in connection strings, the lines of a key printed by `env`, and passwords given as options (`mysql -p…`, `sshpass -p`, `redis-cli -a`, `docker login -p`, `chpasswd`, `echo … | sudo passwd`, `IDENTIFIED BY`). `NOPASSWD:` in sudoers, small numbers such as `key_length = 32` and passed Go tests stay readable.
- **Service installer:** it runs as root or administrator in folders that another account may write to. It no longer follows links of other accounts there, copies a file only when every account that chose it, also the owner of a folder in between, may hand it over, prepares the copy of the database in a folder that only root can open, and refuses to use a folder of the system (such as `/etc` or `/var/lib`) as the data folder. Links inside copied folders come along when they stay in the folder; others are named in the output.
- **Excel import:** a workbook of 61 KB could take 4 GB of memory. It is read part by part with limits: 128 MB unpacked, 2 million cells, 32 MB of text.
- **Git webhooks:** requests to hooks that do not exist left memory behind; now nothing the sender makes up is remembered.
- **Planned Git runs** are bound to the server that was chosen. When somebody changes the address or the way of the connection, the run stops with a message.

### Added

- `-service-new-settings` with `-install-service` sets the settings of an earlier installation aside instead of keeping them.

### Database

- No schema change and no new settings.
- Tests: `v14592_fixes_test.go`, `v14592_service_test.go`, `ftp_files_test.go`, `tools/test-admin-tabs.js`, `tools/test-mcp-cards.js`.

## [14.63.0] - 2026-12-24

Passkeys (#286).

### Added

- **Passkeys** (WebAuthn) in *Settings → Security*: Windows Hello, Touch ID, Face ID, Android, a phone next to the computer, password managers and FIDO2 security keys.
  - Sign in without a password. The device must check the person (fingerprint, face or its PIN), so this counts as 2FA.
  - Second step after the password or a directory sign-in, next to the authenticator app.
  - Unlock the screen lock and confirm step-up actions.
- Policies `passkeys`, `passkey_login` (`passwordless`, `second_factor`, `off`) and `passkey_synced`.
- Mail notices when a passkey is added or removed; audit entries `auth.passkey_added`, `auth.passkey_removed`, `auth.passkey_renamed`, `auth.passkey_add_failed`, `auth.passkey_counter`.
- Help article *Passkeys*.

### Changed

- *Reset two-factor* of an administrator and `wrm -reset-2fa` also remove passkeys. Resetting a password says when the account has passkeys.
- Where 2FA is required, a passkey is enough as the second factor.

### Security

- A PIN alone never signs in. A passkey works only on the exact address where it was added, an answer counts once, and a counter that goes back is refused.
- A session that signed in with only the password can set up the first second factor of an account, but no longer add one next to a factor that was set up in the meantime. Other sessions that wait for this setup end.
- Directory accounts (LDAP) are looked up at each sign-in with a passkey, including their groups, role and teams.

### Database

- New tables `passkeys` and `passkey_used`, new column `users.webauthn_handle`. The previous version still starts on the database; it does not know passkeys.
- Tests: `v14630_passkeys_test.go`, `tools/test-passkeys.js`.

## [14.62.0] - 2026-12-24

Reports for audits and incidents (#287).

### Added

- **Admin → Reports**, for administrators and security auditors. Tables on the page, each as a CSV file, and the whole report for printing or saving as PDF.
  - **Inventory:** accounts with their role, status, ways to sign in and teams; where they are signed in now; who can open which connection, through which share or team and whether an approval is needed; the names of SSH keys, vault credentials and proxies each person can use.
  - **User activity:** time per server, sessions with links to their recordings, file transfers, edited files, AI sessions and audit entries of one user in a period.
  - **Incident:** the same for up to 200 chosen connections, with who can open them now. Deleted users and connections can be chosen while something about them is kept.
- `GET /api/admin/reports/options`, `…/inventory`, `…/activity`, `…/incident`, with `format=csv&section=…`. Every report and export is audited (`admin.report`, `admin.report_export`).

### Changed

- The audit entry of a deleted connection refers to that connection and has its protocol.

### Security

- Reports contain no passwords, keys, tokens, file contents or differences.
- The audit entry for opening a web interface no longer has the part of the address after `?` or `#`, which can hold a token.

### Database

- No schema change and no new settings.
- Tests: `v14620_reports_test.go`, `tools/test-reports.js`.

## [14.61.0] - 2026-12-24

Shared connections open in the same dialog as your own (#209).

### Added

- **The connection dialog for shared connections.** Members whom the owner lets edit get the owner's dialog: folder path, colour and icon, tags, jump host, login, notes and the full tunnel editor with templates. They log in with a password or a pasted private key of their own. The owner's saved logins, proxies, monitoring, out-of-band management and remote desktop options are not shown.
- A member can choose a jump host, but only a connection of the same share. A jump host outside the share stays as it is and is not named.
- Members with only *add and edit tunnels* get the same tunnel editor and nothing else.
- `/api/share-team/{share}/connections`: `label`, `auth_method` (`PASSWORD` or `KEY`), `private_key` and `jump_id`; the answer has `label`, `jump_choice`, `jump_hidden` and `login_removed`.

### Changed

- WRM says so when a change by a member removed the saved login.
- A member's change sends only the changed fields, so it no longer writes back what the owner changed meanwhile.
- Running tunnels of a shared connection restart after a member changed it, as after a change by the owner.

### Fixed

- Tunnels that could not be loaded cannot be edited; until now saving replaced the whole list.
- The help said that Shares is in the top bar; it is in the menu under your user name (#208).

### Security

- A member's change of the way to a server (jump host, or a folder with another default) removes the saved login, unless WRM knows the host key of that server.
- A member cannot make a route that sends the password of the owner's proxy or management controller through a jump host.
- Changing the address of a jump host now also needs the confirmation (owner) or is refused (member) when only a proxy password or a management controller login goes through it.
- A member can no longer change the device of a shared serial connection.

### Database

- No schema change and no new settings.
- Tests: `v14610_share_dialog_test.go`, `tools/test-share-dialog.js`.

## [14.60.1] - 2026-12-24

Fixes from a review of the whole code of v14.59.0: its four high findings and everything found while checking the fixes. The medium and low findings follow in the next versions.

### Fixed

- **Git deployment and symbolic links.** An installation folder that is a symbolic link was read as empty: an update wrote over its files without a backup, and a rollback deleted them. WRM now follows the link of the folder itself. Linked files and files in linked folders inside it are shown as *behind a link* and are never replaced, and an update never touches a file that the scan did not see. Installing into an existing folder backs up files in folders that the scan skips. A rollback leaves a file alone when its backup is missing.
- **Credential rotation could lose the new password.** It is stored in the vault as pending before the first server gets it. When the vault cannot be written, nothing is changed. When the connection breaks while a password is being changed, WRM finds out which one the server accepts, and keeps both when neither answer is possible. The password cannot be edited or deleted while a rotation runs.
- **The command palette (Ctrl+K) listed nothing** since v14.30.0.
- WRM ended itself when a key path was only `~`, when an ignore pattern of Medium had a backward range such as `[z-a]*`, or when a command for the AI guard was a wrapper without its command (`nice -n`). A fault in one tool call of the assistant no longer ends WRM.
- Very long command lines (100 KB) kept the AI guard busy for up to a minute; now it takes about a second.

### Security

- **AI guard in automatic mode with `*`:** some destructive commands ran without a question. The guard now also reads commands after `then`, `do`, `else` and `!`, in quoted scripts, functions, `trap` and `alias`, and behind more programs that start another one. It follows `cd`, `pushd`, `env -C` and `sudo -D`. New rules: `relative_delete` (a delete that depends on the current directory: asks), `network_down` (asks), `system_sync` (`rsync --delete` below system folders: asks). `iptables` and `nft` flushes, more PowerShell forms and every starting point of `find` are covered.
- **Deny lists of a session** also hold when the guard asks about a command, and *Files it must not change* now covers deleting, moving and changing the rights of a listed file, also after `cd` and behind wrappers.

### Changed

- `mv` into `/opt`, `/srv`, `/usr/local`, `/home`, `/mnt` and `/media`, and cleaning up `/var/tmp` with `find`, are no longer refused.

### Database

- No schema change and no new settings.
- Tests: `v14591_fixes_test.go` (with two fuzz tests), `tools/test-smoke.js`. A new CI job, *UI in a browser*, starts WRM and runs all browser tests; a release waits for it.

## [14.60.0] - 2026-12-24

Requests from users: monitoring for many servers (#292), sorted lists (#229) and the first part of the changes for shares (#209).

### Added

- **Monitoring by folder.** A folder filter (with subfolders) and *Monitored only*, which this browser remembers. The server lists of Monitoring and of the log viewer are grouped by folder.
- **Map** in Monitoring: folders, connections and what they go through (jump hosts, proxies). It shows the connection settings and changes nothing.
- **Monitoring panel** next to the terminals: monitored servers by folder with state, CPU, memory and the fullest disk. Hidden until it is shown.
- **Monitoring section in the connection dialog:** on or off and the interval, with a button for limits, checks and log alerts. Off for a new connection.
- *Edit connection* on every monitoring card.
- Shared connections show the owner's icons and colours, and 🔀 when they have tunnels that you may use.
- `GET /api/monitoring?enabled=1`.

### Changed

- The longest monitoring interval is 24 hours (was 1 hour).
- Pickers of connections and folders are sorted by the text they show: folder path first, then the name, with numbers in counting order (`web2` before `web10`).
- The folders of a share start closed and stay as you left them until the page is reloaded; a search opens the ones with matches.
- *Tunnels…* on a shared connection lists the tunnels of that connection, with a button for all tunnels of the share.

### Fixed

- Saving a connection while another one is opened no longer closes the second dialog or writes tunnels into the wrong connection.
- The tunnel list of a share did not name the connection of a tunnel.
- Importing an old encrypted mRemoteNG file without its master password could, in about 1 of 256 cases, end with an XML error instead of asking for the password.

### Database

- No schema change and no new settings.
- Tests: `v14600_monitoring_view_test.go`, `tools/test-monitoring.js`, `tools/test-monitoring-view.js`.

## [14.59.0] - 2026-12-23

WRM makes the copies itself that administrators had to remember before, and on Windows it installs itself in protected folders after a confirmation.

### Added

- **Copy before every upgrade.** The first start of another version copies the SQLite database and its encryption key to `<database>.copies/` before it changes anything, whatever way the program was replaced. The last three copies stay. A key that is kept elsewhere on purpose (`ENCRYPTION_KEY`, a key file outside the data folder, a key store) is not copied.
- **Recovery file.** *Admin → Backups → Save the recovery file…* downloads the database and the encryption key in one file, locked with a random password that is shown once and that WRM does not keep. It asks for a fresh confirmation, is audited, and the other administrators are told. Not offered with a key store or when *Allow export of passwords & keys* is off.
- **Windows: WRM installs itself in its own folders.** When it runs from a folder that others can write to, WRM says so after an upgrade and names the new places: the program in `C:\Program Files\WRM`, database, key, addons and recordings in `C:\ProgramData\WRM`, which only SYSTEM and administrators can open. After a confirmation it moves there, checks the new installation and starts it; when something fails it goes on in the old place. The update dialog offers the same together with an update. The old files stay until an administrator deletes them with one button. A recordings or addon folder that is a link is not copied; WRM names it.
- The Security page has a new check, *Copy outside this computer*.
- `wrm -restore` and `wrm -restore-test` accept a recovery file (they ask for its password) and a folder with a copy from before an upgrade.

### Changed

- `-install-service` also takes addons, their drafts and tools, session recordings, the copies and WRM's own certificate along to the new data folder, on every system. Until now they stayed in the old one.
- Windows: `-install-service` lets the installed program check the copied data before it starts the service, takes everything back when something fails, and copies the firewall rules of the old program.

### Security

- On Windows an installation in a user's folder let every program of that user replace WRM or read its database and key. The move closes that.

### Database

- No schema change and no new settings.
- Tests: `v1459_copies_test.go`, `service_move_windows_test.go` (moves a real service in CI), `tools/test-safety.js`.

## [14.58.0] - 2026-12-23

Fixes from the final independent audit of the whole code (access, data and operation, robustness and page): nothing critical, 3 high, 13 medium and 25 low findings.

### Added

- Just-in-time access: approvers see the active access of others in *Access approvals* and can end it, approve for a shorter time, and add a note that the requester receives. Requesters see and cancel their waiting requests in the account menu.
- Just-in-time access rules: choose the connection, folder, tag and owner by name. The preview also shows other connections that a rule protects because they lead to the same servers.
- A provisioning client (SCIM) belongs to a sign-in provider.
- Alerts when a session could not be recorded, and when the SIEM never takes an entry.
- `wrm -new-encryption-key` for an installation whose key is lost for good. `-install-service` prints the commands for the guides. WRM names unknown `WRM_…` variables at the start.
- The *Storages* window shows administrators the number of a storage, for `WRM_FILE_STORAGE_ID` and `WRM_BACKUP_STORAGE_ID`.

### Changed

- **Auditors can only read.** Their own account settings stay open to them.
- **WRM does not start without the encryption key of its database**, or with another one, instead of making a new key. It names the file it expects.
- **Business and Enterprise refuse sessions that cannot be recorded.** A break-glass administrator gets in, with an alert.
- A tunnel to a protected server needs just-in-time access, also when it runs over another server.
- Requests for just-in-time access that nobody decides expire after 7 days.
- A second WRM on the same SQLite database does not start (lock file `<database>.lock`).
- `/healthz` and the page say when the disk of the database is full.
- When the server of an addon app cannot be reached, users see a general text; administrators and the owner of the connection see the cause.

### Fixed

- **Many requests at the same moment could stop the whole WRM for good (SQLite):** lists that ask the database again while reading waited for each other. WRM also ends within 45 seconds when it is stopped and something does not answer.
- **SSH CA: after *Rotate key*, logins with WRM certificates stopped working** on servers that knew only the old key. WRM now offers a certificate of the old key too, until it is retired, and *Test login* says when a server still needs it.
- **After a restore onto an installed service WRM started with the wrong encryption key.** The restore sets a foreign key file aside, names the path that counts, and the database knows which key it needs.
- Files that were being moved between storages could be lost when the connection to PostgreSQL broke at the wrong moment.
- SSH CA: the install helper reported success although sshd did not use the setting. It now asks sshd, leaves a server alone that already trusts another CA, and never writes a configuration that did not fit into the temporary folder.
- Starting WRM a second time on the same SQLite database disturbed the sessions, recordings and backups of the running one.
- SIEM over syslog with TLS: entries were skipped when the server refused the client certificate. Elastic: one entry that is never accepted no longer stops the export.
- S3 file manager: an object could be replaced when the storage did not answer whether it exists. Many files share connections to the storage. A write whose answer was lost no longer ends with "already exists".
- Just-in-time access: the question before a decision was hidden behind the approvals window, and active access was missing in the account menu.
- Phone: *Just-in-time access*, *SSH CA* and *Security policies* fit the screen. Connection tree: the name is shown before the address. Help: numbered steps keep their numbers.
- `stepUpPaths` of an addon with a final `*` had no effect.
- Documentation: commands and paths that did not exist, and dead links; a link check runs with every build (`tools/check-links.js`).

### Security

- Auditors could change things over some API paths, among them power commands and logins on their own servers; one gate now refuses everything that is not reading or their own account.
- Windows, panels and assistant tools of addon apps, chain discovery and the logins of the SSH CA could reach a server protected by just-in-time access without access.
- Backups are only written as new objects (`If-None-Match`), and the guide no longer trusts the date in their path.
- An account made by provisioning could be taken over by the first sign-in at a second provider. WRM refuses that sign-in now, and does not make a second account that provisioning would not end.
- Sign-ins of assistants (OAuth) belong to the browser that started them and end with a password or 2FA reset.
- Running tunnels and serial consoles end when their user loses the right to them.
- Addon apps on their own address obey the access mode; headers with underscores and unusual spellings of a path no longer get around checks.
- SSH CA: the KRL revokes a retired CA key itself.
- Windows service: the data folder belongs to the administrators, also when somebody else made it first. The start also warns when others may read the data.
- Self-update installs only the release that was asked for.
- A release that is published late no longer takes the place of a newer one as the latest version.
- GitHub webhook deliveries cannot be replayed under a new delivery ID; more cloud metadata addresses are blocked; more files that usually hold secrets need an approval before an assistant may read them, also in a recursive search through their folder.

### Database

- Additive: `scim_clients.provider_id`. No new settings.
- Tests: `v1458_*_test.go`, `tools/test-access-requests.js`, `tools/test-help-lists.js`.

## [14.57.0] - 2026-12-23

### Added

- **Several WRM servers on one PostgreSQL database** (access platform plan A5b, optional): `WRM_NODE`, `WRM_NODE_LISTEN` and `WRM_NODE_ADDRESS`. The nodes stand behind a load balancer. When one fails, its users stay signed in and go on at another one; open terminals and desktops of the failed node end. Nothing changes without `WRM_NODE`.
- **Admin panel → Nodes**: which nodes run, which one leads, what runs on each, and variables that are not the same everywhere (names only). Auditors can read it.
- *Admin panel → Overview* lists the terminals, desktops, rooms and tunnels of all nodes with the name of the node, and ends a terminal wherever it runs.
- Nodes speak with each other over TLS 1.3; each accepts only the certificates that are stored for the others, signed with the encryption key.
- Background work (status checks, notifications, backups, cleanup) runs on one node at a time. Failed sign-ins, lockdown, sign-outs and withdrawn rights hold on every node.
- An order for a node that does not answer (stop this, end that session) is repeated until it arrives. The administrator sees `nodes_not_reached`, and it is in the audit log.
- Security page and `wrm doctor`: checks for several nodes (settings that differ, recordings on the disk of one node, the audit export file).
- `GET /api/admin/nodes`, `DELETE /api/admin/nodes/{name}`; audit actions `cluster.leader` and `cluster.node_removed`.
- Guide [docs/NODES.md](docs/NODES.md) with examples for HAProxy, nginx and Docker Compose; help article *Several WRM servers* (English and Croatian).

### Changed

- When WRM stops, it tells its pages first (WebSocket code 1012), so terminals and rooms connect again as soon as it is back.
- The sign-in page tries again when WRM answers slowly, instead of showing an error.
- Requests to addon apps without a sign-in leave nothing in memory.

### Fixed

- An e-mail or webhook is claimed before it is sent, so it is not sent again after a database outage.
- A terminal session without a recording keeps the time when it ended.
- Medium jobs of a disabled user stop within 30 seconds.

### Security

- A node that alone loses the database ends its sessions after 45 seconds, because it can no longer see withdrawn rights. After every lost connection it checks the encryption key and the version again, and stops when they no longer fit.
- A node with another encryption key, a version that does not fit (the first two numbers must be the same) or a name that is already in use does not start and says why.

### Database

- New tables `cluster_nodes`, `cluster_homes`, `cluster_files` and `cluster_drafts`, used only with `WRM_NODE`; a `node` column in the tables of sessions and jobs, and `holder` in `notify_pending`.
- Tests: `v1457_*_test.go`, `tools/test-nodes.js`.

## [14.56.0] - 2026-12-23

### Added

- **PostgreSQL instead of the SQLite file** (access platform plan A5a, optional): `DB_URL=postgres://wrm@db.example.com:5432/wrm` with `DB_PASSWORD_FILE`. PostgreSQL 14 or newer. SQLite stays the default and nothing changes without `DB_URL`. WRM still runs on one server at a time.
- WRM connects only over TLS with a certificate that is valid for the server's name (`sslmode=verify-full`), or through a Unix socket. `WRM_DB_INSECURE=1` accepts less and is a serious finding.
- `wrm -migrate-to-postgres` copies a SQLite database into an empty PostgreSQL database in one transaction and compares row counts, a checksum of every table and the audit log. The SQLite file is not changed. `wrm -export-db FILE` copies the other way.
- Protected backups, restore, restore tests, `-rotate-encryption-key`, `-keystore-wrap`, `-rotation-list` and `wrm doctor` work with PostgreSQL. A backup holds a SQLite file, so a restore test needs no PostgreSQL.
- Security page: *Connection to the PostgreSQL database* (`db_tls`) and *Rights of WRM's database account* (`db_superuser`).
- A second WRM on the same PostgreSQL database waits a minute for the first one to stop, then ends with a message. It reads and changes nothing before that.
- WRM uses only the primary server of a PostgreSQL cluster and refuses a connection pool in transaction mode. A connection that falls silent blocks for a minute at most, and WRM recovers by itself when the network is back.
- Help article *WRM on a PostgreSQL database* (English and Croatian) and [docs/POSTGRESQL.md](docs/POSTGRESQL.md).

### Security

These apply to SQLite as well, for example on a full or failing disk:

- **A database that does not answer decides nothing.** A policy, access rule, route, option, recording level or host key that cannot be read is no longer replaced by a weaker default or by "unknown": the action is refused with `503`. An active lockdown stays, a changed host key is not accepted as a new host, no second account is created for a person from a directory, and nobody gets administrator rights.
- Disabling or deleting an account, a lockdown, a revoked AI connection, a ban and a sign-out report an error when the database could not store them. Before, WRM could report success. Open sessions are ended either way.
- Terminals, desktops and AI sessions that could not be listed or recorded are refused. Before, they went on without a recording.
- Audit entries, session ends, recordings, file transfers and file edits that the database does not take wait in memory (10,000 at most) and are stored in order when it works again; the `AUDIT` line is in the program log at once. `security.audit_lost` and an alert say when some are lost.
- WRM does not start when it cannot read its settings or its server secret (it retries for 30 seconds). Before, it started with the default policies.
- Programs started for Medium builds see no `PG…` environment variable.

### Changed

- When the database cannot be read, WRM answers `503` instead of `401`, and a sign-in is not reported as a wrong password. A short outage no longer signs people out or revokes AI connections; the page says that it is trying again.
- Exports and lists that cannot be read completely answer `503` instead of a short file or list.
- Creating or changing a share is stored completely or not at all. A user id that does not exist answers `404`.
- Large SCIM groups are changed in steps of 200 people.
- Commands such as `wrm -lockdown` no longer end AI sessions, model downloads and Medium activities of the running server.
- `NUL` characters and bytes that are not UTF-8 are replaced before an audit entry is signed and stored, so its hash fits in both databases.

### Fixed

- `wrm -env-file FILE doctor` started a server instead of the diagnostics.
- A database that did not answer for a moment could give the installation a new server secret or a new backup folder, delete the only stored copy of an addon, raise settings kept as a deviation, or replace the Git catalog by one service.
- "Always" tunnels start again after a database failure.
- The LDAP synchronisation no longer crashes when a directory cannot be reached.
- The share editor no longer removes people or servers after an incomplete read.

### Database

- No schema change with SQLite.
- Tests: `v1456_*_test.go`; the whole Go suite also runs on PostgreSQL 14 and 18 in CI.

## [14.55.0] - 2026-12-23

### Added

- **File storage** (*Admin → File storage*, access platform plan A5c): session recordings, addons and addon drafts can live in an S3-compatible storage instead of on the disk of the WRM server. Every file is encrypted before the upload with a key of its own, and the storage sees only random names, sizes and times. Off by default; settings `file_storage`, `file_storage_id`, `file_storage_prefix`.
- A local file is removed only after the uploaded copy was read back, decrypted and compared. Recording never waits for the storage: while it is down, sessions go on and the files wait on the local disk.
- Moving existing files to the storage and back to the local disk, with progress; it continues after a restart.
- A changed, shortened or exchanged file is refused, audited (`file_storage.integrity_failed`) and raises an alert. New notification event `file_storage.failed`, new posture check *File storage*, new addon error `E_FILE_STORAGE` (503).
- `WRM_FILE_STORAGE=local` for a test copy or a standby server with a copy of the database: it reads files from the storage and never uploads or deletes there.
- Help article *File storage* (English and Croatian) and [docs/FILE-STORAGE.md](docs/FILE-STORAGE.md).

### Changed

- A storage that holds files of WRM cannot be removed until they are moved.
- The rotation list names the keys of stored files as content, because they open nothing outside WRM.

### Fixed

- The button in the help article about backups opens *Admin → Backups*.

### Database

- New table `file_objects`. A previous version starts on the database; move the files back to the local disk first, because it cannot read them from the storage.
- Tests: `v1455_file_storage_test.go`.

## [14.54.0] - 2026-12-23

This version fixes what two security audits of the whole code and two reviews of the fixes found. Every fix has a test.

### Security

- **Withdrawn access ends everything it opened,** on every path: terminals, desktops, file transfers, tunnels, shared sessions, AI sessions and addon app connections. That includes a password or 2FA reset, sign-out, an expired sign-in and an expired share. A login that is still running when the access is withdrawn opens nothing, and WRM checks everything that is open again every 30 seconds. Shares of a disabled user pause.
- **Just-in-time access rules protect the server, not one connection to it:** copies, quick connections, other names and spellings of the address, its management controller (BMC), a protected jump host, imports, environment plans and pipelines need a grant too. With several rules the strictest terms apply, a grant for a tag or folder answers only rules with that tag or folder, and rules that cannot be read refuse access. Tunnels with the start *Always* wait for the grant.
- **Saved passwords stay with their address.** A saved password or token follows a changed address or route only after a confirmation, unless the server was proven before by its host key. A shared vault password is sent only through jump hosts, proxies, tunnels and RD Gateways that its host list names. A host key first seen on a user's own route counts only for that user, and replacing a known host key asks for the confirmation. Showing, exporting or rotating a secret that a protected connection uses needs access to that connection.
- **Sign-in:** passwords and codes are counted before they are checked, so guesses at the same time cannot overtake the limit. Wrong confirmations are counted per sign-in session, and too many end it; a stranger who locks an account at the sign-in page no longer stops its owner from confirming. A confirmation through a directory needs proof that the person signed in just now (`auth_time`). An unreadable database no longer makes a registration the first one. Reset and invitation links end when the password or the address changes another way. The screen lock covers every route, and setting up 2FA asks for a confirmation.
- **Audit log:** its start and end are signed, so removed newest entries or a replaced log are found, reported and raise an alert. Secrets inside nested details are redacted. A weak or publicly known `ENCRYPTION_KEY` is reported.
- **AI:** commands run without a question only when every option is known to be reading, on Linux, macOS, BSD and in PowerShell, and they run in `/bin/sh` whatever the login shell is. Typographic quotes can no longer hide PowerShell code, git repositories whose configuration names programs ask first, and a chain test cannot give away a value from a protected file. Repeated blocked commands turn AI off for that user and not for everybody.
- **Files:** a hostile server can no longer write outside the chosen folder during a copy between servers or put `..` into a ZIP download. Names from servers and repositories cannot run script in the log viewer, the Git workspace and similar lists. Addon files and storage objects opened as a page run no script.
- **Remote desktop:** guacd 1.6.0 instead of 1.5.5 (CVE-2024-35164), pinned by digest. New RDP connections check the certificate of the server or its RD Gateway and never fall back to the old RDP security. Desktops cannot lead into another user's tunnel, to a cloud metadata service or to guacd itself. Files exchanged in RDP sessions are deleted from guacd's machine.
- **Network:** ping, traceroute, IPMI and Serial-over-LAN use exactly the address that was checked, and the list behind `public_only` is complete. The TURN relay reaches no other service on the WRM server. Programs that WRM starts no longer inherit its secrets.
- **Voice:** a participant muted by a moderator can no longer unmute themselves.
- Updating, rolling back and restarting WRM, teams, a user's AI profile and installing OpenCode need the confirmation when `require_step_up` is on. So does an installation from Git that writes a vault password into a file on a server.

### Added

- Directory sign-in: *Accept a confirmation without a sign-in time* per provider, shown in *Test sign-in* and in the security posture. It is on for providers that exist at the update.
- Security posture: RDP connections that accept any certificate, the sign-in time of directories, a weak `ENCRYPTION_KEY`, and device trust that counts every way to sign in.
- Host lists of vault credentials accept a port (`bastion.example.com:22`).

### Changed

- The RDP option *Accept the server certificate* is now *Accept any certificate (no check)*. It is off for new, imported and quick connections; existing connections keep their choice.
- An upload or copy over a file of up to 16 MB keeps the file and replaces its content, so single files mounted into containers, hard links, ACLs and SELinux labels stay.
- WRM's own guacd container (Windows, macOS) is updated automatically when no desktop is open, also when Docker starts after WRM. `wrm -setup-guacd` does not close open desktops without `-force`.
- Docker Compose: guacd listens on 127.0.0.1 only, and files of an RDP session go after 7 days without a change.
- Changing the address, tags or folder of a protected connection, duplicating it and deleting it need access. Administrators are exempt.
- "Files the AI must not read" (`ai_read_deny_paths`) also applies to PowerShell.
- Storage objects other than pictures, PDF, audio, video and plain text are downloaded instead of shown.
- `wrm -reset-password` keeps a disabled account disabled, except an administrator when no other one is active.

### Fixed

- Deleting a link to a folder emptied the folder it points to.
- A copy between servers onto itself, or one that failed, destroyed the file; a copy could delete a file that had the name of a folder.
- Addon panels could not load their own style sheets, scripts and pictures.
- Share members can start the owner's tunnels when the share allows it; until now WRM always refused.
- *Reason required* of the first access rule was ignored when another rule also covered the connection.
- Uploads to storages, WinSCP imports and addon imports over 1 MB were refused.
- A new password was stored even when the old sign-ins could not be ended, and deleting a user reported success after an error.
- Policy, security and teams pages show the names of all settings instead of raw keys.
- Timeouts of programs that leave a process behind now hold, and folders nested without an end no longer fill the memory.
- The connection dialog kept options of the RDP connection opened before it.

### Database

- New columns `access_requests.target`, `known_hosts.route`, `oidc_providers.accept_no_auth_time` and `oidc_providers.auth_time_seen`. A previous version starts on the database.
- Tests: `v1454_*_test.go`.

## [14.53.0] - 2026-12-22

Plan A3c of `docs/ACCESS-PLATFORM-PLAN-2026-12.md`: disaster recovery and the rotation list.

### Added
- **Rotation list:** `wrm -rotation-list [-format csv|json]` and `GET /api/admin/rotation-list` (administrator, step-up, audited as `security.rotation_list`) name every secret WRM stores: kind, owner, where it is valid, the connections that use it, the last change and how to replace it, sorted by how far it reaches. Values never appear. The command only reads the database, also of a stopped WRM or a restored copy, and works without the encryption key. Encrypted values without a name of their own are counted as `other`, so a new kind of secret cannot be left out silently.
- **After an incident:** the lockdown card on the Security page and the dialog after a lockdown link the new help article *After an incident* (en/hr) and the rotation list (CSV, JSON).
- **`docs/DISASTER-RECOVERY.md`:** a warm standby (preparation, restore on demand or on a schedule, switch, way back) and the complete runbook after a compromise.

### Changed
- `wrm -rotate-encryption-key` also renews the secret that signs short-lived tokens. The next start makes a new one.

### Fixed
- **False tampering alarm in the audit log, second part.** `wrm -lockdown on|off` signed its audit entry without the key of the installation, so *Verify integrity* (and the Security page) reported *this entry was changed*. The command now signs with that key. Entries that versions before v14.49.0 linked or signed wrongly are recognised, accepted and counted (`weak`); anything else that does not fit is still reported.
- The dialogs after a lockdown and after *Stop user* showed the internal name of one line (Medium deploys).
- `wrm -lockdown` still works when the encryption key cannot be read, for example while the key store is out of reach. The entry then has no signature, and the integrity check says so.

### Tests
- `remote-manager/v1453_rotation_list_test.go`: one secret of every kind with values that must not appear in JSON or CSV, unknown columns, older databases, access and step-up, CSV cells that a spreadsheet would run, and the audit chain with a second writer and with the entries of older versions.

## [14.52.0] - 2026-12-22

Plan A3b of `docs/ACCESS-PLATFORM-PLAN-2026-12.md`: the encryption key in an external key store, and key rotation.

### Added
- **Key store (`WRM_KEYSTORE`):** the key that encrypts stored passwords, private keys and tokens can be wrapped by **HashiCorp Vault transit** (`vault-transit`), **Azure Key Vault** (`azure-keyvault`) or **AWS KMS** (`aws-kms`). Only the wrapped key is on the disk (`encryption.key.wrapped`); at every start the key store unwraps it into memory. TLS is always verified, redirects are not followed, and logins (AppRole, token, managed identity, client secret, AWS roles or keys) are read from files or the environment and never logged. Without a key from the key store WRM does **not** start; there is no fallback.
- **`wrm -keystore-wrap`** moves an installation to the key store. It wraps the present key, checks that the key store gives it back, and changes nothing when something fails. No secret is encrypted again, and WRM never deletes the plain key: the command, `wrm doctor` and the Security page say where it still is.
- **`wrm -rotate-encryption-key`** (WRM stopped) makes a new key and encrypts every stored secret with it, in all tables and in the encrypted files next to the database, in one transaction. An interrupted run is finished at the next start. The previous key stays next to the new one as `….old-<id>`.
- The audit log stays verifiable across a rotation: every signing key is accepted only for the entries of its own time. The rotation itself is the entry `security.key_rotated`.
- **Protected backups** of an installation with a key store carry the wrapped key. `-restore` and `-restore-test` open it with the key store (`WRM_KEYSTORE…` variables), and the plain key does not reach the disk. A restore of a backup from before a rotation finds the earlier key kept in the data directory.
- Help article *Key store and encryption key* (en/hr) with least-privilege policies for the three key stores.

### Changed
- **Security posture `encryption_key`** shows where the key is: key store, environment, environment file of the service, separate file or next to the database. On **Enterprise** a plain key on the server is a warning wherever it lies, and a plain key left next to a key store is a warning on Business and Enterprise.
- Once a database has used a key store or a rotation, it remembers a check value of its key (not the key). WRM then refuses to start with a missing or wrong key and names the matching kept key, where earlier versions would have started with unreadable secrets.
- An installed service copies the `WRM_KEYSTORE…` variables and the wrapped key file into its data directory.

### Tests
- `remote-manager/v1452_keystore_test.go` and `v1452_keystore_backup_test.go`: fake Vault, Azure and AWS servers behind their real host names, start refused in every failure, rotation of every column, interruption at every step, the audit chain across rotations, and backups with a key store.

## [14.51.0] - 2026-12-22

Plan A4 of `docs/ACCESS-PLATFORM-PLAN-2026-12.md`: device trust through the identity provider.

### Added
- **Accept only these values (`require_context`) for an OpenID Connect provider:** the ID token must carry one of the listed `acr` / `acrs` values; a second factor (`amr`) alone is not enough. With a Microsoft Entra authentication context whose Conditional Access policy requires a compliant device, only managed devices can sign in to WRM. Without the option a second factor counts in place of the context. With a provider that reports it (`amr`; Microsoft Entra v2.0 tokens normally do not), somebody could take the request for the context out of the sign-in address and still sign in from any device. Off by default, so existing providers keep working. Additive column `oidc_providers.require_context`.
- **Posture check `device_trust`** while an OpenID Connect provider is enabled: OK when every enabled provider requires its context, or when WRM accepts requests only from its access proxy (`access_mode=proxy` with `WRM_TRUSTED_PROXIES`). Otherwise a hint on Home and Business and a warning on Enterprise.
- Hint in the provider form and help article *Device trust (managed devices only)* (en/hr) with the Microsoft Entra steps and the zero-trust proxy alternative.

### Tests
- `remote-manager/v1451_device_trust_test.go`: posture in every state, the authorization request for Entra (`claims`) and other providers (`acr_values`), and a sign-in with a second factor but without the required context, which is refused.

## [14.50.0] - 2026-12-22

P0 of `docs/SECURITY-PLAN-2026-12.md`: the clipboard and file transfer switch in the connection sandbox.

### Added
- **Clipboard switch per connection (RDP, VNC, Telnet):** in the connection dialog and in the desktop toolbar. The clipboard works only when the administrator's setting `desktop_clipboard` **and** the connection's option are on. A change applies on the next connect; when the administrator turned the clipboard off, the switch is grey and says why.
- **File transfer per connection (RDP):** the option *File transfer* (off by default) together with `desktop_file_transfer` gives the session a drive for files and a PDF printer. Transfers are logged with size and SHA-256; their content stays out of the session recording. `max_upload_mb` applies.
- `PUT /api/connections/{id}/desktop-sandbox` changes the two options (owner only, audited).

### Changed
- **The connection's clipboard option is on by default**, so the administrator's setting decides. **An upgraded installation keeps its clipboard:** the first start stores `desktop_clipboard=1` once when the database already has connections and nobody stored a value. A stored value, `WRM_DESKTOP_CLIPBOARD` and the Business and Enterprise levels are never changed. New installations start with it off. Audited as `security.setting_migrated`.
- **Enforced on the server in both directions:** guacd gets `disable-copy`, `disable-paste`, `enable-drive` and `enable-printing` from the effective value, and WRM checks every instruction of the owner, team members and share guests. Turning a setting off also stops running sessions from using it. SFTP inside guacd is never turned on, because it would log in without a host key check.

### Tests
- `remote-manager/v1450_desktop_sandbox_test.go`: the upgrade rule for every kind of database, stricter levels, environment variables, guacd parameters for every combination, refused streams, and owner, team member and guest over a real WebSocket with a fake guacd. `tools/test-clipboard.js` covers the toolbar switch.

## [14.49.0] - 2026-12-22

Plan A3a of `docs/ACCESS-PLATFORM-PLAN-2026-12.md`: protected backups.

### Added
- **Protected backups (`backup_enabled=0` by default):** WRM stores a consistent copy of its database (`VACUUM INTO`), compressed and encrypted with [age](https://github.com/FiloSottile/age) for one or more public keys, in an S3-compatible storage. Every copy is written with S3 Object Lock in `COMPLIANCE` mode (`x-amz-object-lock-*`, `Content-MD5` and `x-amz-checksum-sha256`) under `<prefix>/<install id>/<yyyy>/<mm>/<dd>/<time>.wrmbak.age`. WRM never holds the private key and never deletes a backup. A run every `backup_interval_minutes`, and one daily copy.
- **Write-only check:** when the target is saved and once a day WRM reads the bucket's Object Lock configuration and tries to delete a probe object it just wrote. A delete that succeeds, also one that only adds a delete marker, is reported.
- **Restore on the command line:** `wrm -restore FILE -age-identity FILE -data-dir DIR [-force]` checks the SHA-256, the SQLite file and the audit hash chain before it touches anything, refuses while WRM uses the database, and keeps the replaced database next to the new one. `wrm -restore-test FILE -age-identity FILE` does the same in a temporary directory and prints a JSON report. Without the encryption key the report says that the content of keyed audit entries was not checked.
- **Restore test reports:** `POST /api/admin/backups/restore-report` accepts the report from an isolated computer with a token that is good for nothing else (stored hashed, shown once).
- **Admin panel → Backups** (`static/backups.js`, English and Croatian): target, public keys, interval, lock days, last runs, restore tests and checks. Changing the target, the keys or the switch always needs a fresh confirmation.
- **Settings:** `backup_enabled`, `backup_storage_id`, `backup_prefix`, `backup_interval_minutes`, `backup_lock_days`, `backup_recipients`, `backup_include_key`. **Tables:** `backup_runs`, `backup_restore_tests`.
- **Posture, notifications, audit:** checks `backup_missing`, `backup_deletable`, `backup_no_lock`, `restore_test_stale`; notification `backup.failed` and a security alert after two failures in a row; audit `backup.config`, `backup.run`, `backup.run_failed`, `backup.target_checked`, `backup.restore_report`.
- Help article *Protected backups and restore* (en/hr) and [docs/DISASTER-RECOVERY.md](docs/DISASTER-RECOVERY.md) with bucket setup, policies, restore and restore test.

### Changed
- **Storages** accept a key that may only write, when it can read the bucket's Object Lock configuration; such a storage is no longer reported as down.

### Security
- **WRM SSH certificates (only with `ssh_ca_enabled=1`, off by default):** in v14.48.0 every user who may create a connection could choose the server account the certificate is issued for, `root` included, on every server that trusts the CA. A certificate is now issued only for connections owned by an administrator, or by a user the new policy `ssh_ca_users` (default `admins`) covers and only for the accounts in `ssh_ca_user_principals` (default empty; names and patterns, a pattern never covers `root`). The check runs before every certificate, is audited as `ssh_ca.refused`, and also refuses saving such a connection. A share member who changes the user name of a certificate connection turns it into a password connection.

### Fixed
- **Audit log:** when another process (`wrm -lockdown`, `wrm -reset-password`) wrote to the audit log of a running WRM, the next entry linked past it and *Verify integrity* reported tampering that never happened. Entries are now written only behind the real last entry.
- Desktop recordings could end up corrupt, because the session closed the recording while it was still being written.
- Sessions that were open when WRM stopped could stay "active", because the database closed before their end was written. WRM now waits up to 5 seconds for them.
- A terminal ended by an administrator could be stored as "lost" instead of "killed".

### Tests
- `remote-manager/v1449_backup_test.go`: snapshot under concurrent writes, age round trip, tampered file, wrong identity, database in use, bundled key, changed audit entries, fake S3 that checks Object Lock headers and checksums, delete probe, posture, schedule, failures, leftovers and the report token.
- `remote-manager/v1449_ssh_ca_policy_test.go`: who may get a certificate for which account, shared connections, the setting's validation, and an audit entry written by a second process.
- Flaky tests fixed at their cause: a desktop left open by one test wrote to the database another test had replaced; `tools/test-mcpb-restart.js` could hit the bridge's 1 ms reconnect window.

## [14.48.0] - 2026-12-22

### Added
- WRM as SSH certificate authority (access platform A2, v14.48.0): additive tables `ssh_ca_keys` and `ssh_ca_revocations`; CA key create, rotate with overlap, retire (`POST /api/admin/ssh-ca`, `/rotate`, `/retire`), `TrustedUserCAKeys` (`GET /api/admin/ssh-ca/trusted`) and OpenSSH KRL (`GET /api/admin/ssh-ca/krl`) for administrators with step-up; auth method `WRM_CA` signs an in-memory ed25519 key pair per dial with an OpenSSH user certificate (KeyId `wrm:<username>:<session or job id>`, AI/MCP `wrm-ai:<username>:<session id>`, principals from `ssh_ca_principals`, `permit-pty`, `permit-port-forwarding` only when tunnels are allowed, never agent/X11/user-rc, optional `source-address`); jump hosts with `WRM_CA`; install helper (`GET/POST /api/admin/ssh-ca/install`) writes `/etc/ssh/wrm_user_ca.pub` and the sshd drop-in or marked `sshd_config` block, runs `sshd -t` and restores previous files on failure; test login with `WRM_CA`; audit `ssh_ca.create`, `ssh_ca.rotate`, `ssh_ca.retire`, `ssh_ca.issue`, `ssh_ca.install`; settings `ssh_ca_enabled` (0), `ssh_ca_ttl_seconds` (300), `ssh_ca_principals` (`{conn_user}`), `ssh_ca_source_address`; posture check `ssh_static_secrets` on Business and Enterprise; Admin → SSH CA tab (en/hr) and connection dialog note; help article *SSH certificate authority (WRM CA)* (en/hr).

### Tests
- `v1448_ssh_ca_test.go`: certificate signing/parsing, in-process SSH server with `CertChecker` (success, expired, wrong principal, retired CA, trusted overlap), KeyId for people and AI, serial allocation and audit, private CA key never in APIs or logs, jump hosts with `WRM_CA`, install helper (files written, `sshd -t` failure restores previous files), settings/migration, step-up/permissions and posture.

## [14.47.0] - 2026-12-22

Plan A1 of `docs/ACCESS-PLATFORM-PLAN-2026-12.md`: just-in-time access for people (request, approval, expiry, revoke).

### Added
- **Just-in-time access rules:** additive tables `access_rules` and `access_requests` plus additive column `terminal_sessions.grant_id`. Rules cover a connection, a folder subtree or a tag, with approvers (`operators`, `admins`, `teams:<names>`), maximum/default minutes, reason requirement and optional coverage of the connection owner. **Admin panel → Just-in-time access** lists rules, edits them and previews covered connections (`GET/POST/PUT/DELETE /api/admin/access-rules`, `/preview`).
- **Requests, approvals and grants:** users request time-limited access to a protected connection; approvers see pending requests in the 🔐 inbox (top-bar badge, `/?access=<id>`, `GET /api/access/pending`) and approve, deny or revoke; requesters can cancel. Nobody can approve their own request, also not administrators. Approval and revocation use `requireStepUp`. Active grants appear in the account menu with a countdown (`GET /api/access/grants`).
- **Gate and live sessions:** `authorizeConnection` plus interactive connection uses (tunnels, web open, proxy test, BMC, saved login/hostname, WinRM certificate, network tools, addon apps, Git files/runs/provision, Medium deploys, SSH keys, connection test) require an approved grant when `jit_enabled=1`; background monitoring/status/chains/Git checks stay ungated. The 30 s expiry loop marks expiry, sends a 10-minute warning and closes only terminals/desktops/file pools/tunnels/AI sessions tagged with that `grant_id`; revocation closes them immediately.
- **Break-glass and lockdown:** break-glass administrators may bypass a protected connection after confirming a reason; audited (`access.break_glass`) with `security.alert` (`access_break_glass`) and administrator notification. Lockdown refuses new requests and approvals.
- **Settings (defaults change nothing on upgrade):** `jit_enabled` (`0`), `jit_max_minutes` (`480`), `jit_default_minutes` (`60`), `jit_require_reason` (`1`); forced with `WRM_JIT_*`. `mePayload` carries `jit_enabled`, `pending_approvals`, `active_grants` and connection views carry protected/grant state.
- **Posture, notifications, UI and help:** posture check `jit_production` on Business and Enterprise counts production-tagged connections not covered by a rule. Notifications `access.requested`, `access.decided`, `access.expiring`; audit actions `access.rule_set`, `access.rule_delete`, `access.request`, `access.approve`, `access.deny`, `access.cancel`, `access.revoke`, `access.expire`, `access.use`, `access.break_glass`. UI in English and Croatian: lock/grant badge, request and break-glass dialog, approvals inbox, active grants countdown, admin rules page with preview. Help article `access-requests` (en/hr), README, SECURITY.md, ARCHITECTURE.md, docs/UPGRADING.md and the access platform plan status updated.

### Tests
- `remote-manager/v1447_jit_test.go`: settings defaults and additive schema migration on an old/epeated start, rules by connection/folder subtree/tag and owner filter, no-rule pass-through, pending/denied/cancelled/expired/revoked refusal at `authorizeConnection` and `jitAllows`, first-use audit once, no self-approval (admin included), step-up for approve and revoke, revoke and expiry closing only sessions opened under the grant (terminal), break-glass reason/audit/alert/notification, lockdown refusal, 10-minute expiring notification, production posture check and the full admin/user API lifecycle.
- `tools/test-access-requests.js`: request dialog defaults and payload, approvals inbox rendering/decision, grant countdown and break-glass reason scoping in the UI helpers.

## [14.46.0] - 2026-12-22

P5 of `docs/SECURITY-PLAN-2026-12.md`: access model for personal and server installations.

### Added
- **Installation profile (`install_profile`):** first-run wizard asks **personal** or **server**; existing installations infer **server** when `LISTEN_ADDR` is not loopback, otherwise **personal**. Shown on the security posture page and in *Settings → Policies → Access model*.
- **Personal share listener (`share_listen_addr`):** optional HTTPS-only listener that serves only share routes (share page, guest sign-in, share WebSockets, share file routes and the static assets they need) and answers 404 for everything else, including the full UI, settings, MCP, OAuth and `/.well-known`. An administrator session cookie grants nothing there beyond the share. The personal profile keeps the main listener on loopback. The share dialog shows the listener URL and offers to turn the listener on when it is off.
- **Server access modes (`access_mode`):** `any` (as before), `allowlist` (`access_allow_cidrs`, checked in the listener `Accept` before TLS/HTTP, loopback always allowed for recovery) and `proxy` (only `WRM_TRUSTED_PROXIES`, never trust-any). Changing the allowlist/mode requires step-up and a list that excludes the current administrator's address is refused.
- **Cloudflare Access verification (`cf_access_team_domain`, `cf_access_aud`):** in proxy mode, verifies `Cf-Access-Jwt-Assertion` on every request with the team JWKS (`https://<team>/cdn-cgi/access/certs`), reusing the OIDC JWT primitives (`aud`, `iss`, `exp`, `nbf`, RSA/EC signatures; tokens never logged or echoed). Optional `cf_access_email_login` maps a verified assertion e-mail to a user only through an explicitly verified linked OIDC identity (`user_identities.email_verified`, additive column), never an unverified e-mail. Local loopback health checks stay exempt.
- **Security posture:** new checks `install_profile`, `share_listener`, `access_mode` (Business/Enterprise require allowlist or proxy; an unconfigured path becomes an automatic deviation instead of a lockout), `access_allowlist`, `proxy_access` and `cf_access`.
- UI translations (en/hr), help `security`, `sharing` and `getting-started` (en/hr), README, `SECURITY.md` threat model per mode, `ARCHITECTURE.md`, `docs/UPGRADING.md` and the security plan status updated; version 14.46.0.

### Tests
- `remote-manager/v1446_access_test.go`: profile inference and loopback enforcement, address validation, allowlist helper and `Accept` wrapper, HTTP allowlist gate, settings API step-up/lockout refusal/proxy guard, Cloudflare Access JWT (RS256/ES256 valid, bad aud/iss/exp/nbf/signature, missing token, untrusted source, loopback health, generic proxy, trust-any/empty refusal, no token leak), verified linked-identity e-mail mapping, share listener 404 for non-share routes and share flow with share-context cookie, posture checks and access info, level plan.

## [14.45.0] - 2026-12-22

P1 of `docs/SECURITY-PLAN-2026-12.md`: private service data directory, ACLs, migration and key location.

### Added
- **Private system-service data directory:** system services keep the database, encryption key, environment file and logs in `%ProgramData%\WRM` (Windows), `/var/lib/wrm` (Linux/BSD) or `/Library/Application Support/WRM` (macOS) instead of the folder WRM was started from. New flag `-data-dir DIR`; a macOS user service keeps the interactive database folder.
- **One-step migration in `-install-service`:** creates the private directory, copies the SQLite database with `VACUUM INTO` a temporary file and rename, copies the generated key to `<data dir>/keys/wrm.key`, moves `ENCRYPTION_KEY_FILE` into the data directory, merges the old service environment file and writes the new one there; the old files stay with a `MOVED-TO-<dir>.txt` note. Refuses while WRM still holds the old database ("stop WRM first").
- **OS permissions:** Windows protected DACL with full control only for `SYSTEM` and `BUILTIN\Administrators` on the data directory, database, key and environment file; Unix `0700` directories and `0600` files owned by the service account. Startup permission check audits `system.insecure_service_data`, records the issue as critical posture check `service_data_dir`, continues with a warning at Home and refuses to start on Business and Enterprise.
- **Key handling:** system services generate new keys at `<data dir>/keys/wrm.key` (encrypted at rest), still read the legacy `<DB>.key`; Windows `ENCRYPTION_KEY_DPAPI=1` protects the generated key file with machine-scope DPAPI while plain key files remain readable. `-uninstall-service` still never deletes data.
- Docs/help (en/hr), README, `SECURITY.md`, `ARCHITECTURE.md`, `docs/UPGRADING.md` and security plan status updated; version 14.45.0.

### Tests
- Service tests for data-dir defaults and `-data-dir`, database/key/key-file migration and `MOVED-TO` note, refusal on a locked old database, env merge, Unix permission checks, and Windows-only DACL/DPAPI tests; CI Windows job runs the Windows service data tests.

## [14.44.0] - 2026-12-22

P4 of `docs/SECURITY-PLAN-2026-12.md`: HTTPS posture and enforcement.

### Added
- **HTTPS posture and one-click self-signed fix:** Admin → Security posture now grades plain HTTP on the WRM listener as critical when the listener is not loopback and no certificate is configured. **Use a self-signed certificate** writes `HTTPS_SELF_SIGNED=1` and `HTTPS_SELF_SIGNED_HOSTS` (current request host and host name) into the service environment file (`-env-file` on Windows; `<data dir>/<service>.env` on Unix), removes stale `HTTPS_CERT_FILE` / `HTTPS_KEY_FILE` entries, audits `system.https_self_signed_configured`, and asks for a WRM restart. No privilege is raised and existing service variables are preserved.
- **First-run HTTPS offer:** when the first administrator opens a non-loopback plain HTTP listener without TLS, the first-run screen offers to enable self-signed HTTPS; the registration request writes the same service environment variables and the browser shows a restart note.
- **Full `require_https` enforcement:** plain HTTP from non-loopback addresses is refused at the router boundary on every path when `require_https` is on (forced by Business and Enterprise): API and MCP/OAuth/WebSocket calls get a JSON 403, browser pages get a 308 redirect page explaining the fix and linking to `https://`, while `/api/health` and `/healthz` stay available for monitoring. Loopback and HTTPS through trusted proxies are unchanged.
- **Addon app warning:** the app instance dialog shows a warning when an app uses its own port over plain HTTP and recommends HTTPS or App domain behind an HTTPS reverse proxy.
- Help `security` (en/hr), README, `SECURITY.md`, `docs/UPGRADING.md` and the security plan status updated; version 14.44.0.

### Tests
- `remote-manager/v1444_https_test.go`: plain HTTP browser redirect and API refusal for non-loopback `require_https`, health exceptions and loopback allowance, posture `https_listener` critical finding with `LISTEN_ADDR=0.0.0.0`, one-click self-signed environment update preserving existing entries, first-run HTTPS offer and listener detection.

## [14.43.0] - 2026-12-22

### Added
- **Addon App ports accept ports 1-65535 as one port or a range** (`settings.go`, `addons_app.go`, `addons_local.go`):
  - `addon_app_ports` and `WRM_ADDON_APP_PORTS` accept one port (`84`, the same as `84-84`) or a range (`84-85`) in `1-65535`; the default stays `18780-18879` and an empty value still turns port mode off. Other port-range settings keep the 1024-65535 range-only rules.
  - A range or single port that contains WRM's own listener port is refused with a message naming that port, both when the setting is saved and when a listener is opened.
  - If a port cannot be opened, the instance window shows the port and the reason - for example `Port 84 is not available: WRM does not have permission to use ports below 1024 (CAP_NET_BIND_SERVICE)` or `... already in use` - and WRM keeps running. A range still tries the other ports.
  - Local app instances still never dial target ports below 1024, and the denylist now also covers a single-port App ports setting.
- Updated UI setting description (en/hr), help `addons` (en/hr) and `docs/ADDONS.md` (Linux `AmbientCapabilities=CAP_NET_BIND_SERVICE`, one port per open instance, browser-blocked low ports such as 87 and 95); README, CHANGELOG, RELEASE_NOTES and UPGRADING updated; version 14.43.0.

### Tests
- `remote-manager/v1443_addon_app_ports_test.go`: low/single-port parsing and validation, own-port rejection naming the port, unchanged range rules for other settings, bind error classification, occupied single-port error naming the port and reason, local denylist with a single App port.

## [14.42.0] - 2026-12-21

P2 of `docs/SECURITY-PLAN-2026-12.md`: WinRM no longer has to send an NTLM answer to an unverified server.

### Added
- **WinRM certificate pin** (RDP option `winrm_pin`, SHA-256 of the certificate's SubjectPublicKeyInfo, normalised to 64 hex digits). `winrmOpen` checks the HTTPS certificate itself (`winrmVerifyPeer`): accepted when it chains to the system roots for the host (`winrm_verify`) or matches the pin; a wrong pin or an untrusted certificate is refused before any WS-Management message.
- **`POST /api/connections/{id}/winrm-cert`** (owner): reads the listener's certificate without credentials (`winrmFetchCert`) and returns subject, issuer, validity, names, pin and whether it is trusted. The RDP dialog's **🔐 Fetch certificate** shows it and fills the pin; saving a changed pin is audited as `winrm.pin_set` / `winrm.pin_removed` with `conn_id`.
- **Setting `winrm_require_tls`** (default `0`, forced `1` on Business and Enterprise through `levelRules`, Admin → AI): refuses plain HTTP and HTTPS without verification or pin (`winrmTransportAllowed`).
- **Posture check `winrm_insecure`**: RDP connections with WinRM over HTTP or unverified HTTPS, and how many log in with a domain account (critical when any does).

### Changed
- **RDP dialog:** HTTPS 5986 is listed first and marked recommended; choosing HTTPS turns on certificate verification unless a pin is set, and new connections start with verification on. HTTP is labelled "lab / local account only". A live note explains the chosen transport, in red for a domain account over HTTP or unverified HTTPS. Existing connections keep their stored choice and keep working while `winrm_require_tls` is off.

### Tests
- `winrm_tls_test.go`: fake WS-Management server over TLS with a self-signed certificate: unverified accepted with the setting off, refused by system-root verification, accepted with the right pin (with and without verify), refused with a wrong pin; `winrm_require_tls=1` refuses HTTP and unverified HTTPS and accepts the pin; Business/Enterprise force the setting; pin option normalisation; domain account detection; posture count.

## [14.41.0] - 2026-12-21

P3 of `docs/SECURITY-PLAN-2026-12.md`: four small hardening fixes.

### Added
- **`WRM_TRUSTED_PROXIES`** (comma-separated addresses or CIDRs). `X-Real-IP`, `X-Forwarded-For`, `X-Forwarded-Proto` and `X-Forwarded-Host` are used only on connections from a listed proxy (`proxyTrusted` in `security.go`; also `collab.go`, `mcp_oauth.go`, `turn.go`). With a list the client address is the right-most `X-Forwarded-For` entry that is not itself a trusted proxy. A posture check `trusted_proxies` reports the mode.
- **Setting `update_allow_unsigned`** (default `0`, forced `0` on Business and Enterprise through `levelRules`). Policies → Updates.

### Changed
- **Self-update fails closed without a release key.** When no trusted key exists for `update_repo` (`releaseTrustedKeys()` empty), `checkReleaseSignature` refuses the update unless `update_allow_unsigned=1`; such an update is audited as `system.update_unsigned`. `update_repo` is compared with the default repository case-insensitively, so `Vedranius/Web-Browser-RDM-Public` keeps the built-in key.
- **`WRM_TRUST_PROXY=1` without a list** keeps the old behaviour on Home but logs a start warning and shows a posture warning; on Business and Enterprise the forwarding headers are ignored until `WRM_TRUSTED_PROXIES` is set.
- **Zabbix monitoring egress.** The direct agent dial and the Zabbix API client go through the egress guard (`dialEgressContext`, `egressHTTPTransport`): cloud metadata and link-local are always refused, private targets follow `egress_policy`. Dials through the connection's SSH client or route are unchanged. The config PUT refuses such targets with 400.
- **Zabbix API token** is kept on save only when the API URL keeps its scheme and host (`monitorSameAPIOrigin`); otherwise it must be entered again (400). Changing mode, address, API URL or token asks for step-up (`monitor.configure`) when `require_step_up` is on.

### Fixed
- **Share sessions no longer run auto-run snippets or the start bookmark** (old findings 043/051, `ssh_ws.go`): neither the owner's nor the member's own snippets are typed into a shared terminal.

### Tests
- `v14410_p3_test.go`: update refused without a key, allowed and audited with `update_allow_unsigned`, mixed-case default repository; spoofed headers from an untrusted address ignored, trusted proxy used, chain handling, old mode per level; Zabbix direct/API to `169.254.169.254` refused, API host change without a token 400, same host keeps the token; share terminal without auto-run.

## [14.40.1] - 2026-12-21

### Fixed
- **Bitwarden runtime card.** `static/bitwarden_runtime.js` called a global `tf()` that `index.html` does not define, so the progress and failed cards showed `ReferenceError: tf is not defined` instead of the progress; the file now has its own helper and the test no longer provides one.
- **Settings → Addons with an installed addon.** `static/addon_health.js` called a global `tf()` that `index.html` does not define, so the page stayed on `…` as soon as an addon was installed; the file now has its own helper and the test no longer provides one.
- **Phone top bar.** `fitTopBar` moves `btn-palette`, `btn-activity` and `btn-ai-act` into the ⋯ menu as a last resort (`TB_OVERFLOW_LAST`, after every label level), so Lock and New window stay on a 390 px screen instead of overlapping or leaving it. Wider screens are unchanged.

### Changed
- **Interface mode default.** Without a saved choice every user starts in Advanced (`resolveMode`), so an upgrade hides nothing. Simple is a user's own choice or forced by `ui_mode_lock`.
- **Activity icon** is 🧾 (top bar, panel tab, panel header, command palette); 🗂 stays Sessions.

### Tests
- `tools/test-simple-mode.js` (default Advanced, lock forces Simple), `tools/test-bitwarden-runtime.js` and `tools/test-addon-health.js` (no global `tf`).

## [14.40.0] - 2026-12-21

### Changed
- **Bitwarden runtime preparation now needs an explicit click and shows clear live progress** (`static/bitwarden_runtime.js`, `static/index.html`, `bitwarden_runtime.go`):
  - Opening **Keys & credentials → Bitwarden** no longer starts a download by itself. Administrators see a consent card explaining what will be downloaded (official Node.js runtime and Bitwarden CLI, several tens of MB, typically 1–3 minutes), where it is kept and that nothing happens until they click **Prepare runtime**.
  - While preparing, the panel stays in place (no collapsing progress section) and shows the current phase with steps (**Downloading Node.js → Verifying archive → Extracting Node.js and npm → Installing Bitwarden CLI → Verifying Bitwarden CLI**), the start time, elapsed time, download progress in MB when known, and an always-visible scrolling log. Failed runs show the error and **Try again**.
  - `GET /api/bitwarden` runtime status now also reports `phase`, `started_at`, `finished_at`, `done_bytes` and `total_bytes`; the existing admin-only install endpoint and all runtime pinning/checksum/security rules are unchanged.

### Fixed
- **Bitwarden sign-in is no longer silent when a step is missing:** Bitwarden CLI errors (two-step login required, wrong email/master password, personal API key rejected, server HTTPS certificate, unreachable server, timeout) are captured and shown as a clear inline error with a toast instead of disappearing; a two-step-login response focuses the **Two-step code** field. The sign-in request is capped at 100 seconds server-side and 105 seconds in the browser, with a busy button state, Enter-to-submit on fields and validation of a partly filled personal API key (both Client ID and secret, or neither). Server/email can be prefilled from this browser (`localStorage` `wrm_bw_login`, no secrets).
- **Clearer sign-in form for authenticator apps:** the **Two-step code (authenticator app)** field and method are visible in the main form with a short instruction (code only when two-step login is on; optional personal API key stays in a collapsed section), alongside the master password. Existing lock/unlock flow is unchanged.
- Tests: `bitwarden_runtime_test.go` covers CLI error mapping/redaction and timeout; `tools/test-bitwarden-runtime.js` checks consent, progress, sign-in form/error hooks and translations.

## [14.39.0] - 2026-12-21

### Added
- **Seamless managed Bitwarden runtime (no manual CLI installation).** Native builds now prepare the official Bitwarden CLI automatically on first use instead of asking the user to install `bw` on the server (`remote-manager/bitwarden_runtime.go`, `static/bitwarden_runtime.js`, `static/index.html`):
  - When an administrator opens **Keys & credentials → Bitwarden** and neither `WRM_BITWARDEN_CLI` nor a `bw` on PATH is present, WRM downloads the pinned official Node.js archive (v26.15.1, per OS/arch, verified against its pinned SHA-256), extracts only node and npm, installs the pinned `@bitwarden/cli@2026.9.1` with lifecycle scripts disabled, verifies the CLI starts, and stores the private runtime under `<DB>.bitwarden/runtime`. The panel shows preparation progress and then the normal vault login; no terminal, SSH or manual installation is needed.
  - `GET /api/bitwarden` now includes `runtime` status (supported, installed, installing, error, log); new admin-only `POST /api/bitwarden/runtime/install` starts preparation once and is audited (`bitwarden.runtime_install_requested`, `bitwarden.runtime_installed` / `bitwarden.runtime_failed`). `WRM_BITWARDEN_CLI` and a system `bw` still take precedence (Docker images already include the CLI). `WRM_BITWARDEN_NPM_REGISTRY` overrides the npm registry for mirrors.
  - The SSH key still stays only in Bitwarden and is fetched on demand for connections; the vault cache remains encrypted with the WRM key and unlock session keys stay in memory. Existing Bitwarden policy, idle timeout, cache sealing and permission checks are unchanged.
- Help `keys-credentials` (en/hr), `README`, `CHANGELOG`, `RELEASE_NOTES`, `UPGRADING` updated; version 14.39.0.

### Tests
- `remote-manager/bitwarden_runtime_test.go` (platform asset table and pins, traversal rejection, tar.gz and zip extraction whitelists, override precedence); `tools/test-bitwarden-runtime.js` (preparing/failed/unsupported states, admin hint, automatic install trigger and polling, translations and wiring).

## [14.38.0] - 2026-12-21

### Added
- **Addon trust, permissions and health summary MVP (UX-09).** **Settings → Addons** for administrators now shows an **Addon health and trust** summary above the installed addons (`static/addon_health.js` + `static/addons.js`):
  - **Summary and issues:** counts of OK, disabled, awaiting approval, warning and error addons, plus a short list of addons needing attention with the reason (last background-check error, paused checks or an update asking for more permissions).
  - **Per addon card:** install source badge (Local program offer, Community library or Uploaded archive), health status pill (OK, Disabled, Needs approval, Warning, Error), capability tooltips with plain-language explanations, a collapsible **Permissions** list in words, and background-check health (how many jobs pass, last run and last error) where the addon declares jobs.
  - Health is read only for administrators from the existing addon list and each addon's existing `instances/{id}/jobs` endpoint; no new endpoint, permission, database migration or secret. Installing, enabling, disabling, removing, approval sheets and job controls are unchanged.
- New help article `addon-trust` (en/hr) and `docs/HELP.md` row; `README`, `CHANGELOG`, `RELEASE_NOTES`, `UPGRADING` updated; version 14.38.0.

### Tests
- `tools/test-addon-health.js` (source classification and labels, en/hr capability explanations, job summary with failures/paused/last run, status precedence, summary counts/issues, UI wiring).

## [14.37.0] - 2026-12-21

### Added
- **Git deployment confidence MVP (UX-08).** The Git workspace Simple mode (`static/git.js`) now opens with a **Deployment confidence** card above the environment cards:
  - **Summary chips** count environments by state (up to date, update available, needs review including drift/mixed files, not installed, error, unknown, locked), services and the last check time.
  - **What runs where** matrix with one row per service environment: status badge, deployed version(s), target version and commit, lock owner and drift, and a **Show** button that scrolls to the environment card and highlights it. Chips and matrix update as each environment is read and on **Refresh**.
  - **Risk summary** in the deploy review modal: added / changed / removed files across the selected destinations, excluded files, warnings or errors, typed confirmation requirement and enabled options (post-deploy command, service restart) update live as destinations, exclusions and options change. All existing server-side checks, confirmations, locks, backups and rollback rules remain in force; no new endpoint or permission and no secrets in the views.
- New help articles `git-confidence` (en/hr) and `docs/HELP.md` row; `README`, `CHANGELOG`, `RELEASE_NOTES`, `UPGRADING` updated; version 14.37.0.

### Tests
- `tools/test-git-confidence.js` (status/lock/check summary counts, matrix rows with deployed/target/lock/drift, plan risk aggregation with selected destinations and options, en/hr translations and UI hooks).

## [14.36.0] - 2026-12-20

### Added
- **Simple / Advanced interface mode (UX-05).** A per-user global mode (`static/simple_mode.js`), **Simple** by default:
  - **Simple** keeps daily operations (terminals, files, deploys, logs, monitoring, Home, Activity) and hides advanced Settings tabs (AI assistant, AI connections, Addons, Session history, Data), advanced Admin tabs (Policies, Voice, Hosts, Mail, Notifications, Transfers, File edits), raw audit filters and the Git workspace Simple/Medium/Advanced switcher; Git uses the guided Simple cards. Opening a hidden settings/admin tab directly switches to the first tab and explains that Advanced is needed.
  - **Advanced** shows every tab, setting, filter and the Git workspace mode switcher again. Nothing is removed or disabled in Simple; everything is reachable by switching.
  - Switch in **Settings → General → Interface mode**, in the account menu or from the command palette. The choice is stored per user on the server in the existing generic `user_ui` table (`/api/me/ui/prefs`, key `prefs`, `{"mode":"simple"|"advanced"}`) and cached in this browser (`localStorage` `wrm_ui_mode_<user id>`); no secrets are stored.
  - Administrators can lock Simple with the new setting `ui_mode_lock` (**Admin → Policies → Appearance → Lock Simple interface mode**); the switch is then disabled and explains the lock. The lock is a user-experience control, not a security boundary.
- New help articles `interface-mode` (en/hr) and `docs/HELP.md` row; `README`, `CHANGELOG`, `RELEASE_NOTES`, `UPGRADING` updated; version 14.36.0.

### Tests
- `tools/test-simple-mode.js` (default Simple, lock forces Simple, attribute/event apply, server save and local cache, save failure warning, server load and cache fallback, settings/admin tab redirects, hidden selectors, Git/index/palette wiring).

## [14.35.0] - 2026-12-18

### Added
- **Local app addons ("This computer").** An `app.proxy` instance can target the WRM host itself (`127.0.0.1:<app.port>`) without SSH (`addons_local.go`). Before the first byte of every new connection WRM finds the process on the other end of that exact connection and every listener on the port (Windows `GetExtendedTcpTable` + process image + token SID; Linux `/proc/net/tcp*` → socket inode → `/proc/<pid>/exe`): all must be the program the offer named, run by the OS user recorded at the first connection (shown in **⚙ Server**, resettable by an administrator). Otherwise the connection is closed with `E_APP_TUNNEL` ("port N is held by another program" / "… of another user"). The approved `app.port` is pinned; ports below 1024, WRM's own port, `addon_app_ports`, WRM tunnel ports, TURN and guacd are refused on configure and on every dial.
- **Addon offers from installed programs.** Software installed by a computer administrator publishes `HKLM\SOFTWARE\WRM PRO\AddonOffers\<id>` (64-bit view; `Path`, `Version`, `Name`, `Exe`, `Target=local`, `Instance=shared`) or `/etc/wrm/addon-offers.d/<id>.json`. WRM reads offers at start, every 60 s and when the Addons page loads, and refuses an offer unless: the key name equals the manifest id and `Version` the manifest version; `Path` and `Exe` are under Program Files (Linux `/opt`, `/usr`) with no link, junction or reparse point on the way (`GetFinalPathNameByHandleW` check); owner and DACL of the registry keys, the folder, every file in it, the program and every parent up to Program Files allow writes only to SYSTEM, Administrators or TrustedInstaller (inherit-only entries skipped; Linux: root-owned, no group/other write). The folder is read through `os.Root`, packed in memory with the ZIP limits and validated by the same install code.
- `GET /api/addons/offers` and `POST /api/addons/offers/<id>/accept` (administrators, step-up when required): the accept carries the version and files hash of the sheet that was shown and gets `409 E_OFFER_CHANGED` with a fresh sheet if the offer changed; it refuses without an app origin (App ports / App domain) or with the local target off; then installs or updates the org addon, enables it, creates the shared instance "This computer" with a new key and pushes the server list at once. Audit `addon.offer_accepted`, `addon.offer_updated`, `addon.app_local_owner`, `addon.app_configured` with `target: local`.
- Settings `addon_local_offers` (`off` / `ask` / `auto`, default `ask`; Business and Enterprise force `ask`) and `addon_app_local` (`off` / `admins`, default `admins`). On the Home level updates from the same offer with the same permissions and `app.port` install without a click and keep the instance and its key; others wait for a click. A removed offer never deletes the addon: it is listed as removed and its instance stays offline (no jobs, no pushes, no dial).
- UI: offers section on top of **Settings → Addons**, a banner for administrators, the option **This computer (WRM, 127.0.0.1)** in the instance dialog, and the deep link `#addons`.
- WRM records its local browser address for installers on start: Windows `Url` under `HKLM\SOFTWARE\WRM PRO` (service) or `HKCU\Software\WRM PRO` (user process), Linux `/etc/wrm/url` or `~/.config/wrm/url`; only when it listens on loopback or all addresses, otherwise a stale value is deleted. The service deletes it on a clean stop and `-uninstall-service` deletes the HKLM value.

### Tests
- `addons_local_test.go`: offer checks (writable folder, file, parent, program, offer file, link inside and on the path, outside the base, version mismatch, local target off), owner check on a real loopback connection (recorded owner, other program, other user, changed `app.port`, second `SO_REUSEPORT` listener of another program, removed offer), accept flow (403 for non-admins, no app origin, stale sheet 409, `addon_app_local=off`), Home auto-update with the key kept, port change waits, removal, `auto`, local URL rules.

## [14.34.0] - 2026-12-18

### Added
- **AI profiles (roles for AI access).** One choice per user instead of hand-written scope and mode lists: `policy` (By the AI policies, the default and the previous behaviour), `observer` (read-only; logs, read-only commands, storage reads, chains), `rookie` (read-only and ask; changes with an approval, deleting commands refused with rule `profile_no_delete`, no `storage_delete`), `operator` (read-only, ask and automatic; every scope except full access and addon management) and `god` (every scope including `full_access` and `addons.manage` for administrators; every change still asks). A profile replaces `ai_modes` / `ai_mcp_modes`, `ai_mcp_scopes`, `ai_mcp_elicitation` and the full access switches for its user; mode rules, the kill switch, the user's AI switch and the core destructive class still apply, and Business/Enterprise security levels cap profiles (no full access, automatic mode or approvals in the AI app).
- New column `users.ai_profile`, setting `ai_profile_default` (`WRM_AI_PROFILE_DEFAULT`), `GET /api/ai/profiles`, `profile` in `PUT /api/admin/ai/users/{id}` (audited as `ai.user_profile`; AI connections beyond a narrowed profile are revoked), `profiles`/`profile_default` in the admin AI summary, `ai_profile` in `/api/auth/me` and `profile`/`approve_in_app` in `GET /api/mcp/config`.
- **Admin → AI assistant:** profile cards and a profile picker per user; **Settings → AI connections** shows the user's own profile.
- **One-click approval links.** MCP approval questions, the bridge notification data (`url`) and deferred tool results carry `<WRM>/?approval=<id>`, which opens only that request in WRM; requests that may only be decided in WRM (destructive and addon changes) no longer need a search.

### Changed
- Allowed modes, allowed scopes and allowed provider kinds are picked with checkboxes, and **Mode rules** are edited row by row (match, value, allowed modes) instead of JSON.
- A bounded `find DIR -maxdepth 0|1 -type f -name PATTERN … -delete` in a directory that is not a system tree (`/etc`, `/usr`, `/boot`, `/lib*` …) is no longer refused as `rm_root`: it is the new rule `delete_top_files`, which always asks for an approval (never automatic, refused in read-only) and may be approved in the AI app.
- The AI's explanation of a refusal in the core destructive class no longer suggests turning on full access (which does not unlock that class); it suggests a bounded command or running it in a terminal.

- The MCP janitor revokes AI connections that no longer fit their user's profile (for example after the default profile or the security level changed).

- An `awk`, `grep` or `sed` pattern in single quotes (for example `/(bash|sh)$/`) is no longer read as piping into a shell (`pipe_shell`), unless the line also runs quoted text as code (`sh -c`, `eval`, `ssh host '…'`, `xargs` …).
- The blast-radius kill switch counts distinct refused commands: the same command refused on many servers at once counts once.

### Tests
- `remote-manager/v14340_ai_profiles_test.go` (policy profile unchanged, rookie modes/scopes/no-delete refusals and hints, grant revocation on a narrowed profile, god full access without the global switch, security level caps, bounded find asks while unbounded/system/log trees stay refused, approval links); `ai_policy_test.go` covers `delete_top_files`.
- Help (en/hr) `ai-profiles`, README, CHANGELOG, RELEASE_NOTES, UPGRADING updated.

## [14.33.0] - 2026-12-18

### Added
- **Home dashboard and setup checklist MVP (UX-05).** New layout panel **Home** (`static/home.js`, first tab in the right panel and in the command palette under Panels) gives a daily overview:
  - **Cards:** saved servers with up/down counts (when status checks are on), pending approvals, running work (active AI sessions, connected AI apps and a running Git check) and, for administrators, the security posture with a link to **Admin → Security**.
  - **Pinned connections:** connections starred in the sidebar; clicking opens them like the sidebar does (same permissions and confirmations).
  - **Quick actions:** new connection, quick connect, monitoring, logs, Git workspace (when allowed for the account) and the Activity Center.
  - **Setup checklist for administrators:** six steps — add and test a server, HTTPS/reverse proxy, backups, invite a user or team, set the AI policy, connect an AI app. Each step explains the risk in one sentence and opens the exact screen or help article; HTTPS, existing accounts and a connected AI app are detected automatically, other steps can be ticked manually. Manual ticks and the hide/show choice stay per user in this browser (`localStorage` keys `wrm_onboarding_<user id>` and `wrm_onboarding_hidden_<user id>`), never sent to the server and without secrets.
- New help article `home-dashboard` (en/hr) and `docs/HELP.md` index row; `README`, `CHANGELOG`, `RELEASE_NOTES`, `UPGRADING` updated; version 14.33.0. No new server endpoint, database migration or permission.

### Tests
- `tools/test-home.js` (onboarding automatic/manual checks, health summary with up/down servers, approvals, running work and security posture, greeting, step actions, pinned connection opening, panel/layout/translation wiring).

## [14.32.0] - 2026-12-18

### Added
- **Activity Center MVP (UX-03).** New layout panel **Activity** (`static/activity_center.js`, tab next to Sessions/AI activity on the right, also in the top bar as 🗂 with a badge and in the command palette) with three views:
  - **Running now:** active AI assistant sessions (mode, provider/model, working or waiting for approval), connected AI apps, a running Git check with progress/phase, and a file transfer in progress.
  - **Needs attention:** waiting approvals across AI sessions, failed AI sessions and Git checks that finished with errors; the top-bar badge shows attention count (or running count when none need attention).
  - **History:** recent ended AI sessions, finished Git checks (remembered per user in this browser, max 15) and completed file transfers (per user in this browser, max 10), newest first, with a filter by kind.
- **Open** jumps to the existing place: live AI session or transcript, the approval inbox, the Git workspace or the AI live view. Nothing in the Activity Center starts, cancels or retries work on its own; permissions and confirmations stay with the normal windows.
- New help article `activity-center` (en/hr); `README`, `CHANGELOG`, `RELEASE_NOTES`, `UPGRADING` updated; version 14.32.0.

### Tests
- `tools/test-activity-center.js` (AI live/ended/failed/idle classification, Git job running/done/cancelled/attention items, open actions, en/hr translations).

## [14.31.0] - 2026-12-18

### Added
- **Pinned and recent connections in the sidebar (UX-06 continuation).** A star button on every saved connection (and **Pin to top** / **Unpin** in the connection context menu) keeps it in a **Pinned** section at the top of the sidebar; a **Recent** section lists the last few connections you opened (double-click, mobile tap or via the command palette). Both lists respect the active search, tag and down-only filters, stay per user in this browser only (`localStorage` keys `wrm_pin_conns_<user id>` and `wrm_recent_conns_<user id>`) and never store secrets; temporary quick connections are not added to Recent.
- en/hr strings and help text for pinned/recent connections; the connection context menu shows the current pin state.

### Tests
- `node tools/check-ui.js` (syntax and en/hr keys) and the wiki/node test suites in CI; the feature reuses the existing `renderTree`, connection opening and palette code paths.

## [14.30.0] - 2026-12-18

### Added
- **Window switcher and panel launcher in the command palette (UX-13 start).** `Ctrl/Cmd+K` now also lists every open window (terminals, file managers, desktops, web and addon windows) with its mode, connection state (connected, connecting, reconnecting, disconnected, error) and a focus marker; Enter brings the chosen window to the front (and focuses its terminal or desktop). The palette also lists the built-in layout panels with their place, and choosing one activates it or shows it when it is hidden; no second window manager is introduced.
- Palette groups `Open windows` and `Panels` with en/hr strings; window items get stable ids (`win:<id>`) and panel items `panel:<id>` so the recent-items list also works for them.

### Tests
- `tools/test-palette-windows.js` (open windows with mode/state/focus, addon title and reconnecting state, panel listing and show/activate action, no layout fallback, en/hr keys).

## [14.29.0] - 2026-12-18

### Added
- **Plan mode for the AI assistant (UX-02).** A new per-session **Plan first** option (enabled by default in the assistant setup, `"plan": true` on session start) makes the assistant first return a structured plan instead of calling tools: a summary and numbered steps with target, expected effect and a display-only risk class (`read`, `change`, `destructive`, `unknown`). The plan is shown as a card in the chat; the user can **Approve plan**, **Deny** or **Edit plan** (summary and steps). Approving turns the plan into the working instruction and the assistant executes it step by step through the normal tool loop; every changing tool call still follows the session mode and asks for approval, and destructive rules and step-up are never relaxed by an approved plan.
- **Plan API and events.** `POST /api/ai/sessions/{id}/plan` with `{decision: approve|deny, plan?, note?}` decides the waiting plan (only the session's user; editing validates and normalizes the plan); new SSE events `plan_required` and `plan_resolved` (outcome, plan, who, optional note) and session view fields `plan_mode`, `plan_state`, `plan`. Audited as `ai.plan_requested`, `ai.plan_approved`, `ai.plan_denied`, `ai.plan_timeout`, `ai.plan_cancelled` and `ai.plan_invalid`; plan decisions are written to the transcript.
- Plan mode is available in the assistant panel (not for the log/file assistants, AI apps over MCP or OpenCode agents); a denied, cancelled or expired plan runs nothing.

### Tests
- `remote-manager/v1429_plan_mode_test.go` (plan JSON parsing and normalization, first plan request without tools, approve→edit/approve flow, change approval still required after an approved plan, deny/edited plan/timeout/invalid plan and audit events, log assistant refusal).
- Help (en/hr), README, CHANGELOG, RELEASE_NOTES, UPGRADING updated.

## [14.28.0] - 2026-12-17

### Added
- **Admin panel → Diagnostics (UX-10 next).** New admin-only `GET /api/admin/diagnostics` runs the same read-only checks as `wrm doctor` inside the running server (version, data directory, database quick_check, encryption key, web server, HTTPS, guacd) and adds runtime information (uptime, database size, data directory, Go version, goroutines, generation time). The new **Diagnostics** tab shows every check with a status pill, details and a **Fix** for each warning or failure, with **Run checks again** and **Copy JSON**. No key material, password or token is returned or copied.
- **`/healthz` readiness.** The health endpoint now reports `ready` and `checks` for the database, encryption key and data directory next to `status` and `version`; a missing key or data directory answers 503 with `ready:false`. Docker healthchecks still see 200 when ready.

### Changed
- `collectDoctorChecks` is split into a CLI variant (checks the web server over HTTP for `wrm doctor`) and an in-server variant (the Admin panel diagnostics tab, where the server check is "serving this page").

### Tests
- `remote-manager/v1428_admin_diag_test.go` (admin-only diagnostics, check list and runtime metadata, no encryption key leakage, 403 for non-admins, 405 for POST, `/healthz` readiness payload).
- `tools/test-admin-diag.js` (diagnostics renderer, escaping, Copy JSON, en/hr keys, API error state).

## [14.27.0] - 2026-12-17

### Added
- **Connection diagnostics (UX-06 start).** *Test connection* now explains each stage and the connection context menu gains **Diagnose connection**, opening a diagnostics panel (`static/conn_diag.js`):
  - **Timeline:** Route → DNS lookup → TCP connect → SSH handshake → Host key → Authentication → Session (shell/PTY or SFTP subsystem), each with status (OK / Failed / Warning / Skipped), latency, safe error and a plain-language **Fix** for the failing step. FTP, web/desktop (TCP + guacd), and serial checks get the same step view.
  - **Route chips:** direct, jump host (`via bastion` chain), proxy (SOCKS/HTTP/tunnel name), jump + proxy, or WRM tunnel; each hop is listed with its name and host.
  - **Login source indicator:** inline password, inline key, key file on the WRM server, `~/.ssh/` key, key store key (name, type, created, last used) or vault credential (name, rotation state); never a password, key material or token.
  - Actions: Retry, Edit connection, Copy diagnostics (redacted text), Trust this key for a pending host key, and links to the key store / credential vault / administrator Host keys.
- Diagnostics responses include `steps`, `route` and `credential` alongside the existing `ok`, `message`, `latency_ms` and `hostkey` fields; `conndiag.go` holds the display-only helpers and `diagnoseSSH`.

### Changed
- The SSH test now validates the shell or SFTP subsystem after login, so a login that cannot open a session is reported as a failing session step with a fix. Existing connection tests, proxy/jump routing, auth and stored-secret protection are unchanged.

### Tests
- `remote-manager/v1427_conn_diag_test.go` (SSH success stages, auth and TCP failure steps with fixes, no password in the response, route/credential views and no secret leakage).
- `tools/test-conn-diag.js` (renderer, escaping, trust action, saved-connection payload).

## [14.26.0] - 2026-12-17

### Added
- **AI activity rail (UX-01).** A new panel of the page layout with three zones: **Now** (running sessions of the signed-in user with server, mode chip, provider/model, elapsed time, tokens/cost, Stop and End; connected AI apps), **Needs you** (pending approvals across all sessions, newest first) and **History** (recent sessions with their last tool calls, decisions and results, and a link to the full transcript). It follows the existing layout persistence (dock, stack, float, hide, lock) and becomes a tab in the right panel on narrow screens. A new top-bar activity button shows a badge with the number of waiting approvals and opens the approval inbox.
- **Approval inbox and risk cards (UX-02 start).** The top-bar activity button and the rail open an approval inbox listing every pending approval across all AI sessions with server, client, age/expiry, the exact command or diff (never truncated, monospace scroll area), the model's reason and why WRM asks. Actions: Approve once, Deny, Edit (when the engine allows editing), Copy command, Transcript. Bulk Deny is allowed for waiting approvals; bulk approve is not. Kept-for-later requests are labelled and can still be approved or denied until they expire.
- **Display-only risk classes.** Approvals now carry `risk` (`read`, `change`, `destructive`, `unknown`), `rule` and `editable` fields for the UI: reads and sensitive reads are read; commands, file writes and transfers are change; power, full-access overrides and destructive rules are destructive; addon/host calls and opaque sandbox requests are unknown. The permission engine still decides; these fields never grant or bypass anything.

### Changed
- The cross-session active list (`/api/mcp/active`) includes the session mode, purpose, title and start time with each waiting approval; stored kept-for-later approvals include mode and purpose. The session's own view already exposes the same approval fields.
- New approvals are announced by auto-opening the rail (on desktop, without stealing keyboard focus) when the panel is not visible; on phones the existing notification and badge remain.

### Tests
- `remote-manager/v1426_ai_rail_test.go` (risk classification, approval payload and cross-session pending list, other-user isolation, list clears after decision).
- `tools/test-ai-rail.js` (risk cards, escaping/no truncation, editing rules, kept-for-later and opaque requests).

## [14.25.0] - 2026-12-17

### Added
- **Command palette (UX-04).** `Ctrl/Cmd+K` or the search button in the top bar opens a search-and-command palette: connections (opens terminal/files/desktop/web as usual), common actions (new connection/window, quick connect, settings tabs, tunnels, monitoring, Git, storages, chains, shares, keys, help, lock), help articles, and recent items (per user, in this browser). Keyboard navigation with arrows/Enter/Esc, focus restored on close, no bypass of permissions or approvals. `static/command_palette.js`, en/hr strings.
- **`wrm doctor` / `wrm -doctor` (UX-10 start).** Read-only installation diagnostics with clear fixes: version, data directory writability, database file/SQLite header/quick_check, encryption key source/validity/permissions, web server `/healthz`, HTTPS configuration, guacd reachability and remote-desktop policy. `-doctor-json` prints JSON; output never contains key material or secrets. Exit code 1 only on failing checks.

### Tests
- `remote-manager/v1425_operator_focus_test.go` (doctor text/JSON and key validation without leaking key material).

## [14.24.0] - 2026-12-17

### Security
- **Connection sandbox Phase 0/A: safe content defaults.** New settings make terminal output, downloads and remote desktops safe for untrusted servers. Business and Enterprise require the safe values; Security policies shows the new Terminal and Remote desktop options.
- **Terminal output hardening.** OSC 52 clipboard writes are blocked by default (with a one-time warning) and only work when the administrator turns `terminal_clipboard_write` on. Links printed in a terminal are http/https only and ask before opening (`terminal_links`: off, confirm, open; default confirm). Inline images (OSC 1337) are ignored and `terminal_inline_images` defaults off. Terminal titles are sanitized/not rendered and the old automatic WebLinksAddon is replaced by a validating link provider. Replay terminals use the same handlers.
- **Remote desktop opt-in.** guacd clipboard copy/paste is disabled unless the administrator enables `desktop_clipboard` and the connection also sets `clipboard=true`; audio defaults off and needs the connection option. Browser-to-guacd clipboard and file/put/get streams are dropped unless `desktop_clipboard`/`desktop_file_transfer` are enabled. Desktop clipboard reads/writes in the browser follow the same policy.
- **Guacd and tunneling defaults.** The managed guacd container runs with `--cap-drop=ALL`, `no-new-privileges` and a 128-process limit; the compose service sets the same. Remote port forwarding (`tunnel_remote_forward`) defaults to `off` (administrators can opt in).
- **Preview/download guarantees remain strict:** HTML/SVG/JS/XML previews stay escaped text or attachment, with `nosniff` and sandbox CSP; PDF stays behind the native-viewer CSP.

### Tests
- `remote-manager/v1424_sandbox_test.go`; guacd container argument assertions.

## [14.23.1] - 2026-12-17

### Fixed
- **Documentation housekeeping.** Reconciled `ROADMAP.md` with delivered addon and Medium work, fixed the malformed v14.15.8 heading in this changelog, and updated the README limitation list for OIDC, LDAP/AD, SCIM and the remaining SAML/Kerberos/passkey gaps.

## [14.23.0] - 2026-12-17

### Security
- **Addon MCP tools obey the app proxy gates.** A viewer cannot call changing addon tools (only GET tools), and an instance with `step_up_hours` now requires a fresh WRM confirmation for changing tools on the MCP path; the role and step-up are re-checked immediately before sending.
- **Addon notifications are restricted and capped.** Only the instance owner, operators and administrators may send them; messages are capped per user and instance (and 30/min per addon), audited as `addon.notify`, sanitize link schemes and show the instance id in the title instead of caller-chosen text; pruning removes only old addon rows and route addresses are hidden from non-managers. Teams cards escape Markdown.
- **Addon permission atoms include reach.** Updates that change `app.path`, `app.healthPath`, `app.readPaths`, `app.stepUpPaths`, MCP tool paths/params/descriptions, `servers.fields`, `servers.push`, or job path/interval/state need fresh approval; narrowing still needs none.
- **Addon app sessions and cookies.** All app cookies use the instance prefix `a<instance>_` and only that instance's cookies are forwarded; app access follows WRM session expiry, idle timeout, disabled users, lockdown and screen lock in server mode.
- **Encoded path traversal refused.** `wrm:app.http`, addon MCP path parameters and `http.paths` reject encoded dot segments, backslashes and double encoding.
- **Legacy v1 panels lose the connection inventory**, their toasts get the v2 capability and rate limits, and production refuses loopback plain-HTTP community indexes.

## [14.22.0] - 2026-12-17

### Security
- **Host-key accept is bound to its requester.** Pending keys remember the requesting user; another user cannot accept them, and only an administrator can replace an already trusted host key.
- **Screen lock covers direct session endpoints.** Locked sign-in sessions get HTTP 423 on password changes, session revocation, step-up confirmation, OIDC start and connection authorization (SSH/desktop/files/share/API), while `/api/auth/me` stays available.
- **Integration secrets need step-up and re-entry.** Notification channel and AI provider changes require step-up; changing a notification endpoint or AI provider base URL/kind no longer keeps a stored secret and asks for it to be entered again.
- **Administrator e-mail changes require step-up** like other privileged account changes.

## [14.21.1] - 2026-12-16

### Fixed
- **Release asset upload.** The release job no longer passes both `./wrm-pro-*` and `./*.AppImage` to `gh release upload`; every AppImage matched both globs and the second upload failed with HTTP 422 (`ReleaseAsset.name already exists`), which left the automatic releases as drafts. The single `./wrm-pro-*` glob uploads every binary and AppImage once; checksums, signature, SBOM, container digest and packages continue in the same job and the release publishes automatically.

## [14.21.0] - 2026-12-15

### Security
- **Central destructive guard covers the bypass corpus.** Recursive deletes are refused for protected system and data trees (`/home`, `/var/www`, `/var/lib`, `/srv`, `/opt`, `/backup`, etc.) and for glob, brace, variable or substitution targets; pipes into `xargs`, `find -delete/-exec`, `busybox`/`toybox`, `env -S`, `watch`, `docker exec`, remote `ssh` commands, interpreters running destructive code, disk wipers/encryption (`cryptsetup`, `nvme`, `hdparm`, `sg_format`, `mdadm`, `zpool`/`zfs`/`btrfs`, `dmsetup`, `multipath`), archive encryption (`openssl enc`, `gpg`, `age`, `7z`/`zip`/`rar`, `tar` of protected data), cloud/volume destroy commands, log truncation and `journalctl --vacuum*` are refused. PowerShell and cmd scripts go through the same guard, including `ForEach-Object`/`%` delete loops, `for /d` deletion, encoded/dynamic execution, shadow-copy/backup deletion, `bcdedit`, `wevtutil cl`, `reg delete`, `cipher /e`, `manage-bde -off`, `diskpart` and `format`. Overlong commands fail closed.
- **Full access cannot override the core destructive class.** `aiFullAccessDecision` keeps `rm_root`, `mkfs`, `shred_disk`, `audit_off`, `protected_write`, `wrm_recovery`, `windows_recursive_delete` and the other core rules refused; `ai_full_access_blocked` now defaults to `deny`. An administrator can still choose `ask` explicitly for their own blocked patterns.
- **Blast-radius response.** Every blocked destructive attempt is audited (`ai.destructive_blocked`); after five attempts by one user in two minutes WRM raises `security.alert` (`ai_destructive_burst`) and turns on the AI kill switch.
- **Safer defaults and level floors.** New installs start with `ai_mcp_modes=read_only,ask`, `ai_auto_until_grant=0`, `ai_sensitive_reads=deny`, `network_tools=admins`, `turn_bind=127.0.0.1` and MCP scopes `read_logs,run_readonly`. Business and Enterprise force the safe AI values (`ai_mcp_modes`, `ai_auto_until_grant`, `ai_mcp_elicitation`, `ai_sensitive_reads`, `ai_allow_power`, `ai_full_access_blocked`, `ai_full_access`).
- **Loopback binds and proxy-safe setup.** WRM listens on `127.0.0.1` unless `LISTEN_ADDR` is set; TURN listens on `turn_bind` (default `127.0.0.1`); addon app listeners bind to loopback or one explicit WRM interface, never a wildcard. The first-run setup code is still required when a loopback request arrives through a wildcard listener or proxy.
- **Egress checks for BMC and network tools.** BMC addresses are validated at save and dial time and Redfish/IPMI connections use the egress guard; network tools validate targets and dial through the egress guard, refusing cloud metadata and link-local targets always and private targets under `public_only`. `network_tools` defaults to administrators.
- **Origin checks and local binaries.** `WRM_ALLOW_ANY_ORIGIN=1` no longer disables WebSocket origin checks (only API request Origin checks, with a startup warning). A newer binary in the installation folder is probed or executed only after its SHA-256 matches `SHA256SUMS.txt` verified with the project's release key.
- **Windows service location.** Installing the Windows service copies the running binary into `%ProgramFiles%\WRM\wrm-pro.exe` before registering the service.

### Changed
- Docker images listen on `0.0.0.0:8080` so published container ports keep working; `docker-compose.yml` also sets `WRM_TURN_BIND=0.0.0.0`.

### Tests
- `remote-manager/v1421_security_test.go`; updated destructive/full-access/network-tools and local-binary tests.

## [14.20.0] - 2026-12-15

### Security
- **Destructive and addon approvals happen only in WRM.** An MCP client's elicitation answer can approve ordinary commands, edits, transfers and sensitive reads, but destructive rules, full-access overrides of them and addon/host changes stay open for the user to decide in WRM (with step-up when `require_step_up` is on). An app answering "approve" for such an action is treated as a closed question and audited (`ai.approval_wrm_only`). MCP elicitation (`ai_mcp_elicitation`) now defaults to off; administrators can enable it explicitly.
- **Approval keys cover the whole call.** Host, addon and addon-MCP approvals hash the complete input (instance, params, body, files, draft, input; the human reason is excluded), so one deferred approval cannot approve another instance, body or draft. Addon-MCP request bodies and `addon_run` inputs are shown in the approval.
- **Kept-for-later approvals are bound and discarded safely.** Only a normal MCP close/disconnect or idle end keeps them; revocation, grant editing, kill switch, lockdown, administrator kill and policy changes discard them. A stored approval is bound to the connection id, mode and grant policy signature, rechecks that the connection and user are still allowed before recording it, and `runLater` applies the same full-access, addon and scope checks as a normal call before running.
- **MCP storage writes and deletes obey the policy and budget.** `storage_write` and `storage_delete` require an active automatic-mode window whose allow/deny and path lists match the exact `storage_write|storage_delete <storage> <key>` action, and consume one action from the connection's persisted automatic budget under a lock shared with server tool calls. Refusals and successes are audited with the grant and storage key.
- **Server-computed automatic limits.** Caller-supplied `Used` and `Until` are ignored when creating or editing AI connections and panel sessions; the server computes the window and ties `until_grant` to the connection's expiry. MCP automatic actions are reserved atomically from `mcp_tokens.auto_limits` under a lock across parallel calls and sessions; editing a grant preserves active counters only while the policy itself is unchanged.
- **Least-privilege defaults.** `mcpDefaultScopes` is now `read_logs,run_readonly`; write, edit, transfer, addon and storage scopes are explicit administrator choices. Installations still storing the old default are narrowed once on startup; a custom list is untouched.
- **Chains stay within the granted servers.** `chain_test`, `chain_get` and `chain_draft` refuse a chain whose server nodes use connections outside the AI connection's `conn_ids`.
- **Step-up and token revocation.** Creating a personal token, approving OAuth consent and turning on user full access require step-up. Changing a password, using a reset link, an administrator resetting a password or 2FA, and the server-side password reset revoke the user's AI connections and end their sessions.

### Tests
- `remote-manager/v14192_ai_security_test.go`, updated `v13153_storage_mcp_test.go` and `mcp_test.go`.

## [14.19.2] - 2026-12-15

### Security
- **The release signing key stays out of the build artifact's process.** `SHA256SUMS.txt` is signed in a separate `sign-release` job with the small maintainer tool `remote-manager/cmd/release-sign`, built from the repository source, instead of executing the downloaded WRM binary while `RELEASE_SIGNING_KEY` is in its environment. The tool checks the key against the built-in public key before writing the signature; the release is published only after the signature and the container digest are ready.
- **Least-privilege pull-request builds.** The binary and AppImage build jobs use `contents: read`; release packages pass to the tag-only finalize job through short-lived workflow artifacts. Docker publishing moved to a tag-only `docker-publish` job with package and provenance permissions, so PR runs cannot push images.
- **Container supply chain.** Both Dockerfile base images are pinned by digest (pulled through the mirror registry build argument). Release images are pushed with an SBOM, carry a GitHub/Sigstore provenance attestation in the registry, and their immutable digest is recorded in `container-digest.txt` in the release.
- **GitLab mirror token only on trusted refs.** The mirror workflow runs on pushes to `main` and `v*` tags (other branches are mirrored by the daily run or a manual dispatch), not on arbitrary branch pushes.
- **Narrower gitleaks allowlist.** Test files are scanned for secrets again; only the documented invented fixture literals and vendored third-party files are allowlisted.

### Tests
- `remote-manager/cmd/release-sign/main_test.go`: signature format, context, changed manifest and expected-public-key checks.

## [14.19.1] - 2026-12-15

### Fixed
- **AI command parser fails closed.** `$'…'` (ANSI-C quoting, escapes such as `\x2f` hide a path), `$"…"` and `$[…]` make a command unparseable; unquoted brace expansion (`shado{w,}`, `{1..9}`) makes it opaque. Such commands are never read-only and ask in automatic mode, also with `*` in the allow list.
- **Input redirection in automatic mode.** `cat < /etc/shadow` is checked against the sensitive files like an argument; before, the automatic mode ignored input redirections.
- **Blocked commands per simple command.** `ai_blocked_commands` patterns are compared with the raw line and with every simple command after quotes, extra spaces and wrappers (`sudo -n`, `env`, `timeout`, `nice`, `xargs`, `sh -c`) are removed.
- **Approval edits only for commands.** Only a shell command, a PowerShell script or a file's new content can be edited in an approval; reads, transfers and addon calls are approved as shown, and the server ignores an edit for them.
- **Windows file reads.** `win_files` refuses alternate data streams, 8.3 short names, trailing dots, `.`/`..` components and paths through links or junctions; folder searches skip files that may hold secrets (the same list as single files).
- **AI writes and transfers.** A write goes to the checked real path and refuses a symbolic link in its place or a directory that now leads elsewhere (no-clobber for a new file). A transfer re-checks that the source is still the regular file and the destination directory still the checked one, and creates its temporary file exclusively.
- **Git paths.** Repository tree listings (also cached ones) with absolute, `..`, backslash, tab or control-character paths are refused before a deploy; environment rollback refuses a deploy manifest with such paths or with tabs or line breaks in a directory's mode or owner, and install rollbacks skip such paths from `updates.jsonl`.
- Journal unit names are shell-quoted in log search, log patterns and monitoring log reads.
- Tests: `v14191_parser_test.go`.

## [14.19.0] - 2026-12-15

### Added
- **Monitoring without an agent.** New and bulk-enabled servers are read over their SSH connection with read-only commands (`/proc`, `df`, `systemctl`, `ps`, `timedatectl`): CPU, memory, swap, load per core, I/O wait, disks and inodes, network rates, processes, TCP connections, failed systemd units, pending reboot, clock sync and the busiest processes. Mode `agentless` is the default for servers without a saved configuration; Zabbix modes stay.
- **Alert limits and reasons.** Per server warning and problem limits for CPU, memory, swap, disk, inodes and load per core, polls in a row for CPU and load, certificate days and pending reboot. Every sample carries its reasons (`cpu`, `disk`, `check`, `log`, `failed_units`, …), shown on the card and in notifications.
- **Checks on the server.** systemd service, Docker container, HTTP address (expected status), TCP port, process and TLS certificate expiry, run on the monitored server in the same SSH pass, never from WRM. *Suggest from server* (`POST /api/monitoring/services/discover`) lists running services, containers and listening ports.
- **Log alerts.** A log file or `journal:unit` and a text or regular expression; each poll reads only the new part (at most 8 MiB, rotation detected), counts matching lines and keeps the last three. A hit sets warning or problem for the hold time and records an event.
- **Events and history.** Table `monitor_events` (state changes and log alerts, 1000 per server) with `GET /api/monitoring/events`; hourly roll-ups (`monitor_rollups`, 90 days) behind `GET /api/monitoring/history?range=1h|6h|24h|7d|30d|90d` (average, minimum, maximum, availability). `GET /api/monitoring?spark=1` adds the last 30 CPU and memory values and the day's availability.
- **Monitoring overview.** Counters per state that filter the cards, *Select shown* and **Start/Stop monitoring** for many servers (`POST /api/monitoring/bulk`), cards with reasons, sparklines, disk bars, checks, log alerts and busiest processes, 📈 history charts per range with the server's events, a settings dialog for transport, limits, checks and log alerts, and an **Events** tab.
- **Log patterns.** Logs → **🧩 Patterns** groups the last lines of the chosen logs into templates (`POST /api/monitoring/logs/patterns`) with count, level, first and last time, a timeline, *new* and *rising*. Per pattern: search all logs, **🔔 Alert on this** (adds a log alert) and ask the AI; *Ask AI about these* sends the most frequent patterns.
- Tests: `v1419_monitoring_test.go`; `tools/test-monitoring.js` covers the overview and pattern alerts.

### Changed
- Saving the monitoring settings keeps the alert limits, checks and log alerts.

## [14.18.0] - 2026-12-14

### Added
- **Addon notifications into notification channels.** Per instance an administrator routes an addon (🔔 **Notifications** in Settings → Addons) to one or more notification channels (e-mail, webhook, chat, …) with a recipient where the channel allows one, a minimum level (`info`, `warn`, `error`) and optionally the state changes of its background checks. `wrm:notify` from the panel (besides the toast) and check state changes (`down` = error, `warn`/`paused` = warning, back to `ok` = info) go through the normal notification queue, attributed `addon: <name> (<instance>)`; at most 30 a minute per addon, the same level and text within 5 minutes once. Audit `addon.notify_routes`. API `GET|PUT …/instances/{id}/notify/routes`, `POST …/instances/{id}/notify`.
- **Addon tools for AI connections (`mcp.tools`).** An addon with `app.proxy` declares up to 16 tools (`name`, `description`, `method`, `path` with `{param}` placeholders, `approval`, `params` schema). AI connections with the new scope **`addon_tools`** (allowed by an administrator in `ai_mcp_scopes`) see them as `addon_<addon>_<name>` with `session_id`, `instance` (id or name), `params` and `body`. They run in the AI session as the AI connection's user: the app gets `X-WRM-User`, `X-WRM-Role` and `X-WRM-AI`. A GET tool without `approval` is a read; every other tool asks the user before each call, also in the automatic mode, and is not offered to read-only connections. The answer (64 KB) is returned as data, not instructions. Audit `addon.mcp_tool`. Lint code `E_MCP_TOOL`.
- Tests: `addons_notify_test.go`, `addons_mcp_test.go`.

## [14.17.0] - 2026-12-14

### Added
- **Addons: server lists (`servers.read`).** An apiVersion 2 addon declares `servers` (`tags`, `fields`, `secrets`, `push`). Its panel asks `wrm:servers` for the viewer's connections with one of the tags: name, host, port, tags, folder and the addon fields it names, never passwords or keys. Setting `addon_servers` (`off`, `admins`, `all`, default `all`) decides who may use it (`E_SERVERS_OFF`).
- **Addon fields and secrets per connection.** Connection menu → **Addon fields…**: free `name=value` fields (up to 50) and named secrets (up to 20, encrypted, write-only in the UI). With `servers.push` and `app.proxy`, WRM PUTs the list with the named secrets to the app's path, server to server with the instance key, when the window opens, after a change and every 10 minutes (unchanged lists at most every 10 minutes). Audit `connection.addon_fields` (names only).
- **Addons: background checks (`jobs`).** Up to 4 checks per addon (`id`, `path`, `intervalSec` 10-3600, optional `state` with `list`, `key`, `label`, `field`). WRM GETs the app path of every configured instance, also with no window open, keeps 24 hours of history and records state changes of items (`ok`, `warn`, `down`, repeated changes within 5 minutes once). Failures back off (interval x 2^n, at most 1 hour); after 10 in a row the check pauses until someone resumes it in **⚙ Server** (audit `addon.job_resumed`). Lint code `E_JOB_LIMIT`.
- **Overviews for panels.** `wrm:history` (points and state changes), `wrm:instances` (all instances the viewer can see, with server, online state and last check) and `wrm:app.http` (GET of a path listed in `app.readPaths` of any visible instance, as the viewer) let one panel show all instances of an app.
- Lint, schema and llms.txt know `servers`, `jobs`, `app.readPaths`; new codes `E_SERVERS_OFF`, `E_JOB_LIMIT`.
- Tests: `addons_servers_test.go`, `addons_jobs_test.go`.

## [14.16.0] - 2026-12-14

### Added
- **Addons: internal web apps (`app.proxy`).** An apiVersion 2 organisation addon declares `app` (`port`, `path`, `websocket`, `streaming`, `identity`, `healthPath`, `stepUpPaths`). Each instance is bound to an SSH connection an administrator picks (**⚙ Server**); WRM dials `127.0.0.1:<port>` through it (jump hosts and proxies included) and serves the app on its own origin: a port per instance from `addon_app_ports`, or `app-<instance>.<addon_app_domain>`. HTTP/1.1 and WebSocket, unbuffered streaming, 16 MB request bodies, per-instance rate and concurrency limits, idle close after `addon_app_idle_minutes` (an open WebSocket counts as activity).
- **Access to the app origin** only with a one-time ticket from WRM, turned into an HttpOnly cookie bound to user, instance and WRM sign-in session (12 h); signing out ends it. Cross-origin posts and WebSockets are refused. Responses keep the app's CSP and add `connect-src 'self'` and `frame-ancestors <WRM>`; `X-Frame-Options` is removed. HttpOnly app cookies are kept per instance; cookies that would shadow WRM's are dropped.
- **Identity, roles and step-up.** With `app.identity` every request carries `Authorization: Bearer <instance key>`, `X-WRM-User`, `X-WRM-User-Id`, `X-WRM-Role`, `X-WRM-Instance` (browser copies are stripped). Instance key: random, encrypted, rotatable. Roles per instance from WRM roles, teams or users (`viewer` cannot send non-GET requests). Optional step-up: changes need a WRM confirmation within N hours.
- **Audit:** `addon.app_open`, `addon.app_close`, `addon.app_request` (every non-GET), `addon.app_configured`, `addon.app_key_rotated`.
- **`distribution: private`** in addon.json: such an addon is never installed from the community registry.
- Lint and schema know `app.proxy`, `app` and `distribution`; new codes `E_APP_PORT`, `E_APP_TUNNEL`, `E_APP_IDENTITY`, `E_PRIVATE`. Coded manifest errors keep their code on install.
- Settings `addon_app_ports`, `addon_app_domain`, `addon_app_idle_minutes`; WRM's CSP allows framing the app origins.
- Tests: `addons_app_test.go` (fake app behind the test SSH server: identity headers, cookies, WebSocket, roles, step-up, sign-out, port and domain mode, key rotation).

## [14.15.9] - 2026-12-14

### Fixed
- **Double-click on a connection in the tree did not open it.** Every plain click redrew the whole tree (`renderTree`), so the second click of a double-click hit a new element and, depending on the browser, no `dblclick` reached the connection. The tree now opens a connection on the click with `detail === 2`, redraws on a plain click only when a selection has to be cleared, and no longer listens for `dblclick` (no double open). Ctrl/Cmd+click selection and the single tap on touch screens are unchanged.
- Tests: `tools/test-conn-dblclick.js` (real mouse double-click, Ctrl+click, single click).

## [14.15.8] - 2026-12-13

### Fixed
- **Raw database errors reached the browser** as *500* with table and column names. `jsonError` now logs them and answers neutrally: a unique-constraint conflict is *409 An entry with this name already exists*, a busy database *503*, other SQLite errors *Database error (details in the server log)* (`publicDBError`).
- **Nested queries could exhaust the connection pool**: the addon HTTP log, addon instance list, Medium activity and proxy export looked up user or credential names inside an open `rows` loop, so 32 such requests at once could wait for ever for a second connection. Names are now looked up after the rows are closed; Medium activity reads its output policy before the query.
- **Shared rooms**: the *room full* check and the join now happen under one lock (more participants than the limit could join), and a newcomer no longer lands in a room the last leaver just dropped.
- **MCP**: approval questions still open when a tool call ends (timed out, expired, result first) are forgotten instead of piling up for the life of the connection.
- **Remote desktop clipboard**: the local clipboard is sent to the desktop on focus and before Ctrl+V / Shift+Insert, no longer when the pointer merely enters (some browsers showed a paste or permission prompt).
- The help search field has the theme's style; the ‹ › buttons of the window tab strip show only when the tabs overflow.
- Tests: `TestPublicDBError`.

## [14.15.7] - 2026-12-13

### Fixed
- **A panic in a background goroutine ended the whole server.** Long-running loops (monitoring, status, notifications, guacd auto start, storage status, chains, mail, OIDC revalidation, LDAP sync, lockdown watch, SIEM export) now restart after a panic (`goSafeLoop`), and terminal, desktop, chain-check, monitoring-check and session-kill goroutines recover (`recoverGo`) after running their own cleanup; the panic and its stack are logged.
- **A remote desktop whose browser disappeared stayed open** (guacd, jump tunnel and SSH) until TCP gave up, often 15 minutes or more: the desktop websocket now has a 3 minute read deadline (the browser pings far more often, also in a hidden tab).
- **Ending many sessions at once** (lockdown, revocation, disabling a user) waited up to a minute per stalled client: sessions are now ended in parallel with a bounded wait. Stopping or restarting WRM ends terminals and desktops before the database closes, so their sessions and recordings are finalised instead of staying active until the next start.
- Five handlers (session revoke, host key removal, SCIM token rotation and revocation, CLI reset decision) panicked on a nil result when the database was busy; they answer 503 now.
- AI approval events are marshalled from a copy (data race with *later* and *run now*).
- `ipmitool sol deactivate` before a Serial-over-LAN console has a 15 second timeout (an unreachable BMC held the terminal); upload requests accept at most 32 form fields; the Git relay transport stops waiting when its request is cancelled.
- Tests: `v14157_robust_test.go` (loop restart after a panic, cleanup before recover, parallel session kill).

## [14.15.6] - 2026-12-13

### Fixed
- **English texts in the Croatian interface**: the server-to-server transfer (dialog, progress bar, every status, toast and error), the file conflict, pre-check and transfer-close dialogs, the close-window dialog, the connection form (protocol and authentication options, name placeholder, "no folder"), the guest share password page, the session context menu, file manager confirms and errors, *Download as ZIP*, sidebar and top-bar tooltips (`data-i18n-title`, kept in step when the sidebar or panel is collapsed), tab scroll buttons and the help close button. 136 new keys (`xf_*`, `ux_*`).
- Croatian values that were still English (*Admin panel* → *Administracija*, *Upload*, *Offline bundle*, *Jump host* …), also in four Croatian help articles. `storages.js` defined `stg_upload` twice, so the *Allow adding new files* switch read "Upload"; it is `stg_allow_upload` now.
- **Policies respected in the interface**: with `desktop` off, RDP, VNC and Telnet are not offered in the connection and quick-connect forms and such connections do not open (a translated notice instead of an English error inside the window); *Tools from here* and *Check ports* follow `network_tools`; the Tools button hides only when network tools, serial, proxies and broadcast are all unavailable, and the proxies item follows its policy.
- **Confirmations**: deleting a locked session names the lock in a second danger confirm before it is forced; *Save current windows here* is hidden for locked sessions; clearing an addon secret and removing the screen-lock PIN ask first. The close-window dialog also mentions a connected remote desktop.
- Regenerating recovery codes says that new codes were generated and the old ones no longer work (it showed "Two-factor authentication is on").
- Example snippets are created in the interface language and are not added twice.
- `tools/check-ui.js` also checks `storages.js`.

## [14.15.5] - 2026-12-13

### Fixed
- **Terminal selection picked the wrong (often empty) lines** when *Appearance → Interface size* was not 100 % or the terminal sat in a scaled Workboard tile: xterm.js maps the pointer with its own unzoomed cell size, so the error grew towards the bottom of a tall or docked pane. Terminals (also Web Serial) now undo the zoom of their ancestors and scale the font instead (`termUnzoom`), and refit when the size changes.
- **The page could jump up and down while working in a remote desktop**: under a zoom the page was taller or shorter than the window (`100vh` scales with CSS zoom) and could be scrolled by scripts; the tab bar called `scrollIntoView`, which scrolls every ancestor, on every click, and a desktop click focused the window twice. `body`/`#layout` now use `100%` with `overflow: clip`, the tab strip scrolls only itself, and a desktop click focuses once.
- **Dialogs, menus and drags under a zoom**: `vh`/`vw` in CSS are divided by the zoom (`--uiz`), so Settings, New connection, Storage, Chains and the Panels menu stay inside the window; the dialog ▁ ⤢ ↺ bar and resize grip, context menus and top-bar menus are placed at the pointer; windows, floating panels, the transfer box, monitoring log panels, the sidebar, the right panel and the bottom dock move exactly as far as the pointer.
- **Remote desktop keyboard**: held keys (Alt, Ctrl) are released on both sides when the desktop loses focus (Alt+Tab); Esc and Alt+N typed into a desktop no longer also close WRM panels or open a window; Enter and Space on the desktop toolbar work; clicking a desktop's tab gives it the keyboard, also after copying; a reconnect starts on fresh elements instead of piling up listeners of the previous client; the toolbar no longer wraps to a second line (which rescaled the picture).
- **Closing and leaving**: closing a window with a connected desktop and leaving the page with open desktops now ask first, like SSH (texts translated).
- A terminal's selection timer is cleared when it closes; a duplicate `copyText` was removed.
- Tests: `tools/test-term-zoom.js` (selection near the bottom of a tall terminal and a window drag at 80, 100, 125 and 150 %).

## [14.15.4] - 2026-12-13

### Fixed
- **AI apps told the user to sign in to WRM again although the WRM tools worked.** A second MCP server or claude.ai connector also named `wrm` (for example an old `claude mcp add` HTTP entry or a connector to a LAN address that the cloud cannot reach) shows *needs authentication*, and the AI took that for WRM. WRM's MCP instructions and the plugin's `wrm` skill now say: check with `list_connections` first, ignore another `wrm` entry, and ask for a new sign-in only when a WRM tool itself answers HTTP 401 or the saved access expired; when WRM does not answer, wait and retry. Claude plugin 1.2.7.
- Tests: the setup-all test points `USERPROFILE`, `APPDATA` and `LOCALAPPDATA` into its own folder, so a run on Windows no longer writes into the real Claude app config (PR #223).

## [14.15.3] - 2026-12-12

### Fixed
- **AI apps still asked to sign in again after a pause**: WRM dropped an MCP session after one hour without requests and forgot all sessions when it restarted. An AI app with an hourly or slower loop then got *404 session not found* on every call (eight parallel `open_session` calls at once) and the AI started a new sign-in. Now WRM continues a session it no longer knows under the same, still valid AI connection (only a well-formed id that no other session uses; audited as `mcp.resumed`; AI sessions opened through the old session are not restored), keeps idle sessions for 24 hours instead of one, and the WRM bridge reopens one session for all calls that fail at once, retries twice and tells the AI not to sign in again. Claude plugin 1.2.6.
- Tests: `TestMCPResumeForgottenSession` and a bridge test with eight parallel calls after a lost session (`tools/test-mcpb-restart.js`).

## [14.15.2] - 2026-12-12

### Fixed
- `run_powershell` on Windows servers refused scripts longer than about 2400 characters, although its description promises 8000. The script now travels on the WinRM input stream (base64 in `Send` messages of at most 32000 characters) and a short bootstrap command reads and runs it, so the command line stays the same length whatever the script's size. The limit is 8000 characters, as for `run_command`.

## [14.15.1] - 2026-12-12

### Fixed
- **AI apps asked to reconnect WRM shortly after connecting** although the sign-in was valid for days. The WRM bridge (Claude plugin, Claude Desktop extension, "all AI apps" setup) went into local mode when WRM did not answer while the app started it, and then offered only `wrm_connect`; apps that had already used WRM tools in the conversation lost them and showed *Reconnect*. The bridge now saves WRM's tool list next to the connection file (`~/.wrm/mcp-tools.json`) and offers it while the saved access is valid, reconnects to WRM on the next tool call, tries a refused connection at start up to three times (`WRM_MCP_INIT_TRIES`), and logs an unexpected error instead of exiting. Start, stop and connection problems appear in the app's MCP log (`wrm-mcp-bridge:` lines). Claude plugin 1.2.5.

### Changed
- **More than 50 servers per AI connection**: the fixed limit of 50 servers per AI connection (token or approved app) is now the policy `ai_mcp_max_connections` (default 1000, 1 to 10000, `WRM_AI_MCP_MAX_CONNECTIONS`), shown as *Servers per AI connection* in the AI connection settings.
- Tests: `v14151_mcp_limit_test.go` and a third bridge test in `tools/test-mcpb-restart.js` (tools offered while WRM is down, reconnect on the next call, only `wrm_connect` once the access expired).

## [14.15.0] - 2026-12-11

### Added
- **AI and MCP on Windows servers through PowerShell remoting (WinRM)**: an RDP connection gets the option *PowerShell remoting for AI (WinRM)* (`winrm` = `http` | `https`, `winrm_port`, `winrm_verify`). The AI assistant (AI button on the RDP window) and AI connections (MCP) then reach the server with the RDP connection's host, user, password and domain. Built-in WinRM client (`winrm.go`): NTLM on one connection, every message sealed with the NTLM session key over HTTP (the multipart/encrypted format Windows requires while `AllowUnencrypted` is false), TLS 1.2+ with channel binding over HTTPS, jump hosts supported.
- **Windows tools** (`ai_winrm.go`): `win_system_info`, `win_event_log` (log, level, hours, source, event id, text), `win_services` (also automatic services that are stopped), `win_disks`, `win_processes`, `win_network`, `win_files` (list folders such as `C:\IR`, last lines of a file, text search through a folder), `win_security_check` (build and patch level, pending restart, local administrators and accounts, password policy, firewall, ports, SMBv1 and signing, RDP NLA, SCHANNEL protocols, NTLM level, WDigest, antivirus; with `updates` a Windows Update search for missing updates) and `run_powershell`.
- The same permission engine as on SSH: the fixed tools only read; `run_powershell` runs directly only for a plain pipeline of reading cmdlets, otherwise it asks (or follows the automatic-mode allow list, stage by stage) and is refused in read-only mode. Destructive scripts are refused (formatting or clearing disks, clearing event logs, deleting shadow copies or backups, `bcdedit`, deleting a drive root or the Windows folder, switching off PowerShell remoting); restart and shutdown follow `ai_allow_power`. Windows files that may hold secrets (registry hives, `ntds.dit`, setup answer files, key stores, `web.config`) need an approval and are redacted.
- Setting `ai_windows` (default on, `WRM_AI_WINDOWS`): administrators can switch the feature off. AI connections list Windows servers with 🪟.
- Help article *AI and MCP on Windows servers* (en, hr); tests `ai_winrm_test.go` (classifier, policy, quoting, a fake WS-Management server, MCP approval round trip) and `tools/test-ai-windows.js`.

### Security
- Built with Go 1.27.5 (fixes in net/http, HTTP/2, mime/multipart and encoding/json), `github.com/pkg/sftp` v1.13.13 and `golang.org/x/crypto` v0.61.0, which govulncheck reported.

## [14.14.1] - 2026-11-14

### Added
- **GitHub wiki generated from the help**: `tools/wiki/build-wiki.js` turns the 34 help articles of `remote-manager/help/en` and `help/hr` into wiki pages (one per article and language, with links to the other language and to the previous and next article), a home page per language with every section, keyword indexes (`Keyword-index`, `Indeks-pojmova`), a sidebar, and *What's new*, *How WRM compares* and *Quick start* taken from the README.
- **Screenshots of every feature**: `tools/wiki/screenshots.js` signs in to a fresh WRM, adds invented demo folders and connections, and for every article opens the feature it explains (its `open:` target) or the help panel, in English and Croatian, plus the main screen and the phone layout.
- **`Wiki` workflow** (`.github/workflows/wiki.yml`): on pushes to `main` that touch the help, the UI, the README or the generator it builds WRM, takes the screenshots, generates the pages and force-pushes them as one commit to the repository's wiki. If the wiki repository does not exist yet it only warns.
- Tests: `tools/test-wiki.js` (every article in both languages, no broken wiki links, README sections found), run with the other UI checks.

### Fixed
- *Open it* in Help for an administration tab loaded the admin panel twice; the first load could finish last and show *Overview* instead of the requested tab.
- The audit log no longer throws in the browser when its tab is changed while the list is loading.

## [14.14.0] - 2026-11-13

### Added
- **Help panel** (`static/help.js`): **?** in the top bar, **F1** (not while a terminal has the focus) or the account menu opens Help on the side. *Topics* lists every article by section with the articles about the open dialog first; search folds Croatian letters; each article links to the same file on GitHub and has *Open it* for the feature it explains.
- **⌖ Pick**: click a part of WRM or drag a frame around an area (Esc cancels). Help shows the articles whose UI selectors match it and passes the picked part (its title, location and visible text, never form values) to the help AI as context.
- **Help AI chat** over `POST /api/help/ask` (server-sent events). Answers may carry a `wrm-actions` block; the browser keeps only known actions (`open` with a whitelisted target, `connection` with name/protocol/host/port/username/folder, `connect`, `assistant`, and `setting` for administrators), shows what each does, and runs one only when its button is pressed. A setting change asks again with the old and new value and goes through the normal settings API (step-up included); `assistant` only fills the prompt box.
- **🧭 Set up AI**: one page (Settings → AI assistant, Help) with a light per step: AI policy, AI services, help AI policy, AI apps (MCP), with buttons for what is missing.
- **Error toasts** get a **?** that opens Help with the error as context.
- **Croatian help**: all 34 articles in `help/hr` translated (titles, sections, summaries, keywords in both languages). `docs/HELP.md` is generated from the articles (`WRM_WRITE_HELP_INDEX=1 go test -run TestHelpDocsIndex`).
- **Automatic model lists**: `POST /api/admin/ai/providers/{id}/models/sync` (and `/api/ai/providers/{id}/models/sync` for own keys) connects to the provider, lists its models (installed models for Ollama and other OpenAI-compatible servers) and adds the missing ones after the existing ones; the default model stays. The AI service wizard runs it after a passing test and shows what was added; the services list has **⟳ Models**. Audited as `ai.provider_models_synced`. A provider's model list may now hold up to 20 000 characters (was 2 000).
- **MCP tool `wrm_help`** (read-only): search the help (`query`), read one article (`article`), or list them, in English or Croatian.
- Tests: `v14140_help_test.go` (both languages, search, docs index, API, help AI prompt and audit, policy, MCP tool), `v14140_models_sync_test.go`, browser test `tools/test-help.js`.

### Changed
- The help articles mention the new places (*✦ AI → 🧭 Set up AI*, Help in the account menu on phones).

## [14.13.0] - 2026-11-13

### Added
- **One import for every tool** (*Settings → Data → Import from another tool*): pick a file, WRM detects the format and shows a **preview** (connections with protocol, host, user, folder and jump host, new folders, what would be skipped) before anything is saved; *Import* writes it. The format can be chosen by hand, everything can go under one folder, and an encrypted file asks for its master password inside the dialog. Replaces the three separate mRemoteNG, OpenSSH and PuTTY rows; a non-JSON file chosen in *Import connections* opens the same dialog. Code in `static/importer.js`; browser test `tools/test-import-picker.js`.
- **New import formats**: mRemoteNG CSV export, Remote Desktop Manager CSV export, Remote Desktop Connection Manager (`.rdg`), Windows `.rdp` files, MobaXterm (`.mxtsessions` or the bookmarks of `MobaXterm.ini`), WinSCP (`WinSCP.ini`, with stored passwords) and Remmina (`.remmina`). API: `POST /api/config/import/auto` (`{data, name, format, folder, password, preview}`) and `GET /api/config/import/formats`.
- **Old mRemoteNG files**: fully encrypted `confCons.xml` from versions before 2.6 and the Twofish engine are read; Serpent, CCM and EAX get a clear message instead of a decryption error.

### Changed
- Duplicates on import are judged per folder: the same server listed in two folders of the source is imported twice, as in the source; importing the same file again still creates nothing new.
- **S3 requests**: a rename that overwrites the target no longer sends a `HEAD` for the target first. docs/STORAGES.md lists the requests of every storage action (also *New folder* and *Save in the editor*) and what they cost on AWS (Tier-1 / Tier-2) compared with Hetzner, DigitalOcean, Backblaze, R2 and MinIO.

## [14.12.0] - 2026-11-13

### Added
- **Branch and tag list in Git *Upgrade…***: the dialog lists the branches (⑂) and tags (🏷, newest version first) of the service's project from GitLab, GitHub or Gitea; *Enter a custom ref…* keeps the free text field (`main`, `tag:v2`, `tag:latest`). With installations of several services selected, a *Service* list picks whose refs are shown. New `GET /api/git/refs?app=` (`{project, branches, tags}`); the project always comes from the catalog entry, never from the request.
- **Serial / USB devices** (*Tools → Serial / USB devices…*): a browser-local manager for serial and USB-serial devices plugged into the computer that runs the browser (Web Serial, Chromium-based browsers over HTTPS or localhost). It recognises common boards by USB VID:PID (Arduino Uno / Mega / Nano, ESP32 native USB, STM32 virtual COM port, Raspberry Pi Pico, CP210x / CH340 / FTDI bridges, without guessing unknown ones), suggests and checks port settings, opens an xterm terminal with send box and line ending, counts received / sent bytes and errors, saves profiles per user in this browser, and copies prompts for the AI assistant (identify the device, minimal serial example). Serial data never goes to the WRM server. The entry follows the existing `serial` policy. Code in `static/serial.js` and `static/serial_terminal.js`, loaded on first use; tests in `tools/test-serial.js`.

## [14.11.9] - 2026-11-13

### Added
- **Remote desktop clipboard like an RDP client**: the local clipboard goes to the remote desktop when the desktop gets the pointer or focus and right before **Ctrl+V** / **Shift+Insert**; text copied on the remote desktop goes to the local clipboard without taking the keyboard away from the desktop. Reading the local clipboard needs HTTPS or localhost and the browser's permission; the 📋 *Clipboard* button stays for other cases. The connection's *Clipboard* option still turns both directions off.

### Fixed
- **Remote desktop stuck on "Connecting…"**: guacamole-common-js 1.5 does not report errors of the tunnel itself, so a WebSocket that failed, timed out ("Server timeout.") or closed before the first frame left the window on *Connecting…* for ever. The desktop window now watches the tunnel and shows the error with **↻ Reconnect**; a tunnel that closes after the desktop appeared shows *Disconnected*.
- **guacd that accepts but does not answer** (Docker Desktop paused): WRM waits 8 seconds for guacd's answer to `select` instead of 20 and says that guacd does not answer and that Docker may be paused, before the browser's own 15-second timeout.
- **Target that never shows a frame**: when guacd reports *ready* but no frame (`sync`) follows within 45 seconds, WRM ends the session with the address guacd tried (and the jump-host route) instead of waiting for ever; the session is logged as failed with a `desktop.error` audit entry.

- **Remote desktop pointer offset and blurry picture with a larger UI size**: with *Settings → Appearance → Size* above or below 100 % the page uses CSS zoom, which guacamole-common-js ignores when it measures the pointer, so clicks landed centimetres away from the mouse. The pointer is now measured against the element's real box, and the desktop is requested in real screen pixels and scaled back, so it stays sharp.

### Changed
- guacd's errors after the handshake name the address WRM gave it, e.g. *Server refused connection (server unreachable?) (target 192.0.2.10:3389)*, so a wrong host in the connection is visible at once.
- RDP errors that mention *refused* or *unreachable* show a hint: check address, firewall and that Remote Desktop is on, then try another *Security* mode (NLA, TLS, RDP).

## [14.11.8] - 2026-11-13

### Added
- **Share a theme with everyone**: administrators publish one of their themes from *Settings → Appearance* (**📢 Share with everyone**, **Stop sharing**); users see it under *From your organisation*, and it can be the default theme. Setting `appearance_shared_themes`, checked on the server (`appearance_themes.go`: `org-` ids, at most 12 themes, token names and values without `url(`, `expression`, `@import`, `;`, braces or angle brackets).
- **Lock colours to the default theme** (`appearance_lock`, Admin → Policies → Appearance): everyone gets the default theme; theme choice, colour editor, import and custom CSS are hidden. Accessibility options, fonts and size stay per user; administrators are not locked.
- **Save changes to this theme**: colour changes go into the selected theme of your own instead of only a new copy.
- **Contrast check** beside the preview: WCAG ratio for text, secondary and faint text, text on the accent and terminal text, updated while you edit.

### Changed
- A theme that lists only some colours (shared, imported or from an addon) takes the missing ones from Graphite or Daylight instead of leaving them unset.

## [14.11.7] - 2026-11-12

The lock button is visible again. No database or API change.

### Fixed

- **🔒 Lock now** is back in the top bar as a one-click icon (since v14.11.0 it was only in the account menu). It is never moved into *More* and stays in the account menu as well.

## [14.11.6] - 2026-11-12

Clipboard and snippets for daily terminal work. No database or API change.

### Added

- Clipboard entries show the source connection, age and line count; **📌 pin** (pinned entries stay on top, are not pushed out and survive the first *Clear*), **✕** remove one entry, **⚡** save as snippet, and a filter field with more than four entries.
- Snippets: a **★ Recently used** group (last snippets run or inserted, per user, in this browser).
- `tools/test-clipboard.js` (history limit, pins, old format, paste safety), run in CI.

### Changed

- **Paste** from the clipboard targets the focused or last used terminal, uses bracketed paste for several lines when the shell supports it, otherwise asks first; dangerous-looking commands always ask (as snippets do). Without a terminal the text is copied.

## [14.11.5] - 2026-11-12

Separate share permissions for adding/editing tunnels and for enabling/disabling them ([#192](https://github.com/vedranius/web-browser-RDM-public/issues/192)). Upgrading from v14.11.4 keeps the database and the encryption key; one column is added.

### Added

- **Share switch "Operators may add, edit and remove tunnels"** (`allow_tunnel_edit`, off by default): signed-in operators and above get **🛠 Edit tunnels…** on a shared SSH connection and may add, change and remove its tunnels. The tunnels stay in the owner's account; each one must be allowed by the tunnel policies of both the owner and the member (listening beyond 127.0.0.1, remote forwarding). New share permission `edit_tunnels`.
- API `GET/PUT /api/share-team/{share}/connections/{id}/tunnels`; `allow_tunnel_edit` in `/api/shares`.

### Changed

- The existing switch now reads *Operators may enable and disable (start and stop) tunnels*. Its meaning is unchanged, and the two tunnel switches are independent, so a member may have either one or both. Existing shares keep what they allowed; adding and editing stays off until the owner turns it on.
- The owner's tunnel editor and the share editor use one code path (`putConnectionTunnels`).

## [14.11.4] - 2026-11-12

AI apps wait for your approval and show it on the desktop. Upgrading from v14.11.3 keeps the database and the encryption key; nothing is migrated.

### Added

- **`wait_for_approval` MCP tool**: when an AI app stopped waiting for an approval (its own tool timeout, e.g. Codex after 60 s, or it declined the question), the tool result names the `approval_id` and tells the AI to wait; `wait_for_approval` (`session_id`, `approval_id`, `seconds` 5–55, default 45) returns *Still waiting*, *Approved* (call the tool again with the same arguments) or *Denied*. The AI no longer carries on without the step or assumes an answer. The plugin's skills `wrm` and `wrm-safe-operator` say so.
- **Desktop notifications from the plugin**: while a tool call waits for an approval, WRM sends a `notifications/message` (logger `wrm.approval`) on the call's stream; the bridge of the WRM PRO plugin and the Claude Desktop extension shows it once per request as an operating-system notification (Windows balloon via PowerShell, macOS `osascript`, Linux `notify-send`), also when no WRM tab is open or in front. A click opens WRM at the saved address (never one from the message); texts are passed through environment variables. `WRM_MCP_NOTIFY=0` turns it off.
- Tests: `v14114_wait_test.go` (deferred result names the approval, still waiting, approved, denied, unknown id) and a notification test in `tools/test-mcpb-restart.js` (one notification per request, the log message still reaches the app).

### Changed

- WRM PRO Claude plugin 1.2.4 (regenerated `packaging/claude-plugin/wrm-pro/server/wrm.mcpb`).

## [14.11.3] - 2026-11-12

AI apps keep their approved access while WRM is briefly unreachable. Upgrading from v14.11.2 keeps the database and the encryption key; nothing is migrated.

### Fixed

- **No early re-approval of AI connections**: the bridge of the WRM PRO Claude plugin and the Claude Desktop extension went into its "not connected" mode whenever WRM did not answer when the AI app started or after a restart (WRM restarting, updating or hanging, or the computer off the network), and then told the AI app to call `wrm_connect`, which registered a new client and asked for a new approval although the saved access was still valid for days. Now only a token WRM refuses (HTTP 401) asks for a new sign-in. Otherwise the bridge reports that WRM is unreachable and that the saved sign-in is still valid, reconnects with the saved token before the next request (also with a token another app on the computer renewed in `~/.wrm/mcp.json`) and tells the app that the tool list changed; `wrm_connect` reconnects instead of starting a new sign-in while the saved access is valid (`force: true` signs in anyway).
- The bridge's first request to WRM gives up after 20 seconds (`WRM_MCP_INIT_TIMEOUT_MS`) instead of waiting forever on a hanging WRM.

### Changed

- WRM PRO Claude plugin 1.2.3 (regenerated `packaging/claude-plugin/wrm-pro/server/wrm.mcpb`).
- `tools/test-mcpb-restart.js`: a second test starts the bridge while WRM is down and checks the message, that `wrm_connect` does not sign in again, the reconnect when WRM is back, and that a refused token still asks for `wrm_connect`.

## [14.11.2] - 2026-11-12

Workboard and panels in one place. Upgrading from v14.11.1 keeps the database and the encryption key; nothing is migrated.

### Changed

- **The ▤ Workboard menu manages panels too**: a *Panels* section lists every panel and every addon docked as a panel with where it is, and ticks show or hide them, next to *Add to the Workboard*, the canvas tools, *Lock the layout* and the new *Reset the layout* entry. A panel's ⋯ → *Panels…* opens the same menu.
- **One top bar button**: the separate ▦ *Panels* button is hidden while the Workboard is available (it still appears for accounts without it), so the top bar keeps more labels. A locked layout shows 🔒 on the ▤ Workboard button.
- **Add to the Workboard** (formerly *Addons*) lists the built-in panels before the addons; a hidden panel has *Show*, which brings it back where it was last.

### Added

- `tools/test-workboard-panels.js`: drives a running WRM in Chromium and checks the Panels section of the Workboard menu, hiding and showing a panel, the catalog's *Show*, the lock mark, the Croatian texts and that there are no page errors.

## [14.11.1] - 2026-11-12

Your own order in the connection tree. Upgrading from v14.11.0 keeps the database and the encryption key; a table `connection_order` is added.

### Added

- **Drag and drop order for connections**: drop a connection (or a selection) above or below another connection to put it there; dropped on a connection in another folder it moves into that folder at that place. The order is kept per user in the new `connection_order` table; connections you have not placed follow by name, and a connection moved with *Move to folder…* or onto a folder row goes after the placed ones.
- Connection context menu: **Move connection up / down** and **Sort connections here A–Z**; folder context menu: **Sort connections in this folder A–Z**.
- API `POST /api/connections/order` (`{ids, reset}`, your own connections only), audited as `connection.reordered` / `connection.order_reset`; `GET /api/connections` lists in your order with `sort_order`.
- Tests: `conn_order_test.go` (order, ownership, moves, reset, delete) and `tools/test-conn-order.js` (drag in Chromium, order kept after a reload, context menu, reset, no console errors).

## [14.11.0] - 2026-11-12

The interface fits every screen: the top bar keeps its labels, tablets get the work area back. Upgrading from v14.7.2 keeps the database and the encryption key; nothing is migrated.

### Added

- **Account menu** on the avatar in the top bar: who is signed in and their role, *Settings*, *Appearance*, *Shares*, *Lock now* and *Sign out*.
- **Side panel drawer on tablets and narrow laptops** (761–1024 px wide, also a desktop browser zoomed in): *Sessions*, *Clipboard*, *Snippets* and a docked AI view slide in from the 🗂 button instead of taking a third of the screen, the same way phones already worked.
- **Minimise a dialog** with the new ▁ button above big dialogs (Settings, Storages, Monitoring …): it becomes a chip at the bottom of the screen and keeps what you typed; click the chip, or open the dialog again from its menu, to bring it back.
- **Grouped notifications**: the same message again raises a ×N counter instead of another toast, and beyond four toasts the oldest fold into one *N more notifications* toast with *Show* to list them, so a burst of alerts never fills the screen.
- `tools/test-ui-sizes.js`: drives a running WRM in Chromium at phone, tablet, laptop and desktop sizes and at browser zoom 67–200 % and checks that the top bar never overlaps or leaves the screen, that buttons keep their labels from 1280 px on, that the page never scrolls sideways and that there are no page errors.

### Changed

- **The top bar keeps its labels.** It used to drop every label as soon as one did not fit, so even a 1920 px screen showed a row of bare icons. Now the less used buttons move into the labelled **⋯** menu one by one (Panels, Workboard, Keys, Storages, Chains, Tunnels, Tools, Git, Monitoring, Settings) and only then do the remaining buttons lose their labels. At 1920 px every button is labelled again; at 1280 px *AI*, *Tools*, *Monitoring*, *Git* and *Settings* keep theirs.
- *Shares*, *Lock now* and *Sign out* moved from the top bar into the account menu.

### Fixed

- On phones the top bar buttons overlapped (*Storages* and *Chains* never moved into the **⋯** menu), and the *ADMIN* badge stayed visible on narrow screens.

## [14.7.2] - 2026-11-12

Shares a team can manage together. Upgrading from v14.7.1 keeps the database and the encryption key; two columns are added to `share_links`.

### Added

- **Team management of shares** ([#192](https://github.com/vedranius/web-browser-RDM-public/issues/192)): two per-share switches, off by default, for signed-in members with the operator role or higher (never guests). *Operators may add and edit connections and folders* (`allow_edit`): edit a shared connection's name, protocol, host, user name, password, folder (inside the share) and notes; add connections and folders under a shared folder and rename shared folders. New items are created in the owner's account. *Operators may start and stop tunnels* (`allow_tunnels`): start and stop the tunnels the owner configured on the shared connections; the owner's tunnel policy applies and the member's account must be allowed to use tunnels.
- API `/api/share-team/{share}/connections[/{id}]`, `…/folders[/{id}]`, `…/tunnels[/{key}/start|stop]`; `allow_edit` and `allow_tunnels` in `/api/shares`; `manage_connections` and `manage_tunnels` in the share permissions (`/api/shared`, `/api/share/{token}`, the room).

### Security

- Members never see or choose the owner's stored secrets (key store, vault credentials, Bitwarden, server key files). Changing a connection's host or protocol through a share removes its saved password and key and any stored-secret reference, so the owner's secret is never sent to a server a member picked. Members cannot delete items or move them out of the share. All changes are audited with the member's name, `share_id` and `owner`.

## [14.7.1] - 2026-11-11

Security fixes and issue #190. Upgrading from v14.7.0 keeps the database and the encryption key; nothing is migrated.

### Added

- **First-run setup code.** While no account exists, WRM creates a one-time code at start, prints it to the console/log and writes it to `first-admin-setup-code.txt` (mode 0600) next to the database. Creating the first (administrator) account from the network needs it; a direct connection from the WRM host itself (loopback, no proxy headers) does not. The sign-in page shows the field only when needed (`setup_code_required` in `/api/auth/config`). Wrong codes count as failed sign-ins for the rate limit. The code and its file are removed when the first account is created.
- **HSTS switch** (`hsts`, *Admin → Policies*, default on). Off sends `max-age=0`, so browsers forget an earlier entry.
- **Open a tunnel through an IP address of the WRM host** for tunnels on 0.0.0.0 (HSTS of WRM's host name does not apply to an IP address) ([#190](https://github.com/vedranius/web-browser-RDM-public/issues/190)).
- **Security overview: tunnels open to the network** (`exposed_tunnels`): a warning for a local tunnel on 0.0.0.0, a failure for a SOCKS (dynamic) tunnel there.

### Fixed

- Two concurrent first registrations could both become administrators; the check and the insert are now serialised.
- The origin check compares the port: another service on the WRM host (for example a web interface published by a tunnel) is a different origin.
- One AI client closing a shared AI session (same AI connection) no longer stops the running commands of the others.
- `~` in AI tool paths could stay unexpanded when several calls started a session at the same moment.
- A data race on the MCP session's last-seen time.
- The sign-in page scrolls when the first-run form is taller than the window; before, the *Create account* button could be out of reach.
- Built with Go 1.27.4 (GO-2026-6859, net/http).

## [14.7.0] - 2026-11-10

Addons can read your chains. Upgrading from v14.6.3 keeps the database and the encryption key; nothing is migrated.

### Added

- **Addon capability `chains.read`** (apiVersion 2, with a panel). The panel reads the chains of whoever opens its window (a shared instance shows every viewer their own): name, nodes with label, kind and role, checks with type, label, target, format and key, links, scenarios, the latest state and the confirmed state, the active scenario and up to 200 timeline entries. It never gets connection ids, host names, commands or raw output; values are the extracted ones Chains already keep. *Check now* from a panel uses the limit of the Chains window (20 a minute per user) and is audited as `chain.checked` with the addon and instance. Refused with `E_CAPABILITY` without the capability, `E_CHAINS_OFF` when Chains are off and `E_NOT_FOUND` for another user's chain.
- Bridge messages `wrm:chains.list`, `wrm:chains.get` and `wrm:chains.check` (answers `wrm:chains` and `wrm:chain`), helpers `wrm.chains()`, `wrm.chain(id)` and `wrm.chainCheck(id)` in `wrm-bridge.js`, `features.chains` in the panel context. API `GET /api/addons/{key}/instances/{id}/chains`, `GET …/chains/{chain}`, `POST …/chains/{chain}/check`.
- The permission sheet, the lint summary and the JSON schema know the capability; lint warns when a panel uses the chain messages without declaring it. `llms.txt` and the *AI addon* prompt document it.
- `wrm -addon-dev` answers the chain messages from the JSON file named by `WRM_ADDON_CHAINS` (a list of `{"chain": …, "timeline": […]}` objects).

### Changed

- **Chains ask a server once per file.** Checks of one node that ask the same thing (the same type and target, for example forty `config` checks reading keys of one INI file) are sent to the server once and every check reads its own value from that answer. A chain that watches many keys of a large file no longer comes near the 1 MB answer limit per node.

## [14.6.3] - 2026-11-09

Fixes for proxies, the screen lock and log discovery. Upgrading from v14.6.2 keeps the database and the encryption key; nothing is migrated.

### Fixed

- **A dynamic SSH tunnel did not show up as a proxy** ([#188](https://github.com/vedranius/web-browser-RDM-public/issues/188)). A `-D` tunnel could only be used after creating a "WRM SOCKS tunnel" proxy for it by hand. Every dynamic tunnel of yours that no proxy uses yet is now offered in the **Proxy** lists of the connection and folder dialogs and under *Proxies*; picking it creates the proxy, also when its port is *auto*. The lists are refreshed when the dialog opens, so a tunnel added a moment ago appears too. `GET /api/proxies` adds `tunnel_offers`.
- **The lock screen lost the keyboard** ([#137](https://github.com/vedranius/web-browser-RDM-public/issues/137)). A terminal that reconnected behind the lock took the focus, and a click on the dimmed page removed it. While locked, the focus now always returns to the password/PIN field (also when the tab becomes visible again) and keys never reach the page behind it.
- **Log discovery stopped on a large or unreadable folder.** Python virtual environments, including renamed copies such as `venv.bak.2026-07-16`, `site-packages`, package caches and `.git` are always skipped (by `find` and by the SFTP walks); a folder that does not answer within 15 seconds is skipped with a note instead of holding up the rest; when the time budget runs out the files found so far are listed.
- **The log viewer failed with *Find logs first*** when the discovery had expired (after an hour) or the settings changed while a log was open. A discovery in use now stays valid, and when it is gone the viewer and the search run it again for the owner and continue.

## [14.6.2] - 2026-11-09

*Forgot password* and activation of new accounts by e-mail. Upgrading from v14.6.1 keeps the database and the encryption key; the table `auth_links` and the `users` column `activation_pending` are added, so the previous binary still starts on it.

### Added

- **Forgot password?** on the sign-in page (when mail is set up). WRM mails a link valid for one hour that works once to the account's confirmed address; the page answers the same whether or not an account matched. On the link the user chooses a new password; an account with two-factor authentication also enters a code or a recovery code. Every other sign-in of the account ends, the user then signs in normally, and a security notice follows. Never for disabled, directory (LDAP/AD) or single sign-on accounts, nor while local sign-in is limited or during a lockdown (except break-glass administrators). At most one link every two minutes per account and five requests in 15 minutes per address. API `POST /api/auth/forgot`, `GET/POST /api/auth/reset`.
- **Policy `password_reset_mail`** (Admin → Policies → E-mail): everyone with a confirmed address (default), not administrators, or off. The Enterprise security level requires *not administrators*, so a taken-over administrator mailbox does not give WRM.
- **Invitations.** *Admin → Users → New user* takes an e-mail address and *Send an invitation*: the user gets a link valid for three days, chooses the password there and confirms the address by opening it; the administrator never sees a password. An address without an invitation is confirmed by the usual link.
- **Self-registration confirms the e-mail address** (policy `registration_verify_email`, on, when registration is open and mail is set up): the form asks for an address and the account starts once the link sent to it (valid 24 hours) is opened. Signing in before that says so; the user list marks such accounts; accounts never confirmed are removed after a week. API `GET /api/auth/activate`.

### Changed

- The sign-in button shows the user's language right after the page loads (it showed *Sign In* until the tabs were switched).

## [14.6.1] - 2026-11-09

WRM sends mail: users confirm their e-mail address and are told when their password or two-factor authentication changes. Upgrading from v14.6.0 keeps the database and the encryption key; two tables (`mail_settings`, `mail_outbox`) and five `users` columns (`email`, `email_verified`, `email_pending`, `email_token`, `email_token_at`) are added, so the previous binary still starts on it.

### Added

- **Admin → E-mail.** One SMTP account WRM writes from, with presets for **Gmail**, **Outlook.com** and **Microsoft 365** (server, port and STARTTLS filled in, with what each needs: an app password, and SMTP AUTH allowed by the tenant for Microsoft 365) and any other SMTP server or relay. *Send a test message* tries the saved settings at once (to the administrator's own confirmed address, else the sender) and explains a failed Gmail/Microsoft login. The password is encrypted at rest and never sent to the browser; changing the server or user asks for it again, a password is sent only over TLS (except to a relay on the same machine), and the sender name cannot carry header lines. WRM's address for links is configured, never taken from the request. Recent messages show whether they were sent, are waiting or failed. API `GET/PUT /api/admin/mail`, `POST /api/admin/mail/test`. The server log records only that a message failed; the error is shown in Admin → E-mail.
- **Delivery queue.** Mail goes through `mail_outbox` and is delivered by the running server with retries (1 min, 5 min, 30 min, 2 h, 6 h; given up after six tries), so a slow mail server never delays a page. Messages are kept for 30 days.
- **Users' e-mail addresses with confirmation.** *Settings → Security → E-mail address* sends a link (valid 24 hours, works once) and uses the address once it is opened; changing it needs a fresh password/2FA confirmation and tells the previous address. Administrators set an address in *Admin → Users → ⋯ → Set e-mail address*, also confirmed by the user, and see it in the user list. Policy `user_email_self` (on) lets users set their own. API `GET/PUT/DELETE /api/me/email`, link `/api/auth/verify-email`.
- **Security notices by e-mail** (policy `mail_security_notices`, on): password changed, reset by an administrator or on the server with `wrm -reset-password` (sent at once even while WRM is stopped), two-factor authentication turned on or off (also by an administrator), a new e-mail address set. Only a confirmed address gets mail. Each message is in English and Croatian.

## [14.6.0] - 2026-11-09

A password reset on the server (`wrm -reset-password`) is no longer a quiet way into WRM. Upgrading from v14.5.1 keeps the database and the encryption key; two tables are added (`server_heartbeat`, `cli_reset_requests`), so the previous binary still starts on it.

### Added

- **Reset protection by security level** (setting `cli_password_reset`, Admin → Policies → Accounts). *Alert* (Home, the default) resets at once and tells every administrator. *Only while WRM is stopped* (Business) refuses the command while a WRM server uses the database, so taking over an account means a visible outage. *Confirmation* (Enterprise) files a request instead: it takes effect when another administrator approves it in Admin → Security, at once with the user's own 2FA or recovery code (`-reset-code`), or when the command is run again after one hour unless an administrator rejected it. Raising the security level raises the setting; a `WRM_CLI_PASSWORD_RESET` variable in the caller's environment can make the command stricter, never looser.
- **Security alert on a server reset** (`alert_cli_reset`, on by default). Every reset, refused attempt, filed request and wrong 2FA code reaches every administrator's inbox and notification channels and goes to the audit log and SIEM as `security.alert`, with the server's host name.
- **Admin → Security → Password resets requested on the server.** Pending and recent requests with *Approve* (always a fresh password/2FA confirmation) and *Reject*. Nobody decides a request for their own account. API: `GET /api/admin/cli-resets`, `POST /api/admin/cli-resets/{id}/approve|reject`.
- `-reset-code CODE` command-line flag.

### Changed

- **An AI never runs WRM's own account recovery.** Commands that run `wrm -reset-password`, `-reset-2fa` or `-lockdown` on a server are a hard block for AI and MCP sessions (rule `wrm_recovery`), also under full access, and a temporary password printed by the command is masked in any AI output.
- A running WRM writes a heartbeat to its database every 20 seconds, so the command knows whether a server is running.

## [14.5.1] - 2026-11-09

Windows you can resize and maximise, and storage columns you can widen. Upgrading from v14.5.0 keeps the database and the encryption key; nothing is migrated.

### Added

- **Resizable and maximisable dialogs.** The big windows opened from the menus (storages, chains, admin, settings, monitoring and the other dialogs at least 560 px wide) have a small bar above their top-right corner: ⤢ shows the window over the whole screen and ⤡ brings it back, ↺ returns to the default size. The grip in the bottom-right corner resizes the window. The size is kept per window in this browser. Phone widths keep the full-width layout.
- **Storage columns.** The storage browser has a header row: click *Name*, *Size* or *Date* to sort (again to reverse), drag a column's border to change its width, and double-click the border of *Name* to fit the longest name shown. A wider name column scrolls sideways instead of cutting names. The storage list and the S3 activity panel can be widened or narrowed by dragging their edges. The widths are kept in this browser.

### Fixed

- The storage browser's search field and sort list used the browser's light default style in the dark theme; fields outside a form row in any dialog now follow the theme.
- The sort direction button showed ↓ (descending) while the list was sorted ascending.

## [14.5.0] - 2026-11-06

The Chains builder recognises what runs on your servers and suggests the checks and links, and its server list is sorted by folder with search. WRM no longer freezes in the browser while an AI app works through MCP. Upgrading from v14.4.0 keeps the database and the encryption key; nothing is migrated.

### Added

- **Server picker in the Chains builder, the AI wizard and the templates.** Servers are listed by folder with their host and tags, can be searched by name, host, folder or tag, and several can be added at once. Quick connections are left out. A server already in the chain is shown but cannot be added twice, and two servers with the same name in different folders are marked. A template refuses the same server for two nodes.
- **Recognition with suggested checks.** Right after servers are added (or with *Recognise services*), WRM runs the fixed read-only discovery on them. It turns running services, Docker containers, listening ports (named: PostgreSQL (5432), HTTPS (443) …) and network mounts into one-click check suggestions, with *Add the recommended* for the usual set. The target field of a check offers what was found on that server.
- **Suggested links.** A network mount whose source is another server of the chain suggests the link between them. A mount from a host outside the chain suggests adding that host as an outside endpoint.
- **Smart outside endpoints.** One line, a URL, `host:port` or a host name, becomes an outside node with the fitting checks: HTTP and certificate, a TCP port (and the certificate on 443), or DNS. Saved HTTP/HTTPS connections can be added the same way from *Web connections*, and a storage node gets its bucket check automatically.
- **Try one check.** The check dialog has *Test now*: it runs only that check once, without saving, and shows what it found.
- Explanations for the check interval, the confirm count and background checking, and for each way of adding to a chain.

### Changed

- The deterministic starter (wizard without AI) labels well-known ports by their service.
- The automatic states are named in the interface language (Normalno / Rezervni put / Otežano in Croatian).
- Monitoring cards show the server's name as the title and the host underneath.

### Fixed

- **WRM froze in the browser while an AI app worked through MCP.** The live view opened one event stream per MCP session, and a browser keeps at most six HTTP/1.1 connections per host for all its tabs. Once an AI app had opened six sessions (e.g. one per server), every further request of the page waited, so nothing could be clicked. All AI and MCP views of a tab now share one stream (`GET /api/ai/events`). Plain-HTTP installations were hit; HTTPS uses HTTP/2 and was not.
- The Chains builder's inputs used the browser's light default style in the dark theme.
- Croatian grammar of the confirm count ("2 provjere" instead of "2 provjera").
- The top bar's lock button stayed in the previous language after a language change.
- Monitoring: the *Settings* button showed the gear icon twice, and the metrics hint mixed an English word into the Croatian text.

## [14.4.0] - 2026-11-06

The storage window shows every S3 request and what the provider bills for it, and the AI works inside the Chains builder and over MCP. Upgrading from v14.3.2 keeps the database and the encryption key; two columns are added.

### Added

- **S3 activity panel.** A live panel beside the storage browser lists every request WRM sends to the bucket. Each line has the operation, key, answer, duration and cause (you, the background check, a chain, an AI connection, a connection check; retries marked). Each operation is counted for today and in total, and marked free or billed for the provider. The panel is shown by default and is hidden with ✕ or 📡; the browser remembers the choice. `GET /api/storages/{id}/activity`, live `storage_op` events.
- **Provider picker with request costs.** The storage form offers Hetzner, DigitalOcean Spaces, Amazon S3, Backblaze B2, Cloudflare R2, MinIO and Other. Picking one fills the usual endpoint and path style. It also states whether, in which class and for how much the provider bills each S3 operation WRM uses (HeadBucket, ListObjectsV2, GetObject, HeadObject, PutObject, CopyObject, DeleteObject), quoting the provider's price page (`GET /api/storages/providers`, docs/STORAGES.md). New column `storages.provider`; existing storages get it from the endpoint.
- **AI in the Chains builder.** The 🤖 AI button takes one instruction for the open chain or draft. The AI reads the definition and the last results and writes a draft (`POST /api/chains/ai-edit`). A draft that changes a chain carries `base_chain_id`. The live chain is updated only by **Apply changes**, and it keeps its id, history and switch. **Test once** runs a draft's checks a single time without saving (`POST /api/chains/test`).
- **Chain tools `chain_get` and `chain_test`.** `chain_draft` now accepts `chain_id` (propose a change to a chain) and `draft_id` (replace a draft), and `chain_status` also lists the drafts.
- **MCP chain tools behind the opt-in `chains` scope.** `chain_status`, `chain_get`, `chain_test` and `chain_draft` work without a server session. Read-only connections may read and test, not draft. The scope is not in the default `ai_mcp_scopes`.

## [14.3.2] - 2026-11-06

A storage can be edited and removed from the list again, and WRM sends fewer background requests to S3. Upgrading from v14.3.1 keeps the database and the encryption key.

### Added

- **`storage_check_minutes`** (default 15, `0` = off): minutes between the background `HeadBucket` checks behind the status dots and the `storage.down`/`storage.up` alerts.
- **`chain_storage_check_s`** (default 300, `0` = every poll): a chain's `storage` check asks the bucket at most this often and reuses the last answer in between. A chain polled every 30 seconds used to send a `HEAD`, or a `LIST` for a prefix check, on every poll.
- **docs/STORAGES.md lists every S3 request** WRM sends per action.

### Changed

- **The background bucket check runs every 15 minutes instead of every 5** (one `HEAD` per storage, no `LIST`).
- **Editing only the name or the permissions sends no S3 request.** The bucket is checked again only when the endpoint, region, bucket, prefix, keys, TLS fingerprint or encryption change, so a storage can be renamed while its endpoint is down.

### Fixed

- **A saved storage could not be edited or removed.** The storage form and its *Remove storage* button existed, but nothing in the list opened them for an existing storage. The storage list now has a pencil and a trash button on every entry, and the selected storage has *Edit* in the toolbar; the edit dialog's **Remove storage** deletes the entry (the bucket and its files are untouched). After saving, the open storage uses its new permissions straight away. On a phone the list sits above the files.

## [14.3.1] - 2026-11-05

Log globs are no longer mistaken for private keys, and WRM stays reachable with parallel MCP sessions and several browser tabs. Upgrading from v14.3.0 keeps the database and the encryption key.

### Fixed

- **A log glob is no longer mistaken for a PuTTY key.** `follower.log*` (and other ordinary log globs) was refused because it could theoretically expand to `follower.log.ppk`; extension-only sensitive patterns now apply to explicit paths, while explicit `.ppk`, `.key`, `.p12` and `.pfx` files stay blocked.
- **WRM stays reachable with parallel MCP sessions and several tabs.** The database pool grew from 8 to 32 connections with idle expiry, and connection/folder lists load their visual labels in one query instead of one query per row. Eight MCP tool calls plus browser tabs could previously hold every connection in a nested lookup and leave the UI waiting until a restart.

## [14.3.0] - 2026-11-05

Storage folders load completely with search, sorting and selection; read-only S3 share links are removed for security; the Chains wizard handles four or more servers. Upgrading from v14.2.0 keeps the database and the encryption key.

### Added

- **Storage browser shows a whole folder.** The window follows every S3 continuation token instead of showing the first 500 objects: while it loads it reports the running count, and when it is done it shows the total object and folder count and size plus "all objects in this folder are shown". Above a 100-page safety limit it offers *Load more* instead of silently truncating the listing.
- **Test connection before saving:** the add-storage form now checks the endpoint, bucket and keys with the values in the form (`POST /api/storages/test`), instead of only testing a saved storage.
- **Search, sort and selection in a storage folder:** search filters the complete folder and reports "showing X of Y", sort orders by name, size or date (ascending/descending), select-all and bulk delete work on the visible selection, and *Copy path* copies an object key. Rows keep download, preview, edit, rename and delete.

### Removed

- **Read-only S3 share links are gone for security.** The `Share` button, the `/api/storages/{id}/shares` API and the public `/s3/{token}` page were removed; links created by an older version stop working. Storage access now always needs a signed-in account with the storage's permissions. The unused `storage_shares` table may remain on old installations and can be dropped.

### Fixed

- **Chains wizard with four or more servers.** A starter built from discovered facts could make check ids longer than the 40-character limit and a "Normal" rule with more than the 20 conditions one rule list may hold, so the wizard answered "Could not build a starter chain". Check ids are now shortened with a numeric collision suffix, and the all-checks-OK rule is nested in groups of 20. The same validation still applies to AI drafts (one repair round).

## [14.2.0] - 2026-11-05

Chains becomes something you build in the window, with an AI that reads the servers first and no storage requirement. Everything is additive; upgrading from v14.1.0 keeps the database and the encryption key.

### Added

- **Chains: the guided builder.** A chain no longer starts with JSON. *New chain* offers **Build with AI**, **Build step by step**, templates and an advanced JSON editor. The guided editor picks servers, storages or outside services from the existing connections, adds checks with a form for each catalog type (a systemd unit, a container, a port, a file, a mount, a config key, DNS/TCP/HTTP/TLS, a bucket), connects nodes (data, read, write, failover, dependency) and builds states (scenarios) with a condition editor; *Normal / Backup / Degraded* can be generated automatically. Every change is validated on the server with the same rules as before.
- **Visual editing on the diagram.** Drag from a node's connector dot to another node to create a link (or use *Connect to…* in the node panel, which also works on touch); add a node or a link from the toolbar, add or remove a check from the node panel, and delete a node or link in one step. The same actions work on AI drafts, which can be adjusted before approval.
- **The AI wizard now explores the servers first.** Pick only servers (storages are optional), optionally describe the system, and WRM runs one fixed read-only discovery over the selected connections: OS, running non-system services, Docker containers, listening ports and network/object-storage mounts (rclone, s3fs, NFS, CIFS, SSHFS). The facts are shown in the wizard and given to the assistant, which chooses real check targets instead of invented unit names and paths. Without an AI provider, or when the model fails validation, the same facts build a deterministic starter.
- **No storage is required.** A chain of servers is complete on its own. Discovered network or object-storage mounts become `mount` checks on the server; when the mount source names a reachable host, the wizard adds an outside endpoint with a DNS check. WRM never attaches to a discovered storage, never needs its credentials and never creates a storage entry for it. Storage nodes still exist for storages the user already saved in WRM.
- **Templates** no longer demand a storage: an unpicked storage node is simply left out.
- **API:** `POST /api/chains/ai-draft` (selection + description → a draft, AI or deterministic fallback), `POST /api/chains/discover` (the read-only facts preview), `PUT /api/chains/drafts/{id}` (save edits to a draft). Discovery scripts are fixed text, bounded, and return names, ports and mount points, never file contents or credentials.

## [14.1.0] - 2026-11-04

Chains: live monitoring of a whole service chain, its live diagram and an AI builder, in one release. Everything is additive; upgrading from v14.0.0 keeps the database and the encryption key.

### Added

- **Chains, step 1: the engine.** A chain is the set of servers, storages and outside endpoints that form one working system. It holds nodes, checks per node from a fixed read-only catalog, links between nodes, and scenarios. Scenarios are ordered rules; the first one that matches is the active scenario (for example "primary" or "ingest on backup").
- **Check types:**
  - checks on a server, all in one SSH round trip per node: systemd unit, systemd timer, Docker container, process count, listening port, file and its age, file count in a directory, one value from a configuration file (INI, JSON, YAML, env, `key = value` or a regular expression), mount point (rw/ro), a crontab line (enabled, commented out or missing), and the server's WRM monitoring state;
  - checks run from WRM through the egress policy: DNS answer (optionally against a chosen resolver), TCP port, HTTP status or a JSON value, TLS days left;
  - storage checks: the bucket answers, and the newest object under a prefix.
- Rules use a fixed operator set (`==`, `!=`, `in`, `contains`, `exists`, `all`, `any`).
- **Background checks.** Each chain is checked every `interval_s` (default `chain_interval_s` = 30 s, minimum 15 s), using the same concurrency slots as monitoring. A change counts only after it is seen `confirm` times in a row (default 2), so a flapping value does not notify.
- **Notifications and timeline.** Changes are recorded in a timeline. The new events `chain.scenario_changed`, `chain.check_changed` (a check turns good or bad), `chain.node_down` and `chain.node_up` go to the Workboard and to the subscribed channels. `chain_changed` on `/ws/events` refreshes an open window.
- **Chains window** (top bar): list with status and active scenario, details per node and check, links, scenarios, timeline, *Check now*, and a JSON editor with server-side validation (every problem with its path), a reference of your connections, storages and check types, plus import and export.
- **API:** `/api/chains`, `/api/chains/{id}`, `/check`, `/timeline`, `/export`, `/api/chains/validate` and `/api/chains/catalog`. Audit entries `chain.created`, `chain.updated`, `chain.deleted` and `chain.checked`. Settings `chains_enabled` and `chain_interval_s`.
- **Chains, step 2: the live diagram.** The Chains window opens on an interactive SVG diagram of the chain (the former cards stay as the *List* view):
  - automatic layout in columns along the links, sources on the left; dragging a node saves every position, and *Arrange automatically* forgets them;
  - servers as boxes, storages as buckets, outside endpoints as dashed pills, each with its check results as dots and an OK count;
  - links coloured by their check or by their two nodes, with animated flow where traffic runs (reversed for `read`), dashed for failover and dependency; a link's new optional `scenarios` list marks it idle outside those scenarios (for example the backup path while on primary);
  - click a node for its state, error, checks (each expands to its definition and history), links and recent changes, with *Check now*; click a link for its kind, scenarios and colouring check; zoom, fit and pan;
  - a scenario band shows the active scenario over time with markers for check and server changes, above the list of changes.
- **Starter templates:** *New chain* offers *One service* and *Primary and backup path* (generic `demo-*` and `example.com` names). Pick a server for each server node and a storage for each storage node, then create the chain or review its JSON first.
- **API:** `PUT /api/chains/{id}/layout` (`positions` per node id, or `reset`) saves only the positions; `GET /api/chains/templates`. Node `x` / `y` are validated (0–20000).
- **Chains, step 3: the AI builder.** The built-in assistant gets two tools:
  - `chain_status` lists the user's chains with their state and every SSH connection, storage and check type a new chain may use, with an example definition;
  - `chain_draft` writes a draft from a definition that uses only catalog check types and the owner's own `conn_id` / `storage_id` values. It validates immediately and returns every problem with its path, so the model can fix the draft; it cannot run a command.
- **Draft review:** a draft is not monitored and starts nothing. It appears in the Chains window under *Drafts from the AI*, opens on the same live diagram, and only **Create chain** validates it again, creates the chain and starts its checks; **Discard** removes it. One draft per assistant session (a new call replaces it), audited as `chain.drafted` and `chain.draft_discarded`; `GET /api/chains/drafts`, `GET /api/chains/drafts/{id}`, `DELETE /api/chains/drafts/{id}` and `POST /api/chains/drafts/{id}/approve`. The tools are for WRM's built-in assistant; MCP connections do not get them yet.

### Security

- Nothing is installed on a server, and a chain can never run a command. The check script is fixed text, and every parameter reaches it on standard input as data.
- A chain may use only its owner's SSH connections and storages.
- Configuration checks keep only the requested key, and keys that look like secrets (password, token, private, credential, API key …) are refused. Raw output is never stored.

## [14.0.0] - 2026-11-04

A major release: **Storages (S3)** as a new part of the product, a release review of it with
the fixes below, the open dependency updates, and the security and reliability work released
in v13.14.11 (see that section). Upgrading from any v13.14.x keeps the database and the
encryption key.

### Added

- **Storages: S3-compatible object storage as a section of its own.** Hetzner Object Storage, DigitalOcean Spaces, Amazon S3, MinIO and Backblaze B2 through one SigV4 client without an SDK. Each storage is confined to a prefix, its secret is encrypted at rest and never returned, and a self-signed endpoint is trusted only by its pinned SHA-256 certificate fingerprint.
- **Browser, editor and player.** List by prefix, download, image preview, video over Range requests with a sibling SRT/VTT/ASS subtitle track, new folder, rename, small uploads and delete. The editor opens text objects up to `storage_edit_kb` (default 2 MB) with JSON formatting and validation, subtitle timing check, shift and renumber; BOM and line endings are kept and a stale save is refused with 409.
- **Per-storage capabilities** (write, upload, delete, size limit) checked on the server; a delete needs `allow_delete`, the `X-WRM-Confirm: delete` header and step-up where the security level asks for it. Every change is audited as `storage.*`.
- **Read-only share links** (`/s3/<token>`) to one prefix: hashed, expiring (up to 30 days), revocable and rendered without script.
- **Storage status** with `storage.down` / `storage.up` notifications, configuration export/import of storages, and the MCP tools `storage_list`, `storage_read`, `storage_write` and `storage_delete` behind the opt-in scopes `storage_read`, `storage_write` and `storage_delete`.
- Settings `storages_enabled` (kill switch for the section, its API, its MCP tools and its share links, default on) and `storage_edit_kb` (default 2048 KB, at most 8192 KB).

### Changed

- The default `ai_mcp_scopes` lists the server scopes and `addons.manage`; the storage scopes are opt-in. `full_access` is still governed by `ai_full_access`.
- Dependencies: `pkg/sftp` 1.13.12, `modernc.org/sqlite` 1.61.0; CI actions `actions/checkout` 7.0.1, `actions/setup-go` 7.0.0, `actions/dependency-review-action` 5.0.0, `actions/upload-artifact` 7.0.2, `github/codeql-action` 4.39.1; the container image is based on `node:26-alpine3.22` (Node runs the Bitwarden CLI).
- AI connections may change a storage (`storage_write`, `storage_delete`) only in the **automatic** mode. A storage has no server session in which WRM could ask for one approval, so the ask mode offers only `storage_list` and `storage_read` instead of running changes without the approval it promises.
- Changing a storage's endpoint needs the secret key again: a stored secret stays bound to the endpoint it was entered for, like saved connection credentials since v13.14.11.
- Creating a new object from the editor or with `storage_write` needs the storage's upload permission, like an upload.
- The roadmap accepts **Chains** (live service-chain monitoring: the user links the servers of one system, describes its workflow to WRM's AI, and WRM checks the chain in the background, draws it as a live diagram and notifies on every change of state or active path). It is the next work; nothing of it ships in 14.0.0.

### Fixed

- **Test connection** on a saved storage signed with the encrypted secret and always failed.
- Saving a storage whose key may only list its prefix failed, because the check listed the bucket root.
- Renaming an object and writing with server-side encryption sent `x-amz-copy-source` / `x-amz-server-side-encryption` unsigned, which S3 refuses.
- The storage editor refused text objects above 2 KB instead of 2 MB.
- The nightly OWASP ZAP scan could not sign in, because over HTTPS the session cookie is `__Host-wrm_session`.

### Security

- The storage share page is rendered with `html/template`, download file names are quoted with `mime.FormatMediaType`, the S3 client re-checks the resolved address against the egress policy on every connection, and audit sizes no longer narrow `Content-Length`.
- Share links are rate-limited before the token lookup and closed by `storages_enabled=0`.

## [13.14.11] - 2026-11-04

### Security

- **Saved connection credentials stay bound to their original destination.** Connection tests no longer reuse stored passwords or keys when the tested host, protocol, or route changes.
- **Share bearer tokens stay out of new request URLs.** New share links exchange a fragment token for a per-share HttpOnly cookie; cookie access is restricted to the intended remote routes and exact WebSocket origin. Legacy links remain supported.
- **Share links are validated before opening collaboration mode.** Invalid or revoked tokens no longer control entry into the share interface; the server confirms the token first.
- **Approval and authentication checks are revalidated.** AI approvals are checked against current policy immediately before execution; MFA checks are consumed atomically; MCP OAuth consent requires explicit initiation confirmation and grant edits require step-up authentication.
- **Outbound requests and addon communication are more tightly bounded.** Tunnel and service clients apply resolved-address egress rules, redirects stay on the intended origin, addon recovery capabilities are one-time, and v2 addon panels use a private message channel.
- **AI destructive-command and network-tool safeguards are stronger.** Windows recursive-delete bypasses are blocked, auto-mode output paths are checked, and HTTP network checks reject embedded credentials and redact URL secrets from audit logs.

### Added

- **MCP reconnects after a WRM service restart** using the saved grant, without sending Claude through sign-in and server selection again. The new UI also has **Select all** in server grant and OAuth consent lists, with individual servers still editable.
- **Persistent desktop approval notifications** alert users to pending AI approvals and focus the matching WRM approval when selected.

### Fixed

- Remote file, tunnel, session and folder actions report failures instead of silently appearing to succeed; appearance synchronization reports and retries transient failures.
- Windows preview fixtures now use SFTP-relative paths. Windows-only fake-host tests identify their POSIX shell requirements explicitly.

## [13.14.10] - 2026-10-29

### Fixed

- **Self-update on Windows no longer fails with "The process cannot access the file because it is being used by another process".** An antivirus scanner (Windows Defender) keeps the freshly downloaded and test-run `.exe` open for a few seconds, so moving it into place failed and WRM stayed on the old version. WRM now retries the rename for about 15 seconds and, when the file stays locked, copies its content into place instead (the leftover download is removed on the next start). Rollback uses the same steps.

## [13.14.9] - 2026-10-29

### Changed

- **Medium explains the original tool's Git section.** The original deploy tool shows its *Git* section (pull, commit and push of deploy-config) only when deploy-config is a Git clone. Step 3 now says that a deploy-config imported as a ZIP has none and points to `DEPLOY_CONFIG_REPO`, or says that deploy-config comes from Git when it is set. *Original runtime settings* explains what the Git section needs (repository URL and an SSH profile with a key for the Git server) and that a ZIP import clears `DEPLOY_CONFIG_REPO`.
- **Every runtime setting shows its default.** Empty fields show in grey what they mean: the original default (`true`, `5`, `300`), WRM's SSH options with the user's profile, `wrm` as the Docker build user, or the WRM computer's name.

### Fixed

- **`DEPLOY_HOSTNAME` is the WRM computer, not the container.** In the managed Docker runtime the original default was the container ID, which then named the computer in locks and deploy history. An empty setting now passes the WRM host name.

## [13.14.8] - 2026-10-29

### Security

- **CSP without `unsafe-inline` for scripts.** The one inline script of the UI is allowed by its SHA-256 hash; an injected `<script>` (or a `data:` source) is refused. Handler attributes keep working through `script-src-attr`.
- **Public-only egress policy.** `egress_policy=public_only` refuses loopback, RFC 1918 and ULA targets for Git, NetBox, AI providers and OIDC unless the host is listed in `egress_allow_hosts` (names, addresses or CIDR). The default stays `allow_private` for on-premise installs.
- **Deploy tar names are checked.** `tarOf` refuses a member name with `..` or an absolute path before it reaches the target host.
- **No race when starting an OpenCode agent.** Mode and auto limits are read under the session lock and handed over as a copy.

### Fixed

- **152 form labels are associated with their fields** (`for="…"`), so screen readers announce the control name.
- Tab and Shift+Tab stay inside the open dialog.

## [13.14.7] - 2026-10-29

### Fixed

- **Keyboard focus no longer leaves an open dialog.** Tab and Shift+Tab wrap inside the topmost open modal instead of moving into the page behind the overlay.

## [13.14.6] - 2026-10-29

### Fixed

- **Two-factor recovery codes no longer pass through an inline event handler.** The modal built `onclick` attributes from the codes and the account name; HTML escaping cannot protect a JavaScript string there, because an entity decodes back to a quote. The buttons now get listeners, so no data reaches an attribute.

## [13.14.5] - 2026-10-29

### Security

- **The audit chain is keyed.** New entries are HMAC-SHA256 over the installation's encryption key (`h2:` prefix) instead of plain SHA-256, so a copied database cannot be rewritten with a recomputed chain. `verifyAuditChain` still accepts old entries.
- **The session cookie is `__Host-wrm_session` over HTTPS** (Secure, Path=/, no Domain), so a sibling subdomain cannot set or overwrite it. Plain HTTP keeps `wrm_session`; sign-out clears both.
- **`/api` and `/ws` are deny-by-default.** `authGate` refuses a request without a valid session unless the path is public (sign-in helpers, share tokens, hook secrets, SCIM, OAuth, MCP), so a handler that forgets `requireAuth` is no longer exposed.

### Fixed

- An empty connection list now shows a first-run card with English and Croatian copy instead of a hardcoded English line.

### CI

- A `windows-latest` job runs `go vet` and `go build`.

## [13.14.4] - 2026-10-29

### Security

- **Cloud metadata and link-local egress are refused.** Git sources, NetBox imports, AI provider base URLs and OIDC discovery go through `guardEgressURL()`; `169.254.169.254`, `100.100.100.200`, `fd00:ec2::254`, `metadata.google.internal`, link-local addresses and URLs with credentials are rejected.
- **A loopback tunnel belongs to its owner.** `dialSSH`, `dialFTP` and `acquireSFTP` refuse a `127.0.0.1` port held by another user's tunnel, so a connection cannot borrow that tunnel and its owner's SSH login.
- **First-use host keys are scoped.** In tofu mode only the owner of a connection to that host (or an administrator) may auto-trust it; a BMC's own SSH address counts as the connection's, so console sessions keep working.
- **Terminal clipboard history expires** after an hour without use (and is still removed on sign-out).

## [13.14.3] - 2026-10-29

### Security

- **`curl` is network egress, not a read-only command.** A model that has just read a file can put its contents into a URL, so URL fetches now need approval (or an automatic-mode pattern).
- **More files are never read (or created) by the assistant:** `.env`/`.env.*`, `*.p12`/`*.pfx`, `.npmrc`, `.pypirc`, `wp-config.php`, `terraform.tfvars`, `credentials.json`, `config/database.yml`.
- **Server-controlled system info is sanitized** (line breaks, control characters and angle brackets) before it enters the system prompt.
- **Guest links stay closed.** With `allow_link_shares` off, an existing link is refused (`403 link_shares_disabled`) instead of becoming available to every signed-in account.
- **HSTS behind a trusted proxy.** The header is now sent whenever `isHTTPS()` is true, including `WRM_TRUST_PROXY=1` setups.

### Fixed

- **Whole-server Git scans are no longer cut at 2 MB.** Scan output has a 32 MB cap, and any truncation is reported as such instead of "the scan did not finish".
- **No `/tmp/deploytool-updates.jsonl`.** The deploy history never uses the predictable `/tmp` path and skips a symlink at its target.
- **Certificate reads stay read-only.** `openssl x509 -in cert.pem -noout` works again; private key bundles remain denied.

## [13.14.2] - 2026-10-28

### Security

- **2FA lockout.** A correct password no longer resets the per-IP counter before the second factor, and a wrong TOTP/recovery code counts against the account (`login_max_failures`, 15-minute lock).
- **Password confirmations are rate-limited.** Password change, config export with secrets, credential reveal, key export and 2FA disable/recovery share the sign-in limiter and account lockout.
- **Destructive AI commands cannot hide.** `sudo -u root …`/`doas …`, `rm -rf ../..` and `bash <<< '…'` are classified and refused like their direct forms.
- **Bundle manifests are validated.** Absolute paths, `..`, dot/empty segments, backslashes and control characters in `bundle.json` or payload names refuse the import.
- **Addon archives are bounded.** The sum of uncompressed entries is capped (64 MB) and an entry over 8 MB fails the install instead of being truncated; `%2e%2e` no longer bypasses `http.paths`; window/secrets/http are refused while the addon is disabled.
- **MCP edits need a fresh confirmation** when step-up is on.
- **Host builds are administrator-only** and no longer inherit `ENCRYPTION_KEY`, `DB_PATH` or `WRM_*` variables.

### Fixed

- **SQLite foreign keys on every connection** (`_pragma=foreign_keys(1)`) with a bounded pool; `ON DELETE CASCADE` now works.
- **Automatic-mode budget survives a new session**, and persisting it no longer closes the session as a permission change.
- **Deleting a connection removes its monitoring samples, profile, log settings and server health.**
- **Embedded UI:** gzip + ETag (304 on reload), deferred vendor scripts; failed deletes/revokes show the server error instead of success; toasts are a live region and the page language follows the chosen language.

## [13.14.1] - 2026-10-28

### Added
- **Freeze diagnostics** (`diag_dump.go`): every stop or restart, and a watchdog that checks WRM's own `/healthz` and the database every 30 s (two failed checks in a row, at most once every 15 minutes), write the stack of every goroutine with goroutine count, memory and database pool figures to `<DB_PATH>.diag/stop-<time>.txt` or `hang-<time>.txt`. The newest 20 files are kept. A frozen WRM that is restarted therefore leaves a record of what it was waiting on.

### Fixed
- **Addon instances were lost at every start** (v13.9.0–v13.14.0): `ensureTable` counted a `NOT NULL` column without a default that its caller did not list (`addon_instances.addon_id`) as unknown, so each start set `addon_instances` aside as `addon_instances_old_<time>` and began with an empty table; two starts within the same second stopped WRM with *Upgrade of table addon_instances … failed*. Columns that the `CREATE` statement declares are now always known. An empty `addon_instances` is refilled, with the same ids, from the newest non-empty `addon_instances_old_*` copy, so the addon store and window positions that point at those ids work again. The copies stay in the database.

## [13.14.0] - 2026-10-26

### Added
- **Folder sorting** ([#134](https://github.com/vedranius/web-browser-RDM-public/issues/134), `folder_sort.go`): right-click a folder for *Sort subfolders A–Z (all levels)* and *Keep subfolders sorted A–Z*, and for the whole tree *Sort all folders A–Z* and *Keep all folders sorted A–Z*. Names compare without case and with numbers in their natural order. A kept-sorted folder (`folders.auto_sort`) or the whole tree (user_ui key `folders_sort`) is sorted again after a folder is created, renamed or moved. `GET / POST /api/folders/sort`, audited as `folder.sorted`.
- **File edit history** ([#129](https://github.com/vedranius/web-browser-RDM-public/issues/129), `file_edits.go`): every save from the text editor (also in shares, `POST /api/remote/upload?…&edit=1`) and every file change the AI assistant makes after approval is stored in `file_edits` with user, connection, server, path, source, session, sizes and hashes, and a unified diff computed on the WRM server, with secrets masked and encrypted at rest. Files over `file_edit_max_kb` (1024) and binary files are recorded without a diff. The table is append-only and kept for `audit_retention_days`. *Admin → File edits* (administrators and auditors) filters by search, user, server, connection, source, session and time, shows the diff and exports CSV (`GET /api/admin/file-edits[/{id}]`, audited as `file_edit.viewed` / `file_edit.exported`). Setting `file_edit_history` (default on).
- **SSH user certificates and opkssh** ([#119](https://github.com/vedranius/web-browser-RDM-public/issues/119), `ssh_cert.go`): a key logs in with an OpenSSH user certificate first and the plain key after it. Key files on the WRM server use `<key>-cert.pub` (read at every login, so `opkssh login` renewals work at once; a path to the `-cert.pub` file works too; *Auto* prefers a key with a valid certificate), key-store keys keep a certificate (`ssh_keys.certificate`, `PUT /api/keys/{id} {"certificate"}`, audited as `ssh_key.certificate_set` / `ssh_key.certificate_removed`), and a pasted private key can carry its certificate line. Certificates must be user certificates for the same key; expired ones are skipped and a refused login names them. The key store shows the validity, principals, CA fingerprint and opkssh certificates.
- **Folder filters in the Git workspace**: a server-folder filter (a tree with counts, a folder includes everything below it) in the overview, *Functionality*, *Environments*, *What is where*, Simple mode and the files of an installation. The connection-folder filter shows the folder tree and includes subfolders.
- **Logs** group in the .gitignore helper's standard patterns (`log/`, `logs/`, `*.log`, `*.log.*`), pre-selected when the repository has log files, with a warning about committed logs.

### Changed
- **Git checks compare only what the catalog tracks.** Files the catalog does not track are listed as *outside the check* and are no longer fetched from Git or compared; the files view opens on *In the check* and its *Why* column says where a file is. Log files (`*.log`, `*.log.*`, files below `log` / `logs` folders except source and configuration files) are never compared, never diffable, not reported as extra and not deployed unless the include list names them.
- The Git overview names servers by hostname or connection name; an IP address is no longer used as the server name. Hostnames are read with a marker line, so a login banner or MOTD cannot become the name.

### Fixed
- The Git overview mixed hostnames and IP addresses for servers: a connection whose hostname was not known yet fell back to its IP address.
- The Git checker compared log files and other untracked files with Git, which filled the files view with differences that the deploy never touches.

## [13.13.1] - 2026-10-26

### Changed
- The Claude app instructions (*Settings → AI connections*, the setup script's summary, README and the plugin's README) give the repository in lowercase, `vedranius/web-browser-rdm-public`. The Claude app names a marketplace after the repository name; GitHub accepts the name in any case.
- Plugin **1.2.1**: the icon path starts with `./`, as the manifest reference asks.

### Fixed
- **Adding the marketplace in the Claude app showed only *Failed to add marketplace***: the instructions now use the lowercase repository name, and README (Troubleshooting) and the plugin's README say what else to check: a marketplace with the same name already added, and where the app's log keeps the real reason (`MARKETPLACE_ERROR`, `REMOTE_SYNC_FAILED`).

## [13.13.0] - 2026-10-24

### Added
- **The WRM PRO Claude plugin works without settings** in the Claude app (chat, Cowork) and in Claude Code. Its MCP server is now the WRM bridge packed as an MCP bundle (`packaging/claude-plugin/wrm-pro/server/wrm.mcpb`, built reproducibly by `buildPluginMCPB` with `pluginMCPBVersion`; `TestV13130PluginBundle` fails when the committed copy is stale, `WRM_WRITE_PLUGIN_MCPB=1` rewrites it). The Claude app runs it on the user's computer with its built-in Node.js, so a WRM on a private network and over plain HTTP is reachable.
- **`wrm_connect`, sign-in from the bridge** (`mcpb/server/index.js`): without `WRM_MCP_URL`/`WRM_MCP_TOKEN` the bridge reads `~/.wrm/mcp.json` (`WRM_MCP_CONFIG`); without a connection, or when WRM refuses the token or cannot be reached, it answers `initialize` itself and offers `wrm_connect` with the reason. `wrm_connect {address}` accepts what a user types (`192.168.1.10:8780`, with or without scheme or `/mcp`), registers with WRM (dynamic client registration, loopback redirect `http://127.0.0.1:<port>/callback`), opens WRM's consent dialog in the browser, exchanges the code with PKCE S256, saves the token (0600, atomically), opens the WRM session with the app's own `initialize` and sends `notifications/tools/list_changed`. It waits up to 90 seconds and otherwise returns the link; the sign-in stays open for 15 minutes. Connected, the bridge appends `wrm_connect` to `tools/list` for signing in again or switching WRM. The token never passes through the chat.
- **Skill `wrm`** (`/wrm-pro:wrm`): connect when needed, list the servers with their modes and everything WRM offers, grouped by area, and how to work through it.
- **All AI apps at once**: *Settings → AI connections → 🧰 All AI apps at once* and `POST /api/mcp/setup-all {os}` (signed in, `mcpUserAllowed`, audited as `mcp.setup_script`) download `wrm-setup-all.ps1` (UTF-8 with BOM) or `wrm-setup-all.sh` with this WRM's address and the bridge, never a token. The script writes `~/.wrm/wrm-mcp.js` and runs `node wrm-mcp.js --setup --url …`: browser sign-in (or `WRM_MCP_TOKEN`), a connection check, `~/.wrm/mcp.json`, then the bridge as MCP server `wrm` in Claude Code (the WRM PRO plugin, else `claude mcp add`), the Claude app (`claude_desktop_config.json`, also the Microsoft Store location), Codex CLI, Gemini CLI, VS Code (user `mcp.json`), Cursor, Windsurf and OpenCode, each edited file copied to `<file>.wrm-backup-<time>` first (JSON with comments and trailing commas is read). All apps share the one connection.
- **`claude-plugin-wrm-pro.zip`** in every release, for *Customize → Plugins → Upload plugin* (outside `SHA256SUMS.txt`, covered by the build provenance).

### Changed
- Plugin **1.2.0**: no `userConfig` (`wrm_url`, `wrm_token`), `mcpServers` is the bundle, an icon and a privacy link; `/wrm-pro:connect` uses `wrm_connect` instead of `claude mcp add`. The wizard's plugin command has no `--config` any more.
- The Claude Desktop extension (`POST /api/mcp/claude-desktop`) uses the same bridge: with a wrong, expired or revoked token it keeps running and offers `wrm_connect` instead of failing every call.
- *Settings → AI connections*: **All AI apps at once** is the first quick-start button; the Claude Desktop and Claude Code texts mention the plugin in the Claude app.

### Fixed
- **Installing the plugin from the Claude app could not work**: its MCP server needed `${user_config.*}` values, which the Claude app cannot ask for (chat ignores such a server, Cowork does not prompt), and an HTTP connector there connects from Anthropic's cloud, which cannot reach a WRM on a private network.
- The OAuth consent dialog showed the key `mcp_sc_addons.manage` instead of a description.

## [13.12.0] - 2026-10-24

### Added
- **Addon platform v2, step 3: tools for AI-made addons** ([docs/ADDONS.md](docs/ADDONS.md#tools-for-writing-addons)).
- **`wrm -addon-lint DIR|ZIP`** (`addons_lint.go`; `-addon-lint-json` for JSON, exit code 1 on an error): the same archive checks as an install (size, paths, file count, manifest decoding and validation, WebAssembly imports and exports), then the files: remote scripts, stylesheets, fonts and images, inline event handlers, `javascript:` URLs, `eval` / `new Function`, `fetch` / XHR / WebSocket / EventSource, `localStorage` / IndexedDB / cookies, token shapes and secret assignments in the ZIP, sites missing from `http.origins`, `wrm:ready` and `wrm:heartbeat` in apiVersion 2 panels, bridge calls without the capability, files never served, apiVersion 1 manifests, hidden files. Every finding is `{level, code, message, file, line, hint}`; the report adds the permission summary and the panel's CSP. Nothing in the addon runs.
- **`POST /api/addons/dev/lint`** and *Settings → Addons → 🛠 Developer tools → Check ZIP*; a failed install opens the lint report by itself, with *Copy report* for an AI.
- **Starter templates** (`addons_templates.go`, `addon_templates/`): `blank`, `fetch-and-render`, `grafana-panel` (alerts from Grafana's Alertmanager API with a secret and notifications) and `wasm-hook` (TinyGo source plus a placeholder module so it installs at once). `wrm -addon-new TEMPLATE [-addon-id ID] DIR`, `GET /api/addons/dev/templates[/{name}.zip?id=]` and *Templates* in the developer tools. The panel templates carry **`wrm-bridge.js`**: `wrm.ready`, `wrm.on`, `wrm.storeGet`, `wrm.storeSet`, `wrm.notify`, `wrm.http`, `wrm.t`, the heartbeat and error reporting.
- **`wrm -addon-dev DIR`** (`addons_dev.go`): a dev server on `127.0.0.1` (`-addon-dev-port`, default 8790) that serves the panel with the real CSP in the real sandbox, a host page with language, theme and visibility switches, an in-memory store, web requests to the listed sites through the same checks as WRM (secrets from `WRM_ADDON_SECRET_<NAME>`, private and plain-http sites only with `-addon-dev-private`), the lint report, the bridge log, the watchdog, and a reload on every file change.
- **JSON Schema and `llms.txt`**: `GET /api/addons/dev/schema.json` (draft 2020-12, the apiVersion 2 manifest) and `GET /api/addons/dev/llms.txt` (the addon contract for AI assistants with every error code). The *AI addon* prompt names the tools.
- Hints for the web request error codes (`E_HTTP_*`, `E_SECRET_MISSING`, `E_LIMIT_RATE`).

### Changed
- Addon ids `dev`, `install`, `drafts`, `community` and `users` are reserved (they collide with API paths).
- Unpacking an addon archive writes through `os.Root`, so no archive entry can reach outside the addon folder even if a path check were missed.

## [13.11.0] - 2026-10-24

### Added
- **Addon platform v2, step 2: web sites through WRM** (`addons_http.go`, [docs/ADDONS.md](docs/ADDONS.md)). A new capability `http` with a manifest block `http: {origins, paths, methods, secrets}` (8 origins, exact `scheme://host[:port]`; paths exact or prefix with a trailing `*`; methods `GET HEAD POST PUT PATCH DELETE`, default `GET`). The panel sends `wrm:http` and WRM performs the request (`POST /api/addons/{key}/instances/{iid}/http`): only listed origins, paths and methods, only `Accept`, `Content-Type` and `Range` from the panel, its own `User-Agent`, no cookies, 256 KB request, 8 MB response (cut with `truncated`), 10 s, at most 3 redirects, each checked again. Text answers come back as text, others as base64; a whitelist of response headers is passed on.
- **SSRF guard**: WRM resolves the host itself and connects to the address it checked, so DNS rebinding does not get around it. Loopback, private, link-local, CGNAT, multicast, broadcast and reserved addresses are refused (`E_HTTP_BLOCKED`, audited as `addon.http_refused`) unless an administrator approved the origin as **private network**; plain `http://` needs that approval too (`E_HTTP_SCHEME`).
- **Administrator approval of origins** (`addon_http_grants`): enabling an organisation addon as an administrator approves its origins (with the *private network* ticks on the permission sheet); personal addons show *sites wait for an administrator*, and administrators approve, change or withdraw them (`POST/DELETE /api/addons/{key}/http`, `/api/addons/users/{user id}/{id}/http`), audited as `addon.http_approved` / `addon.http_revoked`. The permission sheet lists every site, the methods, the paths and the secrets; an update that adds any of them waits for approval again.
- **Secrets** (`addon_secrets`, encrypted): `http.secrets` entries `name` (Bearer), `basic:name` or `header:X-Name:name`. *🔑 Secrets* on an instance sets the value for the instance (administrators for shared instances, the owner for private ones) and, in a shared instance, each user's own value that replaces it for them (`GET/PUT/DELETE /api/addons/{key}/instances/{iid}/secrets[/{name}]`). The panel only learns whether a value is set; WRM adds it to requests for the same origin and strips it on a redirect elsewhere. Audited as `addon.http_auth_set` / `addon.http_auth_cleared` without the value.
- **Rate limits and coalescing** per instance: 120 requests a minute and 20 at once (`E_LIMIT_RATE`); identical `GET`/`HEAD` requests within 2 seconds share one answer.
- **Request log** (`addon_http_log`, 20000 rows kept): method, origin, path, status, size, time and code, never the secret or the body; `GET /api/addons/{key}/instances/{iid}/http/log` and *Recent web requests* in the window's diagnostics.
- Policy `addon_http` (`off`, `admins`, `all`; default `all`): who may use addons with web access (`E_HTTP_OFF`).
- `wrm:context` carries `features.http` and `http: {origins, approved, ready}` (`ready` says which secrets have a value); the *AI addon* prompt describes the http capability and its error codes.

## [13.10.0] - 2026-10-23

### Added
- **Show saved login** in *Edit connection* (and the 👁 in an empty password field): the owner sees what the connection logs in with: its password or private key, the user name and password of an own vault credential, the key store key, the Bitwarden SSH key, or the path of a key file on the WRM server. Confirmed with the WRM password; a domain (LDAP / Active Directory) account confirms with its directory password and an SSO-only account through its identity provider (step-up). `POST /api/connections/{id}/secret`, audited as `connection.secret_revealed` / `connection.secret_denied`, raises the *secret revealed* alert, follows `allow_secret_export` and the step-up policy, and counts wrong passwords towards the sign-in rate limit. A credential shared by another user is never shown to the grantee.
- **Copy username, Copy password and Copy IP address** in the connection's right-click menu. *Copy password* asks for the same confirmation; the password goes to the clipboard and is not shown in the notification (over plain HTTP, where the browser may refuse, a **Copy** button tries again).
- **Use the server's hostname as the name** when adding a connection: the name can stay empty; after saving, WRM logs in once and reads the hostname (SSH, SFTP) or looks the address up in DNS (other protocols) and renames the connection. An unknown host key is shown for approval first. *Rename to the server's hostname* in the connection menu does the same for existing connections (`POST /api/connections/{id}/name-from-hostname`).

### Changed
- **Tabs and window titles show only the connection's name**, not *folder / subfolder / name*; the folder path is in the tooltip. Pickers and search still show the path.
- The vault's *Reveal* and the key store's *Export* accept the directory password of a domain account (they only knew local passwords).

### Fixed
- **The version next to the logo is always visible.** When the top bar shortened its texts it hid the version, and the empty session name *— none —* (whose *SESSION:* label had been hidden) looked like a missing version. Now only the *WRM* prefix gives way, and an empty session is hidden together with its label.
- **The user name in the top bar no longer jumps every 5 seconds.** With MCP enabled the background poll showed the *AI connected* button and the indicator hid it again a moment later; the button now has one owner and is shown only while an AI app is connected or an approval waits, and the poll changes nothing when nothing changed.
- **Git workspace: no more blank servers in the server filter.** Installations found on connections that were later deleted stayed in the database with an empty name; they are no longer listed, and deleting a connection removes its installations and cached hostname.

## [13.9.0] - 2026-10-23

### Added
- **Addon platform v2, step 1** (`addons_v2.go`, `static/addons.js`, [docs/ADDONS.md](docs/ADDONS.md)). A manifest with `"apiVersion": 2` is decoded strictly: unknown fields, also nested ones, refuse the install with `E_MANIFEST_FIELD`. A manifest without `apiVersion` keeps the v1 behaviour.
- **Personal addons.** Any user the new policy `addon_personal` allows (`off`, `admins`, `all`; default `all`) installs addons that only they see (table `addons_personal`, folder `<DB>.addons/.users/<user id>/<id>`, URL key `~<id>`). They run in the same sandbox and cannot carry server code (`E_PERSONAL_SERVER`). Administrators see every user's personal addons in *Settings → Addons* and can turn one off or remove it (`/api/addons/users/{user id}/{id}`).
- **Themes from addons** (`ui.themes`): up to 16 themes per addon with `id`, `name`, `name_hr`, `mode` and CSS variable `tokens` and/or a `css` file, validated on install (token names `--name`, values without `;`, `{`, `}`, `<`, `url(`, `@import`). They are offered in *Settings → Appearance* and used only by the people who pick them.
- **Instances**: an apiVersion 2 panel opens as one or more instances, each with its own stored values and window (`addon_instances`). Administrators create shared instances of organisation addons; everybody else creates their own. *Settings → Addons → Instances* creates, opens, renames, exports, imports and removes them.
- **Server-side store** (`store` capability, `addon_store`): JSON values per instance, 32 KB per value, `store.quotaKb` (default 64, at most 1024) per instance, per user in a shared instance unless `store.shared` makes one set for everybody written by administrators. Export and import of an instance's values as a file.
- **Windows remembered on the server** (`addon_windows`): place, size, minimized and snapped state per user and instance; open windows come back after a reload, a restart or on another device. `ui.defaultSize` and `ui.minSize` set the first and smallest size.
- **Bridge v2** (`v: 2` on every message): `wrm:ready` within 5 s and `wrm:heartbeat` every 15 s with a watchdog banner (*Reload*, *Diagnostics*, *Disable addon*, *Close*), `wrm:context` with user id and display name, language, theme tokens, instance and stored values, `wrm:theme` on a theme switch, `wrm:visibility` on minimize and restore, `wrm:store.get` / `wrm:store.set`, `wrm:notify` (`notify` capability, 200 characters, 5 a minute, repeats within 5 minutes dropped), `wrm:resize`, `wrm:error` into the window's diagnostics (⚠ in the title bar), `wrm:fatal` before WRM closes a panel. Unknown messages are dropped and counted.
- **Permission sheet**: enabling an addon shows what it may do, generated by WRM from `addon.json`, and records it as approved. An update that asks for more (a new capability, a larger or shared store, more server exports) is installed but stays off until approved again; the new lines are marked. A lower version needs `allow_downgrade=1` (`E_DOWNGRADE`; the pane asks).
- **Error codes with hints** on addon API refusals (`{error, code, hint}`: `E_MANIFEST`, `E_MISSING_FILE`, `E_LIMIT_QUOTA`, `E_STORE_READONLY`, `E_INTEGRITY`, …) so an AI that wrote the addon can repair it.
- The **AI addon** prompt describes apiVersion 2: manifest, CSP, bridge, store, notify, themes and error codes.

### Changed
- **apiVersion 2 panels have no network of their own**: their HTML is served with a full CSP (`default-src 'none'`, `connect-src 'none'`, `form-action 'none'`, `base-uri 'none'`, inline scripts allowed only by their SHA-256). v1 panels keep `sandbox allow-scripts`.
- **Every addon file is pinned by SHA-256 at install**; a file changed or added on disk afterwards is refused with `E_INTEGRITY` until the addon is installed again.
- An addon's install, enable, disable and removal are audited with its permissions and, for personal addons, the owner; instances, imports and the kill switch are audited too.

## [13.8.0] - 2026-10-23

### Added
- **AI sessions view** (🧠 *AI sessions* panel next to *Sessions*, `static/aisessions.js`, `ai_sessions_view.go`): every AI session of the signed-in user, from the terminal assistant, the log and file assistants, OpenCode and AI apps over MCP. Search (title, server, host, model or app, and the text of questions, answers and tool calls), filter (`kind`: assistant, logs, file, opencode, mcp, saved, live), paging, transcript, *Go to the chat* for a running assistant, *Open live view* for a running AI app, rename, export and *Continue*. `GET /api/ai/sessions?view=all&kind=&q=&conn_id=&before=&limit=`.
- **Continue any ended session in the WRM assistant**, including OpenCode and MCP sessions: an AI app's tool calls and results become the earlier context. Without a provider the personal default (or the first one offered) is used.
- **Saved AI sessions**: `POST /api/ai/sessions/{id}/save {saved}` (audited `ai.session_saved`); saved sessions are kept beyond `ai_transcript_retention_days` while the new setting `ai_keep_saved_sessions` is on (default).
- **Export**: `GET /api/ai/sessions/{id}/export?format=md|json` (own sessions only, audited `ai.session_export`; transcripts are stored redacted).
- **Personal AI settings** in *Settings → AI assistant*: default engine, provider, model and mode, show thinking, own API keys and the AI connections shortcut. Stored per user in `/api/me/ui/ai`; `GET /api/ai/config` returns them as `prefs` with `show_thinking`. The thinking choice is applied by the server.
- **`ai_mcp_later_approval`** (`run` default, `repeat`): approving a request the AI no longer waits for runs it at once (audited `ai.later_run`), after checking it again against the current mode and policies; the repeated call gets that output without running again.

### Changed
- An explicit *Deny* in the AI app's approval question (MCP elicitation `accept` with `decision: deny`) is final; only `decline` keeps the request for later.
- When a request is decided in WRM, WRM sends `notifications/cancelled` for its open elicitation in the AI app.
- Approvals carry `run_now` when they are kept for later; the live view and the 🤖 menu explain what an approval will do.

### Fixed
- A decision on a request that no longer waits answers `409` with `decided` (`outcome`, `by`, `via`, `at`) and the UI says who decided it and where, instead of "the approval is no longer pending".
- 🤖 menu approval cards are rebuilt when a request becomes "kept for later" (the edit button is gone, as edits are ignored then); approval toasts close once the request is decided.
- AI work log: the thinking line kept only its last 600 characters, so its beginning vanished while it filled; it now keeps the whole text in a scrolling box. An empty work log is removed instead of left above the question, and chat items no longer shrink in the scrolling column.

## [13.7.0] - 2026-10-23

### Added
- **Settings → Appearance** (`static/appearance.js`): eleven built-in themes (Graphite, Midnight, Fjord, Solar dark, Forest, Ember, Daylight, Paper, Solar light, High contrast dark and light), following the system's light/dark setting, a colour picker for every token including the terminal palette, saved, exported and imported themes, interface and monospace fonts, interface size, spacing, corners, line and letter spacing, heavier text and custom CSS (`appearance_custom_css`). Stored per user (`/api/me/ui/appearance`). Administrators set the default theme (`appearance_default_theme`, or **Default for everyone**).
- **Accessibility:** colour-vision palettes for deuteranopia, protanopia, tritanopia and achromatopsia (also for the terminal's ANSI colours), *Do not rely on colour alone* (signs on status badges and toasts, shapes on connection status dots, underlined links), more or maximum contrast, a minimum contrast for terminals (xterm `minimumContrastRatio`), reduced motion and transparency, a strong focus outline.
- **Themes from addons** are listed in Appearance (`ui.themes` with tokens and/or a stylesheet; the older `ui.theme` appears as one theme) and applied only for users who pick them.
- **Settings → Security → Screen lock**: Lock now, idle time with a warning, lock when WRM is hidden, when the computer locks (idle detection) or sleeps, on every start, a keyboard shortcut (Ctrl+Alt+L), the lock screen's background, clock, name, running-window count, message and tab title, and holding notifications while locked. Stored per user (`/api/me/ui/lock`). All tabs of a browser lock and unlock together.
- **Unlock PIN** (`PUT/DELETE /api/auth/lock/pin`, `screen_lock_pin`) and sign-out after wrong attempts (`screen_lock_max_failures`).
- Admin settings `screen_lock_mode` (`server`, `remember`, `browser`) and `screen_lock_max_minutes`; the Business and Enterprise security levels require the server mode and an idle lock of at most 30 / 15 minutes, Enterprise turns the PIN off.

### Changed
- **The screen lock is kept by the server** (`auth_sessions.locked_at`, `POST /api/auth/lock`): a reload or a new tab stays locked, and in the default `server` mode the locked session gets `423 Locked` from the API until it is unlocked. Running terminals, tunnels, AI and MCP sessions are not affected.
- Every colour in the interface is a theme token (`--bg0`, `--*-rgb`, `--red-t` …, `--font-ui`, `--font-mono`); primary buttons follow the accent. The accent colour moved from *Settings → General* to the theme (an earlier choice is carried over once).
- An addon's colour theme is no longer applied globally.

### Fixed
- **Directory (LDAP) accounts could not unlock the screen**: the unlock now checks the password the account signs in with.
- **The lock screen broke after its first use** (a missing helper made the lock screen throw), and reloading the page removed the lock.
- Light themes no longer show a dark top bar, dark menus, toasts and sign-in card.

## [13.6.0] - 2026-10-23

### Added
- **Folder tree in the log viewer.** *View: Folder tree* groups the logs under their **main folder** (`/var/log`, `/home/scripts` …) and its subfolders; every folder can be opened, closed and ticked to search all its logs. A new **Folder** filter (in both views) lists the main folders and their subfolders as a tree, so you can narrow the list to one folder and everything below it.
- **Main folders** in *⚙ Log settings* (`main_folders`): everything under a main folder is grouped under it. The scan paths and the Git workspace server roots count as main folders too, and a main folder is also used for labels before the default patterns, so `/home/scripts/<service>/logs` is no longer read as operator `scripts`.
- **Operators guessed from repeated words** (`guess_operators`, on by default). A word that repeats across service and folder names and is not the product name (the first word shared by several names) or an environment word (`qa`, `test`, `bkp` …) is an operator: `VideoX_NOVA`, `VideoX_NOVA2` and `INGEST_SFTP_novatv` give operators `nova` and `novatv`. Similar operators form one group (`nova` + `novatv`); the operator filter offers the group and each member. Guessed operators are marked with `≈` and a dashed border.
- Each file shows whether it lives in a **log folder** (`/var/log`, `log`, `logs` …) or an **app folder** (scripts and application folders), and the API returns `main`, `place`, `op_group`, `op_guess` per file and `main_folders`.

### Fixed
- **Logs in `/var/log/<service>` seemed missing when a script folder had the same name.** Discovery did find them (`info.txt`, dated `info.txt.2026-10-22`, `workers.out.log` …), but the service filter listed `VideoXTractor_NOVA` (the log folder) and `VideoXtractor_NOVA` (the script folder) as two services that differ only in case, so picking the script folder showed no logs. Services are now compared without case: one entry shows the logs of both folders, each marked log folder or app folder, and the folder tree keeps them apart.

## [13.5.0] - 2026-10-23

### Added
- **Professional log viewer** (*Monitoring → Logs*, `static/logviewer.js`). The file list can be sorted by newest, oldest, name, size, service, operator or path and filtered by operator and service. A log opens in a tab with line numbers, level colours (a stack trace keeps the level of its line), highlighting of times, IPs, URLs, HTTP status codes, UUIDs and key=value pairs, find in the log (regex, case, previous/next, only matching lines), level filters, **Follow** (new lines every 2.5 s, journal by cursor), loading of older lines, go to line, wrap, copy, download and a terminal shortcut. Keys: `/` find, `n`/`N`, `g`, `f`, `w`.
- **Search across logs by time.** The Search tab greps the selected or shown files on the server (`POST /api/monitoring/logs/grep`): literal or regex, case, whole word, context lines, a From/To range in the chosen date format with quick ranges (15 min … 30 days), the log time zone, hits sorted by time in either order, level chips, per-file filter and a timeline with zoom. Clicking a hit opens the file at that line.
- **Log settings, separate from Zabbix** (`⚙ Log settings`, `GET/PUT /api/monitoring/logs/settings`, table `log_settings`): scan paths, excluded names, path patterns that label operator and service (`/home/*/{operator}/{service}/{logdir}/**`), extra log name patterns, depth, file and age limits, time budget, rotated and compressed files, empty files, systemd journal, systemd/Supervisor/Docker metadata and the discovery method (`auto`, `ssh`, `sftp`). Explicit log folders and journal units moved here from the Zabbix configuration; existing ones are read from it.
- **Fast discovery over SSH.** One read-only command collects systemd, Supervisor and Docker metadata and a second runs `find` over the scan paths, so a large server is listed in about a second; servers without a shell fall back to the SFTP walk.
- **`GET /api/monitoring/logs/lines`**: `mode=tail` (`n`), `around` (`line`, `before`, `after`) and `since` (`bytes`, or `cursor` for the journal; only whole lines, `reset` when the file shrank).
- **AI log assistant.** 🤖 in the log viewer opens a chat panel that searches every discovered log on the server with the new **`search_logs`** tool (also offered over MCP under `read_logs`), reads around the hits and explains what happened. It is always read-only.
- **Smart file editor with an AI assistant** (`static/fileeditor.js`, replaces the plain editor of the file manager): syntax highlighting for about 40 languages (off above 300 KB), line numbers, find and replace with regex and case (`Ctrl+F`, `Ctrl+H`), go to line (`Ctrl+G`), auto-indent and block indent, JSON check and format, **review of the changes before saving** (a diff, can be turned off), a check that nobody wrote the file on the server since it was opened (overwrite, or show the differences first), reload from the server, and a **🤖 AI assistant** panel that reviews, explains and edits the open file. Every change of the assistant is a diff that waits for approval; the editor reloads the file afterwards, or warns when you have unsaved changes. **Ask AI about the selection** sends the selected lines.
- **The AI work log shows what the assistant thinks and does**: its reasoning (💭, Anthropic adaptive thinking on models that support it, `reasoning_content` from OpenAI-compatible servers), its narration before tool calls and each tool result. Setting `ai_show_thinking` (default on).
- **AI chats have titles and can be continued.** A short title is generated after the first answer (`ai_auto_titles`, default on; click the title to rename, `POST /api/ai/sessions/{id}/title`). An ended or interrupted session shows **Continue chat**: a new session with the earlier conversation as context (`resume_from`). History lists title, date and time, and log and file chats are kept apart from terminal chats (`GET /api/ai/sessions?purpose=terminal|logs|file`).
- **EU date and time by default** (`dd.mm.yyyy hh:mm`), with ISO, US and the browser's locale under *Settings → Date and time format*.
- **Plugin and skills**: the skills name `search_logs`, the plugin README explains what is in it and where the data goes, and `server.json` describes WRM for the MCP Registry (`io.github.vedranius/wrm-pro`). Tests check the manifests and that every tool a skill names exists.

### Changed
- **Addon panels get the display name, not the sign-in name.** The `user` field of the `wrm:context` message is now the display name (empty when none is set). Log search and the log viewer pass the search text and file paths to the server on standard input instead of on the command line.
- Discovery never lists scripts and code (`.py`, `.sh`, `.js`, …) as logs, finds logs with or without a service label and labels operator and service from the path patterns.

### Fixed
- **A week-wide search no longer stops with "Automatic folder discovery time budget reached" or "Results are bounded or incomplete"**: discovery runs on the server in one command with its own time budget, and searches grep on the server instead of downloading files.
- **Operators were not found** for logs under `/home/<project>/<operator>/<service>`; the path patterns and the operator filter now cover them.
- **AI sessions stuck in "stopped".** A session that ended (WRM restart, idle time, kill switch) kept the browser reconnecting to a dead stream; the stream now answers with an `ended` event and the chat offers **Continue chat** with its history.
- The log viewer's status no longer shows `01.01.1` before the first discovery.
- **The version at the top left is shown again after a reload.** A browser that was already signed in skipped `/api/auth/config`, so the title bar said only *WRM*; it now reads `/api/version`, and the version stays visible until the top bar also hides button labels.

## [13.4.4] - 2026-10-23

### Fixed
- **Claude Desktop and Claude Code are clearly separate in AI connections.** The wizard labels them *Claude Desktop app (chat)* and *Claude Code (terminal or Code tab)*, and says plainly that Claude Desktop uses the `.mcpb` extension while `/plugin` is a slash command inside Claude Code, not a PowerShell command. Running `/plugin` in PowerShell is the error most people hit; the panel now tells you to run `claude` first (or use the `claude plugin install …` / `claude mcp add …` line) and to run `/mcp` or restart Claude Code after adding the connector.

## [13.4.3] - 2026-10-23

### Added
- **Claude in one command, at the top of AI connections.** *Settings → AI connections* now opens with a card that shows the exact `claude mcp add --transport http --scope user wrm … --header "Authorization: Bearer …"` command, a **Copy** button and one-click shortcuts into the step-by-step wizard for **Claude Code**, **Claude Desktop** and **claude.ai / ChatGPT**. The admin view of AI connections has a matching **Open the step-by-step wizard** button. The README has the same quick start, including the WRM PRO plugin command.
- The token wizard already creates the token, fills the address and token into the command and tests the connection; the quick card makes that path discoverable without opening the advanced form.

## [13.4.2] - 2026-10-23

### Fixed
- **The version in the title bar and on the sign-in card is now the running version.** `index.html` still carried a hard-coded `v12.8.1` label, so the Update dialog said v13.4.x while the header said v12.8.1. The title, the header and the sign-in card are filled from `/api/auth/config` / `/api/version`; nothing is hard-coded any more.
- **The screen-lock button is always there and always wired.** It is a fixed top-bar button with its own `wrmLock.lock()` handler instead of one inserted at runtime next to Sign Out; `lock.js` only translates its title and label. A click now opens the lock screen even if the panel was re-rendered.

## [13.4.1] - 2026-10-22

### Fixed
- **OpenCode Go appears on existing installations.** If `ai_provider_kinds` was saved with the old "all kinds" list (before `opencode_go` existed), the setting is upgraded in memory to include it, so the new provider can be added without editing the policy; a deliberately narrowed list is left unchanged.

## [13.4.0] - 2026-10-22

### Added
- **OpenCode Go provider.** OpenCode Go is the subscription next to OpenCode Zen (the pay-as-you-go Console). A Go key is only accepted by the Go endpoints, so sending it to Zen made Console answer *insufficient funds*. The new provider kind `opencode_go` sends the key to `https://opencode.ai/inference/go/...` (chat completions or Anthropic Messages, chosen per model), uses the Go model list (`/v1/models`, with the documented list as fallback), sends a stable `x-opencode-session` per conversation and a `WRM-PRO` user agent. Qwen and MiniMax M3 use the Messages API on Go even where the Zen catalog says chat. The OpenCode agent engine also accepts the provider and runs `opencode-go/<model>`.

### Fixed
- An OpenCode Go subscription key is no longer charged to a Zen balance, and a missing key gives a clear message instead of an *insufficient funds* answer from the wrong endpoint. Models the WRM engine cannot speak (OpenAI Responses, Google Gemini) are left out of the Go list instead of failing at the first prompt.

## [13.3.0] - 2026-10-22

### Added
- **AI addon loop.** The assistant can now write an addon into a draft workspace, `<DB>.addons/.drafts/<id>/`, instead of the live folder. New tools (`addon_list`, `addon_files`, `addon_create`, `addon_write`, `addon_enable`, `addon_disable`, `addon_delete`, `addon_run`, `addon_install_community`) are covered by the new `addons.manage` scope and are available to administrators only. `addon_create`/`addon_write` validate the draft exactly like a ZIP (manifest, layout, declared files, WebAssembly compile check) and can install it in the same call; installing a new draft always leaves it disabled.
- **Drafts in Settings → Addons.** Every draft is listed with its files, version, validity and whether the addon is installed, with **Diff** (a unified diff against the installed version), **Install draft** and **Discard**. Nothing in the workspace is served or executed until it is installed.
- **Approval in every mode.** Addon writes and `addon_run` always wait for the user's approval, including automatic mode and full access; a draft never enables itself.
- **Approvals are impossible to miss.** Every pending approval now also appears in the user's notifications (`ai.approval`, subscribable for email/Telegram/…), pops up as a fixed approval card even when the AI panel or the live view is closed, and plays a short sound. The AI panel keeps a sticky **Approval needed** bar with **Approve / Deny** above the chat, and every assistant reply plays a short sound; the speaker button in the panel header turns sound off for that browser. The global poll runs every five seconds instead of once a minute, and it includes built-in and OpenCode sessions, not only MCP.
- **`file_path` is accepted as an alias for `path`.** Some models send `file_path` (the name other tools use); WRM treated that as an unknown argument and refused the call before any approval was shown. The tool input now accepts both, with `path` winning when both are present.

### Fixed
- **A refused tool call can no longer look like a pending approval.** The assistant is told to claim a change only after a successful tool result; when WRM refuses the arguments, the tool card shows the error and no approval card is created.

### Security
- The addon tools act on WRM itself and are refused for non-administrators even when a token carries `addons.manage`; the scope is also refused when a non-administrator creates an AI connection, and it is not offered in their scope list.
- A draft write is validated in a temporary folder first, so a broken manifest or an unsafe path leaves the previous draft untouched. Draft ids and paths use the same strict checks as an installed addon, and installing goes through `addonInstallArchive`, the function behind an uploaded ZIP and the community library.

## [13.2.0] - 2026-10-22

### Added
- **Screen lock (#115).** After a chosen period without activity (2, 5, 10, 30 or 60 minutes, or off) the interface is covered by a lock screen that asks for the signed-in account's password; a **🔒** button next to Sign out locks it at once. Terminals, tunnels and AI runs keep working, and every unlock attempt is checked and audited (`auth.unlocked` / `auth.unlock_failed`, five attempts per minute). The choice is stored per browser; the lock is a presence check, not a second sign-in, and the session stays valid.

## [13.1.2] - 2026-10-22

### Changed
- **Service labels under `/home`.** Discovery descends one container level under `/home`, so `/home/<project>/<operator>/<service>` is recognised and labelled operator/service without naming any project; labels found this way are defaults and a root line in Monitoring settings (`path | service | operator`) overrides them.
- Documentation, tests, release notes and the community repository use neutral placeholders only; the history of the public branch was rewritten so no private deployment name remains in it.

## [13.1.1] - 2026-10-22

### Added
- **One-command Claude Code setup.** The plugin ships `/wrm-pro:connect` and `scripts/connect-claude.sh` / `.ps1`, which run `claude mcp add --transport http --scope user wrm <url> --header "Authorization: Bearer <token>"`. The README documents the two-line marketplace install and the values it asks for, including a local instance over `http://localhost:8080` (Claude Code opens a sign-in page only over HTTPS, so a local address needs the token header).
- **Release assets match the updater again**: `wrm-pro-v<version>-<os>-<arch>[.exe]` plus `SHA256SUMS.txt` for Windows, Linux (amd64, arm64, 386) and macOS (amd64, arm64). The in-app update failed with "the release has no file for this platform" because the assets were published without the `wrm-pro-` prefix.

### Changed
- Log discovery walks `/home` with the same bounded operator/service depth instead of one hardcoded home directory; documentation uses `/home/<operator>`.
- The generated version file lists deployments under `## Services`.

### Security
- Documentation, tests, release notes and the community repository no longer name private deployments or paths; examples use generic placeholders.

## [13.1.0] - 2026-10-22

### Added
- **Monitored services.** A monitored server can watch up to 20 services next to its metrics: systemd units (`systemd:nginx`) and Docker containers (`docker:web`). They are read on every SSH poll, in the same round trip as the metrics, and each sample carries the state (`active`, `running`, `failed`, `missing`, …). A watched service that is not `active`/`running` turns the sample into `problem` with a `service problem: …` message, so the existing notification and history path reports it without a second mechanism. The watch list lives in **Monitoring settings**, and **Poll automatically** can be switched directly on the server card.
- **Safer service checks.** Names are validated before they are stored (`systemd` units and Docker container names only) and the remote command is one fixed POSIX loop that receives the names on stdin through a quoted heredoc, so a name is data and never shell syntax.
- **Community library.** **Settings → Addons** lists the index of the public repository "WRM Pro - community public addons" with each entry's trust badge (**official**, **reviewed**, **community**, **unverified**), license and declared capabilities. Only an administrator installs; the download must be HTTPS from a GitHub host and must match the SHA-256 in the index, and the archive then passes the same manifest, layout, capability and WebAssembly checks as an uploaded ZIP. The source is stored as `community:<id>@<trust>` and every install is audited as `addon.installed`.
- **Recording level per account.** The new-user dialog gained **Session recording** — as the server settings, off for this account, session output only, or output and keystrokes. It is stored in `users.recording_level`, validated on create and on the user update endpoint, and resolved by `userRecordingLevel` for terminals, desktops and AI sessions alike. The server setting remains the master switch: turning recording off there still records nothing, and an account without a choice follows `session_recording_input`. The `terminal.open` and `desktop.open` audit entries now carry the level that was used.
- **Assistant work log.** While the assistant works, the chat shows one collapsible **Work log** per request: it opens with the request, names every tool step as it starts, and collapses to a single line with the step count when the answer arrives. The tool cards below stay the detailed record; the log is the overview you can ignore.
- **Replay shows wall-clock time.** The player puts the exact time at the playhead next to the offset (`0:12 / 3:40 · 22.10.2026. 12:01:05`) and the recording header gains **Ended**; the terminal cast always stored its Unix start in the asciicast header and the desktop recording has `started_at`, so both players show absolute time without re-recording anything and old recordings work too. The session events list already had absolute timestamps.

### Fixed
- **Ollama rejected a turn that only called tools** with `HTTP 400: invalid message content type: <nil>`. The request builder wrote `"content": null` for an assistant message without text; Ollama's OpenAI-compatible endpoint accepts only a string there, and every provider accepts an empty one, so the content field is now always a string.

### Security
- Service state is read with the SSH account and no extra privilege: `systemctl is-active` and `docker inspect` only. A missing container is reported as `missing`, not as a failed container, and a failed check marks the sample `problem` instead of hiding the previous state.
- The community index cannot point WRM anywhere: entries are accepted only from HTTPS GitHub hosts (HTTP is allowed for loopback so the tests can run), downloads are capped at 20 MB, redirects stop after five hops, and an archive whose SHA-256 differs from the index is refused before it reaches the installer. An entry that fails validation is dropped instead of hiding the rest of the list.

### Upgrade
Replace the executable or container and keep the database and encryption key. The database is upgraded in place: `users.recording_level` is added with an empty default (follow the server settings), and existing addons, recordings, monitor profiles and audits are untouched. 13.0.0 was never published on its own; its log engine, AI log tools and addon core are part of this release.

## [13.0.0] - 2026-10-22

### Added
- **Find logs is an explicit action.** Opening Monitoring → Logs no longer scans a server. Select a server and click **Find logs**; the result is cached for an hour per connection and configuration, and the file list is served from that cache. The tab states plainly that nothing was scanned yet.
- **Service inventory.** Discovery reports services, not just folders: systemd units, Docker containers, Supervisor programs, Git installs and plain folders. A service whose output goes to journald is listed as `journal` instead of disappearing. Services with no readable file log are shown with that reason.
- **systemd journal sources.** A log root can be `kind: journal` with a unit name. It is read with `journalctl --output=short-iso`, filtered by time range and keyword, and followed live by timestamp. Unit names are validated against a strict pattern and every other argument is generated server-side.
- **Broader log folder detection.** `log`, `logs`, `log-*`, `logs_*`, `*-log`, `*_logs`, and `WorkingDirectory/{log,logs,var/log,var/logs}` are recognised; project folders such as `catalog`, `dialog` or `blog` are not.
- **Application folders under a broad root are services.** A folder inside `/var/log` (or any configured root without a service label) that contains a `*.log` file is listed as a service, and every file in it is listed under that service name — including extensionless names such as `info` or `warn` that a logger writes next to `error.log`.
- **The assistant reads logs through that inventory.** `find_logs` lists the discovered services with their folders or journal unit and `read_log` opens one service's newest log, or its journal unit, with optional literal filtering. Both are ordinary read tools: allowed in read-only sessions, covered by the `read_logs` MCP scope, redacted, size-limited and audited. The cache of the Logs tab is reused; only the connection owner can trigger a scan and it runs over the session's existing SSH connection.
- **Addons, in the spirit of Omarchy.** An addon is a folder under `<DB_PATH>.addons/<id>/` with `addon.json`; it is installed from a ZIP in **Settings → Addons** and discovered at runtime, never compiled into the binary. This version implements the core: the manifest, a capability allowlist (`ui.panel`, `ui.theme`), install/enable/disable/remove with an audit entry for each, an archive checksum kept in the database, strict entry-name checks (absolute paths, `..`, backslashes, duplicates, oversize and missing declared files are refused), and a served asset endpoint limited to known file types.
- **Panels and themes.** A panel opens as a normal WRM window whose content is a sandboxed `iframe` (`sandbox="allow-scripts"`, no same-origin): it cannot read the page, cookies or other panels, and it receives only a small context through `postMessage` (user name, language, theme tokens, connection names and hosts) and can send a toast back. A theme is a stylesheet link applied while the addon is enabled and removed when it is disabled. Only an administrator installs, enables or removes; other users see the enabled addons.
- **Server code runs in a WebAssembly sandbox.** A manifest may declare `"server": {"module": "plugin.wasm", "exports": ["status"]}` with the `server.wasm` capability. The module is executed by `wazero` (pure Go, no CGO) in a fresh instance per call, with no WASI: no files, no network, no environment and no clock; the only import is `wrm.log`, the memory ceiling is 64 MiB and a call is stopped after five seconds. The ABI is two functions — `wrm_alloc(size) -> ptr` for the request buffer and `<export>(ptr, len) -> ptr` returning a NUL-terminated UTF-8 result. Administrators run a declared export from **Settings → Addons** (`POST /api/addons/{id}/call/{export}`, 64 KB input, 1 MB output), and every call is audited as `addon.call`. The installer compiles the module without running it and refuses an archive whose module is invalid, lacks `wrm_alloc` or its memory, misses a declared export, or imports anything but `wrm.log`.
- **AI addon action.** **Settings → Addons** generates a prompt from the capabilities this server actually reports — the manifest, the panel/theme rules, the WebAssembly ABI and its limits — with a **Copy prompt** button and a shortcut to the built-in assistant. WRM does not start another desktop app and does not trust what the AI writes: the result still arrives as a ZIP and goes through the same install checks.

### Changed
- Log discovery no longer runs inside the log-list request, so opening the tab cannot start an unbounded scan.
- Discovery keeps its depth and file caps; the root budget rises from 100 to 200 roots and the folder scan visits up to 400 directories.
- The addon installer accepts an `addon.json` written with a UTF-8 byte order mark, which editors on Windows add by default.

### Security
- Journal access uses the existing SSH account and the file-read permission, exactly like a file read; the SSH account still needs journal read access on the host.
- Discovery is audited as `monitor.logs_discovered` and stays owner-only; shares can read a journal source but cannot trigger a scan.
- Docker container names and log paths come from bounded reads of `config.v2.json`; no Docker socket or daemon command is used.
- Addons execute nothing at install time: the manifest is validated and the archive unpacked into its own folder, and a capability that is not implemented refuses the whole install instead of being ignored. Panel HTML is served with `Content-Security-Policy: sandbox allow-scripts` and same-origin framing only; other documents stay unframeable. Server code is WebAssembly only (no native binaries, no shell), runs without WASI or host filesystem access, is limited to 64 MiB and five seconds, and only an administrator can call it. The addon settings tab carries the community and no-warranty notice.

## [12.8.1] - 2026-10-21

### Security
- **Go 1.27.3 fixes GO-2026-6809 / CVE-2026-111943.** The standard library's `crypto/x509` verifier now rejects known compromised intermediate certificates instead of trusting them through an older system trust store. The module toolchain is `go1.27.3`, and the security workflow's `govulncheck` run is clean. WRM reaches the affected API in `nettools.go` when it verifies an HTTP check's certificate chain.
- **gosec G702 at `opencode_sandbox.go:492` is a reviewed false positive, not a command injection.** gosec follows the operator-set `WRM_MEDIUM_DOCKER` value from `mediumDockerCLI()` as tainted input. The flagged `docker inspect` passes the internally generated `wrm-opencode-<session>-<random>` container name as a separate argument, never through a shell. The call is now in the reviewed baseline with that reason; the existing G204 entry for the same line is unchanged.

### Upgrade
Replace the executable or container and keep the database and encryption key. No database migration is required. This release only updates the Go runtime and the reviewed security baseline.

## [12.8.0] - 2026-10-21

### Added
- **Recursive folder deletion.** Deleting a folder now deletes every subfolder and every connection inside it, together with its tunnels, SSH-key deployments, snippets, bookmarks and share entries, in one database transaction. Nothing is moved to the root first. The confirmation shows how many folders and connections will be removed, and the API returns both counts.
- **Reliable folder and connection moves.** Folders and connections have a **Move to folder…** action. Connection drag-and-drop moves all selected connections, and folder/connection positions persist after reload. A folder cannot be moved into itself or one of its descendants.
- **File-manager permissions.** The context menu can change permissions with a three- or four-digit octal mode. Folders can apply it recursively; if SSH reports a permission error, WRM offers an optional sudo password and retries. FTP limitations are reported clearly.
- **Upload queue.** Additional uploads dropped into a file-manager window are queued and start automatically when the current upload finishes. Each queued job keeps the destination folder it was dropped into.
- **Tunnel filters and proxy shortcuts.** The Tunnels panel can filter by name/description, port, host or route, and can show active tunnels only. Proxy settings are available from **Tools** and from the Tunnels panel.
- **Terminal title-bar actions.** Owned SSH and SFTP windows have **Edit** and **Tunnels** buttons in the title bar.
- **Tab scroll arrows.** Settings and Admin tab rows, and the folder tab bar, get left/right arrows when they overflow. The Settings window now uses the same size as the Admin window.

### Fixed
- **Shared and collaboration folders keep their hierarchy.** Nested shared folders are returned by the API and rendered as a tree instead of flattened into the root, including the share room.
- **Case-insensitive name ordering.** Connections and shared connections sort by name case-insensitively, and folder dropdowns and paths compare names case-insensitively. Folder sibling order stays manual: a new folder is appended and can then be moved.
- **No duplicate saves.** **Save Connection** and **Save Folder** disable during the request and show a saving state, so a double click cannot submit twice.
- **Folder `+ Connection` is pre-filled.** Creating a connection from a folder context menu selects that folder and inherits its jump-host and proxy defaults.
- **Delete confirmation describes the real result.** The old text promised that connections would be moved to the root; it now reports the recursive folder and connection counts.

### Upgrade
Replace the executable/container and keep the database and encryption key. No database migration is needed. Recursive deletion is intentional: deleting a folder removes everything inside it.

## [12.7.4] - 2026-10-20

### Added
- **Remote desktop works out of the box on Windows and macOS.** When guacd is not reachable and `guacd_address` is local, WRM starts the official `guacamole/guacd:1.5.5` container in Docker Desktop (name `wrm-guacd`, published on `127.0.0.1:4822` only, restart policy `unless-stopped`) and waits for it. The first RDP/VNC/Telnet click can start it; later starts happen when WRM starts. A custom (non-local) guacd is never touched.
- The new policy **Start guacd automatically** (`guacd_auto`, default on) controls this. Admin → Overview shows the state and has a **Start guacd** button; `-setup-guacd` sets the container up once from the command line.
- If Docker Desktop is missing, stopped or set to Windows containers, the desktop window says exactly what to do (including switching Docker Desktop to Linux containers) instead of only showing the old Linux instructions.
- **Every textual file opens in Preview, with the right formatting.** Text is now detected from the content instead of a short extension allowlist, so scripts, configuration files and files without an extension open as text too. UTF-8, UTF-16 (with a BOM or a detected byte order) and single-byte text are decoded; binary files still get the clear 415 answer. A bundled PrismJS 1.29.0 highlights XML/SMIL/SVG, JSON, YAML, TOML, INI, shell, Python, JavaScript/TypeScript, Go, SQL, CSS/SCSS/LESS, Markdown, PowerShell, batch, Dockerfile, Makefile, C/C++/C#/Java/Rust/Ruby/PHP and similar files, offline and without a CDN. The 256 KiB text limit and the escaped-text safety policy are unchanged.

### Fixed
- **RDP on Windows no longer fails with “Remote desktop needs guacd … but it is not reachable”.** WRM manages guacd itself instead of requiring a manual `docker run` or a Linux machine.

### Upgrade
Replace the executable/container and keep the database and encryption key. No database change. On Windows/macOS install or start Docker Desktop; then the first desktop connection (or Admin → Overview → Start guacd) sets guacd up. Linux keeps using the system guacd or docker-compose.

## [12.7.3] - 2026-10-20

### Added
- **Medium build locations.** A project with a `build` step can now deploy with the **WRM native** engine. For each project, choose where the build runs: on the WRM host, on a chosen Linux build server over SSH, or not at all (`none`). The choice is stored per user and project and audited (`git.medium_build_set`).
- The whole commit is prepared, the `build` command runs in the repository root, and `source_dir` is read from the result. A build server receives a temporary directory containing only the prepared source (no Git metadata and no SSH keys); the build runs through the account's login shell, and the temporary directory is removed afterwards.
- The plan shows the build location, the build's platform and architecture, and the last build output. A destination whose platform or architecture differs from the build is refused with the reason. WRM-host builds need a POSIX host with the toolchain; on Windows, choose a Linux build server or no build.

### Fixed
- **Monitoring → Logs discovers every service under `/home/<operator>`.** The first level is now read as the operator and the second as the service, so the Service and Operator dropdowns show the correct values. Virtual environments, builds, distributions, archives, temporary and private-key directories are skipped instead of consuming the visit limit.
- Service `log` and `logs` folders list their log files, including FTP `.txt` logs, and skip compressed archives; `/var/log` and broad roots keep the name filter. Archive, backup and old subfolders are pruned. Discovery and listing have larger time budgets (20 s and 60 s), so large hosts no longer return an incomplete list.

## [12.7.2] - 2026-10-19

### Added
- **The deployed version is read from the code, not from `VERSION.md`.** The Git workspace compares every tracked file on the server with the repository tree at the target and at the earlier tags. All files matching one version show that version; a consistent older version is named exactly from its commit tree; a mix of versions or a hand-edited file shows **Mixed / modified** with the per-file details. Deployments and updates still write `VERSION.md` for compatibility with the original tool.
- **Optional `VERSION.md` check.** A checkbox next to *Check now* (off by default) also reads `VERSION.md` and warns when it disagrees with the code. With it on, the commits list follows `VERSION.md`; with it off, the list follows the detected commit.

### Changed
- The installs table, the details dialog and the Simple view show the detected version and commit. The per-environment behind/drift comparison uses the detected commit and falls back to the deploy record only when the code cannot be identified.
- Older stored targets and offline bundles without version trees keep working through the per-file history fallback; they are marked *approx.* when no full tree is available.

## [12.7.1] - 2026-10-19

### Fixed
- **Medium deploy-config: per-environment server lists** (`medium_config.go`): `environments.yaml` now accepts the original deploy tool's `servers: [name, ...]` key. A listed server must exist in `servers.yaml` exactly once; an empty list is refused because it would forbid every deploy; and every project target in that environment may only use a listed server. Environments without the key keep every server. Errors name the file and the key, and `medium_env_servers_test.go` covers valid, unknown, duplicate, empty and out-of-list cases.

## [12.7.0] - 2026-10-18

### Added
- **Medium native engine: deployments and rollbacks** (`medium_deploy.go`, `medium_rollback.go`, `medium_state.go`, `medium_host.go`, `medium_deploy_api.go`): WRM deploys a project from its WRM Git source to every destination of an environment through the user's WRM connections (SFTP plus `sh` over SSH), without Docker and without the original tool. The server state is the original tool's, byte for byte: `lock/` (created with `mkdir`) and `lock/owner.json`, `current.json`, `history.jsonl` (compact JSON, the original's key order, every field present), `backups/<deploy_id>/` with `<deploy_id>.added` and `<deploy_id>.dirs`, and `rollback-<id>/` for rollbacks. Either tool reads, continues after and rolls back what the other wrote.
- **Deployment sequence per destination:** lock; compare again under the lock and stop when the result differs from the reviewed plan (nothing written); manifests; removals deepest first into the backup; new directories; uploads to temporary files next to their targets (four at a time, new files 0664/0775 minus the server's umask, changed files keep their permissions); SHA-256 check of every upload; replacement (the old file goes to the backup first); `post_deploy` in the application directory through the login shell; a final check; `current.json` and history; pruning (the current deployment and the last five applied ones keep their backups, rollbacks their newest five); lock released. A failure after the first change writes a partial history entry (`current: false`) so it can be rolled back.
- **Dry run:** takes the lock, compares again under it and releases it, changing nothing.
- **Rollback:** WRM chooses the deployment to undo and what it restores from the history as the original tool does (applied deployments that changed files, rollbacks that completed, `previous` where recorded), restores files, symbolic links and directories with their modes from the backup, removes what the deployment added, and records a `ROLLBACK` entry. A dry rollback shows what would happen. The chosen deployment must still be the last one when the rollback starts.
- **Locks:** a deployment by someone else (WRM or the original tool) is reported with its owner and age. A lock older than the longest a deployment may take (`medium_command_timeout` and `medium_transfer_timeout`, at least 30 minutes) can be released by hand, only if its owner did not change meanwhile (`POST /api/git/medium/native/lock/release`, step-up, audited).
- **Per-project engine** (table `medium_project_engine`, `POST /api/git/medium/native/engine`): every project starts on the Docker runtime (the original tool deploys it); a user allowed by the new policy `medium_native` (default `admins`) switches it to the WRM native engine and back at any time, since the server state is the same.
- **Leave changes out:** in the plan, tick changes to leave out of this deployment and compare again; the plan keeps them as they are on each server and `current.json` records them in `excluded`.
- **WRM engine panel** (Medium): the engine switch per project, exclusions, the typed environment confirmation where `confirm` is set, *Dry run* and *Deploy*, a live log with the outcome per destination and *Cancel* (it stops before the next destination starts changing), and *History and rollback* with the current version, the lock with its owner and *Release lock*, the recent entries with their changes, and *Dry rollback* / *Roll back* grouped by deployment.
- **Jobs** (`GET /api/git/medium/native/jobs`, `/jobs/{id}?from=`, `POST /jobs/{id}/cancel`): one running deployment or rollback per user, kept for an hour, each with a row in the Medium activity log (`native_deploy`, `native_deploy_dry_run`, `native_rollback`, `native_rollback_dry_run`). Stopping a user or a lockdown cancels their jobs before the next destination.
- New settings `medium_command_timeout` (300 s) and `medium_transfer_timeout` (3600 s).
- Audit: `git.medium_engine_set`, `git.medium_native_deploy`, `git.medium_native_rollback`, `git.medium_native_<kind>_done`, `git.medium_native_lock_released`, `git.medium_native_cancelled`. Deploying, rolling back and releasing a lock need step-up (`medium.deploy`, `medium.rollback`, `medium.lock_release`).

### Changed
- A comparison's result carries a `revision` (over the commit, the exclusions and every server's plan) and `deployable`; a deployment names the revision it was reviewed at and is refused when the plan changed. A plan is deployed at most once.
- Projects with a build step are still deployed by the original tool; build locations (WRM host, a Linux build server over SSH, none) come in v12.7.3.
- A repository path that is absolute or has empty, `.` or `..` components stops the comparison.
- Symbolic links created over SFTP are checked and made with `ln -s` when the SFTP server changed their target.

## [12.6.26] - 2026-10-18

### Added
- **SIEM export** (`siem.go`, table `siem_destinations`): every audit entry goes to up to 20 destinations, in order and at least once. Kinds: *syslog* (RFC 5424 over TLS with RFC 5425 octet counting, structured data `wrm@32473`, facility `authpriv` by default, optional client certificate), *JSON lines* file on the WRM host (absolute path ending in `.jsonl`, `.json` or `.log`, no symbolic links, mode 0600, rotated at 100 MB keeping three files), *Splunk HEC*, *Elastic* (`_bulk` into `wrm-audit` or a chosen index, optional API key), *Microsoft Sentinel* (Logs ingestion API with an Entra application's client credentials, data collection rule and stream) and *generic HTTPS* (a JSON array, optional bearer token). Each event carries `@timestamp`, `event.action` / `category` / `outcome`, the user with role, e-mail and directory identity, `source.ip`, target, details, connection and session IDs, and the audit hash chain (`hash.prev`, `hash.this`). A destination keeps its own position in the audit log (`cursor`), so nothing is lost while it is unreachable; it is retried with growing pauses (5 s up to 5 min). A new destination starts with new events or with the whole kept audit log. An action filter (prefixes such as `auth.`, `security.`) limits what is sent. Secrets (HEC token, API key, client secret, private key) are encrypted at rest, never sent to the browser, and never sent to a changed address.
- **Admin panel → Security → SIEM export:** destinations with a status light (*Delivering*, *Behind*, *Failing*, *Off*), sent and waiting counts, the last delivery, the last error with its time, the next try, *Test* (sends a `siem.test` event) and an editor with the fields of each kind. Creating, changing and deleting a destination needs step-up and is audited (`siem.destination_created`, `siem.destination_updated`, `siem.destination_deleted`, `siem.tested`, `siem.test_failed`).
- **Security alerts** (`alerts.go`): rules on the audit log raise a `security.alert` entry (it reaches the SIEM like everything else), a Workboard inbox entry and the new `security.alert` notification for every active administrator. Rules and settings: repeated failed sign-ins from one address or for one name (`alert_failed_signins`, default 10, within `alert_failed_signins_minutes`, default 10; password, 2FA, step-up and AI token sign-ins), a break-glass sign-in (`alert_break_glass`, SIEM only, administrators are already told), a new administrator by any route (`alert_new_admin`), a revealed or exported secret (`alert_secret_reveal`), an AI command approved under full access that WRM otherwise refuses (`alert_ai_full_access`), and the audit log or a SIEM export turned off or deleted (`alert_audit_off`). *Admin panel → Security* lists the recent alerts; *Policies → Security alerts* holds the rules.
- **Stop user** (`POST /api/admin/users/{id}/stop`, user menu): one click disables the account and ends its sign-in sessions, terminals, collaboration rooms, tunnels, AI sessions and AI connections, then shows how many of each were ended (audited `admin.user_stopped`, step-up). Not for yourself or the last administrator.
- **Lockdown** (`lockdown.go`): in an incident only break-glass administrators can sign in or keep a session; everyone else is signed out at once (sessions, terminals, rooms, tunnels), AI and AI connections are switched off as with the AI kill switch, and shares are refused (`lockdown`). Turned on from *Admin panel → Security* with a reason everyone sees (fresh step-up, refused while there is no break-glass administrator), on the WRM host with `wrm -lockdown on -lockdown-reason "…"` / `off` / `status`, or forced with the `WRM_LOCKDOWN=1` environment variable. A lockdown set from the command line or by another instance on the same database applies within five seconds. Only a break-glass administrator ends it in the UI. The sign-in page shows it with the reason (`/api/auth/config` returns `lockdown`). Audited `security.lockdown_on`, `security.lockdown_off`, `security.lockdown_enforced`.

### Changed
- Security events (`security.*`: alerts, lockdown) are always recorded, like administrator actions, even with `audit_enabled` off.
- AI approvals record the policy rule that asked for the approval (`rule`, for example `full_access`).

## [12.6.25] - 2026-10-18

### Added
- **LDAP / Active Directory sign-in** (`ldap.go`, `ldap_proto.go`, tables `ldap_directories`, `ldap_identities`): people sign in on the normal sign-in page with their directory name (`name`, `DOMAIN\name` or `name@domain`) and password. WRM looks the person up with a service account, then checks the password by binding as that person; the password is never stored. The connection is always encrypted: `ldaps://` or `ldap://` with StartTLS (TLS 1.2 or newer, certificate checked against the system store or a CA certificate pasted per directory). An empty password is refused before it reaches the server, because servers treat it as an anonymous bind. The LDAP client is WRM's own (BER, simple bind, paged search, StartTLS, an RFC 4515 filter compiler that escapes every value).
- **Directory kinds:** *Active Directory* (sAMAccountName or userPrincipalName, `objectGUID`, nested groups through `LDAP_MATCHING_RULE_IN_CHAIN`) and *other LDAP* (OpenLDAP, 389 Directory Server, FreeIPA and similar: `uid` or `mail`, `entryUUID`, groups through `memberOf` or `member` / `uniqueMember` / `memberUid`, nested up to ten levels). The user filter, sign-in attribute, ID attribute and group base can be changed under *Advanced*.
- **Immutable identities:** a directory account is keyed by its `objectGUID` (`guid:<hex>`) or the chosen ID attribute, never by name, so a renamed or re-used name does not reach someone else's account.
- **Mapping rules** per directory (the same rules as directory sign-in): a group name or DN (nested groups included) or any user attribute gives a WRM role (the strongest wins) and teams. Accounts are created on the first sign-in only for people a rule matches; everyone else is refused with a message that says why. Disabled, locked and expired accounts are refused (`userAccountControl`, `msDS-User-Account-Control-Computed`, `accountExpires`, `nsAccountLock`, `loginDisabled`, `pwdAccountLockedTime`).
- **Directory sync** (`ldap_sync_minutes`, default 15): WRM checks every linked account with the service account. A deleted, disabled, locked or expired account, or one that left every mapped group, loses access at once (`ldap.access_ended`); role and team changes are applied (`team_members.source = 'ldap'`). *Check now* runs it on demand and shows how many accounts were checked and ended.
- **SCIM 2.0 provisioning** (`scim.go`, tables `scim_clients`, `scim_users`, `scim_groups`, `scim_group_members`; endpoint `/scim/v2`): Microsoft Entra ID, Okta and other identity providers create, change, disable and delete WRM accounts and groups at once. Each provisioning client has its own bearer token (`wrm_scim_…`, shown once, stored only as SHA-256, rotatable and revocable) and sees only the accounts and groups it created. Users, Groups, `ServiceProviderConfig`, `ResourceTypes` and `Schemas`; `filter=attr eq "value"`, paging, PATCH in the forms Entra and Okta send. `active=false` or DELETE disables the account and ends all its access; WRM keeps the account so its work can be handed over. Groups become WRM teams named `<group> (SCIM)`, a team made by hand is never taken over, and mapping rules on the client turn groups into roles. The last active administrator is never disabled or demoted (`scim.disable_refused`). 600 requests a minute per address, 1 MB per request.
- **SCIM and directory sign-in together:** when a SCIM account first signs in through OIDC, WRM links it if its `externalId` equals the token's `oid` (Entra) or `sub`, and only if the account has no directory link yet (`oidc.scim_account_linked`).
- **Admin panel → Directory sign-in:** an *LDAP / Active Directory* section (directories with kind presets, *Test connection* step by step: address, connection, TLS and certificate, service account, base DN, users, the test user and their groups, each with what to fix; *Test sign-in* that shows the account, groups, attributes and what WRM would do without creating anything; *Check now*; linked accounts with their last check and unlinking) and a *SCIM provisioning* section (the endpoint address to paste into the identity provider, clients with token rotation and revocation, provisioned accounts). Saving, deleting, unlinking and token changes need step-up.
- **Settings → Security → Organisation accounts:** link a directory account to an existing WRM account with the directory name and password (after a fresh confirmation, even with step-up off). The account then signs in with its directory password.
- **One path that ends access** (`endUserAccess`, `directory.go`): an administrator disabling an account, the directory refusing it (OIDC revalidation, LDAP sync) and SCIM deprovisioning all end the user's sign-in sessions, terminals, tunnels, collaboration rooms, AI sessions and AI connections (MCP tokens).

### Changed
- A stored secret is never sent to a changed server address: changing an LDAP directory's address asks for the service account password again, and changing an OIDC provider's issuer asks for the client secret again.
- Password sign-in limited to break-glass (`local_login = break_glass`) also applies while an LDAP directory is enabled; directory users sign in with their directory password on the same form.
- `/api/auth/config` returns `ldap` (the directories' names); `/api/auth/me` returns `directory_password` (the account confirms with its directory password). Accounts that sign in with a directory password cannot change it in WRM, and confirm step-up and 2FA changes with it.
- LDAP sign-in and sync errors are logged and audited by kind only (for example *connection refused*, *LDAP error: invalid credentials*), never with the server's message or the typed name.

### Fixed
- Automatic releases: the `Tag new version` job was always skipped on `main`, because the build jobs it waits for depend on the release job that only runs on tags. v12.6.24 was therefore not released on its own; this release includes it.

## [12.6.24] - 2026-10-18

### Added
- **Directory sign-in (OIDC)** (`oidc.go`, `oidc_jwt.go`, tables `oidc_providers`, `user_identities`): sign-in through Microsoft Entra ID, ADFS, Okta, Keycloak, Google Workspace or any OpenID Connect provider with the authorization code flow and PKCE (S256), `state` bound to the browser by a cookie and used once, and a `nonce`. ID tokens are verified with the standard library (RS256/384/512, PS256/384/512, ES256/384/512 from the provider's JWKS, keys refetched on rotation; `none` and HS* refused; issuer, audience, `azp`, expiry, `iat`/`nbf` with two minutes of clock skew). Provider addresses must use HTTPS (plain HTTP only on loopback).
- **Immutable identities:** a directory user is keyed by Entra's `tid` + `oid`, otherwise `iss` + `sub`, never by name or e-mail.
- **Mapping rules** per provider (`claim`, `value`, `role`, `teams`): app roles, group IDs or any claim give a WRM role (the strongest wins) and teams. Accounts are created on first sign-in only for matched users (`jit`), without a password (`users.sso_only`); unmatched users are refused with a message that says why (and a hint for Entra group overage). Every sign-in syncs the role and the SSO team memberships (`team_members.source = 'oidc'`); hand-added teams stay, the last active administrator is never demoted, break-glass accounts cannot be linked.
- **MFA proven by the token** (`require_mfa`, `mfa_values`): `amr`, or accepted `acr` / Entra `acrs` values requested through `claims` (Entra) or `acr_values`. A provider that proves MFA satisfies `require_2fa`; otherwise accounts with WRM's own 2FA enter their code after the directory sign-in (the signed MFA token carries the identity).
- **Revalidation** (`oidc_revalidate_minutes`, default 60; `oidc_unverified_hours`, default 12): WRM refreshes each signed-in directory identity with its refresh token (encrypted at rest). A refused refresh, a refreshed token no rule matches, or no successful check within `oidc_unverified_hours` ends the user's sessions, terminals, tunnels, rooms and AI sessions (`oidc.access_ended`).
- **`local_login`** (`all` / `break_glass`): with `break_glass`, password sign-in and self-registration are limited to break-glass administrators while a provider is enabled. The Enterprise security level requires it.
- **Admin panel → Directory sign-in:** providers with presets and setup hints, step-by-step *Test connection* (`POST /api/admin/oidc/check`), rule editor with a claims preview (`POST /api/admin/oidc/{id}/preview`), *Test sign-in* in a new window that shows the claims and what WRM would do without creating anything, the linked accounts with their last directory check, and unlinking. Saving, deleting and unlinking need step-up.
- **Sign-in page:** *Sign in with <provider>* buttons; with `local_login = break_glass` the password form is folded behind *Emergency sign-in with a local account*.
- **Step-up through the provider** (`prompt=login`, `max_age=0`, the same directory identity) for accounts without a password; 2FA changes of such accounts use that confirmation instead of a password.
- **Settings → Security → Organisation accounts:** link a directory account to an existing WRM account (the provider must confirm it, and WRM asks for a fresh confirmation first, even with step-up off; an existing link is never replaced silently) and unlink it.
- The project's release public key is built in (`builtinReleaseKeys`): self-update refuses a release whose `SHA256SUMS.txt.sig` is missing or does not verify, and the release workflow signs with the `RELEASE_SIGNING_KEY` secret. A test checks that every built-in key parses.
- **Automatic releases:** the `Tag new version` job in `build.yml` tags a push to `main` whose version is new (`APP_VERSION`, `AppVersion` and the top CHANGELOG section must agree) once every build passed, and starts the release on that tag.

### Changed
- A failed AI connection sign-in (`mcp.auth_failed`) records the first 12 hex characters of the presented token's SHA-256 instead of its last four characters.
- `/api/auth/config` returns `sso` (the sign-in buttons) and `local_login_limited`; `/api/auth/me` returns `sso_only` and `sso`; the admin user list shows which accounts are linked to a directory; a step-up answer carries `password` and `sso`.
- The sign-in page is shown in the chosen language (it stayed partly English before signing in).

## [12.6.23] - 2026-10-17

### Added
- **Roles** (`roles.go`): every account is an *Administrator*, *Security auditor*, *Operator* or *User* (`users.role`; administrators stay `is_admin=1`, so a previous binary sees the same administrators). Auditors may `GET` the audit log, terminal sessions and recordings, file transfers and the security posture (`requireAuditRead`), and are refused connections, the AI assistant and AI connections. Roles are set on create (`role`) and with `PUT /api/admin/users/{id}` (`role`); switching to auditor ends the user's terminals and AI sessions.
- **Teams** (`teams.go`, tables `teams`, `team_members`, `share_teams`): *Admin panel → Teams* with members and leads (`GET/POST /api/admin/teams`, `PUT/DELETE /api/admin/teams/{id}`, audited `admin.team_*`), `GET /api/teams` for the share dialog. Shares in *Members only* mode take teams with a role (`teams: [{team_id, role}]`); members get the best of their team and direct roles, and leaving a team revalidates open share connections.
- **Who-policies accept `operators` and `teams:<names>`** besides `off`, `admins` and `all` (`whoPolicies`, `policyAllows`): tunnels, remote forwarding, serial ports, network tools, proxies, the Git actions, Medium, Bitwarden, the AI assistant, personal AI keys, OpenCode, the OpenCode sandbox and AI connections. Team names are validated against existing teams; a team named in a policy cannot be deleted or renamed.
- **Step-up re-authentication** (`require_step_up`, `step_up_minutes`, `POST /api/auth/step-up`): changing policies or the security level, creating administrators or auditors, changing roles, disabling or deleting users, break-glass changes, password and 2FA resets, revealing a credential password, exporting a private key and exporting connections with secrets answer `403 {step_up: true}` until the session confirms with the password (and TOTP or a recovery code). Signing in counts as a confirmation. The UI asks and repeats the request by itself. Required by the Business and Enterprise security levels. Audited `auth.step_up`, `auth.step_up_failed`.
- **Break-glass administrator** (`users.break_glass`, `break_glass_ips`): must use 2FA, may only sign in from the allowed networks, and every sign-in is audited (`auth.break_glass_login`) and notified to the other administrators (event `security.break_glass_login`).
- **Handover on delete:** `GET /api/admin/users/{id}/handover` lists what a user owns and suggests their team lead; `DELETE /api/admin/users/{id}?transfer_to=<id>` moves connections, folders, credentials, SSH keys, shares and proxies to that account first (audited `admin.user_handover`). The delete dialog offers it.

### Changed
- `/api/auth/me` returns `role`, `is_auditor`, `break_glass`, `teams` and `step_up`; the admin user list returns `role`, `break_glass` and `teams`. Disabling a user also ends their AI sessions and AI connections.
- The share dialog shows a hint text when no members were added (the keys were missing).

### Fixed
- Release workflow: the check whether the build has a built-in release key always answered yes (with `pipefail`, the failing probe piped into `grep` failed the condition), so every release without `RELEASE_SIGNING_KEY` stopped at *Sign SHA256SUMS.txt* before the SBOM and provenance.

## [12.6.22] - 2026-10-17

### Added
- **Security levels** (`security_level.go`): the new setting `security_level` is *Home* (default, today's behaviour), *Business* or *Enterprise*. Each level sets minimums for the settings that matter (`levelRules`): HTTPS, two-factor authentication, password length, session lifetime and idle time, failed sign-ins, registration, host-key policy, server-side keys, secret export, guest links and their lifetime, AI full access, audit and its retention, session recording and its retention. A higher level raises weaker settings; stronger settings stay as they are.
- **Choosing the level:** on the first-run screen (the first administrator picks it; over plain HTTP the HTTPS requirement is recorded as a deviation to fix later), with `wrm -security-level home|business|enterprise` (also kept by `-install-service`), with `WRM_INITIAL_SECURITY_LEVEL` (applied once, while no level was chosen) or `WRM_SECURITY_LEVEL` (forced and locked), and later in **Admin → Security**.
- **Change preview:** `POST /api/admin/security/level` with `preview` returns what changes, what an environment variable keeps, what blocks the change (for example HTTPS while this browser uses HTTP) and whom it affects (users who must set up 2FA, sessions that end, guest links that become too long or are blocked, passwords checked on the next change). Applying can keep a setting as a **deviation** with a written reason, and can sign out all other sessions at once.
- **Deviations:** a policy weaker than the level asks for a reason (`_deviation_notes` in `PUT /api/admin/settings`); without one the API answers 400 with the required value. Deviations are listed with who recorded them and when, audited (`security.deviation`, `security.deviation_removed`) and removed when the setting meets the level again.
- **Security posture** (`security_posture.go`, `GET /api/admin/security`): Admin → Security grades the installation against the level: transport, every level rule, administrators and users without 2FA, where the encryption key lives, `WRM_ALLOW_ANY_ORIGIN`, guest links without expiry, signed updates, the current version and the audit hash chain. Each item shows the value, the requirement, the explanation and the fix. The report exports as JSON or prints to PDF for auditors.
- New settings `require_https` (sign-in, registration and 2FA only over HTTPS or from localhost) and `link_share_max_days` (longest lifetime of a guest link; 0 means no limit).
- Audit events `security.level_changed`, `security.level_enforced`.

### Changed
- `PUT /api/admin/settings` validates every value before it saves any, and `GET` returns the level's requirement and any deviation per setting; Policies show both.
- `GET /api/auth/config` returns `security_level` on first run and `https_required` when sign-in needs HTTPS; the admin status includes `security_level`.

## [12.6.21] - 2026-10-17

### Added
- **Signed releases** (`releasesign.go`): the release workflow signs `SHA256SUMS.txt` with ed25519 (`SHA256SUMS.txt.sig`; repository secret `RELEASE_SIGNING_KEY`). The signed message is the fixed context `WRM release signature v1`, the file name and the file's bytes. Public keys look like `wrm-ed25519:<base64>`; built-in keys live in `builtinReleaseKeys` (empty in this version), extra keys in the new setting `update_signing_keys` (validated and normalized).
- **Self-update checks the signature:** with a known release key a missing or invalid `SHA256SUMS.txt.sig` refuses the update (`system.update_failed`, step `signature`); `system.update_verified` records the signing key. Without a key the update verifies the SHA-256 only. `GET /api/update` returns `signature_keys` for administrators, and the update dialog shows *Signature: required* or *not checked*.
- **Command line:** `-release-keygen FILE` (new key pair; private key 0600, never overwritten; public key printed), `-release-sign FILE` (key from `WRM_RELEASE_SIGNING_KEY` or `-release-key-file`), `-release-verify FILE` (signature plus the SHA-256 of the listed files next to it; `-release-public-key` adds a key).
- **SBOM and build provenance** in the release workflow: a CycloneDX SBOM (`sbom-vX.Y.Z.cdx.json`, cyclonedx-gomod v1.12.0) and `actions/attest-build-provenance` for the binaries, `SHA256SUMS.txt` and the SBOM (`id-token: write`, `attestations: write` for that job only). With a built-in key and no `RELEASE_SIGNING_KEY` the release fails instead of publishing an unsigned release.
- **Nightly security tests** `.github/workflows/nightly.yml` (daily, on demand, and briefly on pull requests that change them): Go fuzzing of seven parsers (`fuzz_test.go`: mRemoteNG XML, SSH config, CSV/XLSX, PuTTY `.reg`, WinSCP bookmarks, Git configuration files, deploy-config YAML; a crashing input is kept as an artifact) and an OWASP ZAP baseline scan of a running WRM with HTTPS, signed out and with an administrator's session (reports as an artifact).

### Fixed
- PuTTY import: a `.reg` key with invalid UTF-8 before the `Sessions` path made the parser panic (found by the fuzz test; the input is kept in `testdata/fuzz`). The same byte-offset mistake is fixed in the Git web link of a source URL.

## [12.6.20] - 2026-10-17

### Added
- **Security workflow** `.github/workflows/security.yml` (every push and pull request to `main`, weekly on Monday, manual): **govulncheck** v1.9.0 (fails on a reachable vulnerability), **staticcheck** v0.8.2 (`remote-manager/staticcheck.conf`: default checks without ST1005, ST1013 and ST1018), **gosec** v2.29.0 without G104, compared with the reviewed baseline `.github/security/gosec-baseline.json` by `tools/gosec-baseline.js` (fingerprint: rule, file and the flagged line's text, so moved code is not new; fails on new findings and when gosec reports load errors; runs with Go 1.26.9 because gosec v2.29 cannot read Go 1.27 export data; the baseline is the union of about 20 runs, because the taint rules are not deterministic), **gitleaks** v8.30.1 (the commits of the push or pull request, the whole history on the weekly run; `.gitleaks.toml`: default rules, vendor files and Go test files allowed), **actionlint** v1.7.12 and **zizmor** 1.31.1 over the workflows, and **dependency review** on pull requests (fails from moderate).
- **CodeQL** `.github/workflows/codeql.yml`: Go (manual build) and JavaScript, `security-extended` queries, vendor files ignored; push, pull request, weekly.
- **OpenSSF Scorecard** `.github/workflows/scorecard.yml`: push to `main` and weekly, results published and uploaded to code scanning.
- **Claude security review** `.github/workflows/claude-security-review.yml` (`anthropics/claude-code-security-review`): comments security findings on pull requests from branches of this repository (never forks), with WRM's checklist `.github/security/claude-review-instructions.txt` and exclusions `.github/security/claude-review-false-positives.txt`; skipped with a notice while the `ANTHROPIC_API_KEY` secret is not set.
- **Trivy** image scan in the Docker job of `build.yml`: HIGH and CRITICAL shown, fails on a fixable CRITICAL vulnerability.
- **Dependabot** `.github/dependabot.yml`: Go modules (`/remote-manager`), GitHub Actions and Docker, weekly, minor and patch grouped.
- Repository skill `.claude/skills/wrm-security-review/` and a *Security review* step in `CLAUDE.md` → *Before every push*.
- ROADMAP: the accepted security and enterprise identity plan (v12.6.21 signed releases, v12.6.22 security levels Home / Business / Enterprise and the security posture page, v12.6.23 roles and teams, v12.6.24 OIDC, v12.6.25 LDAP / AD and SCIM, v12.6.26 SIEM export and containment).

### Changed
- **Go 1.27.2:** `go.mod` declares `go 1.26.0` and `toolchain go1.27.2` (was `go 1.23.0`, a release without security fixes, which CI used for every binary); CI checks that the toolchain in use matches `go.mod`. Docker build stage `golang:1.27-alpine`.
- **Modules updated:** `golang.org/x/crypto` v0.58.0, `golang.org/x/sys` v0.49.0, `modernc.org/sqlite` v1.60.1, `github.com/pkg/sftp` v1.13.11, `github.com/jlaffaye/ftp` v0.2.4 and their dependencies; `gopkg.in/yaml.v3` is a direct dependency.
- **Workflows:** `permissions: contents: read` by default, `contents: write` only for the jobs that upload release assets; every action pinned to a full commit SHA; `actions/checkout` with `persist-credentials: false`.
- **Medium proxy** (`git_medium.go`): `httputil.ReverseProxy` with `Rewrite` instead of the deprecated `Director`; headers set by WRM (`X-WRM-Medium-Key`, `Origin`, `Sec-Fetch-Site`) and removed (`Cookie`, `Authorization`) can no longer be undone by a client's `Connection` header. `X-Forwarded-*` headers are not added.
- Bundle import accepts regular tar entries without the deprecated `tar.TypeRegA` constant (same behaviour).
- **Docker image:** npm, corepack and yarn are removed after the Bitwarden CLI is installed; only Node stays to run `bw` (npm's bundled `tar` had a fixable critical vulnerability, CVE-2026-59873).

### Removed
- Unused code found by staticcheck (`mediumStart`, `mediumDockerUser`, `aiDelegateModel.mayTrain`, two unused struct fields, an unused test type).

### Fixed
- Git checks: a finished check job frees the user's check slot before it reads as ended, so a check started right after the previous one ended no longer gets *A check is already running* (409).

## [12.6.19] - 2026-10-17

### Added
- **OpenCode's own tools in a Docker sandbox** (`opencode_sandbox.go`): an option next to the contained OpenCode agent. With the policy `ai_opencode_sandbox` (`off` by default, `admins`, `all`) the assistant setup shows **🐳 OpenCode's own tools, in a Docker sandbox**. The agent then runs `opencode serve` in a container on the WRM host and may use its own shell, file and web tools there; the servers are still reached only through WRM's tools.
- **Every sandbox use is approved in WRM:** OpenCode's `bash`, file changes (`edit`, `write`, `patch`) and `webfetch` are set to *ask*. Each request becomes a normal WRM approval card showing the exact command, the diff (secrets redacted) or the URL. It **cannot be edited**, only approved once or refused (with an optional note to the agent). It is never approved automatically, also not with automatic mode or full access. Any other OpenCode permission is refused (`ai.opencode_refused`). Reading files inside the sandbox folder needs no approval.
- **Locked-down container:** image `ai_opencode_sandbox_image` (default `debian:stable-slim`, any image with a shell), run as WRM's own user ID with `--cap-drop ALL`, `no-new-privileges`, a read-only root file system, `/tmp` as tmpfs, 2 GB memory, 2 CPUs and 512 processes. The only mount is the session's own folder (`/work`) plus the OpenCode binary read-only; the API port is published on `127.0.0.1` only; keys and tokens reach the container through the environment, never the command line. Containers carry a label per WRM installation and are removed when the session ends, when WRM stops and on the next start after a crash.
- **Installer:** with the sandbox allowed, *Download and install* also fetches the Linux build of OpenCode for the Docker server's architecture (sha512-checked like the host build) when the host's own build cannot run in the container, pulls the image and runs `opencode --version` inside it. The admin page shows the sandbox state (Docker, image, ready or what is missing). Docker Desktop's Linux containers work too; WRM running inside a container cannot use the sandbox.
- **Reaching WRM and local providers from the container:** on Linux WRM's MCP listener for the sandbox binds to the Docker bridge gateway (token-protected as before); an AI provider on the WRM host's loopback address (for example Ollama) is forwarded to that container only.

### Changed
- An OpenCode agent's step cards in the sandbox say *· sandbox* and that they run on the WRM host, not on the server; `ai.opencode_started` records `sandbox`, `container` and `image`.

## [12.6.11] - 2026-10-17

### Added
- **OpenCode Zen provider** (kind `opencode`, `ai_opencode.go`): OpenCode's model gateway at `https://opencode.ai/zen/v1`. Without an API key only the **free models** are offered and used (WRM sends the public key OpenCode's own client uses); with a Zen API key (an OpenCode account, *opencode.ai/auth*) every model of the account. The model list comes from the public catalog `models.dev/api.json` (cached 6 h, a failure retried after 5 min), with names, prices, context size and the API family of each model: Anthropic Messages, or chat completions. Models only reachable over OpenAI's Responses API or Google's API are refused with a clear message. Prices come from the catalog. The provider wizard has an **OpenCode Zen** preset (no key needed) and marks free models.
- **Data-use labels** for helper models: *zero retention* (🛡), *may use prompts for training* (⚠), *unknown terms* (❔), *paid* (💳) and *your own provider* (🔑). Free Zen models that OpenCode documents as possibly training on prompts (Big Pickle, Exo, MiMo, Ling, Muse Spark, Nemotron) and free models with no published terms are treated as **may train**.
- **Delegation to helper models** (`ai_delegate.go`, tool `delegate_task`, assistant panel only): the assistant can hand a self-contained text subtask (`summarize`, `classify`, `explain`, `draft`, `code`, `other`) to a cheaper or free model. WRM picks the model **automatically by the kind of task** (free models first; then coding and reasoning models for code and drafts, reasoning models for explanations, large-context and fast models for summaries and classification) and falls back to the next one on an error (at most three). The helper gets only the text the assistant passes, with secrets redacted, limited to `ai_delegate_max_kb` (64 KiB); it has no tools. Every delegation is a card in the chat (model, data-use label, size, tokens, cost), part of the transcript and audited (`ai.delegated`, `ai.delegate_result`, `ai.delegate_denied`). Settings: `ai_delegate` (off), `ai_delegate_provider`, `ai_delegate_models` (empty = automatic from the whole catalog). **Training models are off by default:** `ai_delegate_training` = `user` lets each user switch them on for themselves in the assistant (*Helper models* → *Also use free models that may use my prompts for training*), `all` for everyone, `off` never; endpoint `GET/PUT /api/ai/delegate`, audit `ai.delegate_training`; column `users.ai_delegate_training`.
- **OpenCode agents in the assistant** (`opencode_agent.go`, `opencode_install.go`): the setup has an **Engine** choice, *WRM assistant* or *OpenCode agent*, with OpenCode's agents **build** and **plan**. WRM runs `opencode serve` on `127.0.0.1` (a free port, one process per session) in its own folder, with a configuration WRM writes: one provider (OpenCode Zen, Anthropic, OpenAI or an OpenAI-compatible provider of WRM, key passed in the environment), **all of OpenCode's own tools off** (shell, files, web, LSP, questions) and **WRM as its only MCP server** over a loopback-only listener. The agent works through a WRM server session opened for it, so every command and file edit goes through WRM's permission engine and appears in the chat with the same approval cards; nothing runs without approval unless full access is on. Text, OpenCode's own tool steps, tokens and costs stream into the chat; OpenCode's permission and question requests are refused and audited (`ai.opencode_refused`). The session's AI connection (kind `opencode`, valid only from `127.0.0.1` and only while the agent runs) is revoked when the session ends; the folder is removed. Audit `ai.opencode_started`, `ai.request`.
- **OpenCode installed by WRM:** *Admin panel → AI assistant → OpenCode agents* shows the state and a **Download and install** button. After the administrator confirms, WRM downloads the official platform package (`opencode-<os>-<arch>[-baseline][-musl]`) from the npm registry, **checks its sha512 against the registry**, unpacks only the binary into `<DB>.opencode/bin/<version>/`, runs `--version` and records who installed it (`installed.json`, audit `opencode.install_started`, `opencode.installed`); the log is shown live. Settings: `ai_opencode` (`off` / `admins` / `all`, default `all`), `ai_opencode_version` (1.19.3), `ai_opencode_registry` (an HTTPS mirror), `ai_opencode_path` (your own binary instead), `ai_opencode_max_sessions` (4). Endpoints `GET /api/admin/opencode`, `POST /api/admin/opencode/install {confirm}`. `POST /api/ai/sessions` takes `engine: "opencode"` and `agent`.
- **OpenCode in the MCP wizard:** OpenCode (the CLI on your computer) as an AI app, with an `opencode.json` snippet (bearer token from `WRM_MCP_TOKEN`) or the OAuth variant (`opencode mcp auth wrm`), and an `AGENTS.md` instruction file.

### Changed
- `ai_provider_kinds` includes `opencode`.
- An approval card of an OpenCode agent is answered in the chat as usual; WRM routes it to the agent's server session.

### Fixed
- WRM's shutdown waits until every OpenCode agent has stopped (the process group is killed); a start after a crash stops what a previous run left behind (Linux) and removes its folders.

## [12.6.10] - 2026-10-16

### Added
- **One canvas for everything:** the window area is a shared canvas. Workboard addons are **windows on it** next to terminals, file managers and desktops (`mode: 'addon'`, created through `addWindow({mode: 'addon'})`): they move by the title bar, resize from every edge, snap to halves and quarters, minimize, maximize, appear as tabs, stack in the window z-order and can be docked as a panel (⇥ in the title bar or the title bar menu: right, left or bottom). Hiding that panel (⧉ in its bar, or ⋯ → *Back onto the canvas as a window*) brings the window back where it was. ✕ removes an addon (it asks first when the addon has settings or a note that would be lost). An addon's place is kept as fractions of the canvas (or its snap), minimized, pinned and on-top state, per user on the server. Addons of v12.6.9 are placed beside the terminals the first time.
- **Panels anywhere on the canvas:** a floating panel (*On the canvas (anywhere)*, or dropped anywhere on the canvas while dragging its tab) is part of the canvas: it lives in `#win-container`, shares the window z-order, stays inside the canvas when the window or the side panels change size, follows the grid, and comes to the front when chosen in *Panels*.
- **▤ Workboard menu** (the canvas tools): *Add addon…*; *Snap to the grid* with grid size 10 / 20 / 40 px and canvas background (only with the grid, dots, lines, plain); *Tile the windows*, *Cascade the windows*, *Minimize all windows*, *Show all minimized windows*, *Minimize / Show the addons*; *Lock the layout*; **saved layouts** (name, addons, panel layout, canvas settings and, when ticked, the open terminal, file and desktop windows; up to 10; apply from the menu, manage in *Manage saved layouts…*); *Export the layout (JSON)* and *Import a layout…*; *Panels…*.
- **Window menu** (right-click a title bar or a tab): *Pin in place* (📌 in the title bar; a pinned window does not move or resize) and *Always on top*, for every window; for addons also *Settings*, *Refresh now* and *Dock on the right / left / at the bottom*.
- **Grid:** with *Snap to the grid* windows and panels land on grid lines when moved, and the moved edges when resized.
- **New addons:** *Links* (up to 30 `Name | https://…` bookmarks to web pages), *Saved sessions* (open a saved session with one click) and *Timer* (countdown with progress bar and a notification when time is up, or stopwatch; keeps running across reloads).
- **Addon settings** gain *Colour* (a coloured title bar edge) and *Text size* (small, normal, large, extra large), and a *Remove* button.
- The empty canvas offers **▤ Add an addon** next to the connection hint.
- **Reconnect banner** of a closed or failed terminal (and desktop) has a red **✕ Close window** button next to **↻ Reconnect**; the small – button hides the banner and stops the automatic reconnect (#70).

### Changed
- **Top bar:** *Broadcast* moved into a **🧰 Tools** menu with the network tools (the Tools button turns orange with 📣 while a broadcast is on, and the menu can stop it); *Shares* shows only its icon (name as tooltip); **⚙ Settings, ▦ Panels and ▤ Workboard** are one joined group right of *Keys*. Tools is hidden only when both network tools and broadcast are off for the user.
- Locking the layout also locks windows on the canvas (moving and resizing; the snap and maximize buttons still work). Trying to drag explains how to unlock.
- *Back to the Workboard* is now *Back onto the canvas as a window*; *Floating window* is *On the canvas (anywhere)*.
- Opening a saved session never closes addon windows; `restoreWindowLayout` is shared by sessions and saved canvas layouts.
- `/api/me/ui/{key}` values may be up to **256 KiB** (was 64 KiB) for saved layouts.
- Addon windows are minimum 180 × 110 px; terminals stay at 280 × 180.

### Fixed
- Windows on the canvas no longer share a stacking level with page menus and dialogs (`#win-container` is isolated), so a window raised many times can never cover a menu.

## [12.6.9] - 2026-10-16

### Added
- **Workboard** (`static/workboard.js`, **▤ Workboard** in the top bar): a page of tiles over the window area. It starts empty; tiles are added from the **addon catalog** (*＋ Add addon*), at most 24. Every tile has: drag its title bar to reorder, **⇥ / ⇤** wide or narrow, **⤢** pull out into a panel, **⚙** settings (own title, width and the addon's options), **✕** remove. The tiles are stored per user (`PUT /api/me/ui/workboard`, copy in `localStorage` `wrm_workboard_<user id>`; the newer wins), so they follow the user to every browser. Tiles load and refresh only while they are visible.
- **Addons:**
  - *Server status*: up, down, slow and unknown connections from the live status with latency and since when, problems first; all connections with a status or a chosen list; option *only problems*; a click opens the connection.
  - *Server load*: CPU, RAM (with total), load per CPU, uptime and disk usage (fullest first; 3 disks narrow, 6 wide, the rest in a tooltip) of up to 8 chosen SSH/SFTP servers, bars yellow from 75 % and red from 90 %, with the source (*Monitoring (Zabbix agent)* or *read over SSH*) and age; refreshed every minute and with ↻.
  - *Notifications*: the user's WRM events (newest 50) with unread marked; *Mark all read*, *Clear*; a click marks one read. The ▤ button shows the unread count while the tile exists.
  - *Clock*: local time and date (seconds optional) and up to 8 IANA time zones (checked when saved).
  - *Recent commits*: the last 5, 10 or 20 commits and pushes of a service of the Git catalog (optionally one branch) from `/api/git/activity`, with author, branch, short SHA, age and a link to the commit; refreshed every 5 minutes and with ↻ (fresh from the Git server).
  - *Running tunnels*: running tunnels with their local address, and *Tunnels…*.
  - *Quick connect*: buttons with a status light for up to 12 chosen connections.
  - *Notes*: a note of up to 2000 characters, saved with the tiles.
- **Pull a tile out into a panel:** a pulled-out tile becomes a panel of the panel layout (id `wb:<tile id>`): it floats first and can be docked, stacked, split or floated like *Sessions* or *Snippets*, keeps its ↻ and ⚙, and stays where it is after a reload. *Panels* lists it under *Pulled out of the Workboard*; hiding it (⋯ → *Back to the Workboard*, or *Bring it back* on its Workboard placeholder) puts it back on the Workboard. With the layout locked, tiles cannot be pulled out, reordered or resized. Phones show every tile on the Workboard.
- **In-app notifications:** table `user_events` (newest 200 per user, removed with the user). Every notification WRM sends a user (`notifyUser`: status changes, monitoring problems, expiring keys and credentials, new versions, Git jobs …) is also kept there, whatever the user's channels, subscriptions and `notifications_enabled`; repeated reminders (`credential.*`, `git.new_version`, `git.job_upcoming`) at most once a day. The page gets `events_changed`. API: `GET /api/me/events?limit=` → `{events, unread}`, `POST /api/me/events/read` `{ids}` or `{all: true}`, `DELETE /api/me/events`.
- **Server metrics endpoint** `GET /api/workboard/metrics?id=` (own SSH/SFTP connections only): a Monitoring (Zabbix) sample younger than 5 minutes when the server has Monitoring on; otherwise one read-only SSH command (`uname -s`, `/proc/loadavg`, `/proc/stat` twice a second apart, `MemTotal`/`MemAvailable` of `/proc/meminfo`, `df -P -k` without tmpfs/devtmpfs/squashfs/overlay, `/proc/uptime`, `nproc`; Linux only), one collection per server at a time, cached 25 s (`refresh=1` reads again), 25 s timeout; errors are returned in the result.
- Policy **`workboard_ssh_metrics`** (on; *Admin panel → Policies → Live status*): allow reading server load over SSH. Off: only servers with Monitoring show values (403 with a hint otherwise).

### Changed
- `static/layout.js` supports dynamic panels (`wrmLayout.register`, `remove`, `placed`); a stored layout keeps their place until the Workboard registers them. The active tab is scrolled into view when a tab bar is too narrow for all tabs.
- The top bar has the **▤ Workboard** button (into the ⋯ menu when the bar is narrow).

## [12.6.8] - 2026-10-16

### Added
- **Panel layout** (`static/layout.js`): *Connections*, *Sessions*, *Snippets*, *Clipboard* and the AI live view are tabs in groups that sit in a dock zone (left, right, or at the bottom under the windows) or in a floating window. Drag a tab:
  - onto another tab bar to stack it there (dropped between tabs, it reorders them);
  - onto the top or bottom 30 % of a panel to split that column (left or right part in the bottom zone);
  - onto the *Left*, *Right* or *Bottom* strip that appears at the edges of the workspace while dragging, to dock it there;
  - anywhere else to let it float.
  Splitters between groups and the zone edges resize; a floating window moves by the empty part of its tab bar and resizes by its corner. Each group has a **⋯** menu: dock left, right or at the bottom, floating window, hide the panel, lock the layout, *Panels…* and reset.
- **Panels** (▦ in the top bar, 🔒 while locked; in the ⋯ overflow menu when the bar is narrow): shows every panel with where it is, shows or hides it, locks or unlocks the layout and resets it.
- **Lock the layout:** panels can no longer be dragged, split, resized or moved; switching tabs, collapsing the side panels, showing and hiding still work. A drag attempt says how to unlock.
- **Layout per user on the server:** `GET` / `PUT` / `DELETE /api/me/ui/{key}` (keys `layout` and `workboard`, a JSON object of at most 64 KiB), table `user_ui` (removed with the user). The browser keeps a copy (`localStorage` `wrm_layout_<user id>`) for an instant first paint; the newer of the two wins, so the layout follows the user to every browser.

### Changed
- The AI live view is a panel of the layout: its title bar buttons and the 🤖 menu dock it right or at the bottom, let it float or hide it, and its tab can be dragged like any other. The v12.6.7 settings (`wrm_ai_dock_<user id>`, `wrm_right_tab`, `wrm_rp_widths`) become the first layout. The title bar drag zones and `#ai-dock-bottom` are replaced by the panel drag and the bottom zone `#dz-bottom`.
- The side zones remember their width per user; while the AI live view is shown in a zone it has its own width (default 400 px, up to half the window). A zone without panels disappears.
- Phones (below 760 px) keep the fixed layout with the two drawers; the AI live view stays a sheet at the bottom.

## [12.6.7] - 2026-10-16

### Added
- **Dockable AI live view** (`static/mcp.js`): the live view of MCP sessions is a **🤖 AI** tab in the right panel next to Sessions and Snippets (default), a dock under the windows (`#ai-dock-bottom`, resizable by its top edge, sessions side by side), a floating window (moved by its title bar, resized by its corner) or hidden behind a chip that pulses while an approval waits. The layout is chosen with the title bar buttons, in the 🤖 menu (*Layout*) or by dragging the title bar onto the right or bottom drop zone, and is remembered per user in this browser (`localStorage` `wrm_ai_dock_<user id>`: mode, hidden, floating position and size, dock height). The AI tab counts the open sessions and turns yellow while one waits for approval. On phones the live view is a sheet at the bottom. Approval cards still always pop up.
- **⋯ menu in the top bar** for buttons that do not fit, with their badges.
- **Medium's Docker runtime trusts the WRM host's certificates** (`git_medium_ca.go`): the host's trusted roots (Windows certificate stores of the user, the machine, group policy and the enterprise; macOS keychains; the Linux/BSD CA bundle) and an optional PEM file go to `<DB>.medium/host-ca.pem`, mounted read-only into every Medium container and added to the image's own roots at start; `PIP_CERT`, `SSL_CERT_FILE`, `REQUESTS_CA_BUNDLE`, `GIT_SSL_CAINFO` and `CURL_CA_BUNDLE` point at the combined bundle. Behind a proxy or antivirus that inspects HTTPS, pip failed with *self-signed certificate in certificate chain*. New policy `medium_host_ca` (default on) and setting `medium_ca_file`.

### Changed
- The top bar measures itself (`ResizeObserver`) and steps through compact levels (labels hidden, smaller gaps) before moving the less used buttons into the ⋯ menu, so buttons no longer overlap at 1100–1920 px or at browser zoom.
- The right panel remembers its width (`wrm_rp_widths`), separately for the AI tab (default 400 px, up to half the window).
- CI and the documented test command allow the full race test suite 45 minutes (it now takes about 20).

### Fixed
- Text on the page could not be selected or copied (the page set `user-select: none` everywhere); now every text can, and only buttons, tabs, title bars, tree rows and resize handles stay unselectable.
- The Snippets tab of the right panel looked selected (styled as a primary button) while Sessions was open.
- A pip failure caused by an untrusted certificate now says so and what to do, instead of the generic "check access to the package registry".

## [12.6.6] - 2026-10-16

### Added
- **Docker for Medium, installed by WRM** on Linux, macOS and Windows. When Docker is missing, Medium step 2 says which Docker WRM installs and how; an administrator presses **Install Docker** once (`POST /api/git/medium/docker`), accepting Docker Desktop's licence on Windows and macOS. The consent is stored and audited (`git.medium_docker_consent`); afterwards a tool ZIP import or *Prepare runtime* installs, starts and prepares everything by itself.
  - Linux: Docker Engine from the distribution's packages (apt `docker.io`, Fedora `moby-engine`, Docker's `docker-ce` repository on RHEL-like systems, zypper/pacman/apk `docker`) and its service, as root, through `systemd-run` from WRM's sandboxed service, or with passwordless `sudo` (then WRM's account joins the `docker` group).
  - macOS: `Docker.dmg` from docker.com, Docker Inc.'s code signature checked, installed with the accepted licence for the signed-in user; without administrator rights copied to `~/Applications` and started.
  - Windows: the Docker Desktop installer from docker.com, its Authenticode signature checked, installed quietly with the accepted licence (`install --user --quiet --accept-license --backend=wsl-2`).
- New steps *Installing Docker*, *Downloading Docker Desktop*, *Checking the installer's signature*, *Starting Docker* and *Waiting for the Docker engine*, each with output and what to do when it fails.
- **`wrm -setup-docker [-service-user ACCOUNT]`** (Linux, as root): installs and starts Docker Engine, adds the WRM account to the `docker` group and restarts the WRM service. Medium shows this command when WRM has no administrator rights or Docker refuses WRM's account (*permission denied*).
- Policy **`medium_docker_install`** (default on) and `medium_log_output` in *Administration → Policies → Git*.

### Changed
- Medium uses the managed Docker runtime by default on Linux and macOS too (`WRM_MEDIUM_RUNTIME=auto`); a host runtime prepared earlier stays until the Docker runtime is prepared (`docker` moves it, `native` keeps it), and systems without Docker (FreeBSD, OpenBSD) use the host runtime.
- Medium preparation and tool import may run for 60 minutes (was 10), the combined setup too (was 30); a Docker installation has its own 45-minute budget.
- The Docker CLI is also found at Docker Desktop's standard macOS locations, and Docker commands get its directory on `PATH` (Docker Desktop's credential helper).
- Clearer Docker errors: what failed, why (the output) and what to run, for each operating system.

## [12.6.5] - 2026-10-16

### Added
- **Medium step-by-step guide** for the original deploy tool (tool ZIP, runtime preparation, deploy-config, SSH profile, start/stop) with a state, a reason when a step cannot run yet (also as the disabled button's tooltip) and what to do when it fails. The original tool and the read-only WRM preview are separate, labelled panels, each with a status light.
- **Running operation and steps:** `GET /api/git/medium` names the running operation, its user and start time, and lists the caller's steps with start time, duration and error. A busy Medium answers `409` naming them instead of a bare "busy".
- **Medium activity log** (`medium_activity`, `GET /api/git/medium/activity`): imports, preparation, starts, stops, unexpected exits, settings, WRM preview runs and requests to the original tool with time, user, result, duration, steps and output. Users see their own and the shared runtime's rows, administrators all.
- **Command output** of Docker, pip, the config check and the original tool's process (`GET /api/git/medium/log` live, kept per operation, at most 200 lines), redacted and stored encrypted. New setting `medium_log_output` (`all` default, `admins`, `none`).
- WRM's console logs each Medium operation and step (`Medium (user): …`).

### Changed
- A deploy-config ZIP is checked by WRM's own reader at once (`400` with file and key). Uploaded while the runtime is being prepared, before it exists or while another operation runs, a deploy-config or SSH ZIP is kept (`202`, `pending`) and checked by the original tool and applied at the next start instead of being refused.
- `POST /api/git/medium/start` and the tool import run in the background (`202`); the UI follows them every 2 seconds and shows the tool as running only when it answers (`ready`). An error stays shown until the next operation, with the failed step.
- A deploy-config the original tool rejects is discarded (the previous one stays in use); a check that could not run (Docker not running, timeout) keeps the ZIP and says so. The WRM preview uses a kept deploy-config. Actions in the original tool are logged with its answer.

### Fixed
- **AI connections:** a request kept to approve later could not be approved once the AI app had closed its session (404 "AI session not found or ended"). Such requests now stay listed and approvable for their hour, and the approval covers the same call once in the user's next session on that connection.
- **AI read checks:** a `grep` pattern (also `-e` values), a `sed`/`awk` script and `find -name`/`-path` patterns were checked as if they were files, so a regular expression such as `'^[[:space:]]*command=.*'` was reported as a PuTTY private key and asked for approval. Only file operands are checked now.
- An administrator's runtime preparation blocked every other Medium action for several minutes with "Medium is busy" and no way to see what ran or how far it was.

## [12.6.4] - 2026-10-16

### Added
- **`ai_full_access_blocked`** (`ask` default, `deny`): with `deny`, commands matching the administrator's `ai_blocked_commands` (rule `admin_pattern`) stay refused under full access, also after the user edits a command in the approval. The refusal tells the AI that an approval cannot help and that the administrator can change the list or the setting. The built-in destructive list, deny lists, power commands and secret files still become approvals under full access.

## [12.6.3] - 2026-10-15

### Added
- **Full access modes** (`ai_full_access_mode`, default `all`): the administrator decides how `ai_full_access` applies. `all` gives every AI session (the WRM AI panel and every AI connection) full access with the switch alone; `connection` keeps the v12.6.2 behaviour (only AI connections with the `full_access` scope, which is offered only in this mode); `user` lets each user turn it on for their own AI sessions in *Settings → AI connections* (`POST /api/mcp/full-access`, column `users.ai_full_access`, audited as `mcp.full_access`).
- *Settings → AI connections* shows whether full access is on and how it applies.

### Changed
- `GET /api/mcp/config` returns `full_access` (`on`, `mode`, `mine`). The refusal hint for blocked commands names where the administrator turns on full access.
- An installation that had `ai_full_access` on now applies it to every AI session; set `ai_full_access_mode` = `connection` for the previous behaviour.

## [12.6.2] - 2026-10-15

### Added
- **Full access with approval** for AI connections: the new scope `full_access` (offered only while the administrator turns on `ai_full_access`, default off) means nothing is refused outright any more. Commands on the destructive list or `ai_blocked_commands`, the connection's deny lists, power commands, protected file paths and secret files (also with `ai_sensitive_reads` = deny) ask the user instead, every time and never automatically, even with "Allow everything". The approval is marked *FULL ACCESS* and names the rule WRM would have applied. A read-only connection stays read-only, other scopes still apply, and the decision is re-checked at every call, so turning the policy off restores the refusals at once.

### Changed
- A refusal of a blocked command tells the AI that full access exists and who can turn it on.

## [12.6.1] - 2026-10-15

### Added
- **Approve later:** over MCP, an approval nobody answered in time, that the AI app declined or stopped waiting for, stays in WRM for an hour (live panel, 🤖 menu and approval card with the full command). Once approved there, the same call runs once when the AI repeats it; the AI is told to say so and repeat the call instead of giving up. Audited as `ai.approved` / `ai.denied` with `later`.
- **Reading files that may hold secrets with an approval:** keys, credentials and `ai_read_deny_paths` files are no longer refused outright; each read asks the user and secret-looking values are redacted for the AI. The new policy `ai_sensitive_reads` (`ask` default, `deny`) restores the old behaviour.
- **Allow everything** for AI connections in automatic mode: one button fills the allow lists with `*` and `/**`, and **No time or action limit** keeps automatic mode on for as long as the AI connection is valid (`until_grant`). Administrators can turn the option off with the new policy `ai_auto_until_grant` (default on).

### Changed
- `*` in the automatic allow list now allows every command, including chains with `&&`, variables, groups, command substitution and redirections. Blocked commands, the deny lists, sensitive files and commands WRM cannot parse still ask or are refused; the grant still covers only the chosen servers and its lifetime.
- When WRM asks for an approval that is then denied or not answered, the AI is told which rule asked (for example the session's time limit or a command outside the allow list), what the user can change in WRM so it is not asked again, and to tell the user why WRM asked before trying again.
- MCP sessions with no limit report `until_grant` and an `auto_note` in `open_session`.
- Hard refusals (destructive or blocked commands, deny lists, read-only sessions, scopes) tell the AI that an approval cannot help and what the user can do instead. The approval question in the app says that an unanswered request stays open in WRM.

### Fixed
- A long MCP session in automatic mode silently fell back to asking after the session time limit (at most `ai_auto_max_minutes`), and a command with a variable such as `$venv` asked even with `*` allowed. Both ended as "The user denied this action" when the app declined the question, although the user had allowed everything.
- An MCP tool call whose approval the app stopped waiting for was reported to the AI as "the session was stopped".

## [12.6.0] - 2026-10-15

### Added
- **Medium native engine preview (read-only):** a *Native engine* panel in the Medium view reads the user's imported `deploy-config` as it is (`servers.yaml`, `environments.yaml`, `projects/*.yaml`) with a Go reader and validator that follows the original tool's rules (unknown keys, duplicate keys, YAML 1.1 booleans, `<<` merges, names, ports, `allowed_refs`, ignore rules, absolute paths, `source_dir`, state locations and overlapping destinations).
- **Native plan:** for a project, environment and branch or tag, WRM prepares the source from the matching WRM Git source (GitLab, GitHub or Gitea API, `source_dir`, symlinks, SHA-256) and compares it with each destination over SFTP through a saved WRM connection. The diff follows `rsync -rlc --delete` with the project's exclusions, including directory-only, anchored, `**` and `***` patterns, kept directories that hold excluded items and the "cannot make way" error. Server state (`current.json`, the history tail, the lock owner) is read in the original format.
- **Comparison with the original tool:** with Medium running, *Compare with the original tool* runs the original comparison (fetch, export, build, `rsync --dry-run`) through the authenticated bridge and shows, per server, whether the native plan is the same, with changes only in one engine or of a different type. The original tool's prepared source is used for projects with a build, and the WRM Git source is checked against the original export.
- **Servers ↔ WRM connections:** each `servers.yaml` server is matched to a saved SSH connection by address and user, or linked explicitly (`medium_server_links`, audited as `git.medium_server_linked`). Previews are audited as `git.medium_native_preview`.
- API: `GET /api/git/medium/native/config`, `POST /api/git/medium/native/link`, `GET /api/git/medium/native/refs`, `POST /api/git/medium/native/plan`, `GET /api/git/medium/native/plan/<id>`.

### Changed
- `medium_wrapper.py` exposes `POST /__wrm_plan` (behind the bridge key) that returns the original comparison and a manifest of its prepared source; the original tool is still unchanged.
- The ROADMAP keeps v12.7.0 (native engine and build location) and v12.8.0 (switch-over).

## [12.5.1] - 2026-10-15

### Added
- **Claude Desktop extension (`wrm-pro.mcpb`):** *Settings → AI connections → Claude Desktop* downloads an MCP bundle with the WRM address and the new token filled in; Claude Desktop installs it with one click. Its dependency-free Node.js bridge (`remote-manager/mcpb/server/index.js`) runs on the user's computer, so a WRM on a private network or over plain HTTP works; optional CA file for self-signed HTTPS. Endpoint `POST /api/mcp/claude-desktop`, audited as `mcp.desktop_extension`.
- **Claude Code plugin `wrm-pro`:** the repository is a Claude Code plugin marketplace (`.claude-plugin/marketplace.json`, plugin in `packaging/claude-plugin/wrm-pro`); one `claude plugin install … --config` command connects Claude Code to WRM over HTTP with the token in secure storage. The wizard shows the command.
- **Live view of AI sessions:** when an AI app starts working on a server over MCP, WRM opens a live panel with every command or file action, WRM's decision, the approval with **Approve** / **Deny**, the exit code and the output. Reopen it with *Watch live* in the 🤖 menu; the automatic opening can be turned off there (per browser).
- The token lifetime of AI connections can be entered in hours or days (setup wizard, advanced form, OAuth approval dialog).

### Changed
- After a denied or unanswered approval the AI is told where it was refused (in WRM or in the app) and to ask the user whether to continue, change the command or stop, instead of only "The user denied this action".
- Default AI connection lifetime is 7 days (`ai_mcp_token_hours` 168, was 8 hours), at most 30 days (`ai_mcp_max_token_hours` 720, was 24 hours). Explicitly saved values are kept.
- The wizard's cloud connector option is named *Claude.ai (cloud connector, public HTTPS)* so it is no longer mistaken for the Claude Desktop setup.

### Fixed
- Claude Desktop could not be connected to a WRM that is not reachable from the internet over HTTPS: the only offered route was the cloud connector, and `claude_desktop_config.json` ignores HTTP server entries.

## [12.5.0] - 2026-10-15

### Added
- **Stamp as it is:** the Stamp dialog lists differing files per installation and explains why nothing can be stamped (instead of "No files are selected"). An option stamps installations that are not up to date: VERSION.md records each file's actual version and a `Napomena` note.
- **Back navigation in dialogs:** Git dialogs opened from another dialog return to it with **← Back** (Alt+←), keeping ticks and typed values. Settings → Inventory/Admin panel and Tunnels → Edit connection return to their opener.
- **Medium forced stop** after a second confirmation when the original tool's state cannot be read.

### Fixed
- Production confirmation in Git workspace runs compared the typed text with a hostname instead of the connection name.
- Medium: starts no longer hold the global process lock while waiting for Docker/readiness; Stop no longer waits for another user's setup; empty settings no longer override WRM's SSH options and original defaults; successful starts/imports clear stale setup errors and pending imports; Advanced config imports replace a config repository; replaced SSH profiles are deleted; case-only duplicate ZIP entries are rejected; status polling survives errors; stage texts are translated.
- Logs: invalid UTF-8 in scanned segments (quadratic trimming and a stuck Continue); segments split mid-line; regex errors and wrong highlights for keywords with special characters; empty files reported as incomplete; Previous segment skipping 192 KiB; discovered roots rejected after settings changes; a closed tab during Check now recording a failed sample and notification; late checks repainting another tab; untranslated Zabbix link.
- Client GitLab cache: cleanup could delete a newer published generation; relay POST errors were shown as CORS problems; a failed status poll blocked later refreshes; untranslated pagination error.
- Following a log kept no shell after Ctrl+C; folder moves/deletes did not recheck folder shares.

## [12.4.5] - 2026-10-15

### Added
- **One-click Medium setup:** combined trusted tool/config/optional SSH ZIP upload, retained imports, background dependency preparation, config validation/profile synchronization and automatic launch of the unchanged original deploy tool. Installed Docker is started automatically; first interactive Windows setup can download and verify the official signed Docker installer. Vendor/OS prompts and restart requirements remain explicit.
- **Cross-log search:** combined server/operator/service/date/timezone/keyword filtering, historical scanning across matching files, incremental per-file results, highlighted excerpts, counts, event ranges, open/follow actions, cancellation and continuation of bounded scans.
- **Environment filters:** combined text/service/environment/server filters, preserved values and a sticky control area.

### Fixed
- Logs start discovery automatically, update as each server finishes and show persistent progress/errors/empty states. Known installation log folders, bounded service/operator folders and Supervisor log paths supplement configured roots; non-log files and symlinks are excluded. Metadata discovery avoids repeated remote per-file realpath round trips.
- Log cards show file modification times; excerpts show matching event times and last-read time in the selected timezone, including timestamp inheritance for continuation matches. Time-only searches count matching records correctly.
- Late discovery/Functionality responses cannot paint into a different Monitoring tab. Host-metric versus service/log prerequisites are explained in the UI.
- Overview and Installations pin the complete filter/check/action stack while scrolling. Environment cell requests are deduplicated during filter changes.

[Operation guide](docs/V12.4.5_GUIDE.md) · [Validation](docs/RELEASE_SUMMARY_v12.4.5.md).

## [12.4.4] - 2026-10-15

### Added
- **Monitoring workspace:** server overview with Zabbix agent/agent 2 metrics, freshness, CPU/RAM/load/uptime, filesystem usage, network rates, history charts and problem/recovery notifications. Supports passive checks through SSH or a network route, verified TLS certificates, existing remote `zabbix_get` for PSK, and existing HTTPS Zabbix server API items for active-only installations. Includes OS/installed-agent detection and setup guidance.
- **Logs:** multiple per-server roots with service/operator labels, bounded discovery and segmented historical search, server/service/operator/time/timezone/keyword filters, highlighted matches and navigation, copy/download excerpts and terminal actions. Up to 16 movable/resizable live panels support pause, recent-line counts, autoscroll, vertical/horizontal/cascade layout, rotation/truncation detection, reconnect diagnostics and request cancellation.
- **Client GitLab access:** a browser token or WRM companion on the computer with GitLab access supplies repository API data. Tokens stay on that computer. Complete bounded snapshots are encrypted and atomically published on WRM; the latest successful generation survives disconnect/restart and failed/out-of-order refreshes. Explicit cache members, contributor/freshness/progress and live uncached reads are supported. Reviewed deployment manifests preserve the reviewed target across refreshes.
- **MCP workflows:** downloadable CLI setup scripts, Codex OAuth instructions, Cursor install link and cloud HTTPS guidance; `wrm` MCP prompt, `select_server` picker where supported, native assistant `/wrm` / `/wrm server`, and structured SFTP `inventory_files` for permitted `.ini`/`.py` searches. Existing MCP grants can change servers/modes/limits without replacing their bearer token or expiry; old sessions and approvals are canceled immediately.
- **Terminal context:** Copy/Paste and native Shift + right-click fallback; preview/redact selected text or file context before queuing an AI question. Open terminal here starts in the safely quoted directory on the same authorized connection, with POSIX/PowerShell startup handling.
- **Visual connection labels:** validated colors and 18 curated IT/streaming icons for folders and connections, defaults/reset/preview, persistence, duplication and configuration export/import.

### Changed
- **Functionality moves into Monitoring**, preserving Git catalog/config associations. Hostname groups show connection context, counts and collapse controls; search and combined server/service/environment/runtime/health/freshness/problem filters preserve state. Search/filter bars stay visible while scrolling Git overview, installations, activity, Simple, Functionality, Monitoring and existing search dialogs/admin lists.
- **MCP Automatic within limits** is visible alongside read-only and approval modes, with explicit opt-in, command/path allowlists, time/action budgets and existing policy/approval checks. Enabling this mode never enables MCP globally.
- **AI provider timeouts:** configurable response-header wait (900 s default), total request (3600 s) and stream inactivity (600 s), with cancellation and distinct diagnostics. A slow local provider is not retried automatically, avoiding duplicate tool execution.

### Fixed
- **Issue [#5](https://github.com/vedranius/web-browser-RDM-public/issues/5):** the general configuration import recognizes mRemoteNG XML and PuTTY registry exports rather than reporting invalid JSON. Real-browser synthetic 4 MiB XML and UTF-16 PuTTY imports pass; existing encrypted/nested/proxy import regressions remain supported. The reporter's original file was not supplied.
- **Replay fit:** very wide terminal recordings scale to the available width without horizontal scrolling; graphical replay accounts for padding and existing resize/fullscreen/font handling remains active.
- **MCP wizard checkbox/radio alignment:** controls retain their natural width beside wrapped labels at phone and desktop sizes.

Full operation limits, setup and validation: [v12.4.4 guide](docs/V12.4.4_GUIDE.md) and [release validation](docs/RELEASE_SUMMARY_v12.4.4.md). The original private Medium tool and deploy-config integration remain as delivered in v12.4.3/v12.4.3b.

## [12.4.3b] - 2026-10-14

### Fixed
- **Windows Medium dependencies:** automatic managed Linux Docker runtime; host Windows no longer needs Python, Git, SSH or rsync. Native Linux remains available, with optional automatic Docker fallback. CLI detection includes standard Docker Desktop paths and an explicit override; daemon/Linux-engine diagnostics explain what to start.
- **Import recovery:** trusted tool archives are retained when setup fails. Administrator retry prepares the existing archive; failed/pending setup is never reported ready.
- **Linux filesystem behavior on Windows:** per-user persistent Docker volumes preserve native permissions, symlinks, Git/deploy state and history. Source/venv are read-only; profiles synchronize only after explicit import. Standard `~/.ssh` references resolve to the private profile. Native builds use an unprivileged account; its access to SSH keys/config is rejected.
- **Runtime cleanup/context:** only owned containers are stopped; runtime environment aliases preserve the host Docker CLI's HOME/context and keep secret values out of argv. Docker's inherited WRM healthcheck is replaced by the authenticated wrapper readiness/busy probes.
- **Letter hotfix versions:** v12.4.3b is parsed/ordered after v12.4.3 and before v12.4.4, with executable/version identity checks. Earlier updater binaries require a manual download for this first letter-suffixed release.

### Changed
- Existing deferred requests and new monitoring/MCP/log/import/terminal requirements are consolidated into the accepted **v12.4.4** roadmap. They are not delivered in this urgent Medium hotfix.

## [12.4.3] - 2026-10-14

### Added
- **Medium original deployment tool** beside Simple and Advanced. Administrators import the supplied private tool ZIP; operators import their native deploy-config/SSH profile. The original Python app, templates and deployment engine run unchanged behind WRM authentication in private per-user directories. All original UI/config options remain native, including comparisons, exclusions, builds, plans, confirmation, deployment progress, backup/history/rollback and config Git controls. ZIP SHA-256, setup/dependency status, encrypted runtime preferences and idle-only stop are exposed. See the [parity record](docs/MEDIUM_PARITY_v12.4.3.md).
- **Functionality configuration profiles**: upload a reference INI/config/Python file and inspect matching catalog installations by hostname, connection, environment, operator, section and setting. Searchable reference/actual matrix with missing/different/additional/masked states, parse warnings and bounded parallel remote reads. Stored structured references are masked and encrypted; source expressions are not executed.
- **Bitwarden native SSH keys**: official CLI account login/MFA or personal API login, unlock/sync/lock/logout, cloud/EU/self-hosted HTTPS servers and per-user profiles. SSH/SFTP connections store a native item reference and fetch the key only for authentication; private keys never reach the browser. Unlock sessions stay in memory and expire after interactive inactivity (15 minutes by default), WRM logout or restart. CLI profiles are encrypted between commands with startup recovery.
- **Manual folder ordering**: drag before/after siblings, nest/reparent or move up/down from the menu. Additive `sort_order`, owner/cycle/depth validation, persistent sibling order and export/import support.

### Changed
- Docker includes Python 3.12+, git, OpenSSH, rsync, Node and pinned official Bitwarden CLI 2026.9.1. Standalone packages retain optional runtime dependencies. Medium access defaults to administrators and is intended for trusted operators: native build/config commands run as the WRM OS account; per-user directories are not an OS sandbox.
- Additive `git_config_profiles` table; new Medium/config-profile/Bitwarden/folder-reorder APIs and English/Croatian controls. Earlier client GitLab relay/replay, AI timeout/navigation and color/icon requests remain documented backlog; the owner prioritized v12.4.3.

### Fixed
- Git dialogs remain above mobile drawers and fit narrow widths; wide profile matrices scroll inside the dialog.
- Native same-origin forms with `Origin: null` under the original tool's no-referrer policy work through the authenticated bridge; cross-site/null-origin submissions remain rejected.
- Connection tests display provider-specific errors for locked/unavailable Bitwarden authentication.

## [12.4.0] - 2026-10-14

### Added
- **Service Functionality** in the Git workspace, also reachable from Simple mode: per-server Supervisor worker inventory, failed systemd units, disk/memory checks, per-installation runtime checks and bounded error logs. Manual and periodic checks use the existing Git catalog and GitLab/GitHub/Gitea/bundle installations. Services may specify additional runtime units, HTTP health URLs and TCP endpoints. Missing/inaccessible checks remain unverified.
- **Configuration visibility** per installation: section/key/value/function tables, comments as descriptions, INI/config/environment files and JSON settings, automatic discovery or explicit relative catalog paths. Secrets, private-key blocks and secret continuation lines are masked before the API response; content is read on demand, not stored with comparison results. File/entry limits, parse gaps, missing/unreadable files and symlink escapes are explicit.
- **Functionality notifications** for service/server problems and recovery, including workers not associated with a catalog service. Quoted secrets with spaces are redacted completely. Identical states do not repeatedly notify.
- **Nested folders and connection context** ([#57](https://github.com/vedranius/web-browser-RDM-public/issues/57)): parent selection, recursive sidebar, full folder paths in pickers/titles/tabs, and a folder row that filters open connection tabs. Hierarchy survives config export/import and new mRemoteNG imports. Sharing a folder includes its descendants; route defaults stay scoped to the immediate folder. Owner, cycle and 32-level depth checks protect moves/imports; deleting a folder reparents its children without deleting their connections.
- **Remote previews and streaming** ([#55](https://github.com/vedranius/web-browser-RDM-public/issues/55)): embedded video/audio playback with SFTP/FTP byte-range seeking, image/PDF previews and text previews capped at 256 KiB. Preview/download actions work on a path selected in a terminal; relative paths use its CWD. The file manager has a Preview action. Every request enforces connection/share permissions; active document formats render as text, and closing the viewer stops media playback.

### Fixed
- **AI assistant availability** ([discussion #56](https://github.com/vedranius/web-browser-RDM-public/discussions/56)): SSH-backed SFTP connections can use the assistant in both frontend and backend. A permanent AI entry point and Settings → AI assistant explain effective account/policy blockers. Provider setup shows availability separately from connectivity. Open connection titles refresh after folder changes, and shared tabs resolve the correct share. Policy changes broadcast to other open browsers, and reconnecting the event bus refreshes effective policy; shared connection resolution uses the matching share. The terminal assistant works independently of MCP settings.
- **Missing installations** remain registered with a failed/gone warning instead of disappearing from discovery. Supervisor discovery associates only the program stanza that references the installation directory.
- **Release version consistency**: Docker Compose now matches the application and release version.

### Changed
- Additive schema: `folders.parent_id` and `git_server_health`; existing catalogs, databases and route defaults remain compatible. New API: `GET|HEAD /api/remote/preview`, `GET /api/git/installs/{id}/configuration`; Git state includes server health and installation functionality.
- Regression coverage for nested-folder ownership/imports, shared subtree access, Supervisor group failures/log redaction, configuration boundaries, SFTP/FTP ranges, preview permissions and cross-window AI policy refresh. UI checks include workspace-context regressions.

## [12.3.6] - 2026-10-13

### Added
- **Linux AppImage**: portable x86_64 and ARM64 packages with persistent user data, localhost defaults, desktop icon and FUSE-free extraction fallback. Updates preserve data; boot services use standalone binaries.
- **Complete release publication**: draft releases are published only after all 16 packages, macOS universal binary, SHA-256 checksums and Docker publication succeed.

### Fixed
- **Ollama action completion**: command execution and its audit now finish and release the action lock before the completed status is published, preventing a transient HTTP 409 when the next setup step starts. CI exposed the timing window; the regression checks lock availability at completion.
- **AI server date and tool output reliability**: `system_info` now reports the remote server's actual date and time. The assistant is told not to fabricate tool calls, logs, dates or internal tool-result wrappers.
- **AI button after policy changes**: enabling or disabling the assistant refreshes the current user's policy and AI buttons on already-open terminals without reconnecting. Legacy lowercase SSH protocol values are also recognized; shared connection roles remain enforced.
- **AI processing and tool JSON**: the processing indicator follows the complete model turn; finalized messages remove recognized tool JSON while retaining ordinary text. Corrected the missing English/Croatian label and expanded translation checks to include double-quoted and formatted keys.
- **Local model text fallback**: accepts only complete JSON calls to offered tools with object arguments. Truncated responses are preserved rather than repaired into commands or silently discarded; ordinary JSON answers remain visible. Regression coverage includes multiple streamed calls and refusal to run truncated text even in automatic mode.
- **Git Simple review before deploy**: added combined filters for service, hostname, environment, status, branch and version/commit; cards show when their server state was compared, and the deploy plan lists each changed file with its state on each destination. Users can choose successful destinations and exclude files before confirmation; deploys still use the existing fingerprinted plan, backup, lock and audit flow.
- **Deployment connection binding**: a reviewed plan is also bound to the connection's identity, host, login and effective jump/proxy selection. Changing those settings requires a new comparison; a late change is checked again before taking the destination lock.
- **Linux service database diagnostics**: installation checks whether the service account can write the configured SQLite database and data directory; failed starts include systemd status and recent journal output, with a targeted hint for read-only database errors.
- **Systemd restart storms**: generated units cap repeated restarts to avoid a tight loop after a persistent startup failure.
- **Systemd paths and reinstall**: fixed single-path directives for directories containing spaces, preserved literal dollars in path lists and escaped percent specifiers. Reinstalling clears previous startup failures and restarts the new binary instead of leaving the old process running.
- **Service configuration visibility**: successful installation output names the database path used by the service.
- **Pre-push review fixes**: refusing an explicit empty server selection in both deploy and rollback; recomputing confirmation after server changes; ignoring canceled or superseded comparisons; keeping per-server rollback versions visible; preserving service settings on database preflight failure. Regression checks cover the new paths and run in CI; Ollama setup tests no longer depend on a locally installed binary.

## [12.3.4] - 2026-10-12

### Fixed
- **Multi-Tool Interceptor for Local Models**: Pametno izvlačenje višestrukih JSON poziva alata iz običnog tekstualnog odgovora modela (npr. kada model pošalje uvodni tekst i više alata odjednom).

## [12.3.3] - 2026-10-12

### Fixed
- **Integration Test Race Condition**: Riješeno asinkrono kašnjenje upisa `terminal.close` pod `-race` detektorom u `TestTerminalSessionAuditAndRecording`.

## [12.3.2] - 2026-10-12

### Fixed
- **Ollama Textual Tool Call Interceptor**: Dodan fallback u `ai_llm.go` koji automatski presreće tekstualne JSON pozive alata kada lokalni modeli (Ollama/Qwen) vrate naredbu kroz tekst umjesto API strukture, te ih izvršava na poslužitelju.

## [12.3.1] - 2026-10-12

### Added
- **Prefilled Safe Auto-Mode**: Automatski ponuđene sigurne naredbe (*), blokirane destruktivne i automatski označena kvačica potvrde.
- **UI Thinking Feedback**: Vizualni indikator (loader) i privremeno zaključavanje sučelja dok agent analizira i izvršava upite na serveru.

### Fixed
- **Ollama Context Sanitizer**: Sprječavanje loopa sirovog JSON-a kod ponovnog učitavanja poruka iz baze.

## [12.3.0] - 2026-10-12

### Added
- **Smart Safe Auto-Mode**: Automatsko odobravanje sigurnih dijagnostičkih naredbi (`df`, `free`, `top`, `ps`, `docker ps`, `ls`) u auto modu.
- **AI UI Thinking Status**: Prikaz stanja obrade i izvođenja naredbi na serveru u stvarnom vremenu.
- **Ollama Context Sanitizer**: Sprječavanje slanja tekstualnog JSON-a u model nakon učitavanja povijesti iz baze.

### Fixed
- Ispravljen loop odbijanja alata kod Qwen modela na lokalnoj Ollami.
- Session 0 poboljšanja stabilnosti servisa na Windows poslužiteljima.


# Changelog

All notable changes to Web Remote Manager PRO. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Release notes with downloads are on the
[Releases page](https://github.com/vedranius/web-browser-RDM-public/releases).

## [12.2.9] — 2026-10-12 — Git Simple mode is automatic, servers shown by hostname

Part of #43.

### Added
- **Automatic environments in Git Simple mode.** Services and environments the checker already found on the servers (`git_installs`) are *derived* into virtual environments and shown as ready cards, so the administrator no longer defines environments per service. `GET /api/git/env/overview?auto=1` (Simple mode only) merges them; plan, cell, history, doctor, unlock and run creation resolve them too, so locks, backups, permission checks and audit are unchanged and nothing is deployed without an explicit run. Stored environments win (same name, or the same server and folder); invalid or conflicting derivations are dropped.
- **Save detected environments** (`POST /api/git/env/adopt`): stores the derived environments in the catalog. Requires the `git_update` policy, audited as `git.env_adopted` (neutral keys `services`, `environments`).
- **Find services on my servers** in an empty Simple mode (the normal check).
- **Cached hostnames:** the table `git_hostnames` (additive) caches each connection's `hostname`, read with a fixed command over the existing SSH login during checks and deploy plans (6 h).

### Changed
- **Servers are shown by hostname** instead of the connection name in Git Simple mode and wherever the Git workspace lists servers (Environments, Activity, Installations, Runs, filters), falling back to the connection's host address. Filters and requests still use the connection name.
- English and Croatian texts for the new notice, buttons and messages.
## [12.2.8] — 2026-10-12 — Updates dialog always reachable

Part of #43. Frontend only; no database or backend change.

### Fixed
- **The Updates dialog can be opened without a known update.** It used to open only from the green update badge, which is hidden until an update is known, so an administrator could not force a check. The version label in the top bar ("WRM vX.Y.Z") is now a button (tooltip in English and Croatian, keyboard: Tab, Enter, Space) that opens the dialog; **Check now** is there for administrators, other users see the versions only. On narrow windows, where the text is hidden, the logo next to it stays as the button. The badge and the sign-in page are unchanged.
## [12.2.7] — 2026-10-12 — More AI providers and guided Ollama

Last step of issue #43. One additive table (`ai_ollama_runs`).

### Added
- **Provider presets** in the AI provider wizard for xAI, DeepSeek, Together AI, Fireworks AI, Cerebras, Cohere and Perplexity (all OpenAI-compatible), with refreshed multi-model suggestion lists for the existing presets. The model name stays free text and the lists stay editable.
- **Model list loading:** `GET /api/admin/ai/providers/{id}/models` asks the provider for its `/models` list (OpenAI-compatible and Anthropic kinds) using the stored key; the wizard shows the result as one-click chips. Audited as `ai.provider_models_listed`.
- **Guided Ollama setup** (wizard step "Ollama on this server"): detects Ollama (`/api/version`, `/api/tags`, default `http://127.0.0.1:11434`), shows status and installed models, per-OS install / background-service / pull commands with copy buttons, and adds Ollama as an OpenAI-compatible provider (`/v1`, no key).
- **Optional "do it with WRM"**: `POST /api/ai/ollama/action` (`install`, `start`, `pull`) runs fixed commands as a background job. Server-side checks: administrator, policy `ai_ollama_manage` (default off, `WRM_AI_OLLAMA_MANAGE`), explicit `confirm`, supported OS, validated URL and model name, one run at a time. Runs are stored in `ai_ollama_runs` (`GET /api/ai/ollama/runs`, admin only) and audited as `admin.ai_ollama_install|start|pull|finished|denied` with neutral detail keys.
- Tests: `ai_ollama_test.go` (fake Ollama server, permissions, audit, model list).

### Changed
- The wizard test step and the last step offer "Load the model list". All new texts are in English and Croatian.

## [12.2.6] — 2026-10-12 — Guided AI and MCP setup

Seventh step of issue #43. No database changes; no new endpoints.

### Added
- **MCP connection wizard** (Settings → AI connections): pick the app (Codex CLI, Claude Code, Gemini CLI, Cursor / VS Code / other, Claude and ChatGPT through OAuth) → pick servers and access level (look only / look and change with approval, limited by the admin policy) → ready-made commands and config files (`codex mcp add`, `config.toml`, `claude mcp add`, `gemini mcp add`, `settings.json`, `mcp.json`) with copy and download buttons → in-browser **connection test** that runs `initialize` and `tools/list` with the new token. The token is created through the existing audited `POST /api/mcp/grants` and shown once. The old token form is kept under "Advanced".
- **AI provider wizard**: provider presets (Anthropic, OpenAI, Gemini, Groq, OpenRouter, Mistral, Ollama, custom OpenAI-compatible) → key and model → test → done, using the existing provider endpoints. The old form is kept as the advanced option.
- The MCP server now **introduces itself**: `serverInfo.title` / `description` and rewritten `instructions` explain that "wrm" is WRM PRO and list what it can do and which scopes exist. `GET /api/mcp/config` also returns `instructions`, `description` and `version`, and the wizard offers a ready `AGENTS.md` / `CLAUDE.md` / `GEMINI.md` text, so clients such as Codex no longer ask what *wrm* refers to.
- The `open_session` result lists `not_allowed` and `how_to_allow` when the connection's scopes or mode limit it.
- Tests: `mcp_wizard_test.go`.

### Changed
- The scope-denial message ("Denied by WRM …") now states which scopes the connection has, which one the tool needs, that this is a limit of the connection and not of the server, and tells the user to create an AI connection with that scope (Settings → AI connections). This replaces the vague "insufficient permissions" reaction of AI clients.
- All new texts are in English and Croatian.

## [12.2.5] — 2026-10-12 — Movable, resizable AI assistant window

Sixth step of issue #43. No server or database changes.

### Added
- The **AI assistant panel** inside a terminal window can now be **docked left, right, top or bottom**, shown as a **floating window**, **resized** (drag its inner edge, or the corner when floating) and **expanded** over the whole terminal window with a new ⛶ button (a double-click on the title bar does the same; press it again to restore). Drag the title bar to move it; moving a docked panel makes it float. The terminal and file area shrink beside a docked panel and are refitted, so the full command and output stay visible.
- Dock, size and floating position are **remembered per user** in the browser (`localStorage`, key `wrm_ai_win_<user id>`). The expanded state is not remembered.
- All new texts are in English and Croatian.

### Changed
- On compact windows (up to 760 px wide, e.g. phones) the layout is unchanged: the panel covers the terminal window below the title bar, and the new controls are hidden.

## [12.2.4] — 2026-10-12 — Resizable, fullscreen session replay

Fifth step of issue #43. No server or database changes.

### Added
- **Session recording replay** (terminal recordings) can be **resized** by dragging its bottom-right corner and expanded to **fullscreen** with a new ⛶ button in the header (**Esc** or the button leaves fullscreen). The size resets each time a recording is opened. Remote desktop (RDP/VNC) replays use the same window and also refit to it.
- All new texts are in English and Croatian.

### Changed
- The replay terminal keeps the recorded size (columns × rows) but is now **scaled to fit the available width** (and, in fullscreen, the height), re-fitted whenever the window is resized, so there is no sideways scrolling, also on phones (checked at 390 px). Playback controls and behaviour are unchanged.

## [12.2.3] — 2026-10-12 — Explanations for tabs and settings

Fourth step of issue #43. No server or database changes.

### Added
- **A short description under every tab** of the Advanced Git workspace (Overview, Services, Installations, Environments, Runs, Activity, .gitignore, Settings), also shown as a tooltip on the tab button.
- The same for the **Settings** window (General, Terminal, Security, Notifications, Voice & audio, Session history, AI connections, Data) and every tab of the **Admin panel**.
- All texts are in English and Croatian and wrap on small screens (checked at 390 px).

## [12.2.2] — 2026-10-12 — Git Simple Mode

Third step of issue #43. No server or database changes.

### Added
- **Simple mode for the Git workspace.** A **Simple | Advanced** switch in the header (remembered per user in the browser; Advanced stays the default and is unchanged). Simple shows one guided card per service environment: the version on the server next to the latest version on the branch, a clear status (up to date / update available / not installed / cannot compare / problem), and big actions **Install**, **Update** / **Deploy again** and **Roll back to the previous version**, each with a plain-language confirmation (version change, files per server, optional post-deploy and restart, optional other version, typing the environment name for protected environments).
- It reuses the existing environment endpoints (overview, cell, plan, history, runs), so permissions, locks, backups, audit and run history are exactly those of the Advanced deploy; no new privileged paths.
## [12.2.1] — 2026-10-12 — Terminal fixes

Second step of issue #43 (terminal items). No server or database changes.

### Fixed
- **Copying a long selection from the terminal:** the selection was copied on every change while the mouse was still dragging, which moved the focus out of the terminal and cut a selection that scrolls (more than one screen) short, so people had to zoom out. The copy now happens once the selection has settled (mouse released, 200 ms without change), and the whole selection, scrollback included, is copied.
- **Windows that suddenly shrink or grow:** pressing the mouse on the title bar of a maximized or snapped window restored its size at once, so a click (or the first half of a double-click) shrank it and the second half expanded it. The window is now restored only when the pointer actually moves (5 px), as when dragging.

### Changed
- **New terminal windows open maximized** and the cursor is placed in the terminal at once. Windows restored from a saved session keep their saved layout and focus; small screens already used full-size windows.

## [12.2.0] — 2026-10-12 — AI provider fixes

First step of issue #43. The other items of the issue stay open and are planned for the next versions.

### Fixed
- **Gemini (and other OpenAI-compatible providers) with tools:** the provider's `extra_content` of a tool call (Gemini's `thought_signature`) is now kept in the session history and sent back with the call, so the next request no longer fails with *HTTP 400: Function call is missing a thought_signature*.
- **Temporary provider errors** (HTTP 408 / 429 / 500 / 502 / 503 / 504 / 529, for example *This model is currently experiencing high demand*) are retried up to three times (3, 8 and 15 seconds) instead of ending the turn.
- **Requests that are too large** (HTTP 413, or a 400 / 429 that names a token or context limit, as Groq does) shorten the long tool output of the conversation (4000, 1200, then 300 bytes per result, keeping start and end) and retry, so the assistant's answer is shown instead of only the error.

### Added
- Assistant notices *The provider is busy; trying again shortly…* and *The request was too large for the provider; long command output was shortened…* (English and Croatian).
- Tests: `ai_recovery_test.go` (the `thought_signature` round trip against a fake streaming provider, error classification, history shortening).

## [12.1.0] — 2026-10-10 — AI desktop apps (MCP)

### Added
- **MCP server** at `/mcp` (`mcp_server.go`): Model Context Protocol over streamable HTTP (protocol versions `2025-11-25`, `2025-06-18`, `2025-03-26`), JSON-RPC `initialize` / `ping` / `tools/list` / `tools/call` / `notifications/cancelled`, `Mcp-Session-Id` sessions bound to the token, DELETE to end a session. `tools/call` answers with an event stream that carries **elicitation** requests for approvals (when the client declares the capability), progress notifications and keep-alives. Tools: `list_connections`, `open_session`, `close_session` and the AI tools the scopes allow, each with a `session_id`.
- **AI connections** (`mcp_tokens.go`, tables `mcp_tokens`, `mcp_clients`, column `ai_sessions.mcp_token_id`): bound to a user, chosen own SSH connections, a permission mode (with automatic-mode limits), **scopes** (`read_logs`, `run_readonly`, `run_with_approval`, `edit_file_with_approval`, `transfer`) and an expiry (default `ai_mcp_token_hours` 8, at most `ai_mcp_max_token_hours` 24); bearer tokens are 256-bit random, shown once, stored as SHA-256 and revocable. Personal access tokens (`wrm_pat_…`) and OAuth tokens (`wrm_oat_…`).
- **OAuth 2.1** (`mcp_oauth.go`): protected resource metadata (RFC 9728) and authorization server metadata (RFC 8414), dynamic client registration (RFC 7591) against a redirect URI allowlist (`ai_mcp_redirect_uris`: https, or http on loopback; claude.ai, claude.com and ChatGPT callbacks by default), authorization code with **PKCE S256 only**, consent in WRM after the normal sign-in where the user picks connections, mode, scopes and lifetime, single-use codes bound to client, redirect URI and challenge (a reused code revokes its token), `iss` in the response, token revocation (RFC 7009), rate limits.
- **stdio bridge** `wrm -mcp-stdio -url … -token …` (`mcp_stdio.go`; also `-token-file`, `-ca-file`, `WRM_MCP_URL`, `WRM_MCP_TOKEN`) for clients that only start local servers: newline-delimited JSON-RPC on stdin/stdout, concurrent requests, event streams copied to stdout.
- **Scopes in the permission engine:** sessions carry their scopes; tools outside them are refused (`ai.tool_denied`, rule `scope`); `run_command` without `run_with_approval` runs only read-only commands. New MCP-only tool **`transfer_file`** (`ai_transfer.go`): copies one file between two servers of the same AI connection over SFTP, evaluated like a write of the destination (approval, read-only refusal, protected paths, automatic-mode path lists), sensitive sources refused, temporary file, size and SHA-256 checked, recorded in *File transfers*.
- **Origin checks and CORS** for `/mcp` and the OAuth endpoints: only WRM itself and `ai_mcp_allowed_origins`; CORS without credentials; the WRM session cookie never authenticates MCP.
- **UI** (`static/mcp.js`, loaded on demand): *Settings → AI connections* (the MCP address, AI connections with revoke, a new token with servers, mode, scopes, lifetime and automatic-mode limits, setup snippets for Claude Desktop with the stdio bridge, Claude and ChatGPT connectors, other MCP clients and a shell test); the **🤖 AI connected** top-bar indicator with pending approvals and one-click revoke (one or all); **approval cards** for MCP sessions with Approve, Deny and Edit and a countdown; the OAuth **consent dialog**; *Admin panel → AI connections* (active connections, revoke all, registered OAuth apps, policies). English and Croatian.
- **Policies** in `settingSpecs` (`WRM_*`): `ai_mcp_enabled` (off), `ai_mcp` (who may use AI connections: off / admins / all, default admins), `ai_mcp_scopes`, `ai_mcp_modes` (`read_only,ask`), `ai_mcp_token_hours`, `ai_mcp_max_token_hours`, `ai_mcp_oauth`, `ai_mcp_redirect_uris`, `ai_mcp_allowed_origins`, `ai_mcp_public_url`, `ai_mcp_elicitation`, `ai_mcp_transfer_max_mb`. `mePayload` gains `policy.mcp` and `policy.mcp_enabled`.
- **Audit:** `mcp.grant_created`, `mcp.grant_refused`, `mcp.grant_revoked`, `mcp.revoke_all`, `mcp.client_registered`, `mcp.client_refused`, `mcp.client_removed`, `mcp.authorized`, `mcp.authorize_denied`, `mcp.authorize_refused`, `mcp.pkce_failed`, `mcp.connected`, `mcp.disconnected`, `mcp.auth_failed`, `mcp.origin_refused`, `mcp.tool_refused`, `ai.transfer`; approvals answered in the app carry `via: mcp`. MCP sessions are AI sessions (transport `mcp`) with transcripts and recordings.
- API `/api/mcp/…` and `/api/admin/mcp/…`; `/ws/events` sends `mcp_changed`.
- Tests: `mcp_test.go` — an MCP client harness (initialize, tools/list, tools/call, elicitation), the OAuth flow (discovery, registration and the redirect allowlist, PKCE required, PKCE failure, consent, code reuse, revocation), token scopes, policies and expiry, revoke, revoke-all and the kill switch, an approval round trip through the WRM API with an edit, read-only and scope enforcement, mode rules, the destructive block, prompt injection in output not escalating, audit, transcript and recording, `transfer_file`, the stdio bridge against the HTTP server, origin and CORS checks. The fake SSH host of the tests also serves SFTP.

### Changed
- The AI engine starts sessions without a provider for the MCP transport (`aiStart`), picks the allowed modes per transport (`aiModesFor`: `ai_modes` for the panel, `ai_mcp_modes` for MCP, both narrowed by the mode rules) and checks the user per transport; turning off the built-in assistant no longer ends MCP sessions. MCP sessions cannot be prompted or re-moded through the panel API.
- `logFileTransferAs` records transfers without an HTTP request.
- Top-bar labels hide a little earlier (1260 / 1040 / 700 px of the centre area) so the new indicator never overlaps between 1100 and 1920 px.
- `tools/check-ui.js` also checks `static/mcp.js`.

## [12.0.0] — 2026-10-10 — AI assistant: permission engine and the built-in assistant

### Added
- **AI permission engine** (server-side, transport-independent: `ai_engine.go`, `ai_policy.go`, `ai_classify.go`, `ai_destructive.go`, `ai_shell.go`, `ai_tools.go`):
  - Three modes per AI session: **read-only** (fixed read tools and commands accepted by a strict read-only classifier), **ask before every change** (every change is a pending approval with the exact command or a unified diff; approve, deny, or edit first; unanswered approvals time out as denied), **automatic within limits** (explicit per-session opt-in with command and path allow / deny lists, a time limit and an action limit; everything else asks).
  - **Read-only classifier:** a shell parser (segments, quotes, redirections, substitutions, here-documents, groups, background jobs, variables) and an allowlist of about 150 commands with per-command argument checks (`systemctl status` not `restart`, `sed` without `-i` / `w` / `e`, `find` without `-delete` / `-exec`, `tail` without `-f`, `curl` without uploads, files or cloud metadata …); `sudo -n`, `timeout`, `nice` and `xargs` are unwrapped.
  - **Always-blocked destructive patterns** in every mode, also after an approval or an edit: `rm -r` of `/` and system directories, `mv` of them, recursive `chmod` / `chown` of `/`, `mkfs` / `wipefs` / `blkdiscard`, partitioning, `dd` to devices, `shred` of devices, fork bombs, cutting off SSH (stopping / masking / killing sshd, flushing the firewall, a DROP input policy), killing PID 1 or every process, stopping the audit, `crontab -r`, deleting or locking root, writes to password and group files, sudoers, `/boot`, raw disks, `/dev/mem`, sysrq, `authorized_keys` and login records, piping into a shell or interpreter; power commands only with an approval when `ai_allow_power=ask`. Checked on the parsed command and on the raw text (commands nested in `sh -c` / `eval`). Administrators add patterns (`ai_blocked_commands`).
  - **Sensitive files are never read** (password hashes, SSH / TLS private keys, cloud and tool credentials, process environments; also through wildcards and symlinks), plus `ai_read_deny_paths`.
  - **Tools:** `system_info`, `read_file`, `list_directory`, `tail_log`, `journal`, `service_status`, `list_packages`, `processes`, `disk_usage`, `network_status`, `run_command`, `write_file`, `edit_file`. Read tools run fixed scripts with shell-quoted arguments; file edits are written only if the file did not change since the diff.
  - **Prompt injection:** tool output is framed as untrusted data; only the user can change the mode (API), unknown tools are refused, every call is evaluated by the engine.
  - **Kill switch** per session, per user and global (`ai_kill_switch`, *Stop every AI session now*); a user can be turned off (`users.ai_blocked`); idle sessions end (`ai_idle_minutes`); running sessions follow policy changes.
- **Providers** (`ai_provider.go`, `ai_llm.go`, `ai_cloud.go`): the Anthropic Messages API (latest Claude models, prompt caching, eager tool input streaming and refusal fallbacks on Anthropic's own API, thinking blocks passed back unchanged), OpenAI Chat Completions, Azure OpenAI (deployment + api-version or the v1 API), AWS Bedrock (Converse with SigV4 or a Bedrock API key — own SigV4 and event-stream decoder — or the Messages endpoint), Google Vertex AI (Claude `streamRawPredict` or the OpenAI-compatible endpoint, service account JWT token exchange) and OpenAI-compatible base URLs. Streaming, per-request token and cost accounting (built-in Anthropic list prices or prices per provider), time limits and cancellation. Organisation providers (administrators) and personal keys (policy); keys encrypted at rest, never returned, scrubbed from provider errors; *Test* per provider.
- **Admin policies** in `settingSpecs`, all forceable with `WRM_*`: `ai_assistant`, `ai_kill_switch`, `ai_modes`, `ai_default_mode`, `ai_mode_rules` (per tag, folder, connection or host; the most restrictive wins), `ai_personal_keys`, `ai_provider_kinds`, `ai_models`, `ai_redact_output`, `ai_share_notes`, `ai_transcript_retention_days`, `ai_approval_timeout_seconds`, `ai_auto_max_minutes`, `ai_auto_max_actions`, `ai_allow_power`, `ai_blocked_commands`, `ai_read_deny_paths`, `ai_command_timeout_seconds`, `ai_output_max_kb`, `ai_max_steps`, `ai_idle_minutes`. `mePayload` gains `policy.ai` and `policy.ai_personal_keys`.
- **Redaction** (`ai_redact.go`) of output sent to the provider (policy) and always of transcripts and audit details: the audit's secret key names plus private keys, `Authorization` headers, URL passwords, AWS / GitHub / GitLab / Slack / OpenAI / Anthropic / Google / Stripe / npm / Vault tokens, JWTs, Azure keys, password hashes.
- **Audit and recording:** `ai.session_start`, `ai.context`, `ai.prompt`, `ai.request` (provider, model, tokens, cost), `ai.tool_call`, `ai.tool_result` (redacted output), `ai.tool_denied`, `ai.auto_allowed`, `ai.approval_requested`, `ai.approved`, `ai.denied`, `ai.approval_timeout`, `ai.approval_cancelled`, `ai.mode_changed`, `ai.stopped`, `ai.session_end`, `ai.session_killed`, `ai.kill_all`, `ai.user_blocked`, `ai.provider_*`, `ai.transcript_view`, `ai.session_refused`. Transcripts in `ai_messages` (retention), sessions in `ai_sessions`; every AI session is also a `terminal_sessions` row (protocol `ai`) with an asciicast recording of the transcript.
- **Built-in assistant panel** (`static/ai.js`, loaded on demand): an **AI** button on SSH terminal and file manager windows; a panel next to the window (full width at phone size) with provider, model and mode choice (limited by policy), the automatic-mode opt-in form, optional sharing of the connection notes, a *what can the AI see* summary, streamed answers, tool cards (command, decision, output, redactions), approval cards with an editable command or a diff and editable content, a countdown, stop and end, token and cost counters, the session history and transcripts, and an **✦ AI** badge on windows with an active session. Personal API keys (*🔑 My API keys*). English and Croatian.
- **Admin panel → AI assistant:** kill switch, organisation providers (per kind: keys, endpoints, regions, projects, API mode, models, prices), AI sessions with transcript, replay and kill, usage per user with *turn off*, the AI policies and the destructive rule list.
- API `/api/ai/…` and `/api/admin/ai/…` (server-sent events for the panel).
- Tests: `ai_policy_test.go` (classifier with ~190 cases, every destructive rule, false positives, admin patterns, globs), `ai_engine_test.go` (fake Anthropic and OpenAI-compatible servers with streamed tool calls and the fake SSH host: approve with edit, deny, timeout, read-only, destructive in every mode, automatic-mode limits, file edits, kill switch, most restrictive policy, keys never returned, redaction, audit entries, transcript and recording, prompt injection, the event stream), `ai_provider_test.go` (SigV4 test vector, Bedrock event stream, Vertex token exchange, Azure / OpenAI, Anthropic request shape, refusal, cancel, cost).

### Changed
- `tools/check-ui.js` also checks `static/ai.js`.
- *Sessions & recordings* marks AI sessions with **✦ AI**.

### Fixed
- The top bar: at about 1100 px the sign-out button overlapped *New window*.

## [11.7.0] — 2026-10-10 — Run as a service, self-update, file manager "here" or "/"

### Added
- **Run as a service on every OS** (`service.go`, `service_unix.go`, `service_windows.go`):
  - On an interactive start (stdin is a terminal, not a service, not in a container) WRM asks whether to install itself as a service that starts at boot: *Yes*, *No* (ask again next time), *Don't ask again*. The answer is remembered in `<DB_PATH>.service.json`; `-no-service-prompt` or `WRM_NO_SERVICE_PROMPT=1` skips the question.
  - Flags `-install-service`, `-uninstall-service`, `-service-status`, with `-service-name`, `-service-scope system|user` (macOS) and `-service-user`; general flags `-env-file FILE` and `-workdir DIR`.
  - **Linux:** a systemd unit with `EnvironmentFile`, `WorkingDirectory`, `User`, `Restart=on-failure` and hardening (`NoNewPrivileges`, `ProtectSystem=strict` with `ReadWritePaths`, `ProtectHome=read-only`, `PrivateTmp`, kernel / cgroup protection, `UMask=0077`, `CAP_NET_BIND_SERVICE` below port 1024); a clear message with the start command when systemd is missing. Installing as a normal user runs the installer through `sudo` / `doas`.
  - **macOS:** launchd, as a LaunchDaemon (boot) or a LaunchAgent (login).
  - **Windows:** a real Windows service (Service Control Manager), automatic (delayed) start, recovery *restart on failure*, log file; elevation through UAC or a clear "administrator rights needed" message.
  - **FreeBSD:** an rc.d script with `daemon(8) -r`; **OpenBSD:** an rc.d script with `rc.subr`.
  - The service keeps the data directory and the settings of the interactive start: `<data dir>/<name>.env` (mode `0600`) with `PORT` / `LISTEN_ADDR`, the absolute `DB_PATH`, key and certificate files, proxies and every `WRM_*` variable.
  - **Newest binary in the folder:** a service start switches to the newest valid `wrm-pro-v<semver>-<os>-<arch>[.exe]` next to the binary (it must answer `-version` with the version in its name); the update dialog offers **Restart to v…** for it.
- **Self-update from GitHub releases** (`update.go`):
  - Daily and on-demand check of the releases of `update_repo` (default this project; `WRM_UPDATE_REPO`). New settings `update_check` (on; `WRM_UPDATE_CHECK=off` for air-gapped installations), `update_repo`, `update_proxy` (else `HTTPS_PROXY` / `HTTP_PROXY`). Only the repository path and a fixed User-Agent are sent.
  - **Version badge** *⬆ Update vX.Y.Z* in the top bar and on the sign-in page, with the release notes and a link to the release.
  - **One-click update** for administrators (new policy `self_update`, `off` / `admins`, default `admins`): download of the release file for this OS / architecture with progress, **SHA-256 verification against `SHA256SUMS.txt`** (refused when the file, its line or the hash is missing or different), a `-version` sanity check, an atomic replacement of the binary (Windows: the running `.exe` is renamed to `.old` and kept as the rollback copy on the next start), a restart through the service manager or in place, and a page that reconnects by itself.
  - **One-click rollback** to the previous binary (`<binary>.previous`).
  - Docker never replaces itself: the badge stays and the dialog shows the `docker pull` / `docker compose` commands.
  - Audit entries `system.update_check`, `system.update_started`, `system.update_downloaded`, `system.update_verified`, `system.update_installed`, `system.update_failed`, `system.update_restart`, `system.update_rollback`.
  - API `GET /api/update`, `POST /api/update/check`, `/apply`, `/rollback`, `/restart`; `/api/version` and `/api/auth/config` name an available update.
- **File manager from the terminal: here, / or home** (`termcwd.go`): the 📂 button of an SSH terminal is a menu with *Open here*, *Open /* and *Open home*. "Here" works without configuring OSC 7: WRM asks the server for the shell's working directory over a separate exec channel of the terminal's SSH connection (process table from `/proc` or `ps` on Linux and BSD, the terminal's foreground process first, directory from `/proc/<pid>/cwd`, `pwdx`, `procstat` or `lsof`). OSC 7 stays the fast path; when the directory cannot be found WRM says why and offers home or `/`. WebSocket control message `cwd`.
- Tests: `service_test.go` (golden service files for every OS in `testdata/service`, env file, version comparison, newest binary in the folder), `update_test.go` (fake GitHub releases server: success, rollback, checksum mismatch, missing checksums file or line, missing asset, wrong `-version`, policy, Docker detection, local binary), `termcwd_test.go` (the cwd lookup against the fake SSH host with a real shell on a PTY).

### Changed
- `main.go`: the server runs in `serve(stop)`, so the Windows service manager, signals and restarts share one shutdown path; the shutdown now waits for the HTTP server before closing the database.
- The README's systemd example passes `-service=systemd` and allows exit code 75 (restart requested by WRM).

### Fixed
- Tests: `TestGitDeployScheduledRestart` read the notifications as soon as the run showed *done*, but the run sends them a moment later, so it failed intermittently under load. It now waits for them.
- CI: the unit tests get a 20-minute timeout (the default 10 minutes was nearly reached on the shared runners).

## [11.6.1] — 2026-10-09 — File manager from the terminal's title bar

### Added
- **📂 in the title bar of SSH terminals** ([#24](https://github.com/vedranius/web-browser-RDM-public/issues/24)) opens the file manager of the same server, so you no longer have to find the connection in a long sidebar (and cannot pick the wrong server). If a file manager of that connection is already open, it is brought to the front instead of opening another one. Shown only for SSH connections (not for Telnet, serial or BMC consoles) and only with the *Browse & download files* right on shared connections.
- **The terminal's current directory:** when the remote shell reports its directory with the standard OSC 7 escape sequence (`file://host/path`), the file manager opens there, and an already open one moves there. Shells that do not report it open the home directory. Bash example for `~/.bashrc`: `PROMPT_COMMAND='printf "]7;file://%s%s\" "$HOSTNAME" "$PWD"'`.

### Fixed
- Tests: a test SSH server could get a port an earlier test server had used, and its new host key was then refused as a changed key (`TestStatusMonitor` failed intermittently). The test servers now forget the key remembered for their address when they start.
- CI: the Docker image job pulls the Dockerfile's base images from Google's Docker Hub mirror (`mirror.gcr.io`) first, with retries and Docker Hub as the fallback, because anonymous Docker Hub pulls from shared runners were refused with `429 Too Many Requests`.

## [11.6.0] — 2026-10-09 — Git: activity and deploy history per user and branch

### Added
- **Activity tab** in the Git workspace with three views (`static/git.js`): *Git activity*, *Deploy history* and *What is where*; every view has filters and a **CSV export** of what the filters show. English and Croatian; works at phone width (tables scroll inside their cards).
- **Git activity per service** (`git_activity.go`, `GET /api/git/activity`):
  - GitLab: project events with `action=pushed` (branch and tag pushes with the commit count and the range) and the commits of the listed branches; GitHub: the commits of the listed branches and, where the token allows it, the repository activity (`/activity`: pushes, force pushes, branch creation and deletion, merges); Gitea: the commits of the listed branches.
  - Branches: the chosen branch, or the service's, the target's, the default branch, `fallback_branches` and the branches of the environments' `allowed_refs` (at most 6). A commit on several listed branches is one item with its branches; a GitHub push by a login is attributed to the name seen on that login's commits.
  - Filters: branch, author (name, user name or e-mail, case-insensitive), dates (`since` / `until`, default the last 30 days, at most 366). Summaries **per author** (commits, pushes, branches, last activity) and **per branch** (commits, pushes, authors, last activity, link to the branch's commits). Links to the commit page of every commit and the compare page of every push range (GitLab `/-/commit/`, `/-/compare/`; GitHub and Gitea `/commit/`, `/compare/`).
  - **Paging and rate limits:** listings follow the provider's next links (`Link: rel="next"`, GitLab `X-Next-Page`, GitHub's activity cursors) up to 10 pages per listing, stop early when `RateLimit-Remaining` / `X-RateLimit-Remaining` reports 5 or fewer calls left, and stop at the first commit older than the range (servers that ignore `since`). HTTP 429 and 403 with no calls left become a note with the reset time (`Retry-After`, `RateLimit-Reset`, `X-RateLimit-Reset`); the listing is marked `truncated` / `rate_limited`.
  - Cached per user, source, service, branch and dates for 3 minutes (`refresh=1` reads again); the author filter and the summaries are computed from the cached listing.
  - `GET /api/git/activity/export.csv`.
- **Deploy history** (`git_where.go`): `GET /api/git/history/cell` reads `history.jsonl` of every destination of an environment (one request per service and environment, loaded lazily three at a time, policy `git_checks`), `GET /api/git/history/runs` lists the WRM runs (update, upgrade, rollback, install, transfer) of installations without environments (environment runs are left out: their destinations keep the history). Rows carry the action, result, who, branch, version, commit (linked), the version before, counts and the per-file lists. Filters: service, environment, server, who, branch, version or commit, action (`deploy`, `rollback`, `update`, `upgrade`, `install`, `transfer`), dates. Cells are cached for 2 minutes. `GET /api/git/history/export.csv` merges everything (the server parts only with `git_checks`).
- **What is where** (`git_where.go`): `GET /api/git/where/cell` per environment — per destination the branch (`state.json`, else `VERSION.md`'s *Grana/ref*; a tag falls back to the service's branch), commit, version, who and when, the deploy id, the lock, **commits behind the branch head** (`branchHead` + the compare API, one call per branch head and per distinct commit, cached for 2 minutes) with links to the commit, the branch and the compare page, and **drift**: destinations whose commit and version differ from the most common state of the environment are marked. `GET /api/git/where/installs` lists installations without environment from their last check (no SSH). `GET /api/git/where/export.csv`.
- **Gitea as a Git source** (`kind: "gitea"`, API base `<url>/api/v1`, `Authorization: token …`, paging with `limit`): projects, branches, tags, commits, the paginated recursive tree, blobs and compare work as with GitHub, so targets, comparisons, deploys and the activity work too. A .gitignore pull request is not available for Gitea (the helper says so; the download works).
- `GET /api/git/env/cell` also returns `ref_md`, `user_md` and `updated_md` from `VERSION.md`.
- Tests: `git_activity_test.go` (fake GitLab, GitHub and Gitea: paging over `X-Next-Page`, `Link` headers and cursors, tracked branches, deduplicated commits, branch / author / date filters, servers that ignore `since`, author and branch summaries, links, cache and refresh, few calls left, HTTP 429, CSV header, byte order mark, escaping and formula neutralisation) and `git_where_test.go` (history merged from two destinations on two connections with WRM runs, filters, cache and refresh, CSV with file lists, the `git_checks` policy; commits behind the branch head, drift, installations without environment, CSV); `TestGitTargets` also runs against a fake Gitea.

## [11.5.0] — 2026-10-09 — Git: environments, deploy plans and safe deploys

### Added
- **Environments per service** (catalog `apps[].environments`, `git_env.go`; optional — catalogs and installations without environments work as before):
  - Ordered **destinations** `{server, path}` (`server` = the name of an SSH connection; paths checked like install directories) and per-environment rules: **`confirm`** (type the environment name; always for `prod`, `production`, `prd`, `live`), **`allowed_refs`** (`refs/heads/main`, `refs/tags/v*`; a pattern without `refs/` matches the short name), extra **`ignore`** patterns, an optional **`post_deploy`** command (runs in the app directory only when chosen for a run), **`keep_backups`** (1–50, default 5) and an optional **`state_dir`**.
  - Validation: two destinations on one server where one app path lies inside the other are rejected unless the outer service's excludes / environment ignores cover the inner path; a state directory inside any app path is rejected; one path cannot belong to two services.
- **Deploy plan** (`POST /api/git/env/plan`): per destination one scan over SSH (hash with CR removed, number of CRs, symlinks, unreadable files, `VERSION.md`, `state.json`, the lock) compared with the target or another ref: `new`, `changed` (`local` when it matches no version of the repository, else how many versions behind), **`eol`** (*same (CRLF/LF)*: only the line endings differ — counted separately and sent, which normalises them), `same`, `removed` (in the repository at the deployed commit, not any more; deleted only on request), `extra`, `protected`, `ignored` (with the pattern). Type changes (a directory that becomes a file or back) are listed with the server files that must be deleted; a symlink that would be replaced, files changed by hand, a missing path (the first deploy creates it and its parents) and a lock are warnings. Each destination plan has a **fingerprint**; plans live in memory for 2 hours and are **applied once**.
- **Environment deploy runs** (`git_env_run.go`; `POST /api/git/runs` with `env`): kind `update` (or `upgrade` for another ref), the destinations in order, stopping at the first failure. Per destination: a **server-side mkdir lock** with an owner file (deploy id, WRM user, WRM host, server time), the **plan computed again under the lock** (another fingerprint stops the deploy before anything is written), the selection (minus per-run exclusions; deletes only when chosen), one **tar stream** into `<path>/.wrm-incoming-<id>` verified by hash, a **backup** of replaced and deleted files to `<state>/<deploy id>/`, deletes and renames (mode and owner of replaced files kept; directories emptied by deletes removed and recorded with mode and owner), checks, automatic restore on failure, the **manifest** `deploys/<id>.json`, **`state.json`** (`current`, `previous`), the `updates.jsonl` line, `post_deploy` when chosen, a **DEPLOY entry in `history.jsonl`** (the previous state and the new / changed / deleted / excluded files, at most 500 per kind, with the real counts) and pruning of older backups. Only the deploy's **own lock** is released (its id must be in the owner file).
- **Dry run** for deploys and rollbacks: the exact options of the real run, no lock, nothing written, no typed confirmation; the run log lists what would happen. No notifications for dry runs.
- **Failure handling:** the transfer timeout is at least 1 hour; an **interrupted transfer** is recorded as partial (in the run and in `history.jsonl`) with the files that had arrived (removed again) and writes no new state; a **failed `post_deploy`** is recorded with a note (the files are on the server, the new state is current) and the remaining destinations are not started.
- **Rollback per deploy id** (`kind: rollback` with `env.deploy_id`, chosen destinations, default all, **in reverse destination order**): under the lock it checks that the deploy is still the latest there and that its backup and manifest exist; files the deploy added are **moved** to `<state>/backups/rollback-<id>/`, the current versions of changed files are kept there too, backed-up and deleted files come back atomically, removed directories are re-created with their mode and owner. **Nothing is done through a symlink**: such items are skipped and the rollback is incomplete (state unchanged; it can be repeated). Then `post_deploy` when chosen, the stored `previous` becomes current, and a **ROLLBACK** entry with `rolled_back=<id>` is written. The last 5 rollback backups are kept.
- **Stale locks:** older than max(30 minutes, the transfer timeout) by the server's clock; removed only after a confirmation in the UI (`POST /api/git/env/unlock`) by one server command that checks the owner id and the age again. Audit `git.lock_removed`.
- **Per-run exclusions** are remembered per environment with who and when (table `git_env_exclusions`) and pre-unticked on the next compare; `DELETE /api/git/env/exclusions` clears them. **Permanent exclude** (`POST /api/git/env/exclude`, scope `service` = the catalog's excludes, `env` = the environment's ignore list) writes an anchored pattern with glob characters escaped, unless an existing pattern already covers the file. Audit `git.exclude_added`.
- **Overview by environment** (`GET /api/git/env/overview`, `GET /api/git/env/cell` — one request per cell, loaded lazily): per destination version, commit, who / when, commits behind the target, the lock; a drift warning when the servers of one environment differ.
- **History** (`GET /api/git/env/history`): `history.jsonl` of every destination, one row per destination, newest first, with the current deploy of each destination.
- **Access doctor** (`POST /api/git/env/doctor`): SSH, a clean non-interactive shell, the SSH user (a warning for root), the app directory (OK when a missing path's nearest existing parent is writable), the state directory, unreadable subdirectories, signs of another deploy method (`.git`, `.svn`, `.hg`, `releases` / `current`, a symlinked path), a public web root, `sha256sum` / `rsync` / `tar` with versions, the lock.
- UI: a new **Environments** tab in the Git workspace (lazy cells, ✎ editor, ▶ Deploy with the plan, per-file checkboxes, *⊘ service* / *⊘ environment*, options, dry run, typed confirmation, *Back to the plan*; 🕘 History with expandable file lists and *Roll back…*; 🩺 Doctor). Run details show the deploy id, dry-run badge, partial transfers, skipped symlinks, `post_deploy` and notes; English and Croatian.
- Tests: `git_env_test.go` (plans with CRLF-only files, dry run, typed confirmation, one-shot plans, fingerprint mismatch, lock contention, stale lock, releasing only one's own lock, remembered and permanent exclusions with escaping, `allowed_refs`, nested-path and state-directory validation, type changes, partial transfer, `post_deploy` failure, rollback with moved-aside files, skipped symlinks, re-created directories and kept backups, doctor, drift) on the fake SSH host and the fake GitLab.

### Changed
- Exclude / ignore / protected patterns that start with `/` are **anchored**: they match the whole relative path only.
- The backup list of the per-installation *Rollback…* skips the `backups` and `deploys` directories of the environment state.
- `PUT /api/git/catalog/apps/{name}` keeps the environments of a service when the request does not send `environments`.

## [11.4.1] — 2026-10-09 — Clipboard history per user

### Fixed
- **The clipboard history leaked between accounts on the same browser** ([#30](https://github.com/vedranius/web-browser-RDM-public/issues/30)). The *Clipboard* panel stored its history in one browser-wide `localStorage` key, so after signing out and signing in as another user, the previous user's copied texts were still listed. The history is now stored per user (`wrm_clipboard_v9:u<user id>`), signing out removes the signed-in user's history from the browser, and the old browser-wide key is deleted on the next sign-in (it cannot be attributed to a user).

## [11.4.0] — 2026-10-09 — Git: every file of an installation, partial and incremental checks

### Added
- **Every file of an installation** (`git_files.go`, the details of an installation):
  - `GET /api/git/installs/{id}/files` lists every file of the server folder (one `find` over the folder with POSIX tools, `stat -c` / `stat -f` for size and time, hashes as in checks; `.git`, `.deploy-bak`, `node_modules`, `__pycache__`, virtual environments and the catalog's `ignore_dirs` pruned; backup-looking paths skipped; at most 10 000 entries, then *truncated*) and every file of the repository at the target ref below the service's subdirectory (the cached tree of the target commit; targets now keep the full commit, `commit_full`).
  - Per file: kind, size, modification time, on server / in Git / tracked, a **state** (`ok` / `old` / `modified` for tracked files; `same` / `differs` / `unknown` for repository files the catalog does not track; `extra`, `missing`, `protected`, `symlink`, `unreadable`) and a **reason** with the matching pattern (`tracked`, `excluded`, `not_included`, `protected`, `extra`, `tool`, `compiled`, `not_tracked`, `no_target`). Untracked repository files are compared through the blob cache, fetching at most 200 unknown blobs per listing.
  - Symlinks are listed with their target and never followed (an *outside* flag when they point out of the installation); unreadable files and directories are shown as such.
  - `GET /api/git/installs/{id}/file?path=&side=server|git` opens one file (view only, up to ~1.9 MB, binary detected by NUL bytes, otherwise the size and hash). The server side never follows a symlink and refuses paths that lead out of the installation (`pwd -P` check); paths are always shell-quoted. Audit `git.file_viewed`.
  - `GET /api/git/installs/{id}/diff` works for **any file in the repository at the target**, including files the catalog excludes or does not include (`informational: true`, with the reason and pattern), and files missing on the server; binary or large files are compared by hash (`same`). Protected files are still not compared.
  - `GET /api/git/installs/{id}/commits`: the commits between the commit in `VERSION.md` (or its version) and the target, newest first, with the count (GitLab `repository/compare`, GitHub `compare/a...b`).
  - UI: filters *All / Differing / Tracked only / Not tracked*, search, *Open* (server or Git side) and *Diff* per file, unified and side-by-side diff, the informational label, *Commits behind* with the list.
- **Check jobs** (`git_jobs.go`): `POST /api/git/check/jobs` with `install_ids`, `conn_ids`, `all`, `discover`, `refresh`, `stale_minutes` or `only_never`; `GET /api/git/check/jobs/current?since=N` returns the job with every installation's state (queued / running / done / error / cancelled) and the installations finished after `N`; `POST /api/git/check/jobs/current/cancel` skips the queued installations and aborts running scans without saving them. Each installation is scanned and saved on its own; concurrency is bounded per server and overall by the new settings **`git_check_per_server`** (2) and **`git_check_parallel`** (8; also used by periodic checks). One check at a time per user, as before. Audit `git.checked` (with the job) and `git.check_cancelled`.
- UI: overview filters by **service** and **server** (the search also matches host and environment); checkboxes per installation, server row and service column; *Check selected*, *Check visible*, *Check this cell*, *Check only stale* (never checked, older than 1 hour / 24 hours / 7 days) and *Cancel*; a spinner per queued or running cell; "checked X ago" and the last good result on every cell; the same selection and buttons on the *Installations* tab. *Check now* runs as a job too.
- Tests: `git_files_test.go` (the file list with reasons and patterns, an excluded file that is diffable, CRLF, a file only in Git, symlinks inside and outside, an unreadable file, binary files, quoting, commits, other users — against the fake GitLab and GitHub and the fake SSH host; check jobs: streaming, a partial check that keeps other results, stale and never-checked selections, the per-server and overall limits, cancel, an unreachable server that keeps the last good result, policies; the restore of set-aside Git sources).

### Changed
- A failed check of an installation keeps the files and counts of the last good result; the new columns `git_installs.last_ok_at` / `last_ok_state` remember it.
- Installations carry the connection's host (`host`).

### Fixed
- Upgrading a database from v11.2.0 or earlier to v11.3.0 set the `git_sources` table aside (as `git_sources_old_<time>`) instead of adding its new columns, so Git sources were lost. Columns are now added in place before the table check, and the sources of a set-aside table are restored once when `git_sources` is still empty.

## [11.3.0] — 2026-10-09 — Git: .gitignore helper and optional CI integration (phases 4–5)

### Added
- **.gitignore helper** (`git_gitignore.go`, a new *.gitignore* tab in the Git workspace) per service:
  - **Candidates:** files in state *extra* from the latest checks with their **size** and the **servers** they were seen on, and a suggested pattern (known directories such as `logs/`, known extensions such as `*.log`, or the anchored file); **standard patterns** per stack (Python, Node, Go, Java, Docker, IDE), pre-selected when the repository tree shows the stack; the catalog's **protected globs**; more patterns by hand.
  - The repository's **current `.gitignore`** (in the service's subdirectory) read through the API at the head of the service's branch.
  - **Warnings** about committed secret-looking files (`.env`, `*.pem`, `*.key`, `*credentials*`, `*secret*`, `id_rsa*`, …) and files matching the protected globs, with the advice to commit a `.example` template instead (`config.example.ini`, `.env.example`).
  - The service's catalog **exclude / protected lists** edited on the same screen.
  - **Preview** as a diff against the current file (only new patterns, under a dated comment, line endings kept) and a **download** by default.
  - **Merge request (GitLab) / pull request (GitHub)** on a new branch `wrm/gitignore-<service>-<time>` **only when chosen explicitly**, with a confirmation that names the repository (its name is typed and checked by the server). It needs an optional **write token per Git source** (encrypted, used only for this). Policy **`git_gitignore_mr`** (administrators by default, `WRM_GIT_GITIGNORE_MR`, *Admin → Policies*); `mePayload` flag `git_gitignore_mr`. Audit **`git.gitignore_mr`**.
- **Optional CI integration** (`git_ci.go`; all opt-in, WRM works without any CI):
  - **Incoming webhook per Git source** (`POST /api/hooks/git/<id>`, no session, outside the CSRF check): GitLab push / tag / release events (`X-Gitlab-Token`), GitHub push / release events (HMAC `X-Hub-Signature-256`, `ping` answered), and a generic POST (`X-WRM-Token`, or `X-WRM-Signature` over `<timestamp>.<body>` with `X-WRM-Timestamp` within 5 minutes). It queues an **immediate check** of the affected services (targets refreshed, installations compared, notifications as for periodic checks); deliveries during a check are merged. **Rate-limited** (30 per minute per hook and per client address), **replay protection** by delivery ID (`X-GitHub-Delivery`, `X-Gitlab-Event-UUID` / `Idempotency-Key`, `X-WRM-Delivery`, the generic signature), audit `git.webhook`, `git.webhook_rejected`, `git.webhook_enabled`, `git.webhook_disabled`. The secret is shown once and stored encrypted.
  - **Bundles from CI artifacts** (table `git_feeds`): a URL (GitLab job artifacts API, Jenkins artifact URL, any HTTPS URL) with an optional auth header (encrypted; `Basic user:token` is encoded), fetched by hand or every N minutes by the Git scheduler, imported as an offline bundle when it changed (the feed keeps its newest bundle). Audit `git.bundle_fetched`, `git.bundle_fetch_failed`, `git.feed_added`, `git.feed_changed`, `git.feed_deleted`.
  - **Deploy method "CI pipeline" per service** (table `git_pipelines`, the service's *Edit* dialog, policy `git_update`): *Update* / *Upgrade* trigger a **Jenkins** job (`buildWithParameters` with user + API token or the job's trigger token; queue item and build followed) or a **GitLab pipeline** (trigger token; status read with the source's read token) with `server`, `install_path` and `version`. Same plan, confirmation, policies and audit as a normal update (`git.update` / `git.upgrade` with `via: ci`, link, result); the run history shows the CI status and a link. Audit `git.pipeline_saved`, `git.pipeline_deleted`.
- API: `GET /api/git/gitignore/{app}`, `POST …/preview`, `…/download`, `…/mr`; `POST|DELETE /api/git/sources/{id}/hook`; `POST /api/git/feeds`, `PUT|DELETE /api/git/feeds/{id}`, `POST /api/git/feeds/{id}/fetch`; `PUT|DELETE /api/git/pipelines/{app}`; `POST /api/hooks/git/{hook_id}`. Git sources take `write_token`; the workspace state lists `feeds` and `pipelines` (no secrets).
- Tests: `git_gitignore_test.go` (candidates from a check on the fake SSH host, warnings, preview, download, merge request only with a write token, the explicit request and the typed repository — fake GitLab — and a pull request on the fake GitHub, policy), `git_ci_test.go` (webhook tokens, signatures, rejections, replays and rate limit; artifact feed import, unchanged, error and schedule; Jenkins job and GitLab pipeline runs, failure, policy).

### Changed
- Checks record the **size** of files found only on servers (`wc -c` in the hashing script).
- Write calls to the Git API share the error handling of read calls (`gitProvider.do`).
- The roadmap is done: `ROADMAP.md` keeps a short note for new ideas.

## [11.2.0] — 2026-10-09 — Git: new servers, install and transfer (phase 3)

### Added
- **Install wizard** in the Git workspace (*Installations → Install…*, `git_provision.go`, `git_template.go`): install services on **any SSH connection** into a chosen directory.
  - **Services and versions:** each service at its target (as in the catalog), another branch or tag (Git API) or from an imported **offline bundle** (`ref: "bundle:<source id>"`). **Target directory** per service, suggested from the server roots; system directories are refused.
  - **Pre-checks** on the target (`precheckDirs`): free disk space, a writable directory (or nearest existing parent), `tar`, the `python3` / `node` versions when the service has such files, and an **existing installation** — refused unless the overwrite is confirmed (typed server name), then the replaced files are backed up to `.deploy-bak/`.
  - **Per-host files:** protected files are never taken from the repository. Each is filled **from a template** of the repository (`<name>.example`, `.sample`, `.template`, `.tmpl`, `.tpl`, `.dist`, `.default`, `settings.example.py` → `settings.py`, or the protected file itself; placeholders `{{ name }}`, `${NAME}` / `${NAME:-default}`, `__NAME__`, `@NAME@`, `<NAME>` and `key = value` / `key: value` lines become form fields, INI keys as `section.key`), **copied** from another installation of the same service, **typed**, or left out. Field values can come from the **vault** (password or user name, only for servers the credential's host list allows). Filled files get mode `640`. Typed values and contents are **not stored** with the run.
  - **Writing:** the files travel as one tar stream into a staging directory inside the target, are verified by hash and renamed into place; language checks and the custom check run; any failure rolls back. Then `VERSION.md` and the `updates.jsonl` line, as an update writes them, and the installation is registered (as added by hand) and compared.
  - **Optional unit** (opt-in, with a warning): a systemd unit (`User=`, `WorkingDirectory=`, `ExecStart=`, `daemon-reload`, optional `enable`) or a supervisor program (`supervisorctl reread`), written as root or with `sudo -n`, never over an existing file. **Optional start** afterwards (policy `git_restart`) with the health check of v11.1.
- **Transfer wizard** (*Transfer…* for an installation): copies an installation from server A to server B (or another directory) **with its per-host configuration**, but without logs, `.deploy-bak`, caches, the catalog's `ignore_dirs`, backup-looking paths and the usual prunes (`.git`, `node_modules`, virtual environments). The wizard lists what stays behind. The files stream from A to B through WRM (`tar -c` → `tar -x`, nothing on WRM's disk) with the same pre-checks, overwrite confirmation, backup, verification, checks and rollback; `VERSION.md` gets the new host and user.
- **Policies** `git_install` and `git_transfer` (administrators by default, changeable in *Admin → Policies*, `WRM_GIT_INSTALL` / `WRM_GIT_TRANSFER`); `mePayload` flags `git_install`, `git_transfer`; the workspace state's `deploy` map has `install` and `transfer`.
- **Audit** `git.install` and `git.transfer` per installation (result, files, backup, versions, source, the new installation). Installs and transfers send the run notifications (`git.deploy_started`, `git.deploy_done`, `git.deploy_failed`) with the kind *install* / *transfer*.
- API: `POST /api/git/provision/prepare` (targets, per-host slots with template fields, server roots, pre-checks; or the source files and exclusions of a transfer); `POST /api/git/runs` takes `kind: "install" | "transfer"` with `provision`.
- Tests: `git_provision_test.go` (templates, exclusions, directories, units; install from the fake GitLab with a vault value, a typed file, a systemd unit and a start; refused and confirmed overwrite with backup; install from a bundle with a copied per-host file; transfer between two fake SSH hosts with exclusions and a supervisor program; policies).

### Changed
- Runs carry the source of a transfer (`source_conn_name`, `source_path`) and the installation an install created (`install_id`).

## [11.1.0] — 2026-10-09 — Git: update, upgrade, rollback, restarts (phase 2)

### Added
- **Deploying from the Git workspace** (`git_deploy.go`, `git_runs.go`, new tables `git_runs` and `git_pending_restarts`): *Update*, *Upgrade…*, *Rollback…*, *Restart…* and *Stamp* on the *Installations* tab (for the ticked rows) and in the details of an installation. Everything runs over WRM's SSH connections (jump hosts, vault credentials, proxies) with POSIX tools.
  - **Update** brings an installation to the newest version of the ref it follows; **Upgrade** switches it to another branch or tag (`main`, `tag:v2`) with an extra warning and a summary of the changes (files to change, new, changed locally, no longer in the target); an option makes the new ref the services' ref override. **Rollback** restores a chosen `.deploy-bak` backup. **Stamp** writes `VERSION.md` where an installation is up to date and the file is missing (or overwrites it when forced).
  - **Plan first** (`POST /api/git/plan`): the files of each installation with their state. Default selection: *old* + *missing*. Files changed by hand are written only when ticked explicitly (with a warning); protected files never.
  - **Steps per installation:** a fresh scan (a file changed since the check stops the run), a **dangling-import check** for Python (a `from mod import name` in another file of the installation whose name the new `mod.py` no longer defines; top-level `def` / `class` / assignments / imports, star imports and module `__getattr__` disable it; can be skipped per run), a **backup** to `<install>/.deploy-bak/<bundle id or wrm-YYYYMMDD-HHMM>-<YYYYMMDD-HHMMSS>/<rel>`, **atomic writes** (a temporary file in the same directory copied from the old file, so mode and owner stay, then a rename; the existing line endings are kept, new files follow most files of the installation; the written content is verified by hash), **checks** (`python3 -m py_compile` with the `.pyc` files kept out of the installation, `node --check`, `sh -n` / `bash -n`, or a custom command per service that is remembered), an **automatic rollback** on any failure (files restored, new files and directories removed, the backup dropped), then **`VERSION.md`** and a line in **`updates.jsonl`**.
  - **Compatibility with file-based deploy tools:** `VERSION.md` (Croatian labels, padded per-file table sorted by path, `(per-host)` for protected files) and `updates.jsonl` (one line, sorted keys, Python `json.dumps` style) in the first writable of `/var/log/deploytool/updates.jsonl`, `<install>/.deploy-bak/updates.jsonl` and `/tmp/deploytool-updates.jsonl`. Rollback reads which files a backup holds from WRM's run history or the `updates.jsonl` line; a file that did not exist before is deleted.
  - **Rolling** over several installations, stopping at the first failure; **live progress** per installation and step; *Stop after the current server*.
  - **Double confirmation:** a summary, and for production installations (tag `env:prod` / `prod` or a *prod* environment directory) the server name must be typed — checked again by the server.
  - **Scheduling into maintenance windows:** updates, upgrades and rollbacks run now or at a chosen time. Scheduled runs are stored, survive a WRM restart, can be cancelled, and are skipped when WRM was down past `git_schedule_grace_minutes` (30). A run interrupted by a WRM stop is marked *interrupted*.
  - **Service restart (opt-in, off by default):** the systemd / supervisor units found by the check. Per run: do not restart (the installation shows *restart pending*), restart right after a successful update, at a chosen time, or after a delay. A warning names the units and servers. Scheduled restarts are stored runs too (skipped if the update failed) and are followed by a **health check** (`systemctl is-active`, `supervisorctl status`). `sudo -n` is used when the SSH user is not root and may use it.
  - **Runs tab:** history and scheduled runs with their installations, versions and states; details with every step.
  - **Notifications** (new events): `git.deploy_started`, `git.deploy_done`, `git.deploy_failed` (failed or rolled back), `git.restart_scheduled`, `git.restart_done` (with the health check) and `git.job_upcoming` (15 minutes before a scheduled run).
  - **Policies** (administrators by default, changeable in *Admin → Policies*): `git_update` (also *Stamp*), `git_upgrade`, `git_rollback`, `git_restart`; `git_schedule_grace_minutes`. `mePayload` flags `git_update`, `git_upgrade`, `git_rollback`, `git_restart`.
  - **Audit:** `git.update`, `git.upgrade`, `git.rollback`, `git.restart`, `git.stamp` (one entry per installation with the result, files, backup and versions), `git.run_scheduled`, `git.run_cancelled`, `git.run_skipped`.
  - API: `POST /api/git/plan`, `GET /api/git/installs/{id}/backups`, `GET|POST /api/git/runs`, `GET /api/git/runs/{id}`, `POST /api/git/runs/{id}/cancel`; live update event `git_run_changed`.
- Tests: `git_deploy_test.go` (formats of `VERSION.md` and `updates.jsonl`, dangling imports; against the fake SSH host: update with CRLF, mode and protected files kept, production confirmation, stamp, rollback, failed check → automatic rollback, dangling import, ticked modified files, policies; scheduled restart with notices, health check, cancel and grace period).

### Changed
- The comparison of one installation is shared by checks and runs (`evalInstall`); installations carry `restart_pending`.

## [11.0.0] — 2026-10-09 — Git workspace: compare services (phase 1)

### Added
- **Git workspace** (`git.go`, `git_source.go`, `git_bundle.go`, `git_scan.go`, `git_monitor.go`, `/api/git`): a full-screen workspace opened from the **⎇ Git** button in the top bar. Its code (`static/git.js`) loads only when it is opened. Tabs *Overview*, *Services*, *Installations* and *Settings*. **Read-only on servers** in this version: nothing is updated, installed or restarted.
  - **Sources:** GitLab API v4 and GitHub REST (cloud or self-hosted, groups / organisations with subgroups) with a read-only token, encrypted at rest and never sent to the browser. Self-signed Git servers are pinned on first use. One recursive tree listing per commit (cached forever) gives every file's blob ID; file contents are fetched only for blobs not seen before and cached by blob ID (new tables `git_sources`, `git_trees`, `git_blobs`).
  - **Offline bundles:** import a `.tar.gz` (`<name>/bundle.json` + `payload/<app>/<rel>`, the format of file-based deploy tools; `deploytool.py` and `README.txt` are ignored) when WRM cannot reach the Git server, with its age and source; protected files of the payload are never used. **Export** writes the same format (`bundle.json` with indent 1 and sorted keys, payload without protected files) for servers that only a file-based tool can reach.
  - **Service catalog:** project, ref (`tag:latest`, `tag:vX` or a branch), branch, tag filter, subdirectory = installation root, include / exclude globs, **protected** per-host files, fingerprint files, install hints and kind (app, library, tool). **Suggestion from the repository tree** (subdirectory, fingerprint, protected and exclude globs, kind). Import (replace or merge) and export as catalog JSON. Services of imported bundles are used even when the catalog does not list them.
  - **Refs:** branch-aware tags (only tags whose commit is on the branch count; `tag:latest` falls back to the branch head with a warning), numeric version sort (`v1.10` > `v1.9`), fallback branches, and a ref choice per run: as in the catalog, one branch for all, each project's default branch, or per service.
  - **Discovery over SSH:** one `find` per server over the configured roots (depth 3) recognises installations by their fingerprint files (or install hints), skips copies and backups (`*_BKP`, `backup`, `.deploy-bak`, `kopija`, … as path segments; configurable) and derives an environment label from the path (`/srv/scripts/test/App` → `test`, `App_prod` → `prod`). Installations can also be added by hand.
  - **File-level comparison:** the server hashes its files with POSIX tools (`tr -d '
' < f | sha256sum`, no Python); WRM compares them with the target and with the **history of every file** (the earlier tags of the branch). File states *ok*, *old* (*n behind*), *modified*, *missing*, *extra*, *protected*; installation states *needs update*, *review*, *up to date*. Details show the version from `VERSION.md`, the systemd / supervisor units that mention the directory, the files and a coloured **diff** (server → target).
  - **Overview:** targets per service (version, latest tag, source, warnings) and a servers × services matrix with filters (state, environment, folder, tag, text).
  - **Periodic checks** while WRM runs (per user, opt-in, every `git_check_interval_minutes`): they never change anything and notify through the notifications module — new events **`git.new_version`**, **`git.drift`** (files changed by hand) and **`git.unreachable`**, one digest per round.
  - Policies `git_enabled` (hides the workspace completely), `git_checks` (who may run checks: everyone by default), `git_check_interval_minutes` (60, 0 = off) and `git_backup_words`; `mePayload` flags `git` and `git_checks`.
  - Audit events `git.source_added`, `git.source_changed`, `git.source_deleted`, `git.catalog_saved`, `git.service_saved`, `git.settings_changed`, `git.bundle_imported`, `git.bundle_exported`, `git.checked`, `git.install_added`, `git.diff_viewed`.
- `tools/check-ui.js` also checks `static/git.js` (syntax and translation keys).
- Tests: `git_test.go` (fake GitLab and GitHub servers: targets, branch-aware tags, fallbacks, blob cache, suggestion, tokens; bundle export / import round trip and unsafe archives; catalog import / export; discovery, comparison, `VERSION.md`, units, diff and notifications against a fake SSH host; policies and ownership).

## [10.10.0] — 2026-10-08 — folder bookmarks

### Added
- **Folder bookmarks** (`bookmarks.go`, `/api/bookmarks`, new table `bookmarks`): named remote directories with an optional colour and note, for **one connection**, the connections of **a folder**, the connections with **a tag**, or **all SSH / SFTP / FTP connections** (global).
  - **File manager:** a ★ button next to the path bar with *Bookmark this directory…*, the bookmarks of the connection and *Manage bookmarks…*. A bookmark whose directory is missing on the server gives a clear message and keeps the current folder open.
  - **Terminal:** ★ in the window's title bar and the bookmarks in the Ctrl+Shift+Space picker type `cd -- '<path>'` (shell-quoted on the server; a leading `~/` stays unquoted so the shell expands it). In a broadcast group, 📣 next to a bookmark sends the `cd` to every terminal, each resolved for its own connection (`POST /api/bookmarks/resolve`).
  - **Path variables** filled in by the server per connection: `~`, `$USER` / `${USER}` / `{user}`, `{host}`, `{name}` — e.g. `/opt/app/servers/{name}/downloads`.
  - **Start directory:** a bookmark can be the start directory of its connections. The file manager opens there; a terminal types the `cd` on connect (also after a reconnect), before the run-on-connect snippets. The most specific one wins (connection, tag, folder, global). *★ Start directory…* in the context menu of a connection and a folder.
  - **Management:** rename, reorder, move between scopes, delete. Global bookmarks can be **shared with share members** (read-only, `GET /api/bookmarks?conn=…&share_token=…`).
  - **Import of WinSCP bookmarks:** *Manage bookmarks → Import WinSCP.ini* (`POST /api/bookmarks/import-winscp`) reads the `[Configuration\Bookmarks\Remote\…]` sections as global bookmarks; existing ones are skipped.
  - Bookmarks are part of the configuration export and import (folders and connections are mapped), copied with *Duplicate*, and removed with their connection, folder or user.
  - Audit events `bookmark.created`, `bookmark.updated`, `bookmark.deleted`, `bookmark.imported`; live update event `bookmarks_changed`.
- The file manager opens `~/…` paths below the home directory (SFTP) or the login directory (FTP).
- Tests: `bookmarks_test.go` (scopes, ownership, validation, variables, `cd` quoting, reorder, duplicate / delete, export / import, share access, WinSCP.ini, start directory on connect).

## [10.9.1] — 2026-10-08 — PuTTY session import

### Added
- **Import from PuTTY** (*Settings → Data*, `POST /api/config/import/putty`, `putty.go`): a registry export (`.reg`, UTF-16 LE with a BOM as written by regedit, or UTF-8) of `HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions`.
  - URL-encoded session names are decoded (`My%20Server`); `HostName` (also `user@host`), `PortNumber`, `UserName` and `Protocol` are imported into the folder *PuTTY*. *Default Settings* is not imported but supplies the defaults of the other sessions.
  - SSH and Telnet sessions become connections; raw, rlogin and serial sessions are listed as skipped. `PublicKeyFile` gives a note (convert the `.ppk` with PuTTYgen and add the key).
  - **Proxies:** SOCKS4 / SOCKS5 / HTTP settings (`ProxyMethod`, `ProxyHost`, `ProxyPort`, `ProxyUsername`, `ProxyPassword`, `ProxyDNS`) become saved proxies linked to the connections. One proxy per distinct setting; an identical proxy the user already owns is reused, so importing again creates none. PuTTY's *SSH proxy* becomes the jump host (by name); Telnet and local-command proxies get a note. The policy `proxies` applies.
  - **With mRemoteNG:** connections whose `PuttySession` (also inherited) names an imported PuTTY session get its proxy, whichever file is imported first (new table `putty_sessions`, new column `connections.putty_session`).
  - The import result and the audit event `config.imported` also count `proxies` and `proxy_links`.
- Tests: `putty_test.go` (UTF-16 and UTF-8 files, defaults, proxies and their reuse, SSH proxy → jump host, mRemoteNG linking in both orders).

## [10.9.0] — 2026-10-06 — proxies, folder defaults, notifications

### Added
- **Saved proxies** (`proxy.go`, *🔑 SSH keys & credentials → 🌐 Proxies*, `/api/proxies`): SOCKS5 with an optional user name and password (RFC 1929) and *DNS at the proxy*, SOCKS4 / SOCKS4a, HTTP CONNECT with Basic authentication, and the type **WRM SOCKS tunnel of a connection** (a dynamic tunnel that WRM starts when needed and stops after 30 minutes without traffic).
  - The login is encrypted or a vault credential and never sent to the browser; proxies are shared like credentials (grants, everybody) without revealing it.
  - A **Proxy** field in the connection dialog next to *Connect via (jump host)*, with *＋ New proxy…* and the route of the connection.
  - **Every TCP path goes through it:** the SSH hops in `dialSSH` (terminal, SFTP, search, transfers, tunnels, key deploy, rotation, network tools from a server), FTP/FTPS (control and data connections), the local relay of RDP / VNC / Telnet, web interfaces, live status and *Check now*, Redfish, *Test connection*.
  - **Proxy + jump host:** the proxy is reached through the jump hosts; jump hosts can have proxies themselves. The route is shown and audited, e.g. `bastion → socks5://10.1.1.1:1080 → app-01` (sidebar, dialog, terminal, *Sessions & recordings*, audit details).
  - Errors tell proxy and target apart: proxy unreachable, authentication required / failed, SOCKS5 and SOCKS4 reply codes, HTTP status (`407`, `502`, …).
  - IPMI and Serial-over-LAN (UDP) through a proxy are refused with a clear message.
  - Policy `proxies` (`all` / `admins` / `off`): who may define proxies. Audit events `proxy.created`, `proxy.updated`, `proxy.deleted`, `proxy.granted`, `proxy.grant_revoked`, `proxy.tested`.
  - Export lists the user's proxies (passwords only with secrets) and names them in connections (`proxy_ref`); import creates missing ones and links by name. *Duplicate* keeps the proxy.
  - **Docker:** `docker-compose.yml` maps `host.docker.internal` to the Docker host (`extra_hosts`); WRM warns when a proxy at 127.0.0.1 is saved while it runs in a container (`/.dockerenv`).
- **Folder defaults:** a folder can carry a default jump host and a default proxy (*Folder settings…* in the folder's context menu, `PUT /api/folders/{id}`). Its connections, also new ones, inherit them unless they choose their own (*no jump host / no proxy (not the folder's)*). The connection dialog shows the inherited value (*— as the folder: bastion —*), the tree shows ⤳ after the folder name. Export and import keep them. Audit event `folder.updated`.
- **Notifications module** (`notify.go`):
  - channels configured by administrators (*Admin panel → Notifications*): SMTP e-mail (STARTTLS / TLS), Telegram, Slack / Mattermost / Rocket.Chat (incoming webhooks), Microsoft Teams (Workflows webhook, Adaptive Card), Discord, ntfy, Gotify, Pushover and a generic JSON webhook signed with `X-WRM-Signature: sha256=HMAC-SHA256`; secrets encrypted and never returned; **Send test** per channel; last delivery and last error;
  - users subscribe per event and channel (*Settings → Notifications*), optionally with their own recipient (e-mail, Telegram chat, ntfy topic, Pushover key), and set **quiet hours** in their time zone;
  - one **digest** per user and channel for everything of one check round, at most one message per `notify_min_interval_seconds`; waiting messages are stored and retried with backoff; texts in English or Croatian;
  - first events: a server went down / is up again (live status; owner only, monitoring opt-out respected) and credential rotation due / incomplete;
  - policies `notifications_enabled` and `notify_min_interval_seconds`; audit events `admin.notify_channel_created` / `_updated` / `_deleted` / `_tested`, `notify.settings_changed`, `notify.tested`.
- Tests: `proxy_test.go` (in-process SOCKS5 and HTTP CONNECT proxies with and without authentication for terminal, SFTP, status, jump host + proxy, web interface, desktop relay, WRM tunnel proxy; errors, policy, sharing, Docker warning; folder defaults) and `notify_test.go` (fake HTTP endpoints and a fake SMTP server; digests, rate limit, quiet hours, retries, events).

### Fixed
- **FTP / FTPS behind a jump host** (and now through a proxy): EPSV data connections went to the address the library took from the control connection (the jump host channel or the proxy) instead of the FTP server, and FTPS data connections were not encrypted after `PROT P`. Both are fixed (`routedFTPDial`).

### Changed
- E-mail notifications log in with AUTH PLAIN or, when the server offers only that (e.g. Exchange), AUTH LOGIN.
- `connections.jump_conn_id` NULL now means "as the folder" (still direct without a folder default); deleting a jump host makes its connections fall back to the folder default.
- The admin overview shows proxies and notification channels; the audit filter has *Proxies*, *Folders* and *Notifications*.

## [10.8.1] — 2026-10-05 — fixes: larger imports, install hints

### Fixed
- **mRemoteNG, OpenSSH config and inventory imports of larger files.** The security middleware limited every API body to 1 MB except `/api/config/import`, so `/api/config/import/mremoteng`, `/api/config/import/sshconfig` and `/api/inventory/*` failed with *Bad JSON* from about 1 MB on.
  - One limit for all imports: files up to 20 MB (`maxImportFile`), request bodies up to 32 MB (`maxImportBody`, room for JSON escaping and base64) for `/api/config/import`, `/api/config/import/*` and `/api/inventory/*` (`bodyLimitFor`). The separate inventory limits (10 MB file, 30 MB body) are gone.
  - A file or body above the limit gets **HTTP 413** with its size and the limit (*The file is too large (21.0 MB): the import limit is 20.0 MB*) instead of *Bad JSON* (`decodeImportJSON`).
  - The browser checks the size before sending (mRemoteNG / OpenSSH config import, WRM configuration import, inventory file).

### Changed
- **Install as an app** (*Settings → General*) explains what to do in the current browser:
  - the steps for Chrome / Edge / Brave (the install icon in the address bar or the menu), Safari on macOS (*File → Add to Dock*), iPhone / iPad (*Share → Add to Home Screen*) and Android;
  - the real reason when installing is not possible: plain `http://` to an address other than `localhost` (HTTPS with a trusted certificate is needed), an untrusted certificate, Firefox on the desktop;
  - the *Install* button is shown only when the browser can install right away.
- README: *HTTPS with Caddy* in the reverse proxy section (public name with Let's Encrypt, or `tls internal` for internal names and IP addresses), the import size limit, troubleshooting rows for installing and for too large files.

### Added
- Tests (`import_limits_test.go`), through the real middleware chain: a multi-MB `confCons.xml` and a large CSV import; oversized bodies (with and without `Content-Length`) and oversized files get the clear 413; the browser's limit matches the server's.

## [10.8.0] — 2026-10-02 — quick connect, notes, network tools & installable app

### Added
- **Quick connect** (`quick.go`): a field at the top of the sidebar takes `user@host:port` or a URL-like target (`ssh://`, `sftp://`, `rdp://`, `vnc://`, `telnet://`, `https://`) and connects without the connection dialog:
  - a small dialog for the login (password, vault credential or stored key) and an optional jump host; `POST /api/connections/quick`;
  - the connection is a **temporary** connection of its owner (`connections.temp_until`) — same checks, host keys, recording and audit (`connection.quick`) — listed under *Quick connections*, kept 24 hours after its last use (open terminals keep it alive), at most 20 per user, not monitored, not exported;
  - 💾 / *Save as a connection* turns it into a normal connection (`PUT … {temporary: false}`).
- **Notes & runbook** per connection (`connections.notes`, up to 20 000 characters): a small markdown (headings, lists, bold, code, code blocks, links) rendered as escaped text; edited in the connection dialog or a notes window; 📝 in the sidebar, the terminal window bar and the context menu; owner only (not share members); kept by export / import and *Duplicate*; lists only carry `has_notes`.
- **Network tools** (`nettools.go`, 🧰 *Tools*, `POST /api/nettools`): port check (up to 100 ports and ranges; open / closed / no answer), ping, traceroute (`traceroute`, `tracepath` or `tracert`), DNS (addresses, CNAME, MX, TXT, PTR) and an HTTP/TLS check (status, server, redirect target, TLS version, certificate subject, issuer, expiry and days left, names, trust) — **from the WRM server or from one of the user's SSH connections through its jump hosts** (port and HTTP checks over SSH channels, the other tools with the server's commands); targets are validated as host names or addresses, one run per user at a time, audit event `nettool.run`, policy `network_tools` (off / admins / all, default all); context menu entries *Network tools from this server…* and *Check ports of this host*.
- **Installable app (PWA)** (`pwa.go`): `/manifest.webmanifest` and a service worker (`/sw.js`) that caches the app's own static files per version and shows an offline page; *Settings → General → Install as an app*.
- Tests: quick connect (targets, temporary connections, expiry with and without open terminals, limit, export), notes (save, limit, list flag, duplicate), network tools (ports and HTTP/TLS from WRM and through SSH, DNS, ping and traceroute on a server, validation, ownership, policy) and the PWA endpoints.

### Fixed
- The top bar overlapped its buttons at medium widths (and the version label never collapsed); it now gives way step by step.

## [10.7.0] — 2026-10-02 — out-of-band management, consoles & serial ports

### Added
- **Out-of-band management** (`bmc.go`): a BMC per connection (`connections.bmc`, JSON with the password encrypted, or a vault credential):
  - **Redfish** (iDRAC, iLO, XClarity, Supermicro, OpenBMC): power state, health, maker, model, serial number, BIOS, CPUs, memory, BMC firmware, power draw, inlet temperature; certificates pinned on first use like SSH host keys (shared with FTPS: `pinnedTLSConfig`);
  - **IPMI** with `ipmitool` (`chassis status`, `mc info`, `fru print`), the password in the environment (`-E`);
  - power actions on, graceful shutdown/restart, force off/restart, power cycle and NMI — only those the BMC offers — with confirmation and audit events `bmc.power` / `bmc.power_failed`;
  - through the connection's jump hosts: Redfish over an SSH channel of the last hop, `ipmitool` on the last hop (password over stdin).
- **Serial consoles** in terminal windows (`console.go`): over the BMC's SSH with the vendor's console command (iDRAC `console com2`, iLO `vsp`, …, suggested from the BMC maker), or IPMI **Serial-over-LAN** on the jump host or on the WRM server in a pseudo terminal; owner only, audited and recorded (`protocol` console / sol); saved in workspace sessions.
- **Serial ports** of the WRM server: protocol `SERIAL` (device name, speed, data bits, parity, stop bits, flow control), raw terminal, *Test connection*; policy `serial_ports` (off / admins / all, default admins), Linux.
- Policies `bmc_enabled` (`BMC_ENABLED`) and `serial_ports`; ipmitool in the admin overview; audit filters for `bmc.` and `inventory.`.
- Tests: Redfish against a fake BMC (status, actions, pinning, changed certificate, wrong password, jump host, credential), IPMI with a fake ipmitool (locally and on a jump host), Serial-over-LAN (PTY and jump host), the BMC SSH console and a serial port on a pseudo terminal.

### Changed
- The terminal WebSocket runs on terminal backends (SSH shell, BMC console, SOL, serial port) instead of an SSH session only.

### Fixed
- Saved workspace sessions did not include remote desktop windows.

## [10.6.0] — 2026-10-02 — tags & inventory import (CSV, Excel, NetBox)

### Added
- **Tags** on connections (`connections.tags`): free tags and tags with a key (`env:`, `site:`, `rack:`, `role:`, `tenant:`, `platform:`, `cluster:`), normalised to lower case, at most 30:
  - a tags field with suggestions in the connection dialog, bulk tagging (`POST /api/connections/bulk` action `tag`, add / remove);
  - a tag filter bar in the sidebar (several tags = all must match), tag search (`#tag`, several words);
  - environment badges (PROD / staging / test / dev colours) and a red edge for production connections;
  - kept by export / import and *Duplicate*.
- **Inventory import** (`inventory.go`, *Settings → Data → Import inventory*):
  - **CSV** with automatic separator (`,` `;` tab `|`, Excel's `sep=` line) and encoding detection (UTF-8, UTF-16, Windows-1250), and **Excel .xlsx** (read with archive/zip + encoding/xml, sheet selection, shared and inline strings);
  - a column mapping guessed from English and Croatian header names, checked and changed in a preview;
  - host fields with ports, users, CIDR suffixes, IPv6 and URLs; Windows platforms become RDP; environment / site / rack / role / platform columns become tags; jump hosts by name;
  - **NetBox** devices and virtual machines through the REST API (filters, all pages, primary IP or DNS name, environment custom field), with **sync**: `connections.ext_id` remembers the NetBox object, a later import updates address, NetBox tags and folder (`ext_tags`) and lists objects that disappeared; address and token can be remembered per user (token encrypted, table `inventory_sources`);
  - for both: the login of the imported connections (none, a **vault credential** or a **stored SSH key**), default user and protocol, folders by column / site / role / tenant / one folder, extra tags.
- Audit events `inventory.imported`, `inventory.netbox_imported`, `connection.tagged`.
- Tests: tags (normalisation, bulk, export/import), CSV encodings and separators, an XLSX import, NetBox import and sync against a fake NetBox with pagination.

### Fixed
- Texts that still said mRemoteNG RDP/VNC/Telnet connections are skipped (they are imported since 10.4).

## [10.5.0] — 2026-10-02 — SSH keys & credentials vault

### Added
- **SSH key store** (🔑 *Keys* in the top bar, `keys.go`):
  - generate ED25519, RSA 2048/3072/4096 or ECDSA 256/384/521 keys, or import OpenSSH/PEM private keys (with passphrase) and public keys; private keys are encrypted at rest;
  - new auth method **SSH key from the key store** (`KEY_REF`, `connections.key_id`); last use is recorded;
  - **deploy** a key to many SSH connections at once like `ssh-copy-id` (through jump hosts, idempotent, keeps other lines, restores SELinux contexts) and optionally switch them to the key after a test login;
  - **revoke** a key from many servers (never the key WRM logs in with);
  - **who has access**: read a connection's `~/.ssh/authorized_keys`, match the keys of the key store, mark WRM's login key, remove single entries;
  - public key copy/download, rename, delete (refused while in use), export of the private key with re-authentication and an optional new passphrase.
- **Credentials vault** (`credentials.go`):
  - a credential holds a user name with a password and/or a stored key; new auth method **Credential from the vault** (`CREDENTIAL`, `connections.credential_id`) for SSH, SFTP, RDP, VNC, Telnet and FTP;
  - sharing with selected users (administrators: everybody) without revealing the secret; host lists (glob patterns, CIDR) limit where it can be used — for grantees also the jump hosts;
  - **password rotation** on all SSH servers that use it: pre-flight login check, `passwd` over a PTY, verification of the new login, all-or-nothing with rollback, a *pending* password if a rollback fails, live progress per server; a check-only mode;
  - rotation reminders (badge, admin overview warning), owner-only *Show* with re-authentication, usage list.
- Audit events `ssh_key.*` and `credential.*`; audit filter entries for both; admin overview card with key, deployment and credential counts.
- Bulk action **🔑 Key** for selected connections; context menu entries *Who has access…* and *Deploy SSH key…*.
- Export/import reference keys and credentials by name (`key_ref`, `credential_ref`) instead of copying them.
- Tests with a fake SSH server that runs scripts in `sh` and simulates `passwd`: key store, deploy/revoke/who has access, vault sharing, host and jump-host restrictions, rotation with success, rollback and incomplete rollback.

### Changed
- Deleting an account also deletes its snippets, tunnel definitions, keys and credentials (and its grants).
- RDP, VNC, Telnet and FTP connections offer only password and vault logins in the connection dialog.

## [10.4.0] — 2026-10-02 — RDP, VNC & Telnet in the browser

### Added
- **Remote desktop** connections — **RDP**, **VNC** and **Telnet** — in WRM windows, through guacd (Apache Guacamole proxy daemon):
  - WRM performs the guacd handshake with the stored credentials and options and relays the Guacamole protocol over a WebSocket (`/ws/desktop`, subprotocol `guacamole`);
  - browser → guacd input is limited to an allow-list of instructions; internal pings are answered by WRM;
  - guacamole-common-js 1.5.0 (Apache 2.0) is bundled and loaded on demand.
- **Desktop windows:**
  - scale-to-fit or 1:1 with scroll bars, full screen, dynamic resolution for RDP (display update);
  - keyboard and mouse (also touch), **Ctrl+Alt+Del**, **send to the remote clipboard**, **type text as keystrokes**;
  - remote clipboard into WRM's clipboard panel, sound from RDP, prompts for credentials the server requires, reconnect;
  - tabs with connection state; restored by saved workspace sessions.
- **Connection options:**
  - RDP: domain, security (NLA/TLS/RDP/Hyper-V), keyboard layout, resize behaviour, colors, start program, certificate, console session, sound, clipboard, wallpaper, **RD Gateway**;
  - VNC: colors, pointer, view only, clipboard;
  - Telnet: font size, colors, login/password prompt patterns.
- **Behind jump hosts:** a temporary tunnel through the jump hosts is opened for guacd for the duration of the session.
- **Audit and recording:**
  - desktop sessions in *Sessions & recordings* (`protocol` rdp/vnc/telnet) and audit events `desktop.open`, `desktop.close`, `desktop.error`;
  - the screen stream is recorded (gzip, SHA-256) and replayed in the browser with play/pause/seek, or downloaded as `.guac`.
- **Admin overview** shows whether guacd answers and its version; *Test connection* checks the port and guacd.
- **Policies** `desktop_enabled` (`REMOTE_DESKTOP_ENABLED`), `guacd_address` (`GUACD_ADDRESS`), `desktop_tunnel_bind`.
- `docker-compose.yml` contains a `guacd` service sharing WRM's network.
- **mRemoteNG import** brings RDP (domain, console, colors, RD Gateway, sound), VNC (view only) and Telnet connections instead of skipping them.
- **Live status** checks RDP/VNC/Telnet ports too.
- **Tests:**
  - Guacamole codec;
  - desktop relay against a fake guacd (handshake parameters, allow-list, ping, wrong password, policy, recording and download);
  - VNC through a jump host.

### Fixed
- SQLite `busy_timeout` is now set on every pooled database connection (it reached only one before), avoiding rare "database is locked" errors under concurrent load.

## [10.3.0] — 2026-10-02 — snippets, broadcast input & live status

Daily terminal work for data center admins (extension plan phases 4–6, first part). Release names no longer carry a suffix: this release is `v10.3.0`.

### Added
- **Snippets** — saved commands:
  - in the right panel (⚡ tab, grouped, searchable) and in a quick picker in every terminal (**Ctrl+Shift+Space** or ⚡ in the title bar);
  - click runs in the focused terminal, Shift+click inserts without Enter;
  - scope: all connections, one folder, or one connection; multi-line commands;
  - variables `{{host}} {{port}} {{user}} {{name}} {{folder}} {{wrm_user}} {{date}} {{time}}` and prompts `{{?Label}}` / `{{?Label=default}}` with a preview;
  - shared snippets for all users (administrators); example set; export/import; copied with *Duplicate*.
- **Run on connect:** snippets typed into the shell by the server once a terminal of a matching connection is connected (also after reconnects), e.g. `sudo -i`, `cd /srv/app`, `tmux attach`. Created from the connection or folder context menu; audited as `terminal.auto_run`.
- **Broadcast input:**
  - type into several terminals at once (📣 in the top bar, per-window toggle, orange frame and status bar);
  - dangerous commands (rm -rf, shutdown, mkfs, dd, iptables -F, DROP TABLE, kubectl delete, …) and multi-line pastes ask first, with Cancel as the default;
  - snippets run on every terminal of the broadcast with their own variables;
  - every start and stop is audited per terminal (`terminal.broadcast`); policy `broadcast_enabled` (`BROADCAST_ENABLED`).
- **Live up/down status:**
  - a background monitor checks every saved connection (TCP connect; SSH and FTP read the greeting and close politely, like Nagios check_ssh) once per host:port and round, retrying before reporting down;
  - status dots in the sidebar with latency, banner and "since"; down counter per folder; "show only down" filter;
  - notifications (also desktop notifications in the background) when a server goes down or comes back;
  - *Check status now* for a connection or a whole folder, also through jump hosts;
  - connections behind jump hosts show their jump host's state, or are checked through it (`status_jump_checks`);
  - per-connection opt-out (*Monitor up/down status*); policies `status_enabled` (`STATUS_ENABLED`), `status_interval_seconds`, `status_jump_checks`; API `GET /api/status`, `POST /api/status/check`; event `status_changed`.
- **Tests** for snippets (API, sharing, validation, variables, run on connect, export/import), broadcast audit and the status monitor (up/down, banners, jump hosts, check now, FTP greeting).

### Changed
- Release tags, binaries and the Docker image no longer have a suffix after the version number (`v10.3.0`, `wrm-pro-v10.3.0-linux-amd64`). CI names the release files after the tag.
- Confirmation dialogs for dangerous actions focus *Cancel*, so Enter cannot confirm them by accident.
- The "terminal connected" marker in the sidebar is blue (green is now the live status).

### Fixed
- Deleting several connections at once also stops their tunnels, removes their tunnel definitions and detaches connections that used them as jump host (single deletes already did).

## [10.2.0] — 2026-10-02 — jump hosts, SSH tunnels & mRemoteNG import

Phase 5 (fleet operations) of the extension plan, first part: what mRemoteNG, PuTTY and `ssh -J` users need to manage servers behind bastions (see [ARCHITECTURE.md](ARCHITECTURE.md)).

### Added
- **Jump hosts** (ProxyJump):
  - any connection can go through another saved SSH connection, in chains of up to 5 hops; loops, foreign and non-SSH jump hosts are refused;
  - used by terminals, the file manager (SFTP and FTP/FTPS), search, editor, server-to-server transfer, *Test connection*, tunnels and web interfaces;
  - every hop authenticates with its own credentials and its host key is verified;
  - the route is shown in the sidebar (⤳), connection test, terminal, session history (`jump_path`) and audit log.
- **SSH tunnels** (port forwarding) per connection:
  - local (`-L`), remote (`-R`) and dynamic SOCKS5 (`-D`) tunnels, through the jump hosts too;
  - listen address and port (0 = automatic), target, *Open as* http/https + path, start mode *manual*, *with terminal* or *always* (also after a restart);
  - templates: web interface (HTTPS/HTTP), SSH, RDP, VNC, PostgreSQL, MySQL/MariaDB, iDRAC/iLO/IPMI, SOCKS;
  - a hint in plain words for every tunnel;
  - each tunnel keeps its own SSH connection with a 30 s keepalive and automatic reconnect (backoff 2–60 s) while its port stays open;
  - statistics: open and total connections, bytes up/down;
  - **🔀 Tunnels** panel (top bar, with a counter of running tunnels): state, listen → target, traffic, *Open*, *Copy address*, *Start/Stop*; administrators can show and stop the tunnels of all users;
  - connection context menu: *Tunnels*, *Start / Stop all tunnels*, *Add tunnel…*;
  - live updates through `/ws/events` (`tunnels_changed`).
- **Web interface connections** (protocols `HTTPS` / `HTTP`, with a path): a double-click opens the page in a new tab, directly or, behind a jump host, through an automatic temporary tunnel (30 minutes idle limit). *Test connection* checks that the port answers.
- **Import from mRemoteNG** (`confCons.xml`):
  - AES-GCM and legacy AES-CBC passwords, master password (checked with `Protected`, asked for when needed), full-file encryption;
  - inheritance of user name, password, port, domain and SSH tunnel;
  - containers become folders; `SSHTunnelConnectionName` becomes the jump host;
  - unsupported protocols and duplicates are reported as skipped.
- **Import from OpenSSH config:** `Host` blocks, `Host *` and wildcard defaults, `HostName`/`User`/`Port`, `ProxyJump` (implicit jump hosts are created), `ProxyCommand ssh -W`, `LocalForward`/`RemoteForward`/`DynamicForward` (tunnels that start with the terminal), `IdentityFile` (when server key files are allowed).
- **Policies:** `tunnels_enabled` (`TUNNELS_ENABLED`), `tunnel_users`, `tunnel_bind_any`, `tunnel_remote_forward`, `tunnel_idle_minutes`. Running tunnels that a policy change no longer allows are stopped.
- **Audit events:** `tunnel.configured`, `tunnel.start`, `tunnel.stop` (with traffic), `tunnel.error`, `tunnel.reconnected`, `web.open`; connection changes record the jump host.
- **Admin panel → Overview:** active SSH tunnels with *Stop*. **Admin status API** includes the tunnels.
- **API:** `GET/PUT /api/connections/{id}/tunnels`, `GET /api/tunnels[?all=1]`, `POST /api/tunnels/{key}/start|stop`, `POST /api/connections/{id}/open-web`, `POST /api/config/import/mremoteng`, `POST /api/config/import/sshconfig`. Connections have `jump_id`, `web_path`, `route` and `tunnels`.
- **Tests:**
  - the in-process SSH test server also handles `direct-tcpip` and `tcpip-forward`;
  - new tests for two-hop jump chains (terminal, SFTP, connection test, validation), local/SOCKS/remote tunnels (traffic, ownership, policies, audit, start modes) and web interfaces;
  - new tests for mRemoteNG import (both encryption formats, master password, inheritance) and OpenSSH config import.

### Changed
- Export and import of WRM's own format include jump hosts and tunnels (IDs are remapped).
- *Duplicate* copies the jump host, path and tunnels of a connection. Deleting a connection stops its tunnels and makes connections that used it as jump host direct.
- Editing a connection restarts its running tunnels with the new settings.
- The connection dialog is wider and fully translated (labels were partly English in Croatian).

### Fixed
- The connection dialog no longer moves the focus back to *Name* when you already started typing in another field.

## [10.1.0] — 2026-10-01 — audit trail & session recording

First phase of the extension plan: WRM as a lightweight PAM for teams (see [ARCHITECTURE.md](ARCHITECTURE.md)).

### Added
- **Session recording** of every SSH terminal in asciinema format (asciicast v2, gzip, SHA-256 in the database). Recording is written by a background goroutine through a bounded queue, so the terminal is never slowed down. There is a size limit per session (`recording_max_mb`) and a retention period (`recording_retention_days`).
- **Replay in the browser** (play/pause, seek, 0.5–16×, skip idle time) and `.cast` download. Viewing and downloading are audited.
- **Optional keystroke recording** (`session_recording_input`, off by default). Typing at password, passphrase and PIN prompts is masked.
- **● REC** badge and a *“This session is recorded”* notice in the terminal.
- **Terminal sessions log** (`terminal_sessions`): user, IP, server, remote user, start/end, duration, status (closed, failed, connection lost, ended by an administrator, interrupted by a restart), exit code, bytes. Sessions left open by a crash are closed at the next start, and their partial recordings are kept.
- **File transfer log** (`file_transfers`): every upload, download (also editor opens and each file of a ZIP download) and server-to-server copy, with source, destination, size, SHA-256 and status.
- **Admin panel:** *Sessions & recordings* and *File transfers* tabs with filters and CSV export. The *Audit log* tab gained date range filters, recording events, links to sessions and **Verify integrity**.
- **Settings → Session history:** your own sessions and sessions on your connections.
- **Audit integrity:**
  - audit entries now reference the connection and the terminal session;
  - every entry carries a SHA-256 hash chain, checked by `GET /api/admin/audit/verify`;
  - database triggers make `audit_log`, `file_transfers` and `session_recordings` append-only (no UPDATE; no DELETE of entries younger than 7 days);
  - secret-looking keys in audit details are redacted.
- **Feature flags:** `audit_enabled` (`AUDIT_ENABLED`), `session_recording` (`SESSION_RECORDING_ENABLED`), `session_recording_input`, `recording_retention_days`, `recording_max_mb`. Environment aliases are supported for the plan's flag names.
- **API:** `GET /api/recordings`, `/api/recordings/{id}`, `/api/recordings/{id}/cast`, `GET /api/admin/transfers`, `GET /api/admin/audit/verify`, `GET /healthz`.
- **Operations:**
  - `Dockerfile` (unprivileged user, `/data` volume, health check) and `docker-compose.yml`;
  - CI builds and smoke-tests the image and publishes release images to `ghcr.io/vedranius/wrm-pro`;
  - `wrm -healthcheck`;
  - `WRM_RECORDINGS_DIR`.
- **Brand:** new WRM PRO logo for the favicon, app icons, sign-in screen, top bar, sidebar, README, release notes and GitHub social preview. A *WRM Orange* accent color. The logo kit is in `docs/brand/`.
- **Documentation:**
  - `ARCHITECTURE.md` (stack, auth, SSH layer, credentials, collaboration, migrations, extension plan status and touch points);
  - this changelog;
  - README, SECURITY and CONTRIBUTING updated.
- **Tests:**
  - an integration test with an in-process SSH + SFTP server (connect → audit entries → replayable recording without passwords; transfer checksums; access to recordings);
  - unit tests for the recorder (UTF-8 split across chunks, masking, resize, size limit) and for the append-only, hash-chained audit log.

### Changed
- Downloads by connection owners are now audited too (before, only downloads through shares were).
- Server-to-server transfer reports a read error as a failed file instead of a partial "ok".
- The audit log CSV export has new columns: connection, session and hash.

## [10.0.1] — 2026-09-28

### Fixed
- "404 page not found" at `/static/`, the v9 address of the app. It now redirects to `/`.
- Upgrading a database from an earlier build with an incompatible `audit_log` / `collab_messages` table printed `Index warning: no such column: ts / share_id`, and the audit log and chat history could not be written. Such tables are now kept as `<table>_old_<time>` and created again.

### Added
- The startup log shows the address to open in the browser.

## [10.0.0] — 2026-09-28

### Added
- **Voice calls** in collaboration rooms (WebRTC):
  - mute, deafen, push-to-talk, device selection, noise suppression, echo cancellation and gain control;
  - speaking indicators, per-person volume, connection quality;
  - a built-in TURN relay (UDP/TCP 3478) with short-lived credentials.
- **Users and roles:**
  - admin user management (create, disable, reset password/2FA, sign out everywhere, unlock, delete);
  - share access modes (members only / signed-in users / anyone with the link);
  - five roles enforced by the server (observer, viewer, operator, moderator, owner);
  - members, people history, bans, expiry, link rotation, immediate revocation.
- **Collaboration:** collaboration bar, people panel with moderation, chat history, file exchange, raise hand, several shared terminals with screen snapshot, remote keyboard control.
- **Security:**
  - TOTP 2FA with recovery codes and a 2FA policy; closed self-registration; account lockout; hashed session tokens with idle/maximum lifetime; device list;
  - a random AES-256-GCM key per installation (migrated from the v9 default key); secrets never sent to the browser; secret export only after re-entering the password;
  - SSH host key verification (trust on first use, or strict) and FTPS certificate pinning;
  - CSRF protection, CSP and security headers, request limits, local assets (no CDN), self-signed HTTPS option, trusted proxy support;
  - an audit log with CSV export.
- **Admin panel:** overview with warnings, users, shares, policies, voice & network, host keys, audit log. Policies can be forced with `WRM_<KEY>` environment variables.
- `wrm -version`, `wrm -reset-password USER [-reset-2fa]`; unit tests in CI with the race detector; `SECURITY.md`.

## [9.10.2]

### Security
- In a collaboration session any participant could give themselves keyboard control of another participant's shared terminal. Now only the sharer can grant control, keystrokes go only to that sharer, and control ends when sharing stops.

### Fixed
- The *Control* button appears next to participants while you share a terminal; late joiners see *Watch* at once; duplicate names get a suffix.

## [9.10.1]

### Added
- Saved sessions restore all windows (connection, mode, folder, position, snap, minimized, focus).
- Reconnect button on SSH windows (Ctrl+Shift+R).
- Top/bottom half snap targets, drag-to-edge snapping, snap layouts menu.

### Fixed
- Windows stay inside the screen when the zoom, resolution or panel sizes change.

## [9.10.0]

### Added
- Terminal: reconnect and automatic reconnect, connection state, flow control, SSH keepalive, search in output, clickable URLs, configurable scrollback.
- File manager: instant filter and recursive name/content search, breadcrumb path, multi-select, keyboard shortcuts, folder and drag & drop uploads with progress, built-in text editor, pooled SFTP connections.
- Connections: test connection, duplicate, FTPS. Modern dark responsive UI with an accent color; mobile drawers.
- Security: login rate limiting, WebSocket origin check, optional HTTPS.

### Fixed
- Disconnects on large outputs with multi-byte characters (binary frames).
- Full-screen programs drawn at the wrong size (the PTY size follows the window).
- Folder transfer when WRM runs on Windows; several smaller issues.

[10.7.0]: https://github.com/vedranius/web-browser-RDM-public/releases/tag/v10.7.0
[10.6.0]: https://github.com/vedranius/web-browser-RDM-public/releases/tag/v10.6.0
[10.5.0]: https://github.com/vedranius/web-browser-RDM-public/releases/tag/v10.5.0
[10.4.0]: https://github.com/vedranius/web-browser-RDM-public/releases/tag/v10.4.0
[10.3.0]: https://github.com/vedranius/web-browser-RDM-public/releases/tag/v10.3.0
[10.2.0]: https://github.com/vedranius/web-browser-RDM-public/releases?q=v10.2.0&expanded=true
[10.1.0]: https://github.com/vedranius/web-browser-RDM-public/releases?q=v10.1.0&expanded=true
[10.0.1]: https://github.com/vedranius/web-browser-RDM-public/releases?q=v10.0.1&expanded=true
[10.0.0]: https://github.com/vedranius/web-browser-RDM-public/releases?q=v10.0.0&expanded=true
[9.10.2]: https://github.com/vedranius/web-browser-RDM-public/releases?q=v9.10.2&expanded=true
