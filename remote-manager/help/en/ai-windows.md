---
id: ai-windows
title: AI and MCP on Windows servers (WinRM)
section: AI
order: 107
summary: Let the AI assistant and your AI connections work on Windows servers through PowerShell remoting, using your existing RDP connections.
keywords: windows, winrm, powershell, remoting, rdp, event log, services, hotfix, patch, updates, vulnerability, security check, ntlm, 5985, 5986, https, certificate, pin, fingerprint, c:\ir, logs, mcp
ui: #m-desk-fields
open: new_connection
---
An RDP connection can also be used by the **AI assistant** and by your **AI connections (MCP)**. WRM then talks to the server through **PowerShell remoting (WinRM)**, with the same host, user, password and domain as the RDP connection. Nothing new to store.

## Switch it on
1. Edit the RDP connection. Under the remote desktop options, set **PowerShell remoting for AI (WinRM)**:
   - **HTTPS 5986 (TLS, recommended)**: for a WinRM HTTPS listener. Either tick **verify the certificate** (the certificate must come from a CA the WRM server trusts and name the host), or save the connection and press **🔐 Fetch certificate**: WRM shows the listener's certificate and its SHA-256 fingerprint without logging in; compare it with the server and press **Pin this certificate**, then save. From then on WRM talks only to a server that presents this key (changes are audited as `winrm.pin_set`).
   - **HTTP 5985 (lab / local account only)**: the default WinRM listener. Messages are encrypted with the NTLM session key, but the server itself is not verified: a spoofed host on the network would receive the account's NTLM answer and could crack it offline or relay it. The dialog shows a red warning for domain accounts.
   - **WinRM port**: only when the listener uses another port.
2. Save. The **AI** button now appears on the RDP window, and the connection can be added to AI connections (it is marked 🪟 Windows).

On the server, WinRM must be enabled (`Enable-PSRemoting -Force` in an administrator PowerShell; Windows Server 2012 R2 and later have it on by default) and the account must be a local administrator. Another account needs the rights **Read** and **Execute** on WinRM: `winrm configSDDL default` on the server opens the window for them (the group *Remote Management Users* is not enough). For a local account that is not the built-in Administrator, Windows also needs `LocalAccountTokenFilterPolicy = 1` to give a remote login administrator rights. A jump host works; a saved proxy does not.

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
- **run_powershell** runs directly only when the script is a plain pipeline of reading commands that WRM knows, with parameters it knows: for example Get-Service, Get-Process, Get-ChildItem, Get-Content of a log, Get-WinEvent, Get-CimInstance, `ipconfig /all`, `netstat -ano`, `systeminfo`, `sc.exe query`. Variables, script blocks, unknown cmdlets or parameters, typographic quotes and anything that names another computer (`-ComputerName`, `\\server\share`) are not read-only. Everything else shows you the exact script and runs only after you **Approve** it (or, in automatic mode, when it matches your allow list). In read-only mode it is refused.
- Destructive scripts are always refused: formatting or clearing disks, clearing event logs, deleting shadow copies or backups, changing the boot configuration, deleting a drive root or the Windows folder, switching off PowerShell remoting. Restart and shutdown always ask.
- Files that may hold secrets (registry hives, the AD database, setup answer files, key and certificate stores, web.config, `.env`, the PowerShell history, and the administrator's own patterns) need your approval, also in `run_powershell`, and secret-looking values are masked.

## HTTPS on the Windows server
In an administrator PowerShell on the server (with a certificate for the server's name in `Cert:\LocalMachine\My`, from your CA or self-signed):

```powershell
$cert = New-SelfSignedCertificate -DnsName $env:COMPUTERNAME -CertStoreLocation Cert:\LocalMachine\My   # only without a CA certificate
New-Item -Path WSMan:\localhost\Listener -Transport HTTPS -Address * -CertificateThumbPrint $cert.Thumbprint -Force
New-NetFirewallRule -DisplayName "Windows Remote Management (HTTPS-In)" -Direction Inbound -Protocol TCP -LocalPort 5986 -Action Allow
```

On Windows Server 2012 R2 the self-signed command above works; a certificate from your CA works everywhere. When the certificate is renewed with a new key, fetch and pin it again.

Administrators can make it mandatory: **Admin panel → AI → WinRM only over verified HTTPS** (`winrm_require_tls`, always on at Business and Enterprise) refuses plain HTTP and HTTPS without a verified or pinned certificate. **Admin → Security** lists how many connections still use an unverified transport, and how many of them with a domain account.

Administrators can switch the whole feature off in **Admin panel → AI → AI and MCP on Windows servers** (`WRM_AI_WINDOWS=0`).

## If it does not connect
- *cannot reach WinRM*: the port is closed; check the Windows firewall rule "Windows Remote Management (HTTP-In)".
- *login refused*: wrong user or password, or the account is not an administrator and has no rights on WinRM (see above). Use `DOMAIN\user` or set the domain on the connection.
- *TLS … failed*: the HTTPS listener offers only old TLS; enable TLS 1.2.
- *not trusted* / *does not match the pinned key*: the certificate is not from a trusted CA, or the server now presents another key. Check why on the server, then **Fetch certificate** and pin it again.
- *not allowed here (setting winrm_require_tls)*: switch the connection to HTTPS 5986 and verify or pin the certificate.
