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
- **Rotate key** makes a new key active and keeps the previous key **trusted** (overlap). Servers that still list the old key and servers that already list the new one both accept logins during the overlap.
- **Retire** removes a trusted old key from the trusted list. Certificates it signed stop working on servers that no longer list it, and the KRL revokes its serials.
- **Download trusted keys** returns the `TrustedUserCAKeys` file with the active and trusted public keys. **Download KRL** returns an OpenSSH key revocation list for retired CA keys and revoked serials (`RevokedKeys` in `sshd_config`).

## Settings
- `ssh_ca_enabled` (default off): turns the WRM CA on. Existing password, key, external certificate and opkssh logins keep working unchanged.
- `ssh_ca_ttl_seconds` (default 300, 60-3600): certificate lifetime. Valid after is now minus 60 seconds, valid before is now plus this value. OpenSSH checks the certificate only at login, so an open session continues after it expires.
- `ssh_ca_principals` (default `{conn_user}`): comma-separated principal templates. `{conn_user}` is the connection user name, `{wrm_user}` the acting WRM account, `{team:<name>}` the team name only when that WRM user is a member of the team. Literal text works too, for example `wrm-{wrm_user}`.
- `ssh_ca_source_address` (default empty): comma-separated WRM egress addresses or CIDRs written as the `source-address` critical option. Leave empty for no address restriction.

The certificate always has `permit-pty`. `permit-port-forwarding` is added only when tunnels are allowed for that WRM user. `permit-agent-forwarding`, `permit-X11-forwarding` and `permit-user-rc` are never added.

## Installing on a server
1. Open the connection in **Admin panel → SSH CA → Connections** and click **Install helper**. WRM shows the exact commands first: it writes `/etc/ssh/wrm_user_ca.pub`, the drop-in `/etc/ssh/sshd_config.d/50-wrm-ca.conf` with `TrustedUserCAKeys /etc/ssh/wrm_user_ca.pub` (or appends a marked block to `/etc/ssh/sshd_config` when there is no `Include` for `sshd_config.d`), runs `sshd -t` and only then reloads sshd. On any failure it restores the previous files. It uses the connection's current login (root or passwordless `sudo -n` is needed on the server).
2. Click **Test login with WRM CA** to connect once with a WRM CA certificate before switching the connection. This needs `ssh_ca_enabled` turned on.
3. Edit the connection and choose **Login: WRM SSH certificate (WRM CA)**. The connection user name is the default certificate principal; the server must allow it in its account or `AuthorizedPrincipalsFile`.

Every create, rotate, retire, install and issued certificate is audited (`ssh_ca.create`, `ssh_ca.rotate`, `ssh_ca.retire`, `ssh_ca.install`, `ssh_ca.issue` with serial, key ID, principals, connection and validity). On Business and Enterprise the security posture shows **SSH connections with static logins** and counts SSH connections that still log in with a stored password or key while the CA is on.
