---
id: sharing
title: Sharing and collaboration
section: Access
order: 65
summary: Share connections or folders with roles and links, work together in a live room with chat, voice and shared terminals.
keywords: share, sharing, link, guest, role, observer, viewer, operator, moderator, collaboration, room, chat, voice, call, people, raise hand, together, share listener, personal, https
ui: #modal-share, #modal-manage-shares, #collab-bar, #btn-shares
open: shares
---
Recipients use shared connections **with your stored login without ever seeing it**.

## Share
1. Right-click a connection → **🤝 Share** (a folder → *Share Folder*, or select several and use 🤝).
2. Tick connections and folders in the tree; ▶ opens a folder. A folder also includes its subfolders and connections added later.
3. Choose who may open the link: chosen WRM users or teams, anyone with the link (guests), with an optional password and expiry.
4. Choose the **role**: *Observer* (watches), *Viewer* (reads files), *Operator* (terminals and files), *Moderator* (also manages the room).
5. Create, then copy the link. **🤝 Shares** in the menu under your user name lists your shares: pause, edit, see who used them, delete.

When you pause or delete a share, remove a person or lower their role, everything they have open through it ends at once: terminals, desktops, transfers, tunnels and AI sessions. When a share expires, it ends within half a minute. While your own account is disabled, your shares are paused for everybody.

## Share listener on a personal computer
A personal installation keeps the main WRM interface on localhost. The share dialog then offers **Turn on share listener** (`share_listen_addr`, for example `0.0.0.0:8443`). The share listener always uses HTTPS (the configured certificate or a self-signed one) and serves only the share page, guest sign-in, share WebSockets, share file routes and the static assets they need; every other path answers 404, and an administrator session cookie grants nothing there beyond the share. Share links then use that listener's address. Restart WRM after changing the address. Behind a tunnel or access proxy the listener follows the server access mode (see *Security levels and posture*).

## Live room
Everybody who opens the same link joins its room: the bar at the top shows who is online. **💬 Chat** (with history and files), **🎙 Join voice** (push-to-talk, noise suppression), **📡 share a terminal** so others watch, and *request control* to let someone type. Moderators can mute, remove or ban. Someone a moderator muted stays muted, also after rejoining, until a moderator lets them speak again.

The folders of a share start closed in **Shared with me** and keep the owner's icons and colours. 🔀 next to a connection means that it has tunnels you may use; a click lists the tunnels of that connection.

## Let the team edit
In the share, *Team management* has three switches for signed-in operators: add and edit connections and folders, start and stop tunnels, add and edit tunnels. They then right-click a shared connection → *Edit connection…* and get the same dialog as you.

- They never see your saved logins, and cannot choose your keys or credentials. They can enter a password or paste a private key, which replaces the login for everyone in the share.
- As a jump host they can choose only another connection of the share. Proxy, monitoring, out-of-band management and remote desktop options stay with you.
- When a member changes the host, protocol or way to a server without entering a login, the saved login is removed, so it never reaches another server. With another jump host it stays only when WRM knows the server's host key.

A terminal opened through a share never runs auto-run snippets or the start directory, neither yours nor the member's own.

Everything people do through a share is in the audit log of the owner and the administrators.
