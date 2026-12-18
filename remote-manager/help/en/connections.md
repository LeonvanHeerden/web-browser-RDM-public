---
id: connections
title: Connections and folders
section: Basics
order: 20
summary: Add, edit, organise, move and search your servers; protocols, tags and notes.
keywords: connection, server, add, new, edit, folder, move, drag, order, sort, tag, search, ssh, rdp, vnc, telnet, web, quick connect, notes, status, diagnose, diagnostics, key, route, jump, proxy
ui: #sidebar, #modal-conn, #modal-folder, #modal-move, #modal-quick, #modal-notes
open: new_connection
---
A connection is one saved server: protocol, address, login and options. Connections live in folders in the left sidebar.

## Add a connection
1. **+ Connection** in the sidebar.
2. Choose the **protocol**: SSH (terminal and files), SFTP/FTP/FTPS (files only), RDP, VNC, Telnet (remote desktop), or **Web interface** (HTTP/HTTPS page of a switch, iDRAC, NAS…).
3. Enter **host**, **port** and **user**. For the login choose a password, a key from **🔑 Keys**, a shared **credential**, or a Bitwarden SSH key.
4. Optional: **folder**, **tags** (`env:prod`, `site:dc1`), a **jump host** or **proxy**, SSH **tunnels**, **notes**, out-of-band management (BMC).
5. **Save**, then double-click the connection to open it.

## Quick connect
Type `user@host:port` (or `rdp://…`, `vnc://…`, `https://…`) into **⚡ Quick connect** and press Enter. It is kept 24 hours under *Quick connections*; 💾 saves it for good.

## Folders and order
- **📁 Folder** creates a folder; right-click a folder for a subfolder, rename, share, sort A–Z or *keep sorted*.
- **Drag** connections and folders to move them; drop between two rows to put it exactly there. Ctrl+click selects several, then drag them together or use right-click → **Move to…**.
- Right-click a connection: open, edit, duplicate, share, network tools, tunnels, notes, delete.

## Find a server
- **Pinned and recent:** click the star on a connection (or right-click → **Pin to top**) to keep it in the **Pinned** section at the top of the sidebar; the **Recent** section shows the last few connections you opened. Both are remembered per user in this browser only.
- The **search** box filters by name, host, user and tags (`#env:prod`).
- The **🏷 tag bar** filters by tags; `env:prod` connections get a red **PROD** badge.
- The light next to each connection: 🟢 up, 🟡 slow, 🔴 down (hover for why). A red bar lists only the servers that are down.

## Diagnostics
Right-click a connection and choose **Diagnose connection** (or press **Test connection** in the connection dialog) to see every stage of the test:
- **Route:** direct, jump host (`via bastion`), proxy or WRM tunnel, with a chip for each hop; the route also links to the settings.
- **Login source:** inline password, private key, key file on the WRM server, key from `~/.ssh/`, key from the **key store** (with its name, creation and last use) or a **credential** from the vault (with its rotation state). A secret is never shown.
- **Timeline:** Route → DNS → TCP connect → SSH handshake → Host key → Authentication → Session (shell/PTY or SFTP subsystem). Each step is OK, failed, warning or skipped with its latency, a safe error and a **Fix** hint for the failing step. A failing host key offers **Trust this key**; administrators get a link to *Admin panel → Host keys*.

## Notes
📝 on a connection holds procedures, contacts and links (small Markdown). They are shown in the terminal window too.
