---
id: sudo-access
title: Sudo access on servers
section: Access
order: 54
summary: Give an account the right to use stored sudo credentials on its own connections, and choose per connection what may use sudo and which password it uses.
keywords: sudo, root, elevate, privilege, privileges, superuser, password, credential, prompt, chmod, file permissions, restart service, install, monitoring check, log, os family, blocked
ui: #m-sudo-box, #m-sudo-on, #m-sudo-mode, #m-sudo-pass, #m-sudo-facs, #m-sudo-os, #nu-sudo
---
Some work on a server needs root: to change file permissions, to restart a service, to read a protected log. With **Sudo access**, WRM can do that work on the connections you own with a stored sudo password, so you do not type it each time.

## Who may use it
Sudo access is a right for each account. An **administrator** always has it. For other accounts, an administrator switches it on in **Users** (the 🔑 *Grant sudo access* action, or the *Sudo access* box on the account). Without the right, the sudo box is not shown and the server refuses each sudo request.

An administrator can also switch the whole feature off: **Settings → Connections → Stored sudo passwords**. Then no account can store a sudo password or have WRM use one.

**Only the owner of a connection** has WRM use its stored password. A person who works on the connection through a share, also an administrator, never does.

## The sudo box on a connection
Open an **SSH** connection that you own and expand **Sudo access**.

- **Enable sudo on this connection** switches the settings on.
- **Sudo password** chooses where the password comes from:
  - **Current password**: the login password of the connection.
  - **Set a specific password**: a separate sudo password, encrypted on the WRM server and never sent to the browser. Leave the field empty to keep the stored one.
  - **Passwordless (sudo -n)**: the server needs no password (a `NOPASSWD` rule).
  - **Prompt**: nothing is stored. The file manager asks when it needs the password, and cancels the request after 60 seconds without an answer.
- **Facilities that may use sudo** choose what may use it:
  - **AI assistant commands**: a command that the AI wrote, that calls `sudo`, and that a person approved;
  - **Terminal**: the terminal shows a hint when a command needs root;
  - **Security checks**: the installation of the WRM SSH certificate authority;
  - **Software installations**: service units during a Git workspace installation;
  - **System changes**: service restarts after a Git deployment;
  - **Monitoring checks**: monitoring, log and dependency-chain reads of protected files.

  The file manager needs no facility. It can use the stored password whenever sudo is enabled.
- **Operating system family** tells WRM which "needs root" messages to expect in the terminal. With **Auto**, WRM reads the system type when the terminal connects (`uname -s`, without `sudo`). With **Windows**, sudo is never used.

## What runs as root
- **AI commands:** only the part of the command that is behind `sudo`. The rest runs as your login user. The approval card says so before you approve. A command that runs without your approval gets no stored password.
- **Monitoring, logs and chains:** only a read that your login user cannot do, for example one protected log file or the journal. A configuration file in a dependency chain is never read as root. The AI log search never uses root.
- **Git deployment, installations and the certificate authority:** the WRM script for that task runs as root.
- **File manager:** the one `chmod` command.

## What happens in the terminal
WRM never types the stored password into a terminal, so a program on the server cannot get it that way. When a command says that root is needed (for example *you must be root*, or *sudo: a password is required* in the language of the server), WRM shows a hint one time in each session. Type `sudo` yourself and answer the prompt.

## When WRM removes or stops the password
- **The connection goes to another place.** If you change the host, port, login, jump host or proxy, WRM removes the stored password. Enter it again.
- **sudo refuses the password.** WRM stops after one try, so a wrong password does not lock the account. The sudo box shows this. Correct the password and save, or change the login password of the connection.
- **Just-in-time access** applies: where a rule covers the connection, you need an approved request first.

## In the file manager
A password that you type in the file manager works as before, and it needs no sudo access. It is your own password.

## Limits
- If the server does not remember a sudo sign-in (`timestamp_timeout=0`), WRM stops the AI command, installation or deployment step with a message, and runs nothing.
- In an AI command, `sudo` inside a loop or a group that starts a new shell (for example a loop that feeds a pipe) can fail with *a password is required*. Run `sudo` as a direct command.

## Security
- The stored password is encrypted on the WRM server and is never sent to the browser.
- Before WRM uses it, `sudo` checks it alone. An AI command, or a WRM script that runs as root, does not receive it. WRM's monitoring and log scripts are the exception: they run as your login user and hold the password in a shell variable (not exported), to give it to `sudo` for each protected read.
- The audit log records each change (`connection.sudo_updated`), use (`connection.sudo_used`), refusal (`connection.sudo_blocked`) and removal (`connection.sudo_dropped`). It never records the password.
- With step-up confirmation on, a change of the settings asks for your password first.
- **Export and import:** the settings travel with the connection. The specific password is included only in an export with secrets, and not for a connection that is locked at that moment. Without the password, an import stores the setting switched off.
