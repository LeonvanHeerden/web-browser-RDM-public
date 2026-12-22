---
id: addons
title: Addons
section: Personalise
order: 120
summary: Extend WRM with addons (panels, themes, server code), install from the community list or build your own with AI.
keywords: addon, addons, app proxy, internal web app, plugin, extension, install, zip, community, theme, panel, wasm, build addon, develop, permissions, instance, servers.read, jobs, background checks, addon fields, notifications, mcp tools, ai tools, this computer, local offer, offer, installed program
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

*App ports* accepts one port (for example `84`, the same as `84-84`) or a range (`84-85`) from `1` to `65535`; a range that contains WRM's own port is refused. Each open app instance uses one port. On Linux, a service using ports below 1024 needs `AmbientCapabilities=CAP_NET_BIND_SERVICE`; if a port cannot be opened, the instance shows which port and why (no permission below 1024, or already in use) and WRM keeps running. Browsers block some low ports (for example `87` and `95`), so choose another one. Local addons still never dial target ports below 1024.

## Apps installed on this computer
A program installed on the WRM computer by its administrator can **offer its own addon** (Windows: `HKLM\SOFTWARE\WRM PRO\AddonOffers\<id>`; Linux: `/etc/wrm/addon-offers.d/<id>.json`). Administrators see it on top of **Settings → Addons** and in a banner: **Add to WRM** shows the permission sheet, installs and enables the addon and creates the shared instance *This computer*, with no SSH connection. WRM refuses an offer whose folder, files or program others than administrators can change, that lies outside Program Files (Linux: `/opt`, `/usr`), whose version does not match, or that has a link on its path. Before it sends anything to `127.0.0.1:<port>` it checks that the port is held only by the offered program, run by the user recorded at the first connection (shown in **⚙ Server**, where an administrator can reset it). Same-permission updates install by themselves on the Home level; uninstalling the program leaves the addon with a *Remove addon* button. Policies: *Addon offers from installed programs* (ask, automatic, off) and *Apps on this computer*. WRM also records its address for local installers (Windows: `Url` under `SOFTWARE\WRM PRO`; Linux: `/etc/wrm/url` or `~/.config/wrm/url`); `…/#addons` opens this page.

## Server lists and background checks
An addon with **servers.read** lists your connections that carry the tags it names; it never sees passwords or keys. Give connections extra values for addons in the connection menu → **Addon fields…** (`name=value` lines and named secrets; secrets go only to the addon's app on the server). An addon with **jobs** lets WRM check its app in the background, also with no window open: it keeps 24 hours of history and state changes, and pauses a check after 10 failures in a row; resume it in **⚙ Server**.

## Notifications and AI tools
Administrators route an addon's messages and check state changes to notification channels: **Notifications** on an instance, pick the channels, the minimum level and whether check changes are sent. Only the instance owner, operators and administrators may send panel messages; they are limited per user and instance, audited, and never push real alerts out of the queue. An addon with an internal app can also offer **AI tools** to AI apps over MCP; the AI connection needs the scope *addon_tools*. Reading tools run directly, tools that change something ask you each time and follow the app's viewer and step-up rules. Updates that change app paths, tools, server fields or checks need a fresh approval; app cookies are isolated per instance (prefixed `a<instance>_`).

## Build your own
- **With AI:** ask the AI assistant (or an AI app over MCP) to build an addon; it writes a **draft** that you review as a diff in Settings → Addons and install yourself.
- **By hand:** start from a template (*New addon*), use the dev server and `addon lint`; the format is in `docs/ADDONS.md` on GitHub.
