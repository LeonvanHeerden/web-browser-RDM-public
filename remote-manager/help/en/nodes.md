---
id: nodes
title: Several WRM servers
section: Administration
order: 175
summary: Run WRM on two or more servers (nodes) behind a load balancer, so that people can go on when one of them fails, and what the Nodes tab shows.
keywords: nodes, node, cluster, installed per node, opencode, guacd, several servers, second server, high availability, ha, failover, load balancer, haproxy, nginx, sticky session, leader, heartbeat, home node, wrm_node, wrm_node_listen, wrm_node_address, redundancy, maintenance, postgresql
ui: #modal-admin
open: admin:nodes
admin: true
---
**Admin panel → Nodes**.

WRM is one program on one server, and for most installations that is enough. With a PostgreSQL database two or more servers, called **nodes**, can work together behind a load balancer. When one of them fails, people stay signed in and go on at another one, usually within half a minute.

What ran on the failed node **ends**: terminals, desktops, AI sessions, transfers and tunnels. Terminals connect again by themselves.

## How it works
- **Every user has a home node.** Everything the user does runs there. The browser may reach any node; it passes the request on.
- **One node is the leader.** It handles sign-in and does the work that belongs to nobody, such as backups, mail and the SIEM export. When it fails, another one takes over.
- **What must end, ends everywhere:** lockdown, a disabled account, a withdrawn share.

## What you need
- **PostgreSQL**, see *WRM on a PostgreSQL database*. A SQLite file cannot be shared.
- **The same encryption key** on every node: a key store, or a copy of the same `ENCRYPTION_KEY_FILE`.
- **The same WRM version and the same environment variables** on every node.
- **File storage** (S3) for recordings. Without it a recording can be played only while the node that made it runs.
- **A load balancer** with HTTPS, and `WRM_TRUSTED_PROXIES` with its address on every node.
- **A port between the nodes** that nobody else can reach. They encrypt what they tell each other by themselves.

## Turn it on
1. Stop WRM on the first server and add to its environment file:
   - `WRM_NODE=node-1`, a name of its own for each node,
   - `WRM_NODE_LISTEN=10.0.0.11:8444`, the address on which the other nodes reach it,
   - `ENCRYPTION_KEY_FILE`, the file with the common key, if you have no key store.
2. Start it. **Nodes** shows one node, the leader.
3. Copy the key to the second server, install the same WRM version there and use the same environment, with `node-2` and its own address. Start it.
4. Send your address to both through the load balancer. Its health check is `/healthz`.

*docs/NODES.md* in the project has every step, tested settings for HAProxy and nginx, and an example for Docker Compose.

## What the tab shows
For each node: how many users have their home there, what runs there, its version and its last heartbeat. **Overview** lists the open terminals and desktops of all nodes and can end them on any of them.
- **leader** and **serves you:** the node that leads, and the one where your own things run.
- **does not answer:** it reports to the database, but this node cannot reach it. Check the firewall between them and `WRM_NODE_ADDRESS`.
- **gone:** it was killed, the server is down, or it cannot reach the database. Its users are at other nodes. If it will not come back, press **Remove**.
- **not trusted:** the entry was not made with the encryption key of this installation. An old entry looks like this after the key was changed. If you cannot explain it, find out who can write to the database.
- **Not set as on the leader:** the variables named there differ. Give all nodes the same ones.

## Install something on one node
OpenCode, `guacd`, Docker for Medium and the Bitwarden program belong to one machine. Their buttons act on the node that serves you, and the page names it. For another node:
- **OpenCode:** install it there and set `WRM_AI_OPENCODE_PATH` in the environment of that node.
- **guacd:** the package of the system, or `wrm -setup-guacd` on Windows and macOS.
- **Docker for Medium:** `sudo wrm -setup-docker` on Linux, Docker Desktop on Windows and macOS.
- **Bitwarden:** the program `bw` in the `PATH` of WRM, or `WRM_BITWARDEN_CLI`.
- **Any of them, and addons that a program on "this computer" offers:** press the button while that node serves you, for example while the others are stopped for maintenance.

Some things of a user are on one node too: the files of **Medium**, and the sign-in to a **Bitwarden** vault. Their pages and messages name the node.

## Updating
Nodes with different versions do not work together. **Stop all nodes**, install the new version on each server, start one, then the others. The one-click update refuses while more than one node runs.

## When something is wrong
- **"The WRM node for this request does not answer":** a node has just failed. Another one takes over in less than a minute; the page tries again by itself.
- **Nobody can sign in:** there is no leader at the moment. Look at the log of the nodes if it lasts longer than a minute.
- **A node does not start:** its log names the reason, for example another encryption key, another version, a name that is taken, or a WRM without `WRM_NODE` on the same database.
- **All nodes answer 503:** the database is away. Open terminals go on, and the nodes connect again by themselves. The database needs a replica of its own.
