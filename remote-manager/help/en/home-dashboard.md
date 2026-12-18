---
id: home-dashboard
title: Home and the setup checklist
section: Basics
order: 47
summary: Your daily overview: server health, pending approvals, running work, security posture, pinned connections, quick actions and a setup checklist.
keywords: home, dashboard, start, onboarding, setup, checklist, overview, status, approvals, security, favorites, pinned, quick actions
ui: #pnl-home
---
## Home
The **🏠 Home** panel (the first tab in the right panel, also in the command palette under Panels) gives you a short overview without opening every workspace:

- **Cards:** saved servers with up/down counts (when status checks are on), pending approvals, running work (AI sessions, connected AI apps and a running Git check) and, for administrators, the security posture with a link to **Admin → Security**.
- **Pinned connections:** connections you starred in the sidebar. Click one to open it in the usual way; its permissions and confirmations stay the same.
- **Quick actions:** new connection, quick connect, monitoring, logs, Git workspace (when allowed for your account) and the Activity Center.
- **Refresh** reloads the overview; it also refreshes every 30 seconds while the panel is visible.

## Setup checklist
Administrators see a six-step checklist for a new installation:

1. **Add and test a server** — opens the new connection dialog.
2. **Put WRM behind HTTPS or a reverse proxy** — marked done automatically when the page is opened over HTTPS; otherwise tick it after configuring the proxy.
3. **Set up backups** — opens the updates and backups help article; tick it after you have a tested copy of the database, data folder and encryption key.
4. **Invite a user or team** — opens **Admin → Users**; marked done automatically when more than one account exists, or tick it manually.
5. **Set the AI policy** — opens **Admin → AI**; decide who may use AI and in which mode.
6. **Connect an AI app** — opens **Admin → MCP**; marked done automatically while an AI app is connected, or tick it manually.

Each step explains the risk in one sentence and opens the exact screen or help article. Automatic checks read existing data; manual ticks and the hide/show choice are stored only in this browser for the signed-in user (`localStorage` keys `wrm_onboarding_<user id>` and `wrm_onboarding_hidden_<user id>`), never sent to the server and with no secrets. Hiding the checklist never disables anything; **Setup checklist** in the Home panel brings it back.
