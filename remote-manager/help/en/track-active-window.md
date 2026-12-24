---
id: track-active-window
title: Track the active window
section: Personalise
order: 127
summary: Highlight the connection of the window you are working in; the highlight follows when you switch windows.
keywords: active window, track, highlight, focused, connection list, sidebar, switch, windows, tabs, working, current, active connection
ui: #tree-wrap, #setting-track-active, #st-general
open: settings:st-general
---

**Settings → General → Track active window** (No by default) makes WRM mark the connection you are working in. The setting picks how:

- **No** — no tracking; the connection list stays as it is.
- **Yes** — the connection of the window you have focused gets a highlight — an accent-coloured edge — at its place in the connection list in the sidebar, and the highlight moves when you switch windows or tabs. Collapsed folders stay closed and the tree is not scrolled.
- **Full** — like *Yes*, and when the highlighted connection is inside a collapsed folder, WRM opens the folders to reveal it and scrolls the tree to the entry when it is off screen.
- **Recent only** — the highlight marks the connection's copy in the 🕘 Recent section; the tree is not scrolled.

- It works for every window that belongs to a connection: SSH terminals, file managers, remote desktop, telnet and serial consoles.
- It follows you between windows and tabs; when the focused window is closed or minimised and no other window takes focus, the highlight clears.
- The green dot on a connection (live status) keeps its meaning: that connection has an open session. The highlight is separate — it shows the window you are *working in* right now.
- The setting is yours alone and stays in this browser, like the other interface settings; it does not change anything on the server.