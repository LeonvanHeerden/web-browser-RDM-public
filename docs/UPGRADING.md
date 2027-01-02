# Upgrading WRM PRO

In general: replace the executable, AppImage or container image and keep the database and the encryption key. Database changes are additive, so the previous version still starts on the database after an upgrade. The notes below list what changes per version, newest first; see also the [changelog](../CHANGELOG.md).

## Upgrading from v14.63.8

- **Database:** one new table (`connection_sudo`, one row per connection, removed with the connection) and one new column (`users.sudo_access`), added at the first start. Both are additive; the previous version still starts on the new database.
- **New permission:** *Sudo access* is off for every account except administrators. Until an administrator turns it on (Users → 🔑 Sudo access, or the field when creating or editing an account), no sudo box is shown and the server refuses every sudo request.
- **No behaviour change unless you opt in:** sudo wrapping, the terminal hint and privileged file operations only happen on connections whose sudo box is filled in and whose facilities are ticked. Connections without sudo settings behave exactly as before.
- **Export and import:** connection exports now carry sudo metadata. A specific password is included only in an export that carries secrets and whose connection is not locked at that moment; an import restores sudo settings only for an importer that has sudo access and skips invalid ones.
- **Settings:** no new global settings. With *Confirm dangerous actions (step-up)* on, saving sudo settings asks for your password first, like other sensitive changes.

## Upgrading from v14.63.7

- Nothing to do. v14.63.7 was not published, so you most likely come from v14.63.6: read the next section.

## Upgrading from v14.63.6

- **Database:** two new columns, added at the first start. The previous version still starts on the database. No new settings.
- **Shared Git sources:** members accept each shared source once (the offer is shown in Git) and choose it in their Git settings. Until then deployments do not use it, and targets that were made from it deploy nothing.
- **Production:** scripts that start environment or Medium deployments over the API on servers tagged `env:prod` must send the typed environment name.
- **LDAP or OIDC that is turned off:** at the first start the access of people who can sign in only through it ends, including AI connections. When all administrators depend on it, turn it on again before the update, or run `wrm -reset-password USER` on the server afterwards.
- **Local sign-in only for break-glass administrators** (`local_login`): first make an administrator with a WRM password break-glass; WRM refuses the setting, and a provider that is turned on under it, when nobody could sign in.
- **Single sign-on:** people who share or use AI connections are checked every `oidc_revalidate_minutes`, also without an open session. Without a refresh token (scope `offline_access`) this ends after `oidc_unverified_hours`; they sign in again.
- **Password reset on the server** with `confirm`: a request ends after 24 hours.

## Upgrading from v14.63.5

- **Database and settings:** no change.
- **AI and MCP:** a few commands that ran without a question now need an approval, see the changelog. In automatic mode, `cd /srv/app && make build` asks although `make build` is on the allow list: allow `make -C /srv/app build` instead. Look through *AI sessions* and the audit log for `tar`, `docker --version`, `ip … -V`, `unzip … -x` and `awk` if an assistant or an MCP client worked on servers with content you do not trust.

## Upgrading from v14.63.4

- **Database and settings:** no change. Accounts and limits of existing installations stay as they are.
- **Scripts that create the first administrator** (`POST /api/auth/register`) get 400 for an unknown `security_level` and for a password shorter than the chosen level asks. After an error, the header `X-WRM-Account-Created: 1` says that the account exists: sign in instead of registering again.

## Upgrading from v14.63.3

- **Database and settings:** no change. Existing shares stay as they are.

## Upgrading from v14.63.1

- **Database:** one new table and three new columns, added at the first start. The previous version still starts on the database.
- **LDAP with a group base:** groups outside the group base no longer give roles, teams or access, also when the directory names them in `memberOf`. Check with *Test sign-in* that your rules name groups under the base, or empty the group base. Otherwise the regular check ends the access of the people concerned.
- **Active Directory:** the primary group ("Domain Users") counts now. A rule that names it starts to match, for almost everybody in the domain.
- **LDAP size limits:** a directory that cuts off its answer refuses the sign-in instead of leaving groups out. Raise the limit for the service account.
- **VNC connections lose their status dot.** Turn on *Check its up/down status regularly* in the remote desktop options of servers that do not mind a check, such as x11vnc or the consoles of virtual machines. TigerVNC does mind.
- **Self-signed certificate:** 30 days before its end WRM makes a new one, valid for two years, with the same key and browsers warn once more.
- **Bitwarden (without Docker):** the runtime that is there goes on working. An administrator can press *Prepare again* in the Bitwarden tab to get the packages with fixed versions.
- **Assistants** ask before a few more reads: lookups with a DNS server outside your network or with unusually long names, and `openssl`, `dnf`, `yum` or `docker search` with an address. In automatic mode with `*` they also ask when `find`, `grep -r`, `sh -c` or `$(…)` reads a sensitive file; a search through a whole project still runs. Deletes that `find` feeds (`find … | xargs rm`) ask in `/srv`, `/opt`, `/home` and `/var/www`, and are refused in system folders and `/var/log`.
- **`find` with `--`** (`find -- /srv -name …`) no longer counts as reading, because `find` still runs actions behind it. Leave out the `--`. If assistants worked in read-only or ask mode with v14.54.0 to v14.63.1, search the audit log for commands with `find` and `--`.
- **Recordings:** at Business and Enterprise a session is recorded to its end, also beyond `recording_max_mb`. Watch the free space when sessions are long; an alert names them.
- **Personal addons:** each user may have 25 with 256 MB together (`addon_personal_max`, `addon_personal_mb`). What is installed stays.
- **SCIM:** a request that would end the last active administrator gets 409. Make another account an administrator; the identity provider then ends this one with its next request.
- **Syslog export** may send some entries twice after a connection that broke. Nothing is lost.
- **API clients:** `POST /api/config/import` also answers `not_stored` and `no_proxy`, `GET /api/credentials/{id}/usage` has a `kind` for each entry, and `POST /api/addons/drafts/{id}/install` accepts the `hash` of the draft that was shown.

## Upgrading from v14.63.0

- **Database:** no schema change, no new settings. The previous version still starts on the database.
- **`-install-service` over an installed service** keeps its `wrm.env`. What the terminal sets wins, and the file as it was is `wrm.env.old`. To start with new settings add `-service-new-settings`. When the current folder has another database than the service, the installer names both commands instead of choosing one.
- **`-data-dir` with another folder** takes the data of the installed service along. A service whose data lies directly in a folder of the system, such as `/opt` or `/root`, moves into the default data folder. Stop the service first: the installer refuses while a WRM has the database open.
- **A database behind a symbolic link** is copied from where the link leads. When WRM was not stopped cleanly and its last changes are still in the log (`-wal`) next to the real file, the installer stops and says so; start and stop WRM once on that database, or name the real path in `DB_PATH`.
- **Links in the data folder** of the service stay as they are: the installer does not change the rights of what they lead to. A link in place of `wrm.env` is refused, and so is a key file in the old folder that leads to a file of another account.
- **Assistants** ask before a few more reads: `printenv` of a secret, `grep -o` over XML and properties files, and files such as `settings.xml`, `gradle.properties` and `wpa_supplicant.conf`.
- **Approving inside an AI app:** changes over 6000 characters are approved in WRM only.
- **LDAP:** linking an account is refused when the rules of the directory would take its access or its administrator role. After `wrm -reset-password` a linked account signs in with the local password; link it again afterwards.
- **Planned Git runs** made before the upgrade are not bound to a server. Create them again when other people may edit the connection.
- **Excel import:** workbooks over 128 MB unpacked or 2 million cells are refused; save the sheet as CSV.
- **API clients:** `POST` and `PUT /api/connections` answer 400 for notes and labels that are not valid before anything is stored.

## Upgrading from v14.62.0

- **Database:** new tables `passkeys` and `passkey_used`, new column `users.webauthn_handle`. The previous version still starts on the database, but does not know passkeys: an account whose only second factor is a passkey signs in there with the password alone, or must set up an authenticator app where 2FA is required.
- **New settings:** `passkeys` (on), `passkey_login` (`passwordless`) and `passkey_synced` (on). To keep sign-in as it was, set `WRM_PASSKEYS=0` before the start or turn *Allow passkeys* off.
- **Passkeys need HTTPS on a host name.** Behind an HTTPS proxy list it in `WRM_TRUSTED_PROXIES`.
- **Reset two-factor** and `wrm -reset-2fa` also remove passkeys.
- **API clients:** the sign-in answer with `mfa_required` has `mfa_methods` (`totp`, `passkey`).

## Upgrading from v14.61.0

- **Database:** no schema change, no new settings. The previous version still starts on the database.
- **Security auditors** see a new tab, *Admin → Reports*. It lists who can open which server and the names of keys and credentials, which they could not see in one place before.
- **SIEM rules:** `web.open` no longer has the query of the address; `connection.deleted` now has `conn_id`.

## Upgrading from v14.60.1

- **Database:** no schema change, no new settings. The previous version still starts on the database.
- **Shares with *add and edit connections*:** members can now also choose a jump host from the share and paste a private key. A change of the way to a server can remove its saved login. A route through a jump host to a proxy with a saved password can only be set by the owner.
- **Changing a jump host's address** asks for your confirmation also when only a proxy or management controller password goes through it.
- **API clients:** `PUT /api/share-team/…/connections/{id}` answers 403 for the refused routes and has the new fields `jump_choice`, `jump_hidden` and `login_removed`.

## Upgrading from v14.60.0

- **Database:** no schema change, no new settings. The previous version still starts on the database.
- **Assistants in automatic mode** (AI panel and MCP) ask in a few more cases, also with an allow list of `*`: a recursive delete that depends on the current directory (`cd /srv/app && rm -rf dist`), stopping the network, `rsync --delete` below a system folder. Commands that would delete or overwrite system folders after a `cd` are refused. With a full path (`rm -rf /srv/app/dist`) such a delete is refused, as before.
- **Deny lists count first.** A command on the deny list of the session is refused even when the guard would only ask. *Files it must not change* now also covers deleting, moving and changing the rights of these files, and folders that contain them.
- **No longer refused:** `mv` into `/opt`, `/srv`, `/usr/local`, `/home`, `/mnt` and `/media`, and `find … -delete` in `/var/tmp`.
- **Git workspace:** installation folders that are symbolic links are now compared and updated like others. Linked files, and files in linked folders inside an installation, show *behind a link* and are left out of updates. Change the file the link leads to, or register the real folder as an installation of its own.
- **Interrupted password rotation:** a credential shows the pending password when WRM stopped or lost a server in the middle. Open *Reveal*, check which password works on the named server, and save it with *Edit*.

## Upgrading from v14.59.0

- **Database:** no schema change, no new settings. The previous version still starts on the database. It keeps polling a server with an interval over one hour, but refuses to save its monitoring settings until the interval is one hour or less.
- **Shares:** the folders of a share start closed. The list of a share has the new fields `label` and `tunnels`; `tunnels` is only sent to members who may use tunnels.
- **Panels:** the new Monitoring panel is hidden until you show it, also in saved layouts.

## Upgrading from v14.58.0

- **Database:** no schema change, no new settings. The previous version still starts on the database.
- **The first start makes a copy** of the SQLite database, and of the key when it lies in the data folder, in `<database>.copies/`. It needs free space of about the size of the database and takes a moment with a large one. If it fails, WRM starts anyway and shows the reason in *Admin → Backups*.
- **Going back:** the previous version ignores the folder with the copies. To return to a copy, stop WRM and run `wrm -restore FOLDER -data-dir DIR -force`.
- **After replacing the encryption key** (`wrm -rotate-encryption-key`) the older copies still hold the old key. When you replaced it because of a leak, delete those folders and save a new recovery file.
- **Windows:** administrators see an offer to install WRM in `C:\Program Files\WRM` and `C:\ProgramData\WRM` when it runs from a folder that others can write to. Nothing moves without a confirmation. A WRM that was started by hand becomes a Windows service; Windows then asks for administrator rights on the screen of that computer, so open WRM there. Shortcuts and scripts that name the old program must be changed. WRM copies its firewall rules, other rules that name the old path are yours to change.
- **`-install-service`** also copies addons and recordings to the data folder now; make sure there is room for them.
- **API clients:** new `/api/admin/safety` and `POST /api/admin/backups/recovery`. The answer of `GET /api/update` can have `move`.

## Upgrading from v14.57.0

- **Database:** one new column (`scim_clients.provider_id`), no new settings. The previous version still starts on the new database.
- **Encryption key:** WRM does not start without the key of its database, or with another one. It names the file it expects. If the key is lost for good, `wrm -new-encryption-key` starts over without the stored secrets. An `ENCRYPTION_KEY` that you set later, while the generated key file is still there, is ignored with a line in the log.
- **One server per SQLite database:** the running WRM holds `<database>.lock`. A second one does not start.
- **Session recording at Business and Enterprise:** a terminal, desktop or AI session whose recording cannot be written is refused. Watch the free space of the recordings folder or storage. A break-glass administrator gets in, with an alert.
- **Auditors** only read; everything except their own account (sign-in, password, second factor, sessions, appearance, own requests and assistants) answers 403. Give people who need more another role.
- **Just-in-time access:** requests that nobody decides expire after 7 days (older ones at the first check after the update). Addon apps, tunnels, chain discovery and the SSH CA now need access to a protected server too.
- **SSH CA:** run the install helper again on servers where *Test login with WRM CA* fails: a block at the end of `sshd_config` below a `Match` line was never used. If your servers use `RevokedKeys`, download the KRL again; it now holds the retired CA keys. A server that knows none of several old keys sees up to six logins instead of one, which count towards `MaxAuthTries`.
- **Provisioning (SCIM):** with several sign-in providers, choose once to which one a client belongs (*Directory sign-in*). Until then WRM refuses the first sign-in of its new accounts. The same holds when the chosen provider is off or removed.
- **Backups to S3:** add the statement `OnlyNewObjects` from [the guide](DISASTER-RECOVERY.md) to the policy of the bucket. WRM itself no longer replaces an object.
- **Assistants (MCP, AI):** more files that usually hold secrets need an approval. A recursive `grep` for `*.yml` runs without a question with `--exclude-dir=.config`; the refusal says what to add.
- **Monitoring:** `/healthz` answers 503 while the disk of the database is full (new entry `disk`); `wrm -healthcheck` does not, so a container is not started again for it. Sign-in and saving answer 503 instead of 429, 400 or 500 while the database cannot be used.
- **API clients:** unknown paths under `/api/auth/` answer 401 without a sign-in. The audit entry `ssh_ca.issue` has the new detail `ca_state`.
- **Windows service:** `-install-service` refuses a data folder that belongs to another account. At the start WRM also warns when another account may read the data or owns it; only write access stops it (Business and Enterprise), as before.
- **Rolling updates of a container with SQLite:** stop the old one first (Kubernetes: `strategy: Recreate`). The new one waits 10 seconds for the lock and then ends.

## Upgrading from v14.56.0

- **Nothing changes for one server.** The new tables stay empty until `WRM_NODE` is set, and there are no new settings.
- **Several nodes** need PostgreSQL (`DB_URL`), the same encryption key on every node, and versions whose first two numbers are the same. All steps are in [Several WRM servers](NODES.md).
- **Updating several nodes:** stop all of them, replace the program everywhere, then start them one after the other. A node with a version that does not fit refuses to start next to running ones, and self-update refuses while other nodes run.
- **Going back to an older version:** stop every node first and start only one. An older version ignores `WRM_NODE` and must not run next to others on the same database.
- **API clients:** when WRM stops, WebSockets close with code 1012. Connect again.

## Upgrading from v14.55.0

- **Nothing changes until you set `DB_URL`.** WRM stays on its SQLite file; there is no schema change and there are no new settings.
- **Moving to PostgreSQL:** make a backup, stop WRM, run `wrm -migrate-to-postgres`, add `DB_URL` and `DB_PASSWORD_FILE` to the environment of the service and leave `DB_PATH` as it is: the encryption key, addons and recordings stay next to it. All steps are in [WRM on PostgreSQL](POSTGRESQL.md).
- **`DB_URL` was already set for another program?** WRM did not read this variable before. If the environment of WRM's service holds one that is not meant for WRM, remove it there; WRM would try to use that database.
- **Going back to an older version:** with SQLite as usual. With PostgreSQL go back to SQLite first (`wrm -export-db`), because an older version ignores `DB_URL` and would start on the old SQLite file.
- **While the database cannot be read** (with SQLite for example on a failing disk), WRM refuses new terminals, desktops, AI sessions, connections to new hosts and exports instead of going on with default values. Running sessions stay. WRM does not start when it cannot read its settings, its server secret or the columns of its tables; it tries for about 30 seconds.
- **API clients:** while the database cannot be read, requests with a sign-in get `503` instead of `401`. Try again later instead of signing in again. Calls that take away access answer `503` when the change was not stored (SCIM `500`, so the provider repeats it), where they used to answer `200`.
- **New audit action** `security.audit_lost`: the program had to give up audit entries that the database did not take. The entries are in the program log.

## Upgrading from v14.54.0

- **Nothing changes until you turn file storage on.** The database gets one new table (`file_objects`); there are three new settings (`file_storage`, `file_storage_id`, `file_storage_prefix`).
- **Before you turn it on:** set up protected backups (*Admin → Backups*) and keep the encryption key apart from them. The keys of the files are in the database, so files in the storage without the database are unreadable.
- **The access key of the storage** needs write, read, list and delete. Do not use the write-only key of the backups, and no Object Lock on this bucket.
- **Test copies and standby servers:** start a WRM with a copy of the database with `WRM_FILE_STORAGE=local`. It reads the files and never uploads or deletes in the storage of the real installation.
- **Going back to an older version:** first move the files back (*Admin → File storage → Move back to this server*). An older version does not know the storage and shows such recordings as missing.
- **Addon API:** calls that need files of an addon can answer `503` with `E_FILE_STORAGE` while the storage does not answer.

## Upgrading from v14.53.0

- **Database:** four additive columns (`access_requests.target`, `known_hosts.route`, `oidc_providers.accept_no_auth_time`, `oidc_providers.auth_time_seen`). Host key entries with another spelling of an address are renamed at the first start. A previous version starts on the database; it learns some host keys again. No settings change their value.
- **guacd 1.6.0:** with Docker Compose take the new `docker-compose.yml` (image, `command`, health check), then `docker compose pull && docker compose up -d`. On Linux with WRM's own container run `wrm -setup-guacd`; it stops with exit code 1 while a desktop is open, `-force` updates anyway. On Windows and macOS WRM replaces its container by itself when no desktop is open. Update an external guacd by hand, and change a systemd-tmpfiles rule for its session folders from `1d` to `7d`.
- **RDP certificates:** existing connections keep their choice. New ones check the certificate: valid for the name, or remembered on first use; `host_key_policy=strict` needs an approval first. Turn on *Accept any certificate (no check)* for farms and brokers with several certificates, for servers only guacd can reach, and for servers without TLS 1.2. WRM looks up the name of a desktop server itself, so a name only guacd's machine knows must be replaced by the address.
- **Directory sign-in:** WRM wants to see when a user signed in before it accepts a confirmation through the directory. Existing providers go on without it (*Accept a confirmation without a sign-in time* is on) and the Security page shows a warning. At Microsoft Entra ID: **App registrations → your application → Token configuration → Add optional claim → ID → auth_time → Add**. Run *Test sign-in*, then turn the switch off. New providers start with the switch off.
- **Signing out ends more:** sign-out and an expired sign-in (`session_idle_hours`, `session_max_days`) end the terminals, desktops, transfers, manually started tunnels and AI panel sessions of that browser. An open WRM page keeps the sign-in alive, and closing the browser is not a sign-out. Use the start mode *Always* for a tunnel that must stay up.
- **Shares pause while their owner is disabled,** also when the directory refuses the owner or could not verify them (`oidc_unverified_hours`). They work again when the owner can sign in.
- **Shared credentials with a host list:** people who go through their own proxy, or through a jump host or RD Gateway that is not on the list, are refused. Add the hop to the list (`bastion.example.com:22`) or let an administrator define the proxy.
- **Confirmations:** sending a saved password or token to a changed address asks for one always, unless the server's host key was proven before. Replacing a known host key asks always. With `require_step_up=1` also: rotating a credential, a new connection, proxy or BMC with a vault password that no host list allows, updating and restarting WRM, teams, AI profiles, and a Git installation that writes a vault password into a file. API clients get `403` with `step_up: true`. `login_max_failures` wrong confirmations sign that session out (`401` with `signed_out: true`).
- **Only with `jit_enabled=1`:** more connections can need a grant (the same server under another connection or spelling, its BMC, a way through a protected hop), and grants given under weaker terms than the strictest rule stop working. *Always* tunnels to a protected server wait for the grant. Whoever connects through a WRM tunnel proxy needs access to the connection behind it.
- **AI on servers** asks more often, or refuses in read-only sessions: options WRM does not know, recursive searches outside folders such as `/var/log` (`--include='*.log'` helps), git in repositories whose configuration names programs, `awk --assign`, `sed -l`. On Windows servers: `sc query` (`sc.exe query` runs), `Win32_Product`, `Get-ADComputer -Properties *`, `Get-ChildItem … | Get-Content` without a `-Filter`. Checked commands run in `/bin/sh`; approved ones run in the login shell as before. Commands on an allow list still run.
- **Chain tests by an assistant** over MCP and in read-only sessions refuse new checks that contact an address. Test those in the Chains window.
- **Addon apps without `app.identity`:** viewers get no WebSocket. Set `identity` in the addon or make the person an operator of the app.
- **Files:** while a file is replaced, `.wrm-old-…` lies next to it. If one stays after a broken connection, it holds the content from before.
- **Programs started by WRM** (docker, git, pip, ipmitool and others) see only an allow list of environment variables. Whoever passed another variable through WRM's service must configure the program itself.
- **Audit log:** the first start writes `security.audit_mark_created`. A second such entry later means that the record was removed from the database.

## Upgrading from v14.52.0

- **No settings and no database changes.** The rotation list and the guide are there after the update.
- **Audit log:** if *Verify integrity* reported a changed or removed entry after `wrm -lockdown` or `wrm -reset-password`, run it again. Entries of these commands from older versions are accepted now, and their number is shown. If it still reports a problem, that has another reason: investigate it.
- **Going back to an older version** works as before. Its integrity check reports the entries of those commands again.

## Upgrading from v14.51.0

- **Nothing changes by itself.** The key stays where it is until you set `WRM_KEYSTORE` and run `wrm -keystore-wrap`, or run `wrm -rotate-encryption-key`.
- **Database:** no schema change. A wrap or a rotation stores internal values in `app_settings` (a check value of the key, and after a rotation the earlier audit signing keys, encrypted).
- **Going back to an older version** works as before while you use neither. After `-keystore-wrap` an older version does not know the key store: put the plain key back first, otherwise it creates a new key and cannot read the stored secrets. After a rotation an older version works with the new key file, but its integrity check reports the audit entries from before the rotation as changed. With `ENCRYPTION_KEY` in the environment, remove that variable after a rotation.
- **Posture:** on the Enterprise level `encryption_key` is a warning while the key is on the server in plain, also in `ENCRYPTION_KEY_FILE`.
- **Protected backups made with a key store** can be opened by v14.49.0 and newer, but only this version uses the wrapped key inside them.

## Upgrading from v14.50.0

- **Database:** additive column `oidc_providers.require_context` (default 0); an older binary ignores it and then accepts a second factor again.
- **If you use an authentication context to limit devices:** turn on **Accept only these values** in *Admin panel → Directory sign-in* for that provider, then test with **Test sign-in** before you close the window. Without it WRM also accepts a sign-in that shows only a second factor, when the provider reports one (`amr`; Microsoft Entra v2.0 tokens normally do not). Existing providers are not changed by the upgrade.
- **Posture:** with an OpenID Connect provider enabled, *Admin → Security* shows `device_trust` (a warning on Enterprise until every enabled provider requires its context or the access mode is `proxy`).

## Upgrading from v14.49.0

- **Remote desktop clipboard:** since v14.24.0 the clipboard of RDP and VNC desktops was off unless an administrator turned it on. The first start of this version turns it on once (`desktop_clipboard=1`) when the database already has connections and no administrator stored a value. The change is in the audit log as `security.setting_migrated`. Nothing changes when a value was stored, when `WRM_DESKTOP_CLIPBOARD` is set, or on the Business and Enterprise levels. New installations start with it off. To keep it off, set `WRM_DESKTOP_CLIPBOARD=0` before the upgrade, or turn it off in *Security policies → Remote desktop* afterwards.
- **Per connection:** every RDP, VNC and Telnet connection has its own Clipboard switch, on by default, and both switches must be on. If the administrator setting was already on, connections that never stored the option now have the clipboard. Connections saved in the dialog since v14.24.0 with Clipboard unticked stay off; turn them on in the dialog or in the desktop toolbar.
- **File transfer (RDP):** `desktop_file_transfer` stays off. When it is on, each connection must also turn on *File transfer*. The files of a session stay in `/tmp/wrm-drive-*` on the guacd machine until you delete them.
- **Database:** no schema change. An earlier version still starts on the upgraded database.

## Upgrading from v14.48.0

- **Database:** additive tables `backup_runs` and `backup_restore_tests`; the previous binary still starts on the upgraded database.
- **Nothing changes until you turn it on:** `backup_enabled=0`. To set backups up, follow [Disaster recovery](DISASTER-RECOVERY.md): an age key pair made on another computer, a bucket with versioning and Object Lock, and a storage key that may only write.
- **New settings:** `backup_enabled` (`0`), `backup_storage_id` (`0`), `backup_prefix` (`wrm-backups`), `backup_interval_minutes` (`15`, 5–1440), `backup_lock_days` (`30`, 1–3650), `backup_recipients` (empty), `backup_include_key` (`0`). They are changed only in *Admin panel → Backups*, not through the general settings API, and can be forced with `WRM_<KEY>`.
- **WRM SSH certificates (only if you turned on `ssh_ca_enabled`):** connections owned by users who are not administrators no longer get certificates. To allow them, set *Admin panel → SSH CA → Whose connections may use WRM certificates* (`ssh_ca_users`, default `admins`) and list the server accounts in `ssh_ca_user_principals` (default empty). With other templates in `ssh_ca_principals`, list those names too, for example `wrm-*`. Connections of administrators, also shared ones, work as before. If the CA was on in v14.48.0, look through the `ssh_ca.issue` entries of the audit log.
- **Compliance mode is final:** a locked backup cannot be deleted before its date, not even by the account owner. Start with a few lock days and raise them once you know the size.
- **Posture:** on Business and Enterprise, *Admin → Security* now reports missing backups and a missing restore test as errors.
- **Storages:** a storage key that may only write is accepted when it can read the bucket's Object Lock configuration.

## Upgrading from v14.47.0

- **Database:** additive tables `ssh_ca_keys` and `ssh_ca_revocations`; the previous binary starts on the new database and ignores them. No existing table changes.
- **Defaults unchanged on upgrade:** `ssh_ca_enabled=0`, no CA key exists, and existing password, key, external certificate and opkssh logins keep working unchanged. Nothing changes until an administrator creates a CA key, installs it on a server and switches a connection to `WRM_CA`.
- **New settings:** `ssh_ca_enabled` (default `0`), `ssh_ca_ttl_seconds` (default `300`, 60–3600), `ssh_ca_principals` (default `{conn_user}`; templates `{conn_user}`, `{wrm_user}`, `{team:<name>}` and literal text) and `ssh_ca_source_address` (default empty). All are in *Admin panel → SSH CA* and forced with `WRM_<KEY>`.
- **New admin API (administrator + step-up):** `GET/POST /api/admin/ssh-ca`, `POST /api/admin/ssh-ca/rotate`, `POST /api/admin/ssh-ca/retire`, `GET /api/admin/ssh-ca/trusted`, `GET /api/admin/ssh-ca/krl`, `GET/POST /api/admin/ssh-ca/install`, `POST /api/admin/ssh-ca/test-login`, `POST /api/admin/ssh-ca/revoke`; new connection auth method `WRM_CA`. The CA private key is encrypted at rest and never returned or logged.
- **Install helper:** writes `/etc/ssh/wrm_user_ca.pub` and `/etc/ssh/sshd_config.d/50-wrm-ca.conf` (or a marked block in `/etc/ssh/sshd_config` when there is no `Include`), runs `sshd -t` before reloading and restores previous files on failure. The SSH login of the connection needs root or passwordless `sudo -n`.
- **Posture:** with `ssh_ca_enabled=1`, Business and Enterprise report `ssh_static_secrets` (the count of SSH connections that still log in with a stored password or key). Existing connections keep working; switch them gradually after installing the helper and testing the WRM CA login.
- **Audit:** `ssh_ca.create`, `ssh_ca.rotate`, `ssh_ca.retire`, `ssh_ca.issue`, `ssh_ca.install`/`_failed`, `ssh_ca.test_login`/`_failed`, `ssh_ca.revoke`; details carry neutral keys only.

## Upgrading from v14.46.0

- **Database:** additive tables `access_rules` and `access_requests`, additive column `terminal_sessions.grant_id` (default 0) and indexes; the previous binary still starts on the upgraded database (it ignores the new tables and column).
- **Defaults unchanged on upgrade:** `jit_enabled=0`, `jit_max_minutes=480`, `jit_default_minutes=60`, `jit_require_reason=1`; rules can be created while JIT is off, but nothing is gated until `jit_enabled=1` (or `WRM_JIT_ENABLED=1`) and a rule covers a connection. Background monitoring, live status, chain checks and Git checks are never gated.
- **New settings:** the four JIT settings live in *Settings → Policies → Just-in-time access (JIT)* and can be forced with `WRM_JIT_ENABLED`, `WRM_JIT_MAX_MINUTES`, `WRM_JIT_DEFAULT_MINUTES`, `WRM_JIT_REQUIRE_REASON`.
- **Behaviour when enabled:** protected connections show a lock and require an approved request (duration, reason, optional ticket); approval and revocation use `requireStepUp` when enabled; nobody can approve their own request, also not administrators; active grants expire by themselves and revocation/expiry close only sessions opened under that grant; break-glass administrators may bypass with a reason (audited, alerted and notified); lockdown refuses new requests and approvals. Business and Enterprise posture adds `jit_production` (production-tagged connections not covered by a rule). New audit actions `access.*`, notifications `access.requested` / `access.decided` / `access.expiring`, user/API endpoints under `/api/access/` and `/api/admin/access-rules`. Help article `access-requests` (English and Croatian).

## Upgrading from v14.45.0

- **Database:** additive column `user_identities.email_verified` (integer, default `0`); an older binary ignores it. Existing linked identities keep `0` until they sign in again with an ID token that carries `email_verified=true`, so `cf_access_email_login` never trusts an unverified e-mail.
- **Defaults unchanged on upgrade:** `access_mode` stays `any`, `share_listen_addr` stays empty and existing addresses keep working. `install_profile` is inferred from `LISTEN_ADDR` (server when it is not loopback, otherwise personal); the first-run wizard asks new installations. `install_profile=personal` with a non-loopback `LISTEN_ADDR` keeps the main listener on loopback (same port) and logs a warning; turn on `share_listen_addr` to share.
- **New settings:** `install_profile`, `share_listen_addr` (HTTPS-only share listener, serves only share routes, restart required), `access_mode` (`any`/`allowlist`/`proxy`), `access_allow_cidrs`, `cf_access_team_domain`, `cf_access_aud`, `cf_access_email_login` (default off). All are in *Settings → Policies → Access model* and forced with `WRM_<KEY>`.
- **Allowlist:** connections outside `access_allow_cidrs` are closed before TLS/HTTP; loopback is always allowed. Changing the list or mode asks for step-up and a list that excludes your current address is refused (`WRM_TRUSTED_PROXIES` must be set before `access_mode=proxy`).
- **Proxy mode:** requires a non-empty `WRM_TRUSTED_PROXIES` list (not `WRM_TRUST_PROXY=1` alone). Add Cloudflare Access settings to verify `Cf-Access-Jwt-Assertion` on every request; local loopback `/healthz` and `/api/health` stay exempt. Optional e-mail sign-in uses only verified linked OIDC identities.
- **Security levels:** Business and Enterprise require `allowlist` or `proxy`. If neither is configured, upgrading/applying the level records an `access_mode` deviation instead of locking administrators out; configure the allowlist or proxy, switch the mode, then remove the deviation.
- Share links now show the share listener address when configured; existing links keep working on the main listener. No existing behaviour changes until you turn on a profile, share listener or access mode.

## Upgrading from v14.44.0

- No database migrations or new settings. The database keeps its format; an older binary can still read it.
- **System services:** the data directory moves to `%ProgramData%\WRM` (Windows), `/var/lib/wrm` (Linux/BSD) or `/Library/Application Support/WRM` (macOS); `-data-dir DIR` overrides it. To move an existing installation, stop WRM, run `-install-service` again with the new binary (it copies the database with `VACUUM INTO`, copies the key to `<data dir>/keys/wrm.key`, moves `ENCRYPTION_KEY_FILE`, writes the new environment file and leaves `MOVED-TO-<dir>.txt` in the old folder), then start the service. It refuses while WRM still holds the old database.
- **Startup permissions:** if the service data directory, database, key or environment file can be read or changed by other accounts, WRM logs and audits `system.insecure_service_data` and shows the critical posture check `service_data_dir`. On Home it keeps running with a warning; on **Business and Enterprise it refuses to start** until the data is moved or permissions are restricted. Move before upgrading those levels.
- **Keys:** existing `<DB>.key` / `ENCRYPTION_KEY` / `ENCRYPTION_KEY_FILE` keep working. New keys generated by a system service are written to `<data dir>/keys/wrm.key`. On Windows, `ENCRYPTION_KEY_DPAPI=1` protects the key file with machine-scope DPAPI; it is only readable on the same computer. `-uninstall-service` still never deletes data.

## Upgrading from v14.43.0

- No database migrations, new settings or endpoints.
- **HTTPS posture:** when WRM listens on a non-loopback address without TLS, **Admin → Security** shows a critical item with **Use a self-signed certificate**. It writes `HTTPS_SELF_SIGNED=1` and `HTTPS_SELF_SIGNED_HOSTS` into the service environment file (existing variables kept) and asks for a restart; or configure `HTTPS_CERT_FILE` / `HTTPS_KEY_FILE` or an HTTPS reverse proxy with `WRM_TRUSTED_PROXIES`.
- **`require_https`:** for non-loopback plain HTTP requests, API/MCP/OAuth/WebSocket calls are refused with a JSON 403 and browser pages redirect to `https://`; health checks (`/api/health`, `/healthz`) and loopback stay available. Business and Enterprise still force `require_https=1`.
- First-run setup over plain HTTP on a non-loopback listener offers self-signed HTTPS; addon app dialogs warn when an app runs on its own port over plain HTTP and recommend HTTPS or App domain.

## Upgrading from v14.42.0

- No database migrations, new endpoints or permissions. `addon_app_ports` / `WRM_ADDON_APP_PORTS` now also accept one port (`84`) or a range starting at 1 (`84-85`) up to 65535; a value containing WRM's own listener port is refused with that port named. The default `18780-18879` and empty behavior are unchanged; other port-range settings still require 1024-65535.
- On Linux, a service that listens on ports below 1024 (including addon App ports) needs `AmbientCapabilities=CAP_NET_BIND_SERVICE`; without it, opening an instance shows that the port is not permitted and WRM keeps running. Each open app instance uses one port; browsers block some low ports (for example 87 and 95). Local app instances still never dial target ports below 1024.

## Upgrading from v14.41.0

- No database migrations. New RDP connection option `winrm_pin` and new setting `winrm_require_tls` (default `0`, forced `1` on Business and Enterprise). New endpoint `POST /api/connections/{id}/winrm-cert`.
- **Home level:** WinRM connections over HTTP or HTTPS without verification keep working. The RDP dialog warns (in red for domain accounts) and the security posture page counts them; switch them to HTTPS 5986 and pin the certificate (**🔐 Fetch certificate**) when you can.
- **Business and Enterprise:** `winrm_require_tls` is forced on, so the AI and MCP refuse WinRM over plain HTTP and HTTPS without a verified or pinned certificate, with an error that says what to change. Check **Admin → Security → WinRM connections without a verified server** before upgrading, and enable an HTTPS listener on those servers (see the help article *AI and MCP on Windows servers*).
- A certificate pin follows the key: a renewed certificate with a new key must be fetched and pinned again.

## Upgrading from v14.40.1

- No database migrations. New setting `update_allow_unsigned` (default `0`, forced `0` on Business and Enterprise) and new environment variable `WRM_TRUSTED_PROXIES`.
- **Behind a reverse proxy:** set `WRM_TRUSTED_PROXIES` to the proxy's address or range (for example `127.0.0.1` when the proxy runs on the same host). `WRM_TRUST_PROXY=1` alone still works on Home but logs a warning and shows one on the security posture page; on **Business and Enterprise** the forwarding headers are ignored until the list is set, so IP limits, audit addresses and the HTTPS check would see the proxy's address.
- **Own release repository (`update_repo`) without a signing key:** the self-update is now refused. Add the publisher's key in Policies → Updates (`update_signing_keys`) or, on Home, turn on **Allow unsigned updates**; such updates are audited (`system.update_unsigned`). The default repository is unchanged, in any letter case.
- **Zabbix monitoring:** direct agent and API targets on cloud metadata or link-local addresses are refused, and with `egress_policy=public_only` private ones too, unless listed in `egress_allow_hosts`. Saving a different Zabbix API host needs the API token again; changing the address, API URL or token asks for step-up when `require_step_up` is on.
- **Shared terminals** no longer run auto-run snippets or the start-directory bookmark.

## Upgrading from v14.40.0

- No database migrations, setting changes or new endpoints.
- **Settings → Addons** no longer stays on `…` when an addon is installed; the Bitwarden runtime progress card renders again.
- Users who never chose an interface mode now start in **Advanced** (was Simple since v14.36.0). A saved choice and the `ui_mode_lock` setting are unchanged.
- The Activity panel and button use the 🧾 icon instead of 🗂.

## Upgrading from v14.39.0

- No database migrations or setting changes. **Bitwarden runtime is no longer prepared automatically when opening the Bitwarden tab**: an administrator clicks **Prepare runtime** after reading what will be downloaded. The progress panel now shows the current step, start/elapsed time, download bytes and an always-visible log, and `GET /api/bitwarden` adds `phase`, `started_at`, `finished_at`, `done_bytes` and `total_bytes`. Existing installed runtimes need nothing.
- **Bitwarden sign-in:** errors such as two-step login required, wrong master password, invalid personal API key, TLS certificate or unreachable server are now reported inline instead of silently; the authenticator code field is visible in the main form (code only when 2FA is on), personal API credentials are optional in a collapsed section, and server/email are stored in this browser (`wrm_bw_login`, no secrets). Total sign-in timeout is 100 s server-side/105 s browser-side.

## Upgrading from v14.38.0

- No database migrations, setting changes or new required permissions. The new admin-only `POST /api/bitwarden/runtime/install` endpoint starts the runtime preparation.
- On native builds, the first administrator who opens **Keys & credentials → Bitwarden** triggers a one-time automatic download of the pinned Node.js v26.15.1 archive (official nodejs.org, SHA-256 verified) and `@bitwarden/cli@2026.9.1` (npm, install scripts disabled), stored privately in `<DB>.bitwarden/runtime/`. If `WRM_BITWARDEN_CLI` or a system `bw` exists it is still used instead; Docker images already include the CLI and need no download. Set `WRM_BITWARDEN_NPM_REGISTRY` to use an npm mirror.

## Upgrading from v14.37.0

- No database migrations, setting changes or new endpoints.
- **Settings → Addons** now shows an administrator **Addon health and trust** summary and per-addon source, status, capability explanations, permissions list and background-check health; it reads the existing addon list and `instances/{id}/jobs` endpoint only. No addon permission or approval rule changed.

## Upgrading from v14.36.0

- No database migrations, setting changes or new endpoints.
- The Git workspace Simple mode now shows the **Deployment confidence** card (summary chips, what-runs-where matrix, Show link) and the deploy review shows a live **Risk summary**. They only read the existing environment, plan and history endpoints; permissions, confirmations, locks, backups and rollback rules are unchanged.

## Upgrading from v14.35.0

- New setting `ui_mode_lock` (bool, default off): **Admin → Policies → Appearance → Lock Simple interface mode** forces Simple for everyone and disables the switch.
- New whitelisted key `prefs` on the existing per-user UI endpoint `/api/me/ui/prefs`: holds `{"mode":"simple"|"advanced"}`; no database migration (the `user_ui` table already exists) and no new permission. The browser also caches the choice in `localStorage` (`wrm_ui_mode_<user id>`). Existing users start in Simple by default and can switch to Advanced in **Settings → General**, the account menu or the command palette.

## Upgrading from v14.34.0

- No database migrations. Local instance data is stored in the existing `addon_instances.app_conf` JSON (`local`, `exe`, `offer`, `local_port`, `owner`, `owner_name`); an older binary ignores these fields and sees such an instance as not configured.
- New settings `addon_local_offers` (default `ask`; Business and Enterprise force `ask`) and `addon_app_local` (default `admins`). Nothing changes until a program publishes an offer; set `addon_local_offers=off` to ignore offers.
- New endpoints `GET /api/addons/offers` and `POST /api/addons/offers/<id>/accept` (administrators); `offers` is now a reserved addon id.
- WRM now writes its local address on start: Windows `Url` under `HKLM\SOFTWARE\WRM PRO` (service) or `HKCU\Software\WRM PRO`, Linux `/etc/wrm/url` (service or root) or `~/.config/wrm/url`. It is skipped (and a stale value removed) when WRM listens on one non-loopback address only.

## Upgrading from v14.33.0

- Database: new column `users.ai_profile` (text, default empty = the default profile). Additive; an older binary ignores it.
- New setting `ai_profile_default` (`WRM_AI_PROFILE_DEFAULT`), default `policy`: every user keeps the current AI policies until an administrator picks a profile. Users with another profile get that profile's modes, scopes, approvals in the AI app and full access instead of `ai_modes` / `ai_mcp_modes` / `ai_mcp_scopes` / `ai_mcp_elicitation` / `ai_full_access*`; mode rules and the security level still narrow it.
- Narrowing a user's profile revokes that user's AI connections whose mode or scopes the new profile does not allow; the AI app signs in again.
- `find … -maxdepth 1 -type f -name … -delete` outside system trees now asks for an approval (rule `delete_top_files`) instead of being refused as `rm_root`. Administrators who want it refused add a pattern to `ai_blocked_commands`.
- Approval questions and deferred results now contain a link `<WRM address>/?approval=<id>`; set `ai_mcp_public_url` if the address the AI app uses is not the one your browser uses.

## Upgrading from v14.32.0

- No database migrations or setting changes.
- New **Home** panel (`home` in the layout; existing layouts get the tab in the right zone) with dashboard cards, pinned connections, quick actions and the administrator setup checklist. It reads existing endpoints (`/api/connections`, `/api/status`, `/api/mcp/active`, `/api/ai/config`, `/api/git/check/jobs/current`; administrators also `/api/admin/security` and `/api/admin/users`) and stores checklist ticks and the hide/show choice only in this browser per user (`localStorage` keys `wrm_onboarding_<user id>` and `wrm_onboarding_hidden_<user id>`), without secrets. No new server endpoint or permission.

## Upgrading from v14.31.0

- No database migrations or setting changes.
- New **Activity** panel (`activity` in the layout; existing layouts get the new tab in the right zone) and top-bar 🗂 button. It reads existing endpoints (`/api/mcp/active`, `/api/ai/config`, `/api/ai/sessions`, `/api/git/check/jobs/current`) and watches the browser's own file-transfer state; Git check and transfer history are stored only in this browser per user (`localStorage` keys `wrm_activity_git_<user id>` and `wrm_activity_local_<user id>`), without secrets. No new server endpoint or permission.

## Upgrading from v14.30.0

- No database migrations or setting changes.
- Pinned and recent connections are stored per user only in this browser (`localStorage` keys `wrm_pin_conns_<user id>` and `wrm_recent_conns_<user id>`); nothing is sent to the server and no secrets are stored. The star button and **Pin to top** in the context menu toggle a pin; opening a connection (including from the command palette) adds it to Recent.

## Upgrading from v14.29.0

- No database migrations or setting changes.
- The command palette (`Ctrl/Cmd+K`) now also lists open windows and layout panels; choosing a window focuses it and choosing a panel shows or activates it. No new endpoint or permission is added (it uses the existing window focus and layout functions).

## Upgrading from v14.28.0

- No database migrations or setting changes.
- New optional `plan: true` on `POST /api/ai/sessions` (assistant panel only) starts plan mode; the UI checkbox **Plan first** is on by default for new sessions. Existing clients that do not send `plan` keep the previous behaviour.
- New `POST /api/ai/sessions/{id}/plan` with `{decision: "approve"|"deny", plan?, note?}` decides a waiting plan; the session's own user only. New SSE events `plan_required` and `plan_resolved`; session views include `plan_mode`, `plan_state` and `plan`. Plan approval never changes permissions or auto-approves tool calls.

## Upgrading from v14.27.0

- No database migrations or setting changes.
- New admin-only **Admin panel → Diagnostics** tab and `GET /api/admin/diagnostics` (read-only doctor checks plus runtime info; no secrets). Non-administrators receive 403.
- `/healthz` keeps answering 200 with `status` and `version` and now also includes `ready` and `checks` (`database`, `encryption_key`, `data_dir`); if the encryption key or data directory is missing it answers 503 with `"ready":false`.

## Upgrading from v14.26.0

- No database migrations or setting changes.
- **Test connection** now returns `steps`, `route` and `credential` (display-only, no secrets) alongside `ok`, `message`, `latency_ms` and `hostkey`. The SSH test also checks that a shell/PTY (or SFTP subsystem) session can be opened after login; a login that cannot open a session is reported as a failing session step.
- Right-click a connection → **Diagnose connection** opens the new diagnostics panel; **Test connection** in the connection dialog shows the same stages inline with a **Details** button.

## Upgrading from v14.25.0

- No database migrations or setting changes.
- New **AI activity** panel (Panels menu or the right-panel tabs): Now shows your running AI sessions and connected AI apps, Needs you lists every waiting approval across sessions with risk cards and an editor where the engine allows editing, History shows recent sessions and their last steps. Layout placement is remembered like other panels; existing layouts get the new tab next to Sessions and AI sessions.
- The top bar gains an AI activity button (📡) with a badge for waiting approvals; clicking it opens the approval inbox. Approvals now include display-only `risk`, `rule` and `editable` fields; no permission rules changed.
- `/api/mcp/active` pending entries include `mode`, `purpose`, `title` and `started_at`; stored kept-for-later entries include `mode` and `purpose`. Old clients ignore the extra fields.

## Upgrading from v14.24.0

- No database migrations or setting changes.
- New command palette: press `Ctrl/Cmd+K` or click the search icon in the top bar; recent items are stored per user in this browser only.
- New CLI diagnostics: `wrm doctor` (or `wrm -doctor`) and `wrm -doctor-json`; read-only, safe while the server runs, never prints key material.

## Upgrading from v14.23.1

- No database migrations. New policies appear in **Security policies**: `terminal_clipboard_write` (default off), `terminal_links` (default confirm; http/https only), `terminal_inline_images` (default off), `desktop_clipboard` (default off), `desktop_file_transfer` (default off). `tunnel_remote_forward` now defaults to `off`.
- Terminal OSC 52 clipboard writes are blocked unless `terminal_clipboard_write` is turned on. Terminal links ask before opening; only http/https are allowed. Replay terminals use the same rules.
- Remote desktop clipboard requires `desktop_clipboard=1` and the connection's `clipboard=true` option; audio also needs the connection's `audio=true`; browser file streams need `desktop_file_transfer=1`. Existing connections with explicit options keep them, but the global policy gates them.
- Business and Enterprise enforce the safe values for the five new policies (managed as audited deviations if kept looser).
- Managed guacd containers start with dropped capabilities, `no-new-privileges` and a 128-process limit; recreate an existing `wrm-guacd` container to apply the new flags.

## Upgrading from v14.23.0

- No database, setting or behaviour changes; documentation only.

## Upgrading from v14.22.0

- No database or setting changes.
- Addon app cookies are now all prefixed `a<instance>_<name>` in the browser (the app still receives the original name). Apps whose own panel JavaScript reads `document.cookie` should use the prefixed name or rely on the server.
- Addon updates whose manifest changes app paths/readPaths/stepUpPaths, MCP tool paths/params/descriptions, server field globs/push or job definitions are installed disabled until the permission sheet is approved again.
- Addon notifications from the panel are limited to the instance owner, operators and administrators; per-user rate limit is 5/min and per addon 30/min.
- Encoded traversal (`%2e%2e`, `%5c`, double encoding) in addon app/HTTP paths is refused.

## Upgrading from v14.21.1

- No database or setting changes.
- Locked sign-in sessions now receive 423 on password changes, session management, step-up, OIDC start and connection authorization (SSH/desktop/files/shares/API); unlock first.
- Notification channel and AI provider changes need step-up when `require_step_up` is on; changing a notification endpoint or AI provider base URL/kind requires entering its secret again.
- Admin e-mail changes need step-up when `require_step_up` is on. A pending host key can only be accepted by the user who requested it, and replacing an existing trusted key is administrator-only.

## Upgrading from v14.21.0

- No database or setting changes. This release only fixes the release asset upload so the automatic signed release can be published.

## Upgrading from v14.20.0

- **WRM now binds to `127.0.0.1` by default.** For access from other computers set `LISTEN_ADDR=0.0.0.0:8080` (or a specific address), or put a reverse proxy on the same host in front of it. The official container image and `docker-compose.yml` already set `LISTEN_ADDR=0.0.0.0:8080`; for voice, compose also sets `WRM_TURN_BIND=0.0.0.0`. TURN listens on `turn_bind` (default `127.0.0.1`). Addon app listeners stay on loopback unless WRM listens on one specific interface.
- **New defaults:** `ai_mcp_modes=read_only,ask`, `ai_auto_until_grant=0`, `ai_sensitive_reads=deny`, `ai_full_access_blocked=deny`, `network_tools=admins`. Existing installations that explicitly stored other values keep them unless a Business or Enterprise level forces them; review the AI and network policies before upgrading.
- **Guard and approvals:** recursive deletes under protected data trees, glob/substitution targets, `find`/`xargs`/wrappers, disk wipers, encryption/archiving of protected data, cloud destroy commands and PowerShell/cmd cleanup loops are refused; full access no longer overrides the core destructive class. Use a specific allow-listed workdir or let the user run those commands outside the AI when needed. Five blocked destructive attempts in two minutes turn on the AI kill switch and alert administrators.
- **Setup code:** a first registration from loopback behind a wildcard listener (`:8080` or `0.0.0.0:8080`) now needs the setup code. Service installs on Windows copy the binary into `%ProgramFiles%\WRM\wrm-pro.exe`.
- A newer binary dropped into the installation folder is used only when `SHA256SUMS.txt` and its `.sig` verify with the release key. Use the built-in update or place the complete release (manifest, signature and binaries) together.

## Upgrading from v14.19.2

- No database changes and no new settings, but several defaults and behaviours changed:
  - `ai_mcp_scopes` defaults to `read_logs,run_readonly`; an installation still storing the old default (`read_logs,run_readonly,run_with_approval,edit_file_with_approval,transfer,addons.manage`) is narrowed to the new default on startup. Add the write/edit/transfer/addon/storage scopes you need in the policy to offer them again.
  - `ai_mcp_elicitation` defaults to off. If you want approvals in MCP apps, turn it on explicitly; destructive commands, full-access refusals and addon/host changes always require approval in WRM and step-up when `require_step_up` is on.
  - AI connections in automatic mode now count actions on the server across sessions, and clients cannot set `used` or `until`. Storage writes and deletes need an active automatic window whose allow/path list matches the action, and use the same action budget.
  - Kept-for-later approvals are discarded by revocation, grant edit, kill switch, lockdown and policy changes, and are bound to the connection, mode and permission policy.
- Creating a token, approving OAuth consent and enabling user full access ask for step-up when `require_step_up` is on. Changing or resetting a password revokes the user's AI connections (MCP tokens).
- MCP clients with the `chains` scope can only test, read or draft chains whose server connections are in the AI connection's `conn_ids`.

## Upgrading from v14.19.1

- No database or setting changes.
- Release assets keep their names; `container-digest.txt` is new and records the immutable image digest (`ghcr.io/.../wrm-pro@sha256:...`). Docker users can pull the version tag or that digest.
- `SHA256SUMS.txt.sig` is still signed by the release key; the workflow now signs it in a separate job with `cmd/release-sign` built from source, and publishes only after the signature and container digest exist.
- GitLab mirror: pushes to `main` and `v*` tags run the mirror immediately; other branches are mirrored by the daily run or a manual dispatch.

## Upgrading from v14.19.0

- No database or setting changes.
- AI sessions: commands with `$'…'`, `$"…"`, `$[…]` or brace expansion (`file{a,b}`) now always need approval, also in automatic mode with `*` allowed; rewrite them with plain quotes and full paths to run them automatically. Read approvals can no longer be edited.
- `win_files` refuses 8.3 short names, alternate data streams and paths through links or junctions: use the real long path.
- A Git repository with unsafe file paths (absolute, `..`, backslash, tab) can no longer be deployed; a cached listing of such a commit is refused too.

## Upgrading from v14.18.0

- New tables `monitor_events` and `monitor_rollups` (created on start); `monitor_profiles` and `monitor_samples` are unchanged. v14.18.0 still starts on the database and ignores the new configuration fields.
- Servers without saved monitoring settings now default to the agentless mode. Saved settings keep their Zabbix transport; switch a server to *Agentless over SSH* in its settings if you want it.
- Saved settings without alert limits get the defaults (CPU 85/95 %, memory 85/95 %, swap 50/80 %, disk and inodes 85/95 %, load 1.5/3 per core, 2 polls in a row, certificates 14 days, pending reboot on). A server that used to be healthy can therefore show *Warning*, for example for a nearly full disk.
- Watched services (`systemd:` and `docker:`) are now checks; the list is kept and more kinds can be added.

## Upgrading from v14.17.0

- No database changes: notification routes are kept in the instance settings (`addon_instances.app_conf`).
- New AI connection scope `addon_tools`. It is not in the default `ai_mcp_scopes`; add it there to let users give AI connections the tools of addons. Existing AI connections do not get it.
- Addon notifications queue as rows of the administrator who saved the routes, so that administrator's language and quiet hours apply.

## Upgrading from v14.16.0

- Database: new tables `connection_fields`, `connection_secrets` (addon fields and secrets per connection), `addon_job_history` and `addon_job_events` (24 hours of background check history; older rows are pruned every hour). Older versions ignore them.
- New setting `addon_servers` (default `all`): who may use addons with `servers.read`.
- Addons with `jobs` make WRM open the SSH connection of each configured instance in the background, also when nobody has the app open. Disable the addon or remove the instance's server to stop it.
- Removing a connection also removes its addon fields and secrets.

## Upgrading from v14.15.9

- Database: `addon_instances` gets the column `app_conf` (added on start; older versions ignore it). The instance key of an app is kept with the addon secrets (`wrm.app`).
- New settings `addon_app_ports` (default `18780-18879`), `addon_app_domain` (empty) and `addon_app_idle_minutes` (30). Ports are opened only when someone opens an app window; set `addon_app_ports` empty to never open them.
- WRM's own CSP gets `frame-src 'self'` plus the app origins (port mode: any port of WRM's host name; domain mode: `*.<addon_app_domain>`).
- Requests whose host is `app-<n>.<addon_app_domain>` go to the app proxy, not to WRM.

## Upgrading from v14.15.8

- No database or setting changes.
- The connection tree opens a connection on the second click of a double-click; scripts that dispatched a synthetic `dblclick` on a `.conn-item` should click twice (or send a click with `detail: 2`).

## Upgrading from v14.15.7

- No database or setting changes.
- API clients that matched raw SQLite error texts: duplicates now answer 409 *An entry with this name already exists*, a busy database 503; the full error is in the server log.
- The remote desktop no longer reads the local clipboard when the pointer enters it, only on focus and before Ctrl+V / Shift+Insert.

## Upgrading from v14.15.6

- No database or setting changes.
- A remote desktop tab that sends nothing for 3 minutes is closed by the server (normal browsers ping every few seconds, also in the background).
- Stopping or restarting WRM now ends open terminals and desktops first; users see "WRM is stopping".
- Upload requests with more than 32 form fields ignore the extra fields.

## Upgrading from v14.15.5

- No database or setting changes.
- Users whose policy turns remote desktop off no longer see RDP, VNC and Telnet in the connection forms, and existing connections of those types do not open for them (the server already refused them).
- Croatian: *Admin panel* is now *Administracija* in the interface and the help.

## Upgrading from v14.15.4

- No database or setting changes.
- With *Interface size* other than 100 %, terminals render their font scaled by that size inside an unzoomed box; the terminal font size setting is unchanged. Custom CSS that set `zoom` on `.term-host` should be removed.
- Closing a window or the browser tab with a connected remote desktop now asks first (*Confirm before closing* in Settings still controls the window prompt).

## Upgrading from v14.15.3

- No database changes, no new settings.
- Claude plugin 1.2.7 (skill text only). If an old MCP server or claude.ai connector named `wrm` shows "needs authentication", remove it (`claude mcp remove wrm -s user`, or claude.ai → Settings → Connectors); the plugin's server is `plugin:wrm-pro:wrm`.

## Upgrading from v14.15.2

- No database changes, no new settings.
- MCP sessions stay 24 hours without requests (was one hour), and a request with a session id WRM no longer knows (after a restart) continues under the same valid token instead of answering 404; the audit log shows `mcp.resumed`.
- Claude plugin 1.2.6: update the plugin (or download the Claude Desktop extension again) for the bridge that reopens one session for parallel calls.

## Upgrading from v14.15.1

- No database or setting changes.
- `run_powershell` sends the script on the WinRM input stream instead of the command line; scripts up to 8000 characters work. Nothing to change on the Windows server.

## Upgrading from v14.15.0

- No database changes.
- New setting `ai_mcp_max_connections` (default 1000, `WRM_AI_MCP_MAX_CONNECTIONS`): servers per AI connection, previously fixed at 50. Existing AI connections keep their servers.
- Claude plugin 1.2.5: update the plugin (or download the Claude Desktop extension again, or rerun the "All AI apps" setup) to get the bridge that keeps WRM's tools while WRM is not reachable at start. The bridge saves `~/.wrm/mcp-tools.json` next to `~/.wrm/mcp.json`; `WRM_MCP_INIT_TRIES` (default 3) sets how often it tries a refused connection at start.

## Upgrading from v14.14.1

- No database changes. RDP connection options gain `winrm` (`off`, `http`, `https`), `winrm_port` and `winrm_verify`; an older binary ignores them.
- New setting `ai_windows` (default on, `WRM_AI_WINDOWS`): AI and MCP on RDP connections with PowerShell remoting. Nothing changes until a user switches WinRM on for a connection.
- AI connections (MCP) may now include RDP connections with WinRM; `list_connections` marks them as Windows, and the MCP tool list gains the `win_*` tools and `run_powershell` (scopes `read_logs`, `run_readonly`, `run_with_approval` as for SSH).
- Built with Go 1.27.5 and updated `pkg/sftp` and `x/crypto` (security fixes); nothing to change.
- WinRM needs the server's listener (5985 or 5986) reachable from WRM or from the connection's jump host; a saved proxy is not used for WinRM.

## Upgrading from v14.14.0

- No database, setting or API changes. The fix for admin tabs opened from Help is in the browser only.
- The GitHub wiki is now generated from the help articles by the `Wiki` workflow; edit `remote-manager/help/en|hr` instead of wiki pages.

## Upgrading from v14.13.0

- No database changes. The setting `ai_help` (who may use the help AI: `assistant` = same as the AI assistant, default; `off`, `admins`, `all`) is new and can be forced with `WRM_AI_HELP`.
- New API: `GET /api/help`, `GET /api/help/articles/{id}`, `GET /api/help/search`, `GET /api/help/ai`, `POST /api/help/ask` (signed-in users) and `POST …/ai/providers/{id}/models/sync`. Help questions are audited as `help.ask` without their text; model refreshes as `ai.provider_models_synced`.
- Behaviour: the AI service wizard adds every model the service offers after a passing test. Users still see only models allowed by *Allowed models* (`ai_models`); set it if a long list is not wanted.
- **F1** opens Help unless a terminal has the focus (the terminal keeps F1).
- AI apps connected over MCP see one more read-only tool, `wrm_help`.

## Upgrading from v14.12.0

- No database or setting changes.
- *Settings → Data*: the rows *Import from mRemoteNG*, *Import OpenSSH config* and *Import from PuTTY* are replaced by **Import from another tool**. The old API endpoints (`/api/config/import/mremoteng`, `/sshconfig`, `/putty`) still work; new are `POST /api/config/import/auto` and `GET /api/config/import/formats`.
- Behaviour: an import now judges duplicates per folder. A server that is in two folders of the source file is imported into both; before it was imported once. Importing the same file again still skips everything.

## Upgrading from v14.11.9

- No database or setting changes.
- New read-only API `GET /api/git/refs?app=` (needs the Git workspace like the other `/api/git` calls).
- *Tools → Serial / USB devices…* follows the existing `serial` policy (Admin → Policies). It talks to devices on the computer running the browser, never on the WRM server, and needs a Chromium-based browser over **HTTPS or localhost**: on plain `http://` from another computer the browser hides Web Serial and the manager says so. WRM's `Permissions-Policy` header does not block `serial`.

## Upgrading from v14.11.8

Replace the executable/AppImage/container and keep the database and encryption key. No database, API or setting change. Behaviour: a desktop session whose guacd does not answer `select` within 8 seconds, or whose target shows no frame within 45 seconds after guacd's *ready*, now ends with an error (status `failed`, audit `desktop.error`) instead of waiting.

## Upgrading from v14.11.7

Replace the executable/AppImage/container and keep the database and encryption key. No database migration. Two new settings: `appearance_lock` (`0`) and `appearance_shared_themes` (`[]`, managed from *Settings → Appearance*); `/api/auth/me` returns them in `appearance.lock` and `appearance.shared`. Nothing changes until an administrator uses them.

## Upgrading from v14.11.6

Replace the executable/AppImage/container and keep the database and encryption key. No database, API or setting change.

## Upgrading from v14.11.5

Replace the executable/AppImage/container and keep the database and encryption key. No database or API change. The clipboard history in the browser is converted to the new format on first load; pins and the recently used snippets are kept in the browser only.

## Upgrading from v14.11.4

Replace the executable/AppImage/container and keep the database and encryption key. The database gets one new column, `share_links.allow_tunnel_edit` (off); an older binary still starts on it. Existing shares keep exactly what they allowed: *start and stop tunnels* stays as it was, and adding or editing tunnels stays off until the owner turns it on.

## Upgrading from v14.11.3

Replace the executable/AppImage/container and keep the database and encryption key. No database change. New MCP tool `wait_for_approval`; while a tool call waits for an approval WRM sends a `notifications/message` (logger `wrm.approval`) on the call's event stream. Update the WRM PRO Claude plugin to 1.2.4 (`/plugin` in Claude Code, or upload the new `claude-plugin-wrm-pro.zip`) and download the Claude Desktop extension again to get the desktop notifications; set `WRM_MCP_NOTIFY=0` for the bridge to turn them off.

## Upgrading from v14.11.2

Replace the executable/AppImage/container and keep the database and encryption key. No database change and no API change. The WRM PRO Claude plugin is now 1.2.3: update it in Claude Code (`/plugin`) or upload the new `claude-plugin-wrm-pro.zip`; download the Claude Desktop extension again from *Settings → AI connections* to get the same bridge. `~/.wrm/mcp.json` stays as it is, so no new sign-in is needed.

## Upgrading from v14.11.1

Replace the executable/AppImage/container and keep the database and encryption key. No database change and no API change. The ▦ *Panels* button is no longer in the top bar while the Workboard is available: its list is now the *Panels* section of the **▤ Workboard** menu (a panel's ⋯ → *Panels…* opens it too).

## Upgrading from v14.11.0

Replace the executable/AppImage/container and keep the database and encryption key. Additive migration: a new table `connection_order` (your position of each connection in its folder); a previous version still starts on the database and lists connections by name again. New endpoint `POST /api/connections/order`; `GET /api/connections` returns your order and a `sort_order` per placed connection.

## Upgrading from v14.7.2

Replace the executable/AppImage/container and keep the database and encryption key; nothing is migrated. *Shares*, *Lock now* and *Sign out* are now in the account menu on your avatar (top bar, left of the AI button). Between 761 and 1024 px the right panel is a drawer opened with 🗂.

## Upgrading from v14.7.1

Replace the executable/container and keep the database and encryption key. The database gets two new columns on `share_links` (`allow_tunnels`, `allow_edit`, both off); an older binary still starts on it. Existing shares behave as before until you turn the switches on.

## Upgrading from v14.7.0

Replace the executable/container and keep the database and encryption key. No database change. New setting `hsts` (default on, as before). If you start a **new** installation and create the administrator from another computer, enter the setup code from WRM's console/log or from `first-admin-setup-code.txt` next to the database; existing installations are not affected.

## Upgrading from v14.6.3

Replace the executable/AppImage/container and keep the database and encryption key; nothing is migrated. Addons may declare the new capability `chains.read` (apiVersion 2, with a panel); the permission sheet shows it, and an update of an installed addon that adds it waits for a new approval. New API `GET /api/addons/{key}/instances/{id}/chains`, `GET …/chains/{chain}` and `POST …/chains/{chain}/check`; the panel context's `features` adds `chains`. See [Addons](../README.md#addons).

## Upgrading from v14.6.2

Replace the executable/AppImage/container and keep the database and encryption key; nothing is migrated. `GET /api/proxies` adds `tunnel_offers` (your dynamic tunnels not yet used by a proxy). Log discovery always skips folders named `venv*`, `.venv*`, `virtualenv*`, `site-packages`, `dist-packages`, `node_modules`, `__pycache__`, `.git`, `.tox`, `.mypy_cache` and `.pytest_cache`, in addition to the excluded names of *Log settings*.

## Upgrading from v14.6.1

Replace the executable/AppImage/container and keep the database and encryption key. The table `auth_links` and the `users` column `activation_pending` are added; v14.6.1 still starts on the database. New policies `password_reset_mail` (`all`; the Enterprise level requires `users`, so such an installation shows it as a check to fix in *Admin panel → Security*) and `registration_verify_email` (on). New public API `/api/auth/forgot`, `/api/auth/reset`, `/api/auth/activate`; `GET /api/auth/config` adds `password_reset` and `registration_email`, `POST /api/auth/register` takes `email`, `POST /api/admin/users` takes `email` and `invite`, `GET /api/admin/users` adds `activation_pending`. See [Forgot password, invitations and registration](../README.md#forgot-password-invitations-and-registration).

## Upgrading from v14.6.0

Replace the executable/AppImage/container and keep the database and encryption key. Two tables (`mail_settings`, `mail_outbox`) and the `users` columns `email`, `email_verified`, `email_pending`, `email_token`, `email_token_at` are added; v14.6.0 still starts on the database. Nothing is sent until an administrator sets up and turns on *Admin → E-mail*. New policies `mail_security_notices` and `user_email_self` (both on), new API `/api/admin/mail`, `/api/me/email`, `/api/auth/verify-email`; `GET /api/admin/users` adds `email`, `email_verified`, `email_pending` and `PUT /api/admin/users/{id}` takes `email`. See [E-mail](../README.md#e-mail).

## Upgrading from v14.5.1

Replace the executable/AppImage/container and keep the database and encryption key. Two tables are added (`server_heartbeat`, `cli_reset_requests`); v14.5.1 still starts on the database. New settings `cli_password_reset` (`alert`; the Business level requires `stopped`, Enterprise `confirm`, so an installation at those levels shows it as a check to fix in *Admin panel → Security*) and `alert_cli_reset` (on), new flag `-reset-code`, new API `/api/admin/cli-resets`. AI sessions can no longer run `wrm -reset-password`, `-reset-2fa` or `-lockdown`. See [Password reset on the server](../README.md#password-reset-on-the-server).

## Upgrading from v14.5.0

Replace the executable/AppImage/container and keep the database and encryption key. Nothing is migrated, no setting or API changes. Window sizes are kept in the browser's local storage (`wrm_win_sizes`), storage column and panel widths in `wrm_stg_cols`; ↺ on a window, or clearing the site data, returns to the defaults.

## Upgrading from v14.4.0

Replace the executable/AppImage/container and keep the database and encryption key. Nothing is migrated and no setting changes. Recognition uses the same fixed read-only discovery as the AI wizard (`POST /api/chains/discover`) and runs only when you add servers in the builder or press *Recognise services*; turn off *Recognise … right after adding* in the builder to add servers without it. *Test now* uses `POST /api/chains/test` with a one-check definition and saves nothing. The browser follows AI and MCP sessions over one stream per tab, `GET /api/ai/events`; the per-session stream stays for other clients.

## Upgrading from v14.3.2

Replace the executable/AppImage/container and keep the database and encryption key. Two columns are added (`storages.provider`, `chain_drafts.base_chain_id`); an older binary still starts on the database. Existing storages get their provider from the endpoint (Hetzner, DigitalOcean, AWS, Backblaze, Cloudflare R2, otherwise *Other*); change it in the storage form. AI connections do not get the new **`chains`** scope automatically. An administrator adds it to `ai_mcp_scopes` (*Admin panel → AI connections → allowed scopes*), and then a user enables it on an AI connection.

## Upgrading from v14.3.1

Replace the executable/AppImage/container and keep the database and encryption key. No database change. Two new settings: `storage_check_minutes` (default 15) replaces the fixed 5-minute background bucket check (set it to `0` to send no background requests at all), and `chain_storage_check_s` (default 300) limits how often a chain's storage check asks the bucket.

## Upgrading from v14.3.0

Replace the executable/AppImage/container and keep the database and encryption key. No database or setting change: this is a bug-fix release for AI/MCP responsiveness and sensitive-path matching; existing connections, storages and chains are unchanged.

## Upgrading from v14.2.0

Replace the executable/AppImage/container and keep the database and encryption key. No database or setting change: the storage browser uses the same tables, and existing storages and chains are unchanged. **Read-only S3 share links no longer work**: the Share button, its API and `/s3/` were removed for security. Delete any link you shared from an older version; storage access now needs a signed-in account. The unused `storage_shares` table may remain and can be dropped.

## Upgrading from v14.1.0

Replace the executable/AppImage/container and keep the database and encryption key. No database or setting change: the guided builder and the discovery run in the existing Chains section and use the connections you already saved. Existing chains are unchanged. Discovery is read-only and happens only when you open the wizard or press *Look at the servers*; a discovered mount is shown as a check, not attached and not turned into a storage.

## Upgrading from v14.0.0

Replace the executable/AppImage/container and keep the database and encryption key. Three tables are added (`chains`, `chain_samples`, `chain_drafts`); an older binary still starts on the database. The **Chains** button appears in the top bar: turn the section and its background checks off with `chains_enabled=0`, and set the default interval with `chain_interval_s` (default 30 s, minimum 15 s). Nothing on your servers changes: chains use the SSH connections and storages you already saved, install nothing and run no commands. AI connection scopes do not change; the chain builder is in WRM's built-in assistant, not in MCP clients.

## Upgrading from v13.14.11

Replace the executable/AppImage/container and keep the database and encryption key. Two tables are added (`storages`, `storage_shares`); an older binary still starts on the database. The **Storages** button appears in the top bar (turn the section off with `storages_enabled=0`). AI connections do not get the new storage scopes: an installation that never changed `ai_mcp_scopes` now defaults to the five server scopes plus `addons.manage`; add `storage_read`, `storage_write` or `storage_delete` there, and then to an AI connection, to let it reach a storage; writes and deletes by an AI need the automatic mode. Upgrading from v13.14.10 or older also brings the v13.14.11 changes (share links with a per-share cookie, credentials bound to their destination; see the [changelog](../CHANGELOG.md)).

## Upgrading from v13.14.9

Replace the executable/AppImage/container and keep the database and encryption key. No schema change. On Windows, a self-update that failed with *put the new binary in place: … being used by another process* has to be done once by hand: stop WRM, replace the `.exe` (keep its file name if a shortcut or service points to it), delete leftover `.wrm-update-*.exe` files and start WRM again. From v13.14.10 on, the self-update waits for the lock and copies the file if the lock stays.

## Upgrading from v13.14.8

Replace the executable/AppImage/container and keep the database and encryption key. No database change. In the managed Docker runtime of the original deploy tool, an empty `DEPLOY_HOSTNAME` now becomes the WRM computer's name at the next start of the tool; a value set in *Original runtime settings* is kept. To use the original tool's Git section, set `DEPLOY_CONFIG_REPO` there (see [Git workspace: Medium original deploy tool](../README.md#git-workspace-medium-original-deploy-tool)).

## Upgrading from v13.14.0

Replace the executable/AppImage/container and keep the database and encryption key. No new tables or columns. On the first start, when `addon_instances` is empty, WRM copies the rows of the newest non-empty `addon_instances_old_<time>` table (left there by the start-up bug of v13.9.0–v13.14.0) back with their ids and logs *Addon instances: restored …*; the old copies are kept and can be dropped by hand once the addons look right. WRM now creates the folder `<DB_PATH>.diag/` (goroutine dumps, newest 20 kept) on every stop and restart.

## Upgrading from v13.13.1

From v13.13.0, also read the next section. Replace the executable/AppImage/container and keep the database and encryption key. Additive migration: a new table `file_edits` (append-only like the audit log, kept for `audit_retention_days`) and new columns `folders.auto_sort` and `ssh_keys.certificate`; a previous version still starts on the database. New settings `file_edit_history` (`1`) and `file_edit_max_kb` (`1024`). New endpoints `GET / POST /api/folders/sort` and `GET /api/admin/file-edits[/{id}]`; `PUT /api/keys/{id}` also takes `certificate`. Git checks no longer compare files the catalog does not track: their state is *outside the check* instead of *same* / *differs*, and log files (`*.log`, `*.log.*`, files below a `log` or `logs` folder) are never compared nor deployed unless the catalog's include list names them. A key file on the WRM server with a `<key>-cert.pub` next to it now logs in with that certificate first.

## Upgrading from v13.13.0

Replace the executable/AppImage/container and keep the database and encryption key. No database change; a previous version still starts on the database. The WRM PRO Claude plugin is now 1.2.1 (icon path only). If adding the marketplace failed in the Claude app, add it again with the lowercase repository name `vedranius/web-browser-rdm-public`.

## Upgrading from v13.12.0

Replace the executable/AppImage/container and keep the database and encryption key. No database change; a previous version still starts on the database. New endpoint `POST /api/mcp/setup-all` (audited as `mcp.setup_script`). The WRM PRO Claude plugin 1.2.0 no longer has the settings `wrm_url` and `wrm_token`: after updating the plugin, run `/wrm-pro:wrm` (or `/wrm-pro:connect`) once and approve the sign-in in the browser; drop `--config` from scripts that install it. A Claude Desktop extension downloaded from this version keeps running when its token is refused and offers `wrm_connect`.

## Upgrading from v13.11.0

Replace the executable/AppImage/container and keep the database and encryption key. No database change; a previous version still starts on the database. New command-line options `-addon-lint`, `-addon-lint-json`, `-addon-new`, `-addon-id`, `-addon-dev`, `-addon-dev-port` and `-addon-dev-private`, and new endpoints under `/api/addons/dev/`. The addon ids `dev`, `install`, `drafts`, `community` and `users` are now reserved; an installed addon with one of those ids keeps working but cannot be installed again under that id.

## Upgrading from v13.10.0

Replace the executable/AppImage/container and keep the database and encryption key. Additive migration: new tables `addon_http_grants`, `addon_secrets` and `addon_http_log`; a previous version still starts on the database (it ignores them, and addons with an `http` block were not installable there). New policy `addon_http` (`all`): who may use addons that reach web sites (`off`, `admins`, `all`). Existing addons are unchanged; an addon gets network access only after an update that declares `http` and a new approval.

## Upgrading from v13.9.0

Replace the executable/AppImage/container and keep the database and encryption key. No database change; a previous version still starts on the database. Git workspace installations whose connection was deleted are no longer listed, and deleting a connection now removes its installations. *Show saved login* and *Copy password* follow the existing *Allow export of passwords & keys* policy (`allow_secret_export`, on by default; administrators always can) and the step-up policy.

## Upgrading from v13.8.0

Replace the executable/AppImage/container and keep the database and encryption key. Additive migration: new tables `addons_personal`, `addon_instances`, `addon_store` and `addon_windows` and new columns `files`, `approved` and `pending` in `addons`; a previous version still starts on the database (it ignores personal addons, instances and stored values). Installed addons keep working; their files are pinned by SHA-256 the next time they are installed. New policy `addon_personal` (`all`): set it to `admins` or `off` if users must not install their own addons.

## Upgrading from v13.7.0

Replace the executable/AppImage/container and keep the database and encryption key. Additive migration: a new column `saved` in `ai_sessions` and an index; a previous version still starts on the database. New settings `ai_mcp_later_approval` (`run`: an approval given in WRM after the AI app stopped waiting runs the call at once; `repeat` keeps the earlier behaviour, where the AI must repeat the call) and `ai_keep_saved_sessions` (`1`). *Deny* in an AI app's approval question is now a final denial; closing the question without an answer still keeps the request in WRM. New endpoints: `GET /api/ai/sessions?view=all`, `POST /api/ai/sessions/{id}/save`, `GET /api/ai/sessions/{id}/export`, and the key `ai` of `/api/me/ui/{key}`. A decision on a request that is no longer waiting answers `409` with `decided`.

## Upgrading from v13.6.0

Replace the executable/AppImage/container and keep the database and encryption key. Additive migration: new columns `locked_at` and `lock_failures` in `auth_sessions` and `lock_pin_hash` in `users`; a previous version still starts on the database. New settings `screen_lock_mode` (`server`), `screen_lock_max_minutes` (`0`), `screen_lock_pin` (`1`), `screen_lock_max_failures` (`0`), `appearance_default_theme` (`graphite`) and `appearance_custom_css` (`1`); the Business and Enterprise security levels require `screen_lock_mode=server` and an idle lock of at most 30 / 15 minutes, and Enterprise turns the PIN off. **Two behaviour changes:** a locked browser session can no longer reach the API until it is unlocked (set `screen_lock_mode` to `remember` or `browser` for the looser behaviour), and a colour theme from an addon is no longer applied to everyone: each user picks it in *Settings → Appearance*, or the administrator makes it the default (`appearance_default_theme=addon:<addon>:theme`). The accent colour chosen in *Settings → General* before v13.7 is carried over into the theme once.

## Upgrading from v13.5.0

Replace the executable/AppImage/container and keep the database and encryption key. No migration: the log settings gain `main_folders` (empty) and `guess_operators` (on) inside the existing per-server JSON, and a previous version ignores them. Labels of logs under a configured main folder are taken from it before the default patterns.

## Upgrading from v13.4.4

Replace the executable/AppImage/container and keep the database and encryption key. Additive migration: a new table `log_settings` (per connection, encrypted) and new columns `title`, `purpose`, `resumed_from` and `file_path` in `ai_sessions`; a previous version still starts on the database. Log folders and journal units configured in the Zabbix dialog are read into the new *Log settings* until you save them there. New settings `ai_show_thinking` and `ai_auto_titles` (both `1`). Dates are shown in the EU format by default; pick another in *Settings → Date and time format* (per browser).

## Upgrading from v12.9.0

Replace the executable/AppImage/container and keep the database and encryption key. No database change. New policies: `medium_default_engine` (`native`) and `medium_build_user` (empty). If the original deploy tool was already imported, WRM sets `medium_default_engine=original` once at the first start and logs it, so projects keep their engine; set it to `native` in *Admin → Policies* to deploy with WRM by default. A project with an engine chosen explicitly keeps it. Pulling deploy-config from Git needs `DEPLOY_CONFIG_REPO` in the Medium settings and a WRM Git source for that repository (with a write token for commit and push).

## Upgrading from v12.8.1

Replace the executable/AppImage/container and keep the database and encryption key. No database change. Editing deploy-config in WRM uses the existing `medium_native` policy (default `admins`); users without it see the files read-only.

## Upgrading from v12.7.1

Replace the executable/AppImage/container and keep the database and encryption key. No database change. The Git check reads the version from the code by default; `VERSION.md` is only compared when the new checkbox is on. Deployments and updates still write `VERSION.md`. The first check after the upgrade may need a target refresh to load the older version trees; until then the per-file history is used.

## Upgrading from v12.7.0

Replace the executable/AppImage/container and keep the database and encryption key. No database change. Existing `deploy-config` files keep working; an environment may now add `servers: [name, ...]` to limit its projects to those servers. Importing a config ZIP still replaces the config directory and removes its Git history, so use Git for changes once the directory is a clone.

## Upgrading from v12.6.26

Replace the executable/AppImage/container and keep the database and encryption key. The database gets the table `medium_project_engine`; a previous version still starts on it (projects switched to the native engine are then deployed by the original tool again, which reads the same server state). Every project stays on the Docker runtime until someone allowed by the new policy `medium_native` (default `admins`) switches it to *WRM native*. New settings `medium_command_timeout` (300) and `medium_transfer_timeout` (3600). With step-up on, native deployments, rollbacks and lock releases ask for a confirmation (`medium.deploy`, `medium.rollback`, `medium.lock_release`).

## Upgrading from v12.6.25

Replace the executable/AppImage/container and keep the database and encryption key. The database gets the table `siem_destinations`; a previous version still starts on it (it does not enforce a lockdown, so end a lockdown before going back). Nothing is exported until an administrator adds a SIEM destination. New settings `alert_failed_signins` (10), `alert_failed_signins_minutes` (10), `alert_break_glass`, `alert_new_admin`, `alert_secret_reveal`, `alert_ai_full_access` and `alert_audit_off` (all on); new notification event `security.alert`; new command line flags `-lockdown` / `-lockdown-reason` and environment variable `WRM_LOCKDOWN`. Security events (`security.*`) are now recorded even with `audit_enabled` off.

## Upgrading from v12.6.24

Replace the executable/AppImage/container and keep the database and encryption key. The database gets the tables `ldap_directories`, `ldap_identities`, `scim_clients`, `scim_users`, `scim_groups` and `scim_group_members`; a previous version still starts on it (accounts that sign in with a directory password then cannot sign in, since WRM keeps no password for them). Nothing changes until an administrator adds an LDAP directory or a SCIM client. New setting `ldap_sync_minutes` (15). Changing an OIDC provider's issuer now asks for its client secret again.

## Upgrading from v12.6.23

Replace the executable/AppImage/container and keep the database and encryption key. The database gets the tables `oidc_providers` and `user_identities` and the columns `users.sso_only`, `auth_sessions.identity_id` and `team_members.source`; a previous version still starts on it (directory accounts then cannot sign in, since they have no password). Nothing changes until an administrator adds an identity provider. New settings `local_login` (`all`), `oidc_revalidate_minutes` (60) and `oidc_unverified_hours` (12). The Enterprise level now requires `local_login` = `break_glass`; it takes effect only while a directory sign-in is enabled, so nobody is locked out of an installation without one. Releases from this version on are signed and published automatically when a version is merged.

## Upgrading from v12.6.22

Replace the executable/AppImage/container and keep the database and encryption key. The database gets the tables `teams`, `team_members` and `share_teams` and the columns `users.role`, `users.break_glass` and `auth_sessions.step_up_at`; a previous version still starts on it (it sees administrators as before, and auditors and operators as ordinary users). Existing accounts keep their rights: administrators stay administrators, everyone else is a *User*. New settings `require_step_up` (off; the Business and Enterprise levels require it, so an installation at one of those levels shows it in the security posture until it is turned on), `step_up_minutes` and `break_glass_ips`. Scripts that call `PUT /api/admin/settings`, change roles or delete users with step-up on get `403 {"step_up": true}` unless the session confirmed with `POST /api/auth/step-up` (signing in counts as a confirmation for `step_up_minutes`). `DELETE /api/admin/users/{id}` still deletes everything the user owns unless `?transfer_to=<user id>` is given.

## Upgrading from v12.6.21

Replace the executable/AppImage/container and keep the database and encryption key. The database gets one new table, `security_deviations`; a previous version still starts on it. Existing installations stay at the **Home** level and no setting changes until an administrator picks another level in *Admin panel → Security* (or sets `WRM_INITIAL_SECURITY_LEVEL` / `WRM_SECURITY_LEVEL`). New settings `security_level`, `require_https` and `link_share_max_days`; new endpoints `GET /api/admin/security` and `POST /api/admin/security/level`. Loosening a policy below the chosen level now needs a reason (`_deviation_notes` in `PUT /api/admin/settings`); scripts that set settings at the Home level are not affected.

## Upgrading from v12.6.20

Replace the executable/AppImage/container and keep the database and encryption key. No database change. New setting `update_signing_keys` (empty: only the built-in key). This version has no built-in release key yet, so its self-update still verifies the SHA-256 only and the update dialog says *Signature: not checked*; the version that adds the key turns the signature check on. New command-line options `-release-keygen`, `-release-sign`, `-release-verify`.

## Upgrading from v12.6.19

Replace the executable/AppImage/container and keep the database and encryption key. No database or setting change. Building from source now needs **Go 1.26 or newer** (`go.mod` asks for the Go 1.27.2 toolchain, which `go` downloads by itself when `GOTOOLCHAIN` allows it).

## Upgrading from v12.6.11

Replace the executable/AppImage/container and keep the database and encryption key. No database change. Nothing changes until an administrator sets `ai_opencode_sandbox` (`admins` or `all`) and presses **Download and install** again in *Admin panel → AI assistant → OpenCode agents*, which prepares the Docker sandbox. New settings `ai_opencode_sandbox` and `ai_opencode_sandbox_image`; `POST /api/ai/sessions` takes `sandbox: true`.

## Upgrading from v12.6.10

Replace the executable/AppImage/container and keep the database and encryption key. The database gets one new column, `users.ai_delegate_training` (a user's own choice to allow helper models that may train on prompts); a previous version still starts on it. Nothing changes until an administrator adds an **OpenCode Zen** provider, turns on delegation (`ai_delegate`) or installs OpenCode in *Admin panel → AI assistant → OpenCode agents*. `ai_provider_kinds` now includes `opencode`; if you set it yourself, add `opencode` to allow the new provider. New settings `ai_delegate*` and `ai_opencode*`; new endpoints `/api/ai/delegate` and `/api/admin/opencode`. OpenCode itself is stored next to the database in `<DB>.opencode/`.

## Upgrading from v12.6.9

Replace the executable/AppImage/container and keep the database and encryption key. No database change. The Workboard is now the canvas itself: your v12.6.9 tiles open as addon windows beside your terminals the first time (from the top right), and tiles you pulled out into panels stay where they are. *Broadcast* moved from the top bar into **🧰 Tools**. `/api/me/ui/{key}` now accepts values up to 256 KiB.

## Upgrading from v12.6.8

Replace the executable/AppImage/container and keep the database and encryption key. The database gets one new table, `user_events` (each user's in-app notifications, newest 200); a previous version still starts on it and ignores it. Nothing changes on the page until you open **▤ Workboard** and add an addon. New policy `workboard_ssh_metrics` (on): turn it off if the *Server load* addon must not log in to servers over SSH; servers with Monitoring still show their values. New endpoints `/api/me/events` and `/api/workboard/metrics`.

## Upgrading from v12.6.7

Replace the executable/AppImage/container and keep the database and encryption key. The database gets one new table, `user_ui` (your panel layout); a previous version still starts on it and ignores it. Nothing moves: your first layout is built from what the browser remembered in v12.6.7 (the right panel's tab and width, where the AI live view was docked, floating or hidden). New endpoint `/api/me/ui/{key}`.

## Upgrading from v12.6.6

Replace the executable/AppImage/container and keep the database and encryption key. No database or API change. The AI live view now opens as a **🤖 AI** tab in the right panel instead of a box at the bottom left; pick *Floating* in its title bar (or the 🤖 menu) for the old behaviour. Medium's Docker runtime now trusts the WRM host's root certificates (policy `medium_host_ca`, default on); if runtime preparation failed with *certificate verify failed*, press *Prepare runtime* again.

## Upgrading from v12.6.5

Replace the executable/AppImage/container and keep the database and encryption key. No database change. Medium now uses the managed Docker runtime by default on Linux and macOS too. An installation whose host runtime (Python virtual environment) is already prepared keeps it; set `WRM_MEDIUM_RUNTIME=docker` to move it to Docker, or `native` to keep the host runtime for good. Nothing is installed until an administrator presses **Install Docker** in Medium step 2; the new policy `medium_docker_install` (default on) switches that button and the automatic installation off.

## Upgrading from v12.6.4

Replace the executable/AppImage/container and keep the database and encryption key. One additive table (`medium_activity`); a previous binary still starts on the database. `POST /api/git/medium/start` now answers `202` and starts in the background (poll `GET /api/git/medium`), and a deploy-config or SSH ZIP uploaded while Medium is busy or not prepared yet is kept and applied at the next start (`202`, `pending`). Command output is shown in the Medium activity log to the user who ran it and, for the shared runtime, to every Medium user; set `medium_log_output` to `admins` or `none` to limit that.

## Upgrading from v12.6.3

Replace the executable/AppImage/container and keep the database and encryption key. No database change. Blocked commands keep asking under full access until an administrator sets `ai_full_access_blocked` to `deny` (*Admin panel → AI connections → Blocked commands with full access*).

## Upgrading from v12.6.2

Replace the executable/AppImage/container and keep the database and encryption key. One additive column (`users.ai_full_access`); a previous binary still starts on the database. If `ai_full_access` was already on, it now applies to every AI session (`ai_full_access_mode` = `all`, the default); set the mode to *AI connections with the Full access scope* (`connection`) in *Admin panel → AI connections* to keep the v12.6.2 behaviour, or to *Users who turn it on themselves* (`user`).

## Upgrading from v12.6.1

Replace the executable/AppImage/container and keep the database and encryption key. No database change. Full access stays off until an administrator turns on `ai_full_access` (*Admin panel → AI connections*); then edit an AI connection and tick **⚠ Full access**. Open sessions of that connection end and the app reopens them with the new rules.

## Upgrading from v12.6.0

Replace the executable/AppImage/container and keep the database and encryption key. No database change. Existing AI connections keep their limits. To let an app work without limits, edit its AI connection in *Settings → AI connections*, press **Allow everything** (it also ticks **No time or action limit**), confirm and save; open sessions end and the app opens them again with the new rules. Administrators can forbid connections without limits with `ai_auto_until_grant` = off.

## Upgrading from v12.5.1

Replace the executable/AppImage/container and keep the database, encryption key and Medium directories. One additive table (`medium_server_links`) is created at start; a previous binary still starts on the database. The native preview uses your existing WRM Git sources and SSH connections and writes nothing to servers. Medium deployments keep running through the original tool.

## Upgrading from v12.5.0

Replace the executable/AppImage/container and keep the database and encryption key. No database change. AI connections (MCP) stay off by default; once an administrator turns them on (*Admin panel → AI connections*), **Claude Desktop** users pick *Claude Desktop* in *Settings → AI connections*, download the extension and install it. An old `claude_desktop_config.json` entry with the stdio bridge keeps working. Token lifetimes can now be chosen in **hours or days**. The defaults change from 8 hours (at most 24) to **7 days (at most 30 days)**: `ai_mcp_token_hours` 168, `ai_mcp_max_token_hours` 720. A value an administrator saved explicitly stays in force; lower them again in *Admin panel → AI connections* if your policy needs short lifetimes.

## Upgrading from v12.4.5

Replace the executable/AppImage/container and keep the database, encryption key and private Medium directories/volumes. No database migration. Medium settings saved empty now mean "original default" and are no longer passed to the tool; earlier `.previous` copies of replaced SSH profiles are deleted at the next Medium start. Stamp no longer refuses silently: choose **Also stamp installations that are not up to date** to stamp an installation as it is.

## Upgrading from v12.4.4

Replace the executable/AppImage/container, preserving your database, encryption key and private runtime directories/volumes. No database migration is needed. In Medium use the combined ZIP fields and **Prepare and run**; empty fields reuse existing imports. Setup failure retains approved archives for retry. Existing original-tool deployment history and behavior are retained.

In Monitoring select **Logs** and a server. Discovery uses the same SSH account without sudo; it finds known service `log`/`logs` directories, bounded configured service roots and Supervisor log directories. Manual roots remain editable from the log toolbar. Date/timezone filters and keyword search read historical segments across matching logs, rather than only their recent tail. Progress and bounds remain visible. Zabbix is needed for host metrics, not SSH logs.

Windows first setup can require Docker/WSL license, OS permissions, virtualization setup or a restart on the WRM host. A Windows service cannot display a desktop installer: install Docker once for its account, then resume. Docker in Windows-container mode is not switched automatically because other containers may be using it. See the [guide](V12.4.5_GUIDE.md).

## Upgrading from v12.4.3b

Replace the executable/container with v12.4.4 and retain the DB, encryption key and private runtime directories/volumes. Migrations are additive. Existing explicit policy values remain in force; MCP is still off by default. Functionality moves to **Monitoring → Functionality**. Configure each server's agent transport/log roots; automatic metrics polling is opt-in.

Client GitLab cache requires a client token and browser CORS permission or the companion on the computer that can access GitLab. Native Medium's Git/build subprocesses still need their direct route. [v12.4.4 setup, limits and troubleshooting](V12.4.4_GUIDE.md).

## Upgrading from v12.4.3

Download the v12.4.3b Windows executable, stop WRM and replace the previous executable while retaining its database and encryption key. **The v12.4.3 updater cannot parse the `b` suffix, so this first hotfix needs a manual download.** v12.4.3b adds letter-hotfix support for subsequent checks/updates.

For Windows 10/11, install/start [Docker Desktop with Linux containers](https://docs.docker.com/desktop/setup/install/windows-install/) under the account running WRM. In **Git → Medium**, import the original tool ZIP or, if it is already imported, click **Prepare runtime / retry**. WRM pulls the pinned Linux image and installs the original lockfile in a Linux volume. Import your deploy-config and SSH profile and start Medium. Standard `~/.ssh/key` references work inside its private Linux home. No Windows Python/rsync installation is needed. Browser clients need no deploy tools.

Docker Desktop is not supported on Windows Server: run WRM/Medium on a supported Linux host or Linux VM/container and access it from the Windows browser. A remote Docker daemon is not supported by this bind-mount/localhost bridge. Docker engine access must belong to the account running WRM; installing Docker for a different desktop account does not grant a Windows service access automatically.

Back up the database/key and private `.medium` source/config/preferences **plus** Docker volumes named `wrm-medium-<instance>-runtime` and `wrm-medium-<instance>-u<user>`. Stop Medium before backing up user volumes. Runtime source/venv are read-only; user volumes retain native edits/history across restarts. Re-importing config/SSH replaces that profile explicitly without deleting deploy history. Existing native Linux runtime data is copied into a new user volume on its first Docker start. Source and SSH keys remain private.

Linux keeps its native runtime when dependencies exist; use `WRM_MEDIUM_RUNTIME=docker` to select the managed runtime or `native` to select native explicitly. Windows always selects Docker. Custom Docker paths/images use `WRM_MEDIUM_DOCKER` and `WRM_MEDIUM_CONTAINER_IMAGE`. The Windows CLI is also discovered at standard Docker Desktop installation paths without requiring a PATH refresh. Additional build toolchains/users may require a trusted custom Linux image; the pinned image uses its unprivileged `wrm` account for builds. Unix host-agent forwarding remains a native-runtime option; managed Docker uses the private SSH profile.

## Upgrading from v12.4.0

Replace the binary/AppImage or update the container. Additive migrations create `git_config_profiles` and add `folders.sort_order`. Existing folders retain alphabetical order until reordered. Back up the database, matching encryption key and adjacent `.medium` / `.bitwarden` directories; they contain private runtime/configuration data. Older binaries ignore the new fields, but cannot use the new features.

Medium is enabled for administrators by default. Import the original deploy-tool ZIP once as an administrator, then each operator imports their deploy-config and optional SSH profile. The Docker image includes Python 3.12+, git, OpenSSH, rsync and the official Bitwarden CLI. Standalone binaries keep these dependencies optional: install them on the WRM host before enabling the corresponding feature. Medium uses the original engine's own plans, locks, backups and history; it does not import those into Simple/Advanced runs.

The earlier client GitLab relay/replay and AI/navigation/color/icon requests are delivered in v12.4.4; see the [operation guide](V12.4.4_GUIDE.md).

## Upgrading from v12.3.6

Replace the binary or use the in-app updater; update the AppImage/container as appropriate. Startup adds a nullable folder parent and the `git_server_health` cache table. Existing folders, catalogs and route defaults keep their settings; previous binaries ignore the new fields.

The new **Functionality** view is available from Git Simple and Advanced. Run a Git check to populate it, and enable periodic monitoring/notification subscriptions if desired. Runtime commands read service state with the SSH login's permissions; no services are started or restarted. For AI availability, open **Settings → AI assistant**; provider connectivity and effective account permission are shown separately.

## Upgrading from v12.2.8

Replace the binary. One additive table (`git_hostnames`) is created automatically; v12.2.8 still starts on the same database. No configuration changes.

- **Git Simple mode is automatic.** Services and environments the checker found on your servers appear as ready cards without defining environments per service; **Save detected environments** stores them in the catalog (audited). Advanced is unchanged and your own definitions keep priority.
- **Servers are shown by hostname** (read once over the existing SSH login and cached, falling back to the connection host) instead of the connection name.

## Upgrading from v12.2.7

Replace the binary. No database or configuration changes; v12.2.7 still starts on the same database.

- The **version label in the top bar** ("WRM v12.2.8") now opens the **Updates** dialog, so an administrator can always press **Check now**, even when no update is known and the green badge is hidden. Non-administrators see the versions only.

## Upgrading from v12.2.6

Replace the binary. One additive table (`ai_ollama_runs`) is created automatically; v12.2.6 still starts on the same database. No configuration changes.

- The **AI provider wizard** has presets for xAI, DeepSeek, Together AI, Fireworks AI, Cerebras, Cohere and Perplexity, refreshed model suggestions and a **Load the model list** button (the provider's `/models`). Models can always be typed freely.
- **Ollama, step by step:** detection, status, installed models, per-OS install / background-service / download commands and, optionally, **running them through WRM**. The last is off by default: an administrator enables the policy `ai_ollama_manage` (`WRM_AI_OLLAMA_MANAGE=1`). Each run needs a confirmation, is permission-checked on the server and written to the audit log (`admin.ai_ollama_*`). See the configuration table and the API reference below.

## Upgrading from v12.2.5

Replace the binary. No database or configuration changes; v12.2.5 still starts on the same database.

- **Settings → AI connections** now has a step-by-step **wizard** for connecting Codex CLI, Claude Code, Gemini CLI, Cursor / VS Code, Claude and ChatGPT: it creates the token, shows (and lets you download) the ready command or config file and tests the connection. The AI assistant has a matching **provider wizard**. See *Connect an AI app* below.
- The MCP server explains what "wrm" is to its clients, and permission denials now say which scope is missing and how to fix it.

## Upgrading from v12.2.4

Replace the binary. No database or configuration changes; v12.2.4 still starts on the same database.

- The **AI assistant window** inside a terminal window can now be docked left / right / top / bottom, floated, moved, resized and expanded over the whole terminal window. See *AI assistant* below.

## Upgrading from v12.2.3

Replace the binary. No database or configuration changes; v12.2.3 still starts on the same database.

- The **session recording replay** window can now be resized (drag its bottom-right corner) and expanded to **fullscreen** (⛶ button, **Esc** leaves). The terminal is scaled to the window width, so there is no sideways scrolling. See *Session recording* below.

## Upgrading from v12.2.2

Replace the binary. No database or configuration changes; v12.2.2 still starts on the same database.

- Every tab of the Advanced Git workspace, of Settings and of the Admin panel now has a short explanation of what it is for. See [Git workspace: tab explanations](../README.md#git-workspace-tab-explanations).

## Upgrading from v12.2.1

Replace the binary. No database or configuration changes; v12.2.1 still starts on the same database.

- The Git workspace has a **Simple / Advanced** switch in its header. **Simple** shows one guided card per service environment (what runs on the server vs. the latest version on the branch, a clear status) with **Install / Update / Deploy again** and **Roll back to the previous version**. **Advanced** is the unchanged Git workspace and stays the default. See [Git workspace: Simple mode](../README.md#git-workspace-simple-mode).

## Upgrading from v12.2.0

Replace the binary. No database or configuration changes.

- New terminal windows open **maximized** with the cursor in the terminal; windows of a saved session keep their layout.
- Selecting more text than fits on the screen now copies the **whole selection** (it is copied when you release the mouse).
- A click or double-click on the title bar of a maximized window no longer shrinks it; only dragging restores it.

## Upgrading from v12.1.0
Replace the binary. There are no database changes; v12.1.0 still starts on the same database.

- **Gemini and other OpenAI-compatible providers** work with tools: the provider's `extra_content` (Gemini's `thought_signature`) of each tool call is stored in the session and sent back unchanged, which fixes *HTTP 400: Function call is missing a thought_signature*.
- **Temporary provider errors** no longer end the turn at once: HTTP 408 / 429 / 5xx (for example 503 *high demand*) are retried up to three times with a back-off, and a request that is too large for the provider (HTTP 413, or a token limit such as Groq's) shortens the long command output of the conversation and is retried. The assistant shows a short notice for both.

## Upgrading from v12.0.0
Replace the binary. The database gets new tables (`mcp_tokens`, `mcp_clients`) and the column `ai_sessions.mcp_token_id`; v12.0.0 still starts on it and ignores them.

- **AI desktop apps (MCP)** are **off by default**. An administrator turns them on in *Admin panel → AI connections* (`ai_mcp_enabled`); by default only administrators may create AI connections (`ai_mcp` = `admins`), with the modes `read_only,ask,auto` (`ai_mcp_modes`), a default lifetime of 8 hours (`ai_mcp_token_hours`) and at most 24 hours (`ai_mcp_max_token_hours`; since v12.5.1 the defaults are 7 and 30 days). Users then find *Settings → AI connections*. See [AI desktop apps (MCP)](../README.md#ai-desktop-apps-mcp).
- MCP clients reach WRM at `https://<your WRM>/mcp`. Hosted connectors (claude.ai, ChatGPT) connect **from the provider's cloud**: WRM must be reachable from the internet over HTTPS for them. Behind a reverse proxy set `ai_mcp_public_url` (the address the apps use) and pass `/mcp`, `/oauth/` and `/.well-known/` through. Desktop apps with the stdio bridge only need to reach WRM from your computer.
- The kill switch of the AI assistant (`ai_kill_switch`) also stops every AI connection. Turning off the built-in assistant (`ai_assistant`) does not turn off MCP, and the other way round.
- The top bar shows **🤖 AI connected** while an AI app is connected; at narrower widths the top-bar labels hide a little earlier than before so nothing overlaps.

## Upgrading from v11.7.0

Replace the binary. The database gets new tables (`ai_providers`, `ai_sessions`, `ai_messages`) and the column `users.ai_blocked`; v11.7.0 still starts on it and ignores them.

- **AI assistant** (off by default). An administrator turns it on in *Admin panel → AI assistant* (`ai_assistant` = `admins` or `all`) and adds the organisation's provider (Anthropic, OpenAI, Azure OpenAI, AWS Bedrock, Google Vertex AI or an OpenAI-compatible endpoint). Users then get an **AI** button in the title bar of SSH terminals and file managers. See [AI assistant](../README.md#ai-assistant).
- New modes are restrictive by default: `ai_modes` = `read_only,ask` (the automatic mode must be allowed explicitly), personal API keys are off (`ai_personal_keys`), output is redacted before it is sent to the provider (`ai_redact_output`).
- **Consumer chat subscriptions (Claude.ai, ChatGPT) cannot be used** by WRM or any other third-party application: use an API key, an enterprise gateway, or the MCP integration of v12.1.0 ([AI desktop apps](../README.md#ai-desktop-apps-mcp)).
- AI sessions appear in *Sessions & recordings* with an **✦ AI** mark (the transcript is recorded like a terminal) and in the audit log as `ai.*` events.
- The top bar no longer overlaps the *New window* button at about 1100 px.

## Upgrading from v11.6.1

Replace the binary (or use the new one-click update from the next release on); the database does not change.

- **Run as a service:** on an interactive start WRM asks once whether to install itself as a service that starts at boot (systemd, launchd, rc.d or a Windows service; *Don't ask again* is remembered in `<DB_PATH>.service.json`). Scripts use `-install-service`, `-uninstall-service` and `-service-status`; `-no-service-prompt` skips the question. See [Service](../README.md#service). `sudo wrm -setup-docker [-service-user ACCOUNT]` (Linux) installs Docker Engine for Medium, lets the WRM account use it and restarts the WRM service.
- **Updates:** WRM checks the project's GitHub releases once a day (no user data is sent). The version in the top bar shows **⬆ Update vX.Y.Z** with the release notes; administrators update with one click (SHA-256 checked against `SHA256SUMS.txt`, previous binary kept for a rollback). Air-gapped installations: `WRM_UPDATE_CHECK=off`. Docker never replaces itself. See [Updates & self-update](../README.md#updates--self-update).
- **📂 in an SSH terminal** is now a menu: *Open here*, *Open /*, *Open home*. "Here" works without configuring OSC 7. See [Windows, tabs & snapping](../README.md#windows-tabs--snapping).
- A systemd unit that runs WRM with `ProtectSystem=strict` needs the binary's folder in `ReadWritePaths` for the one-click update (units written by `-install-service` have it).

## Upgrading from v11.6.0

Replace the binary; the database does not change.

- **📂 in the title bar of SSH terminals** opens the file manager of the same server, in the terminal's current directory when the shell reports it (OSC 7) ([#24](https://github.com/vedranius/web-browser-RDM-public/issues/24)). See [Windows, tabs & snapping](../README.md#windows-tabs--snapping).

## Upgrading from v11.5.0

Replace the binary; the database does not change.

- **Activity tab** in the Git workspace with three views — *Git activity* (pushes and commits per branch and author from the Git server), *Deploy history* (the `history.jsonl` of every environment destination merged with the WRM runs of installations without environments) and *What is where* (branch, commit, version, who and when per environment and server, commits behind the branch head, drift). Each view has a **CSV export** of what its filters show. See [Git workspace: activity, deploy history & what is where](../README.md#git-workspace-activity-deploy-history--what-is-where).
- **Gitea sources:** a Git source can now be a Gitea server (API v1, `Authorization: token …`). Targets, comparisons, deploys and the activity work as with GitHub; a .gitignore pull request is not available for Gitea yet (download the file).
- The activity reads the provider API with the source's **read-only token**; for GitHub repository activity (pushes, force pushes) the token needs read access to the repository's metadata, otherwise only commits are shown. The deploy history and the matrix read the destinations over SSH like the *Environments* tab and need the `git_checks` policy; without it only WRM's own records are shown.
- No new settings or policies.

## Upgrading from v11.4.1

Replace the binary. The database gets one new table (`git_env_exclusions`); the previous binary still starts on it and ignores it. Catalogs and installations without environments work exactly as before.

- **Environments (optional):** a service of the catalog can get named environments — ordered destinations `server:/path` (the server is the name of an SSH connection) with rules: typed confirmation, `allowed_refs`, extra ignore patterns, an optional `post_deploy` command and the number of backups to keep. Add them on the new *Environments* tab (✎) or in the catalog JSON (`apps[].environments`). See [Git workspace: environments, deploy plans & safe deploys](../README.md#git-workspace-environments-deploy-plans--safe-deploys).
- **Server-side state:** an environment deploy keeps its state next to the installation, by default in `<path>/.deploy-bak` (the existing backup directory): `state.json`, `history.jsonl`, `deploys/<id>.json`, `backups/rollback-<id>/` and the lock `.lock/`. Backups keep the existing `<id>-<YYYYMMDD-HHMMSS>` layout, and `VERSION.md` / `updates.jsonl` are written as before, so file-based tools keep working.
- **Anchored patterns:** an exclude or ignore pattern that starts with `/` now matches the whole relative path only (`/lib/a.py` does not match `x/lib/a.py`). *Exclude permanently* writes such patterns; existing patterns are unchanged.
- The same policies apply: `git_update` (deploy), `git_upgrade` (deploy of another ref), `git_rollback`, `git_restart`. Environment deploys run right away (no scheduling); use a dry run to preview.

## Upgrading from v11.4.0

Replace the binary; the database does not change.

- **Clipboard history per user:** the *Clipboard* panel now keeps its history per signed-in user, and signing out removes it from the browser ([#30](https://github.com/vedranius/web-browser-RDM-public/issues/30)). The browser-wide history of earlier versions is deleted on the first sign-in, so the panel starts empty once.

## Upgrading from v11.3.0

Replace the binary. The database gets two new columns of `git_installs` (`last_ok_at`, `last_ok_state`); the previous binary still starts on it and ignores them.

- **Git sources lost by the v11.3.0 upgrade come back:** upgrading a database from v11.2.0 or earlier to v11.3.0 set the `git_sources` table aside as `git_sources_old_<time>`. On the first start, v11.4.0 restores those sources (with their encrypted tokens) when no source exists yet; the old table is renamed to `git_sources_restored_<time>`.
- **Every file of an installation:** the details list every file of the server folder and of the repository, with the reason for each state, and diff any repository file (also the ones the catalog excludes). **Refresh the targets once** so the targets keep their full commit and the repository files outside the catalog are listed too. See [Git workspace: every file and partial checks](../README.md#git-workspace-every-file-and-partial-checks).
- **Partial checks:** select installations, servers or services and check only those (or only stale ones); results stream in and can be cancelled. Two new settings: `git_check_parallel` (8) and `git_check_per_server` (2).

## Upgrading from v11.2.0

Replace the binary. The database gets two new tables (`git_feeds`, `git_pipelines`) and four new columns of `git_sources` (`write_token`, `hook_id`, `hook_secret`, `hook_at`); the previous binary still starts on it and ignores them.

- **.gitignore helper:** a new *.gitignore* tab in the Git workspace. The output is a download; a merge / pull request needs an optional **write token** on the Git source and the new policy `git_gitignore_mr` (**administrators only** by default). See [Git workspace: .gitignore helper](../README.md#git-workspace-gitignore-helper).
- **Optional CI integration:** a webhook per Git source, bundles fetched from CI artifacts, and the deploy method *CI pipeline* per service. All of it is off until you set it up; WRM works without any CI. See [Git workspace: CI integration (optional)](../README.md#git-workspace-ci-integration-optional).
- Webhooks arrive at `/api/hooks/git/<id>`: if WRM is behind a reverse proxy that only forwards some paths, forward this one too.
- Checks now also record the size of files found only on servers; installations show it after their next check.

## Upgrading from v11.1.0

Replace the binary. The database is unchanged: installs and transfers are stored as runs in `git_runs`; the previous binary still starts on it.

- **New servers from the Git workspace:** *Install…* on the *Installations* tab (a wizard: server, services with their version, target directory, pre-checks, per-host files from templates / copies / typed, optional systemd or supervisor unit, optional start) and *Transfer…* for an installation (copy it to another server with its per-host configuration). See [Git workspace: new servers (install & transfer)](../README.md#git-workspace-new-servers-install--transfer).
- New policies `git_install` and `git_transfer` — **administrators only** by default; change them in *Admin panel → Policies*.
- Installs and transfers send the existing run notifications (*Git: … started / succeeded / failed*) and are audited as `git.install` / `git.transfer`.

## Upgrading from v11.0.0

Replace the binary. The database gets two new tables (`git_runs`, `git_pending_restarts`); the previous binary still starts on it and ignores them.

- **Deploying from the Git workspace:** *Update*, *Upgrade…*, *Rollback…*, *Restart…* and *Stamp* on the *Installations* tab and in the details of an installation, a new *Runs* tab, and scheduled runs. See [Git workspace: update, upgrade, rollback & restarts](../README.md#git-workspace-update-upgrade-rollback--restarts).
- New policies `git_update`, `git_upgrade`, `git_rollback`, `git_restart` — **administrators only** by default; change them in *Admin panel → Policies* — and `git_schedule_grace_minutes` (30).
- New notification events for runs and restarts (*Git: an update, upgrade or rollback started / succeeded / failed*, *a service restart is scheduled / done*, *a scheduled run starts soon*) in *Settings → Notifications*.
- WRM writes on servers only when you start or schedule a run; checks stay read-only.

## Upgrading from v10.10.0

Replace the binary. The database gets new tables (`git_sources`, `git_trees`, `git_blobs`, `git_workspace`, `git_targets`, `git_installs`); the previous binary still starts on it and ignores them.

- **Git workspace:** the new **⎇ Git** button in the top bar compares the services installed on your servers with GitLab / GitHub or an offline bundle, file by file and read-only. See [Git workspace](../README.md#git-workspace-compare-services).
- It is on for everyone. Administrators can hide it (`git_enabled` off, or `WRM_GIT_ENABLED=0`) or limit checks to administrators (`git_checks`).
- New notification events *Git: a new version is available*, *Git: files changed by hand on a server* and *Git: a server is unreachable for checks* in *Settings → Notifications*.

## Upgrading from v10.9.1

Replace the binary. The database gets a new table `bookmarks`; the previous binary still starts on it and ignores it.

- **Folder bookmarks:** ★ next to the path bar of the file manager and in a terminal's title bar. *Bookmark this directory…* saves the current folder for one connection, a folder, a tag or all connections; paths may use `~`, `$USER`, `{host}` and `{name}`. A bookmark can be the **start directory** of a connection. See [Folder bookmarks](../README.md#folder-bookmarks).
- **WinSCP bookmarks:** *★ → Manage bookmarks… → Import WinSCP.ini* adds the remote directory bookmarks of a WinSCP configuration as global bookmarks.
- Bookmarks are part of *Export* / *Import*.

## Upgrading from v10.9.0

Replace the binary. The database gets a new table `putty_sessions` and a column `connections.putty_session`; the previous binary still starts on it and ignores them.

- **Import from PuTTY:** *Settings → Data → Import from PuTTY* reads a `.reg` export of your saved PuTTY sessions, with their proxies. See [Import from mRemoteNG, PuTTY and OpenSSH](../README.md#import-from-other-tools).
- mRemoteNG connections imported **before** v10.9.1 do not remember their *PuttySession*, and importing the file again skips them as existing: give them the proxy by hand (or through their folder's default proxy).

## Upgrading from v10.8.1

Replace the binary. The database gets new tables (`proxies`, `proxy_grants`, `notify_channels`, `notify_subscriptions`, `notify_prefs`, `notify_pending`, `notify_state`) and columns (`connections.proxy_id`, `folders.jump_conn_id`, `folders.proxy_id`); the previous binary still starts on it and ignores them (connections then go without their proxy and folder defaults).

- **Proxies:** define SOCKS5, SOCKS4/4a or HTTP CONNECT proxies (or a SOCKS tunnel of a connection) under *🔑 SSH keys & credentials → 🌐 Proxies* and choose one in a connection (*Proxy*, next to *Jump host*). See [Proxies](../README.md#proxies-socks--http).
- **Folder defaults:** right-click a folder → *Folder settings…* to give it a default jump host and proxy. Connections in the folder that have no jump host of their own then use the folder's (existing connections without a jump host included). Choose *no jump host (not the folder's)* where a connection must stay direct.
- **Notifications:** an administrator adds channels in *Admin panel → Notifications* (e-mail, Telegram, Slack / Mattermost / Rocket.Chat, Teams, Discord, ntfy, Gotify, Pushover, webhook); users subscribe in *Settings → Notifications*. Nothing is sent until both happened. See [Notifications](../README.md#notifications-e-mail-chat-push-webhook).
- **Docker:** `docker-compose.yml` now maps `host.docker.internal` to the Docker host (`extra_hosts`), for proxies that run on the host.
- Deleting a jump host now makes the connections that used it fall back to their folder's default jump host (or go direct).

## Upgrading from v10.8.0

Replace the binary. Nothing changes in the database.

- **Larger imports work:** mRemoteNG, OpenSSH config and inventory (CSV / Excel) files up to **20 MB** import again (from about 1 MB on they failed with *Bad JSON*). A larger file gets a clear message with its size and the limit, already in the browser.
- **Install as an app** (*Settings → General*) now shows the steps for your browser, or the reason why installing is not possible here (plain `http://` to an address other than `localhost`, an untrusted certificate, Firefox on the desktop). The *Install* button appears only when the browser can install right away. To get HTTPS quickly, see [HTTPS with Caddy](../README.md#https-with-caddy).
- A reverse proxy in front of WRM must allow request bodies of at least 32 MB for imports (`client_max_body_size 0;` in the nginx example does).

## Upgrading from v10.7

Replace the binary. The database gets two new columns (`connections.notes`, `connections.temp_until`); the previous binary still starts on it (it shows quick connections as normal ones).

- **⚡ Quick connect** field at the top of the sidebar: `user@host:port` + Enter.
- **📝 Notes** in the connection dialog and in the right-click menu; a 📝 next to a connection opens them.
- **🧰 Tools** in the top bar, and *Network tools from this server…* / *Check ports of this host* in the right-click menu (policy `network_tools`, default: all users).
- **Install as an app**: *Settings → General*, or the install icon of the browser's address bar (needs HTTPS with a trusted certificate, or `localhost`).

## Upgrading from v10.6

Replace the binary. The database gets one new column (`connections.bmc`); the previous binary still starts on it.

- Connections can have a **BMC** (*Edit → Out-of-band management*); right-click → *Power & status (BMC)…* and *Serial console*. For IPMI install `ipmitool` on the WRM server or on the jump host (`apt install ipmitool`).
- New protocol **Serial port** for console cables on the WRM machine (administrators by default, policy `serial_ports`).
- Saved workspace sessions now really keep remote desktop windows (and console windows).

## Upgrading from v10.5

Replace the binary. The database gets three new columns (`connections.tags`, `ext_id`, `ext_tags`) and a table `inventory_sources`; the previous binary still starts on it (it ignores the tags).

- Connections have **tags**; the sidebar shows a tag filter and an environment badge (`env:prod` …). See [Tags & inventory import](../README.md#tags--inventory-import-csv-excel-netbox).
- **Settings → Data → Import inventory**: CSV / Excel files and NetBox.

## Upgrading from v10.4

Replace the binary. The database gets new tables (`ssh_keys`, `ssh_key_deployments`, `credentials`, `credential_grants`) and two new columns (`connections.key_id`, `connections.credential_id`); the previous binary still starts on it (connections that use the new login types then cannot log in).

- New **🔑 Keys** button: your SSH key store and the credentials vault. See [SSH keys & credentials vault](../README.md#ssh-keys--credentials-vault).
- Connections can log in with an **SSH key from the key store** or a **credential from the vault**; remote desktops and FTP can use vault credentials too.
- Deleting an account now also deletes its snippets, tunnels, keys and credentials.

## Upgrading from v10.3

Replace the binary. The database gets one new column (`connections.options`); the previous binary still starts on it.

- **Remote desktops need guacd** next to WRM: `apt install guacd` (Debian/Ubuntu), `docker run -d --network host guacamole/guacd`, or the `guacd` service that `docker-compose.yml` now contains. Without guacd everything else keeps working; opening an RDP/VNC/Telnet connection then explains what is missing. See [Remote desktop](../README.md#remote-desktop-rdp-vnc-telnet).
- Importing from **mRemoteNG** now also brings RDP, VNC and Telnet connections (with domain, console, colors and RD Gateway).
- SQLite now waits up to 10 s for a busy database on every connection (fixes rare *database is locked* errors under load).

## Upgrading from v10.2

Replace the binary. The database gets a new table (`snippets`) and one new column (`connections.monitor`); the previous binary still starts on it.

- **File names no longer carry a suffix:** releases are `v10.3.0`, binaries `wrm-pro-v10.3.0-linux-amd64` etc. Update scripts and systemd units that use the file name.
- **Live status is on by default:** WRM opens a TCP connection to every saved host:port once a minute (SSH and FTP: it reads the greeting and closes politely, like Nagios `check_ssh`). Servers see it in their logs. Change the interval or turn it off in *Admin panel → Security policies → Live status*, or untick *Monitor up/down status* in a connection. See [Live up/down status](../README.md#live-updown-status) about fail2ban.
- **Broadcast input** is available to everybody; turn it off with `broadcast_enabled` if you do not want it. Every start and stop is in the audit log.

## Upgrading from v10.1

Replace the binary. The database gets a new table (`connection_tunnels`) and two new columns on `connections` (`jump_conn_id`, `web_path`); nothing else changes. To go back, run the v10.1 binary on the same database; it does not know these features (connections behind a jump host then try to connect directly, web interface connections cannot be opened, tunnels do not run).

- New: [jump hosts](../README.md#jump-hosts-bastions), [SSH tunnels](../README.md#ssh-tunnels-port-forwarding), [web interface connections](../README.md#web-interfaces-http--https-connections) and [import from mRemoteNG / OpenSSH](../README.md#import-from-other-tools).
- **Tunnels are on by default for all users**, listening on `127.0.0.1` of the WRM machine only. Remote forwards (`-R`) and listening on network addresses are limited to administrators. Review *Admin panel → Security policies → SSH tunnels* — e.g. turn tunnels off (`WRM_TUNNELS_ENABLED=0`) or limit them to administrators if WRM runs on a shared server.
- Jump hosts need `AllowTcpForwarding yes` on the bastion (the OpenSSH default), exactly like `ssh -J`.

## Upgrading from v10.0

Replace the binary. The database is extended automatically (new tables, columns and triggers only — nothing is changed or removed; the previous binary still runs on the upgraded database).

- **Terminal sessions are now recorded by default** (`session_recording`). Users see *“This session is recorded”* and a **● REC** badge on the terminal. Inform your users (in many countries this is required), or turn it off in *Admin panel → Security policies → Session recording*. Keystrokes are **not** recorded unless you turn on *Record keystrokes*.
- Recordings use disk space next to the database (`recordings/`, typically a few KB to a few MB per session; limit per session `recording_max_mb`, kept `recording_retention_days` = 90 days). Back up or exclude that folder as you need.
- The audit log is now **append-only and hash-chained**. *Admin panel → Audit log → Verify integrity* checks it. Entries written before the upgrade have no hash and are skipped by the check.
- Every upload, download (also files opened in the editor and files in ZIP downloads) and server-to-server copy is logged in *Admin panel → File transfers* with size and SHA-256.
- New: `/healthz` for load balancers and monitoring, `wrm -healthcheck` for container health checks, a `Dockerfile` and `docker-compose.yml`.

## Upgrading from v9

Replace the binary and start it with the same database and the same `ENCRYPTION_KEY` (if you set one). Everything is migrated automatically. Things to know:

- **Stored secrets are re-encrypted.** Without `ENCRYPTION_KEY`, v9 used a public default key. v10 generates a random key file (`remote_manager.db.key`) and re-encrypts all secrets with it on the first start. Back that file up. (If you did set `ENCRYPTION_KEY`, nothing changes.)
- **Self-registration is closed by default.** Existing accounts keep working. Open it again in *Admin panel → Security policies* if you want it.
- **Passwords and keys are no longer sent to the browser.** The *Edit connection* dialog shows “saved and encrypted — leave empty to keep it”. *Export* is without secrets; *Export with passwords & keys* asks for your password.
- **SSH host keys are verified** (trust on first use). The first connection to each server remembers its key; a changed key is refused until you accept it.
- **Key file / Auto (~/.ssh)** authentication (keys stored on the WRM server) is limited to administrators unless the policy *Allow server key files for all users* is on.
- **Existing shares keep their behaviour** (anyone with the link, role *Operator*). Edit them to use the new access modes and roles.
- **Behind a reverse proxy:** state-changing API calls now require the `Origin` to match the `Host` (like WebSockets already did). Pass the `Host` header, or set `WRM_ALLOWED_ORIGINS`. Set `WRM_TRUST_PROXY=1` so rate limits and the audit log see real client IPs.
- The per-IP sign-in limit is now 20 failures / 10 minutes; accounts additionally lock for 15 minutes after 10 wrong passwords (policy).
- If the database comes from an earlier build that already had tables named like the new v10 tables (`audit_log`, `collab_messages`, …) but with a different layout, WRM keeps them as `<table>_old_<time>` and creates new ones (logged as *Upgraded table …*). Nothing is deleted.
- The app is served at `/`. Old bookmarks to `/static/` are forwarded there.
