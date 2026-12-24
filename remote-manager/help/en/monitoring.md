---
id: monitoring
title: Monitoring and server status
section: Operations
order: 70
summary: Live up/down status, the Monitoring window (services, functionality, metrics) and alerts when something breaks.
keywords: monitoring, folder, map, diagram, panel, jump host, interval, monitored only, agentless, thresholds, limits, events, history, sparkline, bulk, log alert, status, up, down, ping, latency, alert, metrics, cpu, memory, disk, services, functionality, health, zabbix, checks
ui: #btn-monitoring, .mon-wrap, #mon-modal
open: monitoring
---
## Live status in the sidebar
WRM checks every saved connection in the background: 🟢 up (hover for latency and SSH version), 🟡 slow, 🔴 down (hover for why: refused, timeout, unknown host). A folder shows how many are down; the red bar shows only the servers that are down. Turn on desktop notifications in **Settings → General**.

## The Monitoring window
**📊 Monitoring** in the top bar:
- **Servers:** one card per SSH server with its state (*Healthy*, *Warning*, *Failed*, *Unverified*, *Not monitored*) and **why**: *Disk /var 91 % full (limit 85 %)*, *Check failed: nginx*, *Log alert: …*. The counters on top filter the cards. Each card shows CPU and memory of the last 30 polls, load, swap, the fullest disks, the checks and the busiest processes. *Check now* reads at once.
- **Find your servers:** choose a **folder** (its subfolders count too), tick **Monitored only**, or pick a server from the list, which is grouped by folder. *✏️ Edit connection* opens the connection dialog.
- **Map:** folders and connections as a tree. A connection behind a jump host or a proxy is drawn to the right of it. The map changes nothing.
- **▣ Show as panel:** keeps the monitored servers visible next to your terminals. A click on one opens its card.
- **In the connection dialog:** the **📊 Monitoring** section turns monitoring on for that connection and sets how often WRM reads it, from 30 seconds to once a day. It is off until you turn it on. CPU and load alerts need two readings in a row by default, so with a long interval they come later; change *Polls in a row* in the settings if needed.
- **Start monitoring without an agent:** tick servers (or *Select shown*) and click **Start monitoring**. WRM then reads each one over its SSH connection every minute with read-only commands (`/proc`, `df`, `systemctl`, `ps`); nothing is installed. A Zabbix agent (through SSH, the network route or a Zabbix server API) is still available in the settings. Direct connections from WRM to an agent or a Zabbix API go through the egress policy (cloud metadata and link-local addresses are always refused), and a changed API host needs the API token again.
- **History:** 📈 on a card shows charts for 1 hour to 90 days (average with the minimum-maximum band), how often the server was reachable and healthy, and its latest events.
- **Settings** on a card: the transport, the interval, **alert limits** (warning and problem for CPU, memory, swap, disk, inodes, load per core; how many polls in a row CPU and load must stay high; certificate days; pending reboot), **checks** (systemd service, Docker container, HTTP address, TCP port, process, TLS certificate; *Suggest from server* lists what runs there) and **log alerts** (a file or `journal:unit` and the text to find; only new lines count). Checks run on the server itself over SSH, so WRM never connects to the target.
- **Events:** state changes and log alerts of all your servers, newest first; they also go to your notifications.
- **Services and functionality:** Supervisor workers, failed systemd units, disk and memory per server, and health URLs or TCP checks of catalog services.
- **Logs:** the log viewer (see *Logs*).

## Alerts outside WRM
**Settings → Notifications** chooses what you receive (server down/up, rotation due, new versions, chain state…) and where: e-mail, Telegram, Slack/Mattermost, Teams, Discord, ntfy, Gotify, Pushover or a signed webhook. Administrators add the channels in **Admin → Notifications**.

## Ask the AI
On a server window, **AI** answers questions such as *why is the load high?* by reading processes, services and logs (it only reads unless you approve a change).
