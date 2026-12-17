---
id: addons
title: Addons
section: Personalise
order: 120
summary: Extend WRM with addons (panels, themes, server code), install from the community list or build your own with AI.
keywords: addon, addons, app proxy, internal web app, plugin, extension, install, zip, community, theme, panel, wasm, build addon, develop, permissions, instance, servers.read, jobs, background checks, addon fields, notifications, mcp tools, ai tools
ui: #st-addons, #addons-pane
open: addons
---
An addon is a ZIP with `addon.json`: a panel (window), colour themes and, for organisation addons, WebAssembly server code. Nothing runs at install time and a new addon is installed **off**.

## Install
**Settings → Addons**:
- **Community** lists published addons with their trust level; the download is checked against its SHA-256.
- **Upload ZIP** installs your own. Administrators install for everybody or only for themselves; others install **personal** addons (policy `addon_personal`).
- **Enable** shows the **permission sheet**: what the addon may do (network origins, secrets, notifications, server code). An update that asks for more waits for your approval again.

## Use
*Open panel* opens it as a window on the canvas (or dock it as a panel). **Instances** keep separate settings, for example one *Server metrics* per cluster.

## Internal web apps
An addon with **app.proxy** shows a web app that runs on one of your servers at `127.0.0.1` (for example a monitoring console). An administrator adds an instance and picks the server with **⚙ Server**, sets who is *app administrator* or *operator* (everybody else only reads) and, if wanted, a fresh confirmation for changes. The app opens on its own port or host name (administrator settings *App ports* or *App domain*), only with your WRM sign-in, and every change is in the audit log.

## Server lists and background checks
An addon with **servers.read** lists your connections that carry the tags it names; it never sees passwords or keys. Give connections extra values for addons in the connection menu → **Addon fields…** (`name=value` lines and named secrets; secrets go only to the addon's app on the server). An addon with **jobs** lets WRM check its app in the background, also with no window open: it keeps 24 hours of history and state changes, and pauses a check after 10 failures in a row; resume it in **⚙ Server**.

## Notifications and AI tools
Administrators route an addon's messages and check state changes to notification channels: **Notifications** on an instance, pick the channels, the minimum level and whether check changes are sent. Only the instance owner, operators and administrators may send panel messages; they are limited per user and instance, audited, and never push real alerts out of the queue. An addon with an internal app can also offer **AI tools** to AI apps over MCP; the AI connection needs the scope *addon_tools*. Reading tools run directly, tools that change something ask you each time and follow the app's viewer and step-up rules. Updates that change app paths, tools, server fields or checks need a fresh approval; app cookies are isolated per instance (prefixed `a<instance>_`).

## Build your own
- **With AI:** ask the AI assistant (or an AI app over MCP) to build an addon; it writes a **draft** that you review as a diff in Settings → Addons and install yourself.
- **By hand:** start from a template (*New addon*), use the dev server and `addon lint`; the format is in `docs/ADDONS.md` on GitHub.
