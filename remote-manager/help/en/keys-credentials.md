---
id: keys-credentials
title: SSH keys, credentials and Bitwarden
section: Access
order: 50
summary: Generate and deploy SSH keys, share logins without revealing them, rotate passwords, use certificates and Bitwarden.
keywords: key, ssh key, ed25519, rsa, deploy key, ssh-copy-id, credential, password, vault, share login, rotate, rotation, who has access, certificate, opkssh, bitwarden, passphrase, ppk
ui: #modal-vault, #modal-keynew, #modal-keydeploy, #modal-cred, #modal-rotate, #modal-authkeys, #btn-vault
open: vault
---
**🔑 Keys** in the top bar opens the vault. Everything in it is stored encrypted on the WRM server and never sent back to the browser.

## SSH keys
1. **Generate key** (ED25519 recommended) or **Import key** (OpenSSH or PEM; a passphrase is asked once). PuTTY `.ppk`: export it as OpenSSH key in PuTTYgen first.
2. **Deploy**: choose connections and WRM appends the public key to their `authorized_keys` (like `ssh-copy-id`), through jump hosts too.
3. In a connection choose **Login: key from the key store**.
4. **Who has access** on an SSH connection lists the keys in its `authorized_keys` and which of them are yours.

## Credentials
A credential is one login (user + password or key) used by many connections, for example `root@dc1`. Change it once and every connection uses the new one.
- **Share** it with colleagues: they can use it but never see it.
- **Only for hosts** (`*.dc1.example.com`, `10.0.0.0/8`, with a port if you like: `bastion.example.com:22`) stops a shared password from being sent to a foreign server. For the people you share it with, every jump host, proxy and RD Gateway on the way must match the list too. Your own proxies and those of an administrator are always allowed.
- **A saved password stays with its address.** When you give a connection, proxy or BMC with a saved password another address, port or route, or change the host list, WRM asks you to confirm with your password (or enter the saved password again). Letting more people use a saved credential asks as well. Changing only the name or the tags never asks, and neither does a vault credential whose host list names the new address and every hop to it. A Git installation that writes a vault password into a file on the server asks too (with step-up on), because the file can be read there.
- **Rotation:** *Check* logs in everywhere without changing anything; *Rotate* sets a new password on all its SSH servers and rolls back if one fails. The new password is in the vault before the first server gets it. If WRM is stopped or a server is lost in the middle, the credential is marked *rotation incomplete*: open *Show*, check which password works on the named server and save it with *Edit*.

## Certificates and Bitwarden
- An OpenSSH user certificate (also from `opkssh login`) can be saved with a key: **📜 Certificate**.
- **WRM SSH CA:** an administrator can create a CA in **Admin panel → SSH CA** and choose **WRM SSH certificate (WRM CA)** as the login of a connection; WRM then signs a short-lived certificate for a key that exists only in memory at dial time (see the help article *SSH certificate authority (WRM CA)*).
- **Bitwarden:** sign in to your vault in **Keys → Bitwarden**, unlock it and choose *Bitwarden SSH key* in a connection; the key is fetched on the server only when logging in. Native builds prepare the official runtime (pinned Node.js and Bitwarden CLI) when an administrator opens the tab and clicks **Prepare runtime**; no terminal or manual installation is needed, and nothing is downloaded before that click. With an authenticator app, enter its current 6-digit code in **Two-step code** (leave empty if two-step login is off); the optional personal API key is in a collapsed section. Errors (two-step code required, wrong password, API key, server certificate or network) are shown inline. Docker already includes the CLI, and `WRM_BITWARDEN_CLI` or a system `bw` still takes precedence. After an upgrade of WRM the prepared runtime goes on working; **Prepare again** brings it up to date.
