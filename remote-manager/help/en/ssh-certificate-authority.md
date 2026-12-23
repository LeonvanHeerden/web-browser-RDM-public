---
id: ssh-certificate-authority
title: SSH certificate authority (WRM CA)
section: Access
order: 52
summary: Sign short-lived SSH user certificates in memory, rotate the CA key, hand trusted keys and the KRL to servers and install the CA with the helper.
keywords: ssh ca, certificate authority, user certificate, short-lived, rotate, krl, trustedusercakeys, revokedkeys, principal, principals, wrm ca, ssh certificate, install helper, sshd -t
ui: #modal-admin, #modal-conn
open: admin:sshca
admin: true
---

**Admin panel → SSH CA** turns WRM into an OpenSSH user certificate authority. For each SSH login of a connection with login **WRM SSH certificate (WRM CA)** WRM creates a fresh ed25519 key pair in memory, signs a short-lived user certificate with the active CA key and throws the private key away when the session ends. Nothing static is stored on the server and the key ID on the server names the WRM user and session (`wrm:<username>:<session>` for people, `wrm-ai:<username>:<session>` for the AI assistant and MCP).

## CA keys and rotation
- **Create CA key** generates the ed25519 CA key on the server. The private key is encrypted with WRM's encryption key and never leaves the server; no API returns it and the audit log never contains it.
- **Rotate key** makes a new key active and keeps the previous key **trusted** (overlap). Logins go on without a break: WRM offers a certificate of the active key first and, when the server refuses it, one of the old key in the same login.
- **Retire** ends the overlap. WRM no longer signs with that key, so a server that knows only the old key refuses WRM CA logins until you run the install helper on it.
- **Download trusted keys** returns the `TrustedUserCAKeys` file with the active and trusted public keys. **Download KRL** returns an OpenSSH key revocation list (`RevokedKeys` in `sshd_config`). It revokes the retired CA keys themselves, with every certificate they signed, and the serials that were revoked one by one.

To rotate without locking anybody out:
1. Click **Rotate key**.
2. Run **Install helper** on every server that trusts the CA, or copy the file of **Download trusted keys** to them. The helper writes the new and the old key.
3. Click **Test login with WRM CA** for each of them. WRM tells you when a server still accepts only the old key. The audit log shows the same for normal logins: `ssh_ca.issue` with `ca_state` = `trusted` is a certificate of an old key.
4. When no server needs the old key any more, click **Retire**, and hand out the new KRL if your servers use one.

## Settings
- `ssh_ca_enabled` (default off): turns the WRM CA on. Existing password, key, external certificate and opkssh logins keep working unchanged.
- `ssh_ca_ttl_seconds` (default 300, 60-3600): certificate lifetime. Valid after is now minus 60 seconds, valid before is now plus this value. OpenSSH checks the certificate only at login, so an open session continues after it expires.
- `ssh_ca_principals` (default `{conn_user}`): comma-separated principal templates. `{conn_user}` is the connection user name, `{wrm_user}` the acting WRM account, `{team:<name>}` the team name only when that WRM user is a member of the team. Literal text works too, for example `wrm-{wrm_user}`.
- `ssh_ca_source_address` (default empty): comma-separated WRM egress addresses or CIDRs written as the `source-address` critical option. Leave empty for no address restriction.
- `ssh_ca_users` (default administrators): whose connections get certificates.
- `ssh_ca_user_principals` (default empty): the server accounts that connections of users who are not administrators may log in to.

## Who may log in as whom
Every server that trusts the CA accepts the user name written in the certificate, and that name comes from the connection. Whoever owns a connection therefore decides which account it opens. That is why only connections of administrators get certificates by default.

To let others use them, choose who in **Whose connections may use WRM certificates** and list the allowed accounts, for example `deploy, app-*`. Everything else is refused, and a pattern never includes `root`. With other templates in `ssh_ca_principals`, list those names too, for example `wrm-*`. People a connection is shared with use the owner's connection as it is and need neither setting; when one of them changes its user name, it becomes a password connection. Refusals are in the audit log as `ssh_ca.refused`.

The certificate always has `permit-pty`. `permit-port-forwarding` is added only when tunnels are allowed for that WRM user. `permit-agent-forwarding`, `permit-X11-forwarding` and `permit-user-rc` are never added.

## Installing on a server
1. Open the connection in **Admin panel → SSH CA → Connections** and click **Install helper**. WRM shows the exact commands first: it writes `/etc/ssh/wrm_user_ca.pub`, the drop-in `/etc/ssh/sshd_config.d/50-wrm-ca.conf` with `TrustedUserCAKeys /etc/ssh/wrm_user_ca.pub` (or puts a marked block at the top of `/etc/ssh/sshd_config` when that file has no `Include` for `sshd_config.d` that applies to everybody). It then asks sshd which settings hold (`sshd -t` and `sshd -T`) and reloads sshd only when the new line really counts. On any failure it restores the previous files. It uses the connection's current login (root or passwordless `sudo -n` is needed on the server).
2. Click **Test login with WRM CA** to connect once with a WRM CA certificate before switching the connection. This needs `ssh_ca_enabled` turned on.
3. Edit the connection and choose **Login: WRM SSH certificate (WRM CA)**. The connection user name is the default certificate principal; the server must allow it in its account or `AuthorizedPrincipalsFile`.

If the server already trusts another SSH CA, the helper changes nothing and tells you which file that CA is in: sshd uses only one `TrustedUserCAKeys` file, so a second line would either have no effect or lock out the people who use the other CA. Add the keys from **Download trusted keys** to that file yourself.

Every create, rotate, retire, install and issued certificate is audited (`ssh_ca.create`, `ssh_ca.rotate`, `ssh_ca.retire`, `ssh_ca.install`, `ssh_ca.issue` with serial, key ID, principals, connection, validity and `ca_state`). On Business and Enterprise the security posture shows **SSH connections with static logins** and counts SSH connections that still log in with a stored password or key while the CA is on.
