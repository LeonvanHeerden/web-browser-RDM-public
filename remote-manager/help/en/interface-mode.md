---
id: interface-mode
title: Simple and Advanced interface mode
section: Basics
order: 48
summary: Simple keeps daily work and hides advanced tabs, rare settings and raw audit filters; Advanced shows everything. Per user, with an optional administrator lock.
keywords: simple, advanced, interface, mode, settings, hide, tabs, audit, filters, simple mode, advanced mode, lock
ui: #ui-mode-row, #setting-ui-mode
---
## Simple and Advanced interface mode
WRM has two interface modes for the same features:

- **Simple**: keeps daily operations — terminals, files, deploys, logs, monitoring, Home and Activity — and hides the advanced Settings tabs (AI assistant, AI connections, Addons, Session history, Data import/export), advanced Admin tabs (Nodes, Policies, Voice, Hosts, Mail, Notifications, Transfers, File edits), raw audit filters and the Git workspace Simple/Medium/Advanced switcher (the Git workspace uses the guided Simple cards). If you open a hidden settings or admin tab directly from Help or another link, WRM switches to the first tab and tells you to use Advanced.
- **Advanced** (the default until you choose): shows every tab, setting, filter and the Git workspace mode switcher.

## Switching
Open **Settings → General → Interface mode** (or the account menu and the command palette, *Switch to Advanced* / *Switch to Simple*). The choice is stored for your user on the server (`/api/me/ui/prefs`, key `prefs`) and cached in this browser (`localStorage` key `wrm_ui_mode_<user id>`) so the page starts in the right mode; no secrets are stored. Nothing is removed or disabled in Simple — hidden screens are only progressively disclosed, and switching to Advanced brings them back immediately.

## Administrator lock
Administrators can tick **Admin → Policies → Appearance → Lock Simple interface mode** (`ui_mode_lock`). Everyone then uses Simple mode, the switch is disabled and the Settings row explains that an administrator locked it. The lock is a user-experience control, not a security boundary: permissions, approvals and server-side checks are unchanged in both modes.
