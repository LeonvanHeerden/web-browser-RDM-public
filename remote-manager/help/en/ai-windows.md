---
id: ai-windows
title: AI and MCP on Windows servers (WinRM)
section: AI
order: 107
summary: Let the AI assistant and your AI connections work on Windows servers through PowerShell remoting, using your existing RDP connections.
keywords: windows, winrm, powershell, remoting, rdp, event log, services, hotfix, patch, updates, vulnerability, security check, ntlm, 5985, 5986, c:\ir, logs, mcp
ui: #m-desk-fields
open: new_connection
---
An RDP connection can also be used by the **AI assistant** and by your **AI connections (MCP)**. WRM then talks to the server through **PowerShell remoting (WinRM)**, with the same host, user, password and domain as the RDP connection. Nothing new to store.

## Switch it on
1. Edit the RDP connection. Under the remote desktop options, set **PowerShell remoting for AI (WinRM)**:
   - **HTTP 5985 (NTLM, messages encrypted)**: the default WinRM listener. WRM logs in with NTLM and encrypts every message with the NTLM session key, as Windows requires by default. Fine for servers that are not in a domain.
   - **HTTPS 5986 (TLS)**: for a WinRM HTTPS listener. Tick **verify the certificate** when it is signed by a CA WRM trusts.
   - **WinRM port**: only when the listener uses another port.
2. Save. The **AI** button now appears on the RDP window, and the connection can be added to AI connections (it is marked 🪟 Windows).

On the server, WinRM must be enabled (`Enable-PSRemoting -Force` in an administrator PowerShell; Windows Server 2012 R2 and later have it on by default) and the account must be a local administrator or in **Remote Management Users**. For a local account that is not the built-in Administrator, Windows also needs `LocalAccountTokenFilterPolicy = 1` to give a remote login administrator rights. A jump host works; a saved proxy does not.

## What the AI can do there
- **win_system_info**: Windows version and build, domain, uptime, memory, last updates.
- **win_event_log**: the Event Log (System, Application, Security or any channel), by level, hours, source, event id and text.
- **win_services**, **win_processes**, **win_disks**, **win_network**: services (also "automatic but stopped"), processes, volumes and disk health, addresses, gateways, DNS and listening ports.
- **win_files**: folders and log files, for example `C:\IR`: list (newest first), the last lines of a file, and a text search through all text files of a folder. The search skips files that may hold secrets (web.config, answer files, key stores). Use the real long path: alternate data streams, 8.3 short names (`C:\PROGRA~1`) and paths through links or junctions are refused.
- **win_security_check**: a read-only hardening and patch review: build, installed updates, pending restart, local administrators and accounts, password policy, firewall, listening ports, SMBv1 and signing, RDP NLA, TLS/SSL protocols, NTLM level, WDigest, antivirus. With **updates** it also asks Windows Update which updates are missing (this can take minutes). Ask, for example: *check this server for vulnerabilities and missing patches*.
- **run_powershell**: any PowerShell script.

## Approvals, the same as on SSH
The session mode, the approvals and the audit are exactly those of the SSH assistant:
- The fixed tools above only read, so they run directly.
- **run_powershell** runs directly only when the script is a plain pipeline of reading cmdlets (Get-*, Test-*, Select-Object, Where-Object, Format-* …) without variables, script blocks or other commands. Everything else shows you the exact script and runs only after you **Approve** it (or, in automatic mode, when it matches your allow list). In read-only mode it is refused.
- Destructive scripts are always refused: formatting or clearing disks, clearing event logs, deleting shadow copies or backups, changing the boot configuration, deleting a drive root or the Windows folder, switching off PowerShell remoting. Restart and shutdown always ask.
- Files that may hold secrets (registry hives, the AD database, setup answer files, key and certificate stores, web.config) need your approval and secret-looking values are masked.

Administrators can switch the whole feature off in **Admin panel → AI → AI and MCP on Windows servers** (`WRM_AI_WINDOWS=0`).

## If it does not connect
- *cannot reach WinRM*: the port is closed; check the Windows firewall rule "Windows Remote Management (HTTP-In)".
- *login refused*: wrong user or password, or the account is not an administrator or in Remote Management Users. Use `DOMAIN\user` or set the domain on the connection.
- *TLS … failed*: the HTTPS listener offers only old TLS; enable TLS 1.2, or use HTTP 5985.
