---
id: getting-started
title: Getting started
section: Basics
order: 10
summary: What WRM PRO is, how the screen is laid out and the first five minutes.
keywords: start, first steps, overview, layout, top bar, sidebar, introduction, tour
ui: #top-bar, #center
open: help:getting-started
---
WRM PRO is one program with a web interface. It runs on a PC, a server or a Raspberry Pi; you open it in a browser and manage your servers from there: SSH terminals, files, remote desktops, tunnels, monitoring, logs, Git deploys, storages and AI.

## The screen
- **Left: Connections.** Your servers in folders, with a live up/down light. Search, ⚡ Quick connect and **+ Connection** are at the top.
- **Middle: the canvas.** Every opened connection is a window (terminal, file manager, desktop) with a tab. Windows can be snapped, maximised and saved as a session.
- **Right: panels.** Sessions, Clipboard, Snippets and AI sessions. Panels can be moved, stacked and docked anywhere (see *Panels and the Workboard*).
- **Top bar:** ✦ AI, **?** Help, Tunnels, Tools, Monitoring, Git, Storages, Chains, Shares, Keys, Settings, Panels, Workboard, Lock and Sign out. When the bar is narrow, the rest is under **⋯**.

## First five minutes
1. Add a server: **+ Connection** in the sidebar (or type `root@10.0.0.5` into ⚡ Quick connect and press Enter).
2. Double-click it: an SSH terminal opens. **📂 Files** in its title bar opens the file manager of the same server.
3. Already have mRemoteNG, PuTTY or `~/.ssh/config`? Import them in **Settings → Data**.
4. Turn on two-factor sign-in: **Settings → Security**.
5. Want AI? Open **✦ AI → 🧭 Set up AI**: one page turns it on and adds an AI service.

On the first start the wizard asks where WRM runs: **personal** (main interface on localhost, optional HTTPS share listener) or **server**, and for a server how it is reached (**any**, **allowlist** or **access proxy**). You can change both in **Admin panel → Security policies → Access model**.

## Getting help
- **?** in the top bar (or **F1**) opens this help. Search it, or ask the help AI in your own words.
- **Pick a part of the screen:** in Help press **⌖ Pick**, then click any button, dialog or window. Help shows the articles about it, and the AI can explain it or do it for you (always after you press the button it offers).
- Error messages have a **?** too: it opens Help with the error already filled in.

## Command palette
Press **Ctrl+K** (or **Cmd+K** on macOS), or click the search icon in the top bar. Type to find an open window (terminal, files, desktop or addon), a panel, a connection, an action such as Settings or Tunnels, or a help article; use arrow keys and **Enter** to open, **Esc** to close. Choosing a window brings it to the front and choosing a panel shows it (even when hidden). Recent items stay in this browser for your account. Actions keep their normal permissions and confirmations.
