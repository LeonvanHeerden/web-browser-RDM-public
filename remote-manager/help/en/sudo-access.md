---
id: sudo-access
title: Sudo access on servers
section: Access
order: 54
summary: Give an account the right to use stored sudo credentials on its connections, and choose per connection which facilities may use sudo and which password it uses.
keywords: sudo, root, elevate, privilege, privileges, superuser, password, credential, terminal prompt, chmod, file permissions, restart service, install, monitoring check, os family
ui: #m-sudo-box, #m-sudo-on, #m-sudo-mode, #m-sudo-pass, #m-sudo-facs, #m-sudo-os, #nu-sudo
---
Some work on a server needs root: changing file permissions, restarting a service, installing software. **Sudo access** lets WRM do that work for you on the connections you own, with a stored sudo password instead of typing one every time.

## Who may use it
Sudo access is a right per account. An **administrator** always has it; for everyone else an administrator switches it on in **Users** (the 🔑 *Sudo access* action, or the *Sudo access* box when creating or editing the account). Without the right, the sudo box never appears on a connection and the server refuses every sudo request, even one sent directly. The right does not say *which* server — that is decided per connection below.

## The sudo box on a connection
Open an **SSH** connection you own and expand **Sudo access**. It is hidden for temporary connections, for shares that only allow viewing, and while you do not have the right.

- **On** switches the settings on for this connection.
- **Password** chooses where the sudo password comes from:
  - **Current password** — the connection's login password (a login+password connection). WRM never stores it twice.
  - **Set a specific password** — a separate sudo password, stored encrypted on the WRM server and never sent to the browser. Leaving the field empty keeps the stored one.
  - **No password** — the servers' sudo needs no password (for example a `NOPASSWD` rule); WRM runs the privileged command as is.
- **Facilities** choose what may use sudo on this connection:
  - **AI assistant commands** — a command the AI wrote that itself calls `sudo`;
  - **Terminal** — the terminal shows a hint when a command says it needs root (see below);
  - **Security checks** — installing the WRM SSH certificate authority helper;
  - **Software installations** — creating and enabling service units during a Git workspace install;
  - **System changes** — restarting services after a Git deploy;
  - **Monitoring checks** — the monitoring polls that read privileged state.
  The file manager uses the stored credentials for privileged file operations (like `chmod` on a file you do not own) whenever sudo is enabled, as long as you have the right.
- **Operating system family** tells WRM which "needs root" messages to expect in the terminal. With **Auto**, WRM reads the system type from the server when the terminal connects (`uname -s`, without `sudo`). You can also choose Linux, macOS, FreeBSD or Windows. With **Windows** sudo is never used.

## What happens in the terminal
WRM never types the stored password into a terminal. A program on the server cannot make it do so, because the terminal does not answer any password prompt. When a command says that root is needed (for example *you cannot perform this operation unless you are root*, or *sudo: a password is required* in the server's language), WRM shows a hint once per session. To run a command as root from the terminal, type `sudo` yourself and answer the prompt with your own password.

The stored password is used only by WRM's own flows (AI commands, file-manager permissions, scripts and the other facilities above). It is passed to `sudo` alone, and only when `sudo` asks for it. A script never receives it.

## Security
- The specific password is encrypted on the server (the same store as every other secret) and is never returned to the browser; the interface only knows whether one is stored.
- Every change writes an audit entry; every use (AI, CA install, unit creation, service restart, monitoring poll) is audited too, without the password in the details.
- With *Confirm dangerous actions (step-up)* on, changing the settings asks for your password first, like other sensitive changes.
- The server checks the right again on every request: a stored setting is only used for a user who has sudo access and owns the connection.
- **Export and import:** the sudo settings travel with the connection. The specific password is included only in an export that carries secrets and whose connection is not locked at that moment; an import restores the settings only for an importer who has sudo access, and invalid settings are skipped.