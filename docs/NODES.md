# Several WRM nodes

WRM PRO is one program on one server, and for most installations that is enough. From v14.57.0 several WRM servers, called **nodes**, can work on one [PostgreSQL](POSTGRESQL.md) database behind a load balancer. When one of them fails or is being maintained, people go on at another one. Without the variables of this page nothing changes.

The same subject, shorter, is in the app: **?** → *Several WRM servers*.

## What you get, and what you do not

| | |
|---|---|
| A node fails | Its users go on at another node, usually within half a minute and at the latest after a minute. They stay signed in. |
| What ran on that node | **ends**: terminals, desktops, AI sessions, file transfers, tunnels. Terminals connect again by themselves, as after a restart of WRM; what ran in them on the server goes on only inside `tmux` or `screen`. |
| Maintenance of one machine | Stop its node; the others carry on. |
| More people at the same time | Users are spread over the nodes, and with them their terminals, desktops and AI sessions. |
| Updates without a pause | **no**: nodes with different versions do not work together (see [Updating](#updating)). |
| The database | is still one. It needs a replica and a failover of its own, for example of a managed service. |

One node costs less work than two. When an outage of a few minutes is acceptable, a [warm standby](DISASTER-RECOVERY.md#7-warm-standby) or a virtual machine that restarts by itself is simpler.

## How it works

- **Every user has one home node.** Everything the user does runs there: terminals, desktops, tunnels, AI. The load balancer may send a request to any node; one that is not the home hands it on. What runs in a shared connection is at the home of the person who shared it.
- **One node is the leader.** It handles sign-in and does the work that belongs to nobody in particular: backups, mail, notifications, SIEM export, directory sync. When it stops or fails, another node takes over.
- **What must end, ends everywhere.** Lockdown, a disabled account, a withdrawn share or a changed policy goes to all nodes at once. A node that does not answer gets the order again until it does, and the answer to you says so. Each node also checks everything that is open against the database every 30 seconds.
- **A node that alone lost the database** cannot check anything, and its users have another node by then. So it ends what is open there: after 45 seconds when another node still has the database, and after two minutes when no other node answers it. When the database is away for all nodes, nothing ends.
- Every node writes a heartbeat to the database every 10 seconds.

*Admin → Nodes* shows all of this: which nodes run, which one leads, how many users, terminals, desktops, AI sessions and tunnels each has, and whether their configuration differs. *Admin → Overview* lists what is open on all nodes and can end it on any of them.

## What you need

- **PostgreSQL 14 or newer** that every node reaches. A SQLite file cannot be shared. See [WRM on PostgreSQL](POSTGRESQL.md), also for moving an existing installation. Each node uses up to 12 connections; small managed databases allow only 20 or 25 in total.
- **The same encryption key on every node:** a [key store](../remote-manager/help/en/key-store.md), or the same `ENCRYPTION_KEY_FILE`. WRM does not start a node with a key file of its own, or with another key than the nodes that run.
- **The same version and the same environment.** Settings from the Admin panel are in the database and count for all nodes. Settings from `WRM_…` variables are read by each node from its own environment, so give all nodes the same ones. *Admin → Nodes* names the variables that differ.
- **A network between the nodes.** Each one listens on a second port for the others (for example 8444). Only the nodes may reach it.
- **[File storage](FILE-STORAGE.md)** (S3) for session recordings. Without it a recording stays on the disk of the node that made it: it can be played only while that node runs, and is lost with its disk.
- **A load balancer** with TLS, for one address people open: HAProxy, nginx or the one of your cloud provider.
- **Correct clocks** (NTP) on all nodes. Codes of authenticator apps, certificates and entries in the audit log depend on them. The heartbeat uses only the clock of the database.
- **Every node must reach your servers.** It connects to them itself, so allow the addresses of all nodes in firewalls, in `ssh_ca_source_address` when you use the [SSH CA](../remote-manager/help/en/ssh-certificate-authority.md), and at your identity provider if it restricts addresses.

## Variables

| Variable | Example | Meaning |
|---|---|---|
| `WRM_NODE` | `node-1` | Name of this node: up to 32 small letters, digits and hyphens. Every node needs a name of its own and keeps it. With it WRM runs as a node. |
| `WRM_NODE_LISTEN` | `10.0.0.11:8444` | Address and port on which this node listens for the others. |
| `WRM_NODE_ADDRESS` | `wrm-1.example.com:8444` | Where the others reach it. Needed only when that is not `WRM_NODE_LISTEN`, for example because it listens on `0.0.0.0` or in a container. |

The nodes encrypt their traffic (TLS 1.3) and check each other with certificates that they make themselves at each start; there is nothing to install or renew. How that works is in [SECURITY.md](../SECURITY.md#several-nodes-v14570-plan-a5b).

## Two nodes, step by step

The example has two servers, `10.0.0.11` and `10.0.0.12`, a load balancer at `10.0.0.5` and the address `https://wrm.example.com`. WRM is installed as a system service on Linux.

1. **Move to PostgreSQL** and let one server run on it for a while ([steps](POSTGRESQL.md#3-move-an-existing-installation)). A new installation starts with `DB_URL` right away.
2. **Turn on the [file storage](FILE-STORAGE.md)** and choose *Move to the storage*, so that every node can play old recordings.
3. **Put the key in place.**
   - *Key store:* give the second server access of its own to the same key, and copy the wrapped key (`encryption.key.wrapped`, or the file in `WRM_KEYSTORE_WRAPPED_FILE`) from the first server.
   - *Key file:* copy the file (`/var/lib/wrm/keys/wrm.key` of a service, `remote_manager.db.key` otherwise) to the second server over an encrypted connection, mode `0600`, owner = the account of WRM. Name it in `ENCRYPTION_KEY_FILE` on **both**.
4. **Stop WRM on the first server** and add to its environment file (`/var/lib/wrm/wrm.env`):

   ```
   WRM_NODE=node-1
   WRM_NODE_LISTEN=10.0.0.11:8444
   LISTEN_ADDR=10.0.0.11:8443
   WRM_INSTALL_PROFILE=server
   WRM_TRUSTED_PROXIES=10.0.0.5
   HTTPS_CERT_FILE=/var/lib/wrm/tls/cert.pem
   HTTPS_KEY_FILE=/var/lib/wrm/tls/key.pem
   ```

   `HTTPS_CERT_FILE` encrypts the way from the load balancer to the node; the certificate can come from an internal authority. On a network only these machines use you can leave both lines out and use plain HTTP there.
5. **Start it** and look at *Admin → Nodes*: one node, the leader.
6. **Install the same version on the second server**, with the same environment file. Change only `WRM_NODE`, `WRM_NODE_LISTEN` and `LISTEN_ADDR`. Its `DB_PATH` must be a folder of its own on its own disk: working copies and tools are kept there.
7. **Firewall:** port 8443 only from the load balancer, port 8444 only between the nodes, the database only from the nodes.
8. **Start the second node.** *Admin → Nodes* now shows both, and neither should say that its configuration differs.
9. **Set up the load balancer** (below) and point the name to it.
10. **Try it:** open a terminal, see in *Admin → Overview* on which node it is, and stop that node. The page answers again after a few seconds.

A new installation: start the **first node alone**, create the administrator with the setup code it prints, and only then start the second one.

## Load balancer

Any load balancer works that passes on WebSockets. What it should do:

- **Send a browser to the same node each time** (sticky sessions). This is not required, because nodes hand requests on, but it saves that extra hop.
- **Check `/healthz`** on every node. It answers `200` when the node works and `503` when it cannot reach its database. When the disk of the database is full, all nodes answer `200` with `"status":"degraded"` and `"disk":"full"`: they share that database, so taking them out would help nobody. Let your monitoring look at the status.
- **Leave long connections alone:** terminals and desktops are WebSockets that stay open for hours. Set the limit for silent ones to an hour or more.
- **Tell WRM the address of the browser** in `X-Forwarded-For`, with the address of the load balancer in `WRM_TRUSTED_PROXIES` on **every** node. Without it all people seem to come from the load balancer, in the audit log and for the limits on wrong passwords.
- **Send nothing to the ports 3478 and 8444.** The voice relay (3478) is reached directly at each node, see [What each node has for itself](#what-each-node-has-for-itself).

### HAProxy

Tested with HAProxy 2.8. `/etc/haproxy/haproxy.cfg`:

```haproxy
global
    maxconn 4000

defaults
    mode http
    timeout connect 3s
    timeout client 60s
    timeout server 10m
    timeout http-request 30s
    timeout tunnel 24h                     # terminals and desktops
    retries 2
    option redispatch                      # a node that is gone: try the other one

frontend wrm
    bind :443 ssl crt /etc/haproxy/wrm.example.com.pem alpn h2,http/1.1
    http-request del-header X-Forwarded-For
    http-request set-header X-Forwarded-For %[src]
    http-request set-header X-Forwarded-Proto https
    default_backend wrm_nodes

backend wrm_nodes
    option httpchk
    http-check send meth GET uri /healthz ver HTTP/1.1 hdr Host wrm.example.com
    http-check expect status 200
    cookie WRMNODE insert indirect nocache httponly secure
    default-server check inter 3s fall 2 rise 2 ssl verify required ca-file /etc/haproxy/wrm-ca.pem verifyhost wrm.example.com
    server node-1 10.0.0.11:8443 cookie node-1
    server node-2 10.0.0.12:8443 cookie node-2
```

`wrm-ca.pem` is the authority that signed the certificates of the nodes. When the nodes speak plain HTTP, leave out everything from `ssl verify` to the end of that line.

Do not add `on-marked-down shutdown-sessions`. When the database is away for a moment, `/healthz` answers `503` on every node; WRM keeps the open terminals, and that option would cut them.

### nginx

Tested with nginx 1.24. Without a paid version nginx has no active health check: it notices a node that refuses connections, but not one that hangs. HAProxy is the better choice when you can choose.

```nginx
# The sign-in cookie chooses the node, so a browser always reaches the same one.
map $http_cookie $wrm_session {
    default "";
    "~(?:^|;\s*)__Host-wrm_session=(?<wrm_cookie>[^;]+)" $wrm_cookie;
}

map $http_upgrade $wrm_connection {
    default upgrade;
    ""      "";
}

upstream wrm_nodes {
    hash $wrm_session consistent;
    server 10.0.0.11:8443 max_fails=2 fail_timeout=10s;
    server 10.0.0.12:8443 max_fails=2 fail_timeout=10s;
    keepalive 32;
}

server {
    listen 443 ssl http2;
    server_name wrm.example.com;
    ssl_certificate     /etc/nginx/wrm.example.com.crt;
    ssl_certificate_key /etc/nginx/wrm.example.com.key;

    location / {
        proxy_pass https://wrm_nodes;
        proxy_ssl_verify on;
        proxy_ssl_trusted_certificate /etc/nginx/wrm-ca.pem;
        proxy_ssl_name wrm.example.com;
        proxy_ssl_server_name on;

        proxy_http_version 1.1;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection $wrm_connection;
        proxy_set_header Host $http_host;           # required: origin check
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto https;
        proxy_connect_timeout 3s;
        proxy_read_timeout 1h;                      # terminals and desktops
        proxy_buffering off;
        client_max_body_size 0;
    }
}
```

When the nodes speak plain HTTP, write `proxy_pass http://wrm_nodes;` and leave out the `proxy_ssl_…` lines.

### Another load balancer in front

When a cloud load balancer or Cloudflare stands in front of HAProxy or nginx, those see its address instead of the browser's. Let them take the address from it (`real_ip_header` in nginx, `req.hdr` in HAProxy) before they set `X-Forwarded-For`, and only from its addresses.

## Docker Compose

Two nodes, the database and HAProxy on **one** machine. This protects against a crash of the program and lets you try everything out; it does not protect against the loss of that machine. For that, run the same `wrm` service on two machines, with a database both reach over TLS.

```yaml
x-wrm: &wrm
  build: .
  image: wrm-pro
  restart: unless-stopped
  depends_on:
    db:
      condition: service_healthy
  secrets: [wrm_key]
  networks: [wrm]

x-env: &env
  DB_URL: "postgres://wrm@localhost/wrm?host=/var/run/postgresql"   # through the shared socket
  ENCRYPTION_KEY_FILE: /run/secrets/wrm_key
  WRM_NODE_LISTEN: "0.0.0.0:8444"
  WRM_TRUSTED_PROXIES: "172.30.57.10"

services:
  db:
    image: postgres:17-alpine
    restart: unless-stopped
    command: ["postgres", "-c", "listen_addresses="]   # only the socket, no network
    environment:
      POSTGRES_HOST_AUTH_METHOD: trust     # whoever has the socket; only the nodes mount it
    configs:
      - source: db_init
        target: /docker-entrypoint-initdb.d/wrm.sql
    volumes:
      - db-data:/var/lib/postgresql/data
      - db-socket:/var/run/postgresql
    healthcheck:
      test: ["CMD", "psql", "-U", "wrm", "-c", "SELECT 1"]
      interval: 3s
      retries: 40
    network_mode: none

  wrm1:
    <<: *wrm
    environment:
      <<: *env
      WRM_NODE: node-1
      WRM_NODE_ADDRESS: "wrm1:8444"
    volumes:
      - wrm1-data:/data
      - db-socket:/var/run/postgresql

  wrm2:
    <<: *wrm
    environment:
      <<: *env
      WRM_NODE: node-2
      WRM_NODE_ADDRESS: "wrm2:8444"
    volumes:
      - wrm2-data:/data
      - db-socket:/var/run/postgresql

  lb:
    image: haproxy:lts-alpine
    restart: unless-stopped
    ports: ["443:443"]
    volumes:
      - ./haproxy.cfg:/usr/local/etc/haproxy/haproxy.cfg:ro
      - ./wrm.example.com.pem:/etc/haproxy/wrm.example.com.pem:ro
    networks:
      wrm:
        ipv4_address: 172.30.57.10
    depends_on: [wrm1, wrm2]

networks:
  wrm:
    ipam:
      config:
        - subnet: 172.30.57.0/24

volumes:
  db-data:
  db-socket:
  wrm1-data:
  wrm2-data:

secrets:
  wrm_key:
    file: ./wrm_key.txt        # openssl rand -hex 32 > wrm_key.txt

configs:
  db_init:
    content: |
      CREATE ROLE wrm LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;
      CREATE DATABASE wrm OWNER wrm ENCODING 'UTF8' TEMPLATE template0;
      REVOKE ALL ON DATABASE wrm FROM PUBLIC;
      ALTER ROLE postgres NOLOGIN;  -- nobody is superuser through the shared socket
```

- `haproxy.cfg` is the one from above with `server node-1 wrm1:8080 cookie node-1`, `server node-2 wrm2:8080 cookie node-2` and without the `ssl verify …` part: the nodes speak plain HTTP inside this network.
- Compose gives a secret the owner and mode of the file on the host. WRM runs as user 10001 in the container: `sudo chown 10001 wrm_key.txt && chmod 400 wrm_key.txt`. Keep a copy of this key somewhere else.
- Start the first node alone: `docker compose up -d wrm1`. `docker compose logs wrm1` shows the setup code. Then start everything with `docker compose up -d` and create the administrator with that code.
- For RDP and VNC give each node its own `guacd`, as in the [compose file for one server](../docker-compose.yml): `network_mode: "service:wrm1"` and `"service:wrm2"`.

## What each node has for itself

| | |
|---|---|
| `DB_PATH` | A folder on the local disk of the node: working copies of addons, recordings until they are uploaded, downloaded tools. Never a shared folder. |
| TLS certificate | Its own, or a copy of the same one. |
| `guacd` for RDP and VNC | Set it up on every node. `WRM_GUACD_ADDRESS` may differ. |
| Voice relay (TURN) | People reach it directly at the node, not through the load balancer. Give each node its own public address in `WRM_TURN_PUBLIC_IP` (or `WRM_TURN_HOST`) and open port 3478 and the relay ports to it. Calls that need no relay work without. |
| Tunnels | The port of a tunnel opens on the node of the user who owns the connection, also when somebody else starts it through a share; the Tunnels panel shows which one. A tunnel others in the network use has the address of that node, and it changes when the user gets another home. For a fixed address keep such tunnels outside WRM. |
| Serial ports | Belong to one machine and are only at the node that has them. |
| Programs on "this computer" for addons | Stay on the node where they were chosen; other nodes reach them through it. |
| Medium | Deploy-config, SSH profile and settings are on the disk of one node: the one where you imported the deploy-config last. WRM writes down which one it is, and only that copy counts. At another node the Medium page names it, and an older copy on that disk is never used. When you have had nothing open for 30 minutes, your work returns to the node with the files. A deploy-config that you import elsewhere meanwhile replaces them; then import the SSH profile and the settings there again too. |
| Bitwarden | You are signed in to the vault on the node where you unlocked it. After a change of the home, sign in and unlock it again. The keys never leave that node. So the assistant of somebody you share a connection with cannot use them when it works on another node; the message names the node. Terminals and files of the share work. |
| Addon drafts of the assistant | Every node shows and installs the newest version. It comes from the file storage, or from the node where it was written. While that node does not run, the draft is listed with the name of the node, and you can only discard it. |
| S3 activity of a storage | Each node counts its own requests since it started; the page adds up the nodes that run. |
| OpenCode, `guacd`, Docker for Medium, the Bitwarden program | Installed per node, see below. |

### Install something on a chosen node

The buttons for these tools act on the node that serves you. The page names it next to the button, and *Admin → Nodes* marks it with *serves you*. For another node:

| Tool | On the machine of that node |
|---|---|
| OpenCode | Install it there yourself and name the program in `WRM_AI_OPENCODE_PATH` in the environment of that node. This variable may differ between the nodes. |
| `guacd` | Linux: the package or container of the system. Windows and macOS: `wrm -setup-guacd`. `WRM_GUACD_ADDRESS` may differ too. |
| Docker for Medium | Linux: `sudo wrm -setup-docker -service-user <account of WRM>`. Windows and macOS: Docker Desktop. |
| Bitwarden | Put the official `bw` program into the `PATH` of the WRM service, or name it in `WRM_BITWARDEN_CLI`. The Docker image has it. |
| An addon that a program on "this computer" offers | Accept the offer while that node serves you. |

Or press the button while that node serves you. The simplest moment is a maintenance of the others: while they are stopped, the node that runs serves everybody.

## Updating

Nodes whose versions differ in the first two numbers do not work together, because a new version may change tables the old one still uses. So there is a pause of about a minute:

1. Make a backup.
2. **Stop all nodes.**
3. Install the new version on every server.
4. Start one node, wait until it answers `/healthz`, then start the others.

The one-click update refuses while more than one node runs. A node with another version next to running ones does not start and says so in its log.

## Everyday work

- **Add a node:** as in the steps above, from *Put the key in place* on. Nobody is moved: a user gets the new node only after half an hour without anything open, when the browser reaches it first.
- **Stop a node for maintenance:** stop its service. It ends what is open there, and its users go on at another node with their next click. After the start it takes part again.
- **Remove a node for good:** stop it, take it out of the load balancer, and remove its entry in *Admin → Nodes*. An entry left behind does no harm, except after a change of the encryption key: WRM keeps the old key until every node on the list has started once.
- **Change a `WRM_…` variable:** change it on every node, and restart them one after the other.
- **Change the encryption key** (`wrm -rotate-encryption-key`): stop **all** nodes, run it on one, copy the new key file or wrapped key to the others, and start them.
- **Commands** such as `wrm -reset-password` or `wrm -lockdown on` work on any node and count for all.
- **Back to one server:** stop all nodes, remove `WRM_NODE`, `WRM_NODE_LISTEN` and `WRM_NODE_ADDRESS` on the one that stays, and start it. `DB_URL` may stay. Nodes that still run keep it from starting. The one server uses what is on its own disk, also an older copy. So people whose Medium files are at another node import their deploy-config and SSH profile again after the change. Without a file storage, open *Settings → Addons* once at the node that stays before you stop the others: that brings the newest addon drafts to it.

## When something fails

| What | What happens |
|---|---|
| A node is stopped | It tells the others first. Its users go on at another node at once, terminals and shared rooms connect again by themselves, and a new leader is there after a second or two. |
| A node crashes or is killed | When its service starts it again within seconds, its users stay there. Otherwise they get another node after about 20 seconds. |
| A machine hangs or loses its network | The others wait 45 seconds, because it could come back, then take over. Requests that were waiting for it get an answer then, and the page goes on at the next node. When the machine does come back, it ends what its former users still had open there. |
| One node loses only the database | It refuses new work (`503`), so the load balancer leaves it out. The others take over its users after about 20 to 45 seconds, and it ends what is still open there (see [How it works](#how-it-works)). |
| The leader fails | As above. Until there is a new one nobody can sign in, and mail and backups wait. People who are signed in at other nodes notice nothing. |
| Nodes cannot reach each other, but reach the database | Everybody works at the node they reach if it is their home; other requests answer *The WRM node for this request does not answer*. A load balancer with sticky sessions hides most of it. Fix the network or stop one of the two. |
| The database is away | All nodes answer `503`, nobody is signed out, and open terminals and desktops go on as long as the nodes reach each other. The nodes connect again by themselves and keep their users. |
| The load balancer fails | Nobody reaches WRM. Run two with a floating address (keepalived), or use one of your cloud provider. |

## Messages in the log

| Message | Meaning |
|---|---|
| `WRM_NODE is set, but several nodes need a PostgreSQL database (DB_URL)` | Move to PostgreSQL first. |
| `… this node would use a key file of its own next to its data` | Set `ENCRYPTION_KEY_FILE` to a copy of the common key, or use a key store. |
| `node "node-2" runs with another encryption key` | The two key files are not the same. |
| `WRM_NODE_LISTEN="…" listens on every address` | Add `WRM_NODE_ADDRESS`, the name or address the other nodes use. |
| `node "node-2" runs WRM v…, this is v…` | Stop all nodes and update them all. |
| `another server runs as node "node-1"` | Two servers have the same `WRM_NODE`, or the old process is still stopping. WRM waits up to a minute for it. |
| `a WRM server without WRM_NODE uses this database` | One server still runs alone on this database. Stop it. |
| `Another WRM server uses this database` | The opposite: this server has no `WRM_NODE`, but nodes are running. |
| `hand a request to node node-2: … connection refused` | The node has just stopped, or its port is closed for this one. If it goes on, check the firewall and `WRM_NODE_ADDRESS`. |
| `The entry of node "…" in the database is not signed with the key of this installation` | An old entry from before a change of the encryption key, or somebody wrote into the database. Remove it in *Admin → Nodes*; if you cannot explain it, find out who can write to the database. |
| `Node node-1: … user(s) have another home now` | This node was away for so long that others took over its users. |
| `Node node-1 has had no connection to the database for …` | Only this node lost the database, or it hears no other node. It ended what ran there. Check its network. |
| `order … node node-2 did not answer yet` | Something that must end, for example the sessions of a disabled account. The node gets it as soon as it answers. |
| `This node stops: the encryption key of the installation was changed …`, `This node stops: node "…" runs WRM …` | While this node had no connection to the database, the others were started with a new key or another version. Give it the same and start it again. |

The page says *The WRM node for this request does not answer. Another one takes over in less than a minute* during a takeover. Terminals and the page try again by themselves.
