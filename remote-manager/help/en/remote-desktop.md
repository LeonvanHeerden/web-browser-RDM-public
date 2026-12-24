---
id: remote-desktop
title: Remote desktop, consoles and BMC
section: Basics
order: 40
summary: RDP, VNC and Telnet in the browser, out-of-band management (iDRAC, iLO, IPMI) and serial consoles.
keywords: rdp, vnc, telnet, remote desktop, windows, guacd, guacamole, clipboard, copy, paste, file transfer, drive, print, certificate, fingerprint, nla, bmc, idrac, ilo, ipmi, redfish, power, serial, console, kvm
ui: .guac-wrap, #modal-bmc
open: new_connection
---
## RDP, VNC and Telnet
Create a connection with protocol RDP, VNC or Telnet and double-click it. The screen opens in a WRM window next to your terminals; keyboard, mouse, clipboard and (for RDP) sound and files go through, as far as the switches below allow. A jump host works here too.

These protocols need **guacd** (the Apache Guacamole proxy) next to WRM:
- Docker/compose: it is already included.
- Linux: install the `guacd` package or run its container; Windows and macOS: `wrm -setup-guacd` starts it in Docker Desktop.
Use guacd 1.6.0 or later: older versions have a known security hole. **Admin → Overview** warns about an old one, and WRM replaces its own container by itself when no desktop is open. `wrm -setup-guacd` does it at once; if desktops are open, only with `-force`, which closes them.

If a desktop does not open, the window says whether guacd is missing or the server refused the login.

## Certificate of an RDP server
A new RDP connection checks that it reaches the right server. WRM remembers the server's certificate at the first connection and refuses another one later. A certificate from an authority that the WRM machine trusts passes without that.
- **Server certificate changed:** Windows makes a new certificate when its own expires, and so does a reinstalled server. Compare the fingerprint, then an administrator chooses **Trust this certificate**. This PowerShell command shows it on the server:
```
Get-ChildItem 'Cert:\LocalMachine\Remote Desktop' | % { 'SHA256:' + [Convert]::ToBase64String([Security.Cryptography.SHA256]::Create().ComputeHash($_.RawData)).TrimEnd('=') }
```
- **Accept any certificate** in the connection's **Remote desktop options** turns the check off. Connections from before v14.54.0 have it on; turn it off there so that they are checked too.
- Turn it on when only guacd can reach the server, or when several servers answer under one name.
- With **Security: Automatic** WRM uses NLA or TLS. The old **RDP** security has no certificate, so nothing can be checked with it.
- Behind an RD Gateway WRM checks the gateway, and guacd remembers the server's certificate by itself.

## Out-of-band management (BMC)
In a connection: **Edit → ⚡ Out-of-band management**. Choose **Redfish** (iDRAC, iLO, XClarity, Supermicro, OpenBMC) or **IPMI**, the BMC address and a login (or a shared credential). Then right-click the connection → **Management**: power on, off and restart, health, inventory and the **serial console**, also when the operating system does not answer. WRM reaches the BMC through the connection's jump host when needed.

## Serial ports
Administrators can allow serial ports of the WRM machine (policy `serial_ports`) for switch and router consoles.

## Clipboard
Copy and paste work both ways when two switches are on: the administrator's rule **Remote desktop clipboard** (`desktop_clipboard`) and the **Clipboard** switch of the connection.
- The connection switch is on by default. Change it in the connection dialog under **Remote desktop options**, or with the switch next to **📋 Clipboard** in the toolbar above the screen (a narrow window shows only its dot; filled means on).
- A change **takes effect on the next connect**. The toolbar then shows **↻ On the next connect**; click it to reconnect now.
- 🔒 and a grey switch mean that the administrator turned the clipboard off; point at the switch to read why. When the administrator does that, open sessions lose the clipboard at once.
- On a shared desktop only the owner of the connection can change the switches. The same limits apply to everybody in the session.
- **VNC:** when `č` or `é` arrive wrong, change **Clipboard text** in the remote desktop options to ISO 8859-1. TigerVNC and others know only the Western European letters there; čćšđž do not go through their clipboard, but you can type them.

The rule is off on a new installation. An installation that already had connections when it was upgraded keeps the clipboard, unless an administrator had decided otherwise or the security level is Business or Enterprise.

## Files (RDP)
Files need the administrator's rule **Remote desktop file transfer** (`desktop_file_transfer`) and the **File transfer** switch of the connection. Both are off by default.
- The remote desktop then has a drive named **WRM**. **📤 File** in the toolbar puts files on it.
- Copy a file to the drive's **Download** folder on the remote desktop and the browser downloads it. The printer **WRM PDF** sends a document to the browser as a PDF.
- Files up to `max_upload_mb` can be sent. Every transfer is listed under **Admin → File transfers** with its size and SHA-256.
- Each session gets its own empty drive, in `/tmp` on the machine that runs guacd. WRM deletes it when the session ends if guacd runs on the same computer or in WRM's container; with Docker Compose it goes after 7 days without a change in it. When guacd runs elsewhere, the administrator has to clean it there (README, *File transfer*).
- VNC and Telnet have no file transfer. For an SSH server use the file manager.

## No status dot on VNC connections
WRM does not check VNC servers regularly. Some of them, such as TigerVNC, take a check for a failed sign-in and, after five, refuse everybody from the address of WRM, so that no desktop opens. **Check status now** still checks the port. For a server that does not mind, such as x11vnc or the console of a virtual machine, turn on **Check its up/down status regularly** in the remote desktop options of the connection.

## Sound
Sound (RDP) is off unless the connection turns it on.
