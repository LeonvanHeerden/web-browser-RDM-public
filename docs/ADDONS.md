# Writing WRM PRO addons (apiVersion 2)

An addon is a ZIP with `addon.json` at its root (or one folder down) and the files it declares. Nothing runs at install time: WRM checks the manifest, the paths and the declared files, pins the SHA-256 of every file, and installs the addon **disabled**. Enabling it shows a permission sheet that WRM generates from `addon.json`.

A manifest without `apiVersion` is a v1 addon and keeps working as before. This page describes **apiVersion 2**, available since v13.9.0.

## Who installs what

- **Organisation addons** are installed by an administrator for everybody (*Settings → Addons*, *Install for: Everybody*). They may carry WebAssembly server code (`server.wasm`).
- **Personal addons** can be installed by any user the policy `addon_personal` allows (default: everybody). Only the user who installed one sees it. They run in the same sandbox and cannot carry server code. Administrators see every user's personal addons and can turn one off or remove it.

## addon.json

```json
{
  "apiVersion": 2,
  "id": "demo.counter",
  "name": "Demo counter",
  "version": "1.0.0",
  "description": "Counts clicks and keeps the count on the server.",
  "author": "Your name",
  "license": "MIT",
  "homepage": "https://example.com/addon",
  "capabilities": ["ui.panel", "ui.theme", "store", "notify", "http"],
  "ui": {
    "panel": "panel.html",
    "title": "Counter",
    "defaultSize": { "w": 420, "h": 260 },
    "minSize": { "w": 300, "h": 180 },
    "themes": [
      { "id": "ocean", "name": "Ocean", "name_hr": "Ocean", "mode": "dark",
        "tokens": { "--bg": "#0b1220", "--accent": "#38bdf8" }, "css": "ocean.css" }
    ]
  },
  "store": { "quotaKb": 16, "shared": false },
  "http": {
    "origins": ["https://grafana.example.com"],
    "paths": ["/api/health", "/api/dashboards/*"],
    "methods": ["GET"],
    "secrets": ["grafana_token"]
  }
}
```

Rules:

- **Unknown fields are rejected** (`E_MANIFEST_FIELD`), including nested ones, so a misspelt field never silently grants nothing.
- `id`: 2-64 characters, lowercase letters, digits, `.`, `-`, `_`. `name` 1-80, `version` 1-32 characters. Versions compare as dotted numbers (`1.10.0` is newer than `1.9.3`). A lower version than the installed one needs an explicit confirmation (`E_DOWNGRADE`).
- `capabilities` is the grant list. A block without its capability, or a capability this WRM does not know, refuses the install.

| Capability | What it allows |
|---|---|
| `ui.panel` | a window inside WRM (`ui.panel`, `ui.title`, `ui.defaultSize`, `ui.minSize`) |
| `ui.theme` | colour themes users pick in *Settings → Appearance* (`ui.themes`, or the v1 `ui.theme` stylesheet) |
| `store` | settings kept on the WRM server per instance (`store.quotaKb` 1-1024, default 64; `store.shared`) |
| `notify` | short notifications from the panel |
| `http` | requests to the web sites in `http`, sent by WRM after an administrator approved them (see [Web sites and secrets](#web-sites-and-secrets)) |
| `chains.read` | read the [chains](../README.md#chains-live-service-chain-monitoring) of whoever opens the window and ask for a check now (see [Chains](#chains)) |
| `server.wasm` | WebAssembly server code, organisation addons only (see the v1 documentation in ARCHITECTURE.md) |

`store`, `notify`, `http` and `chains.read` need `apiVersion: 2` and a panel.

### Themes

`ui.themes` holds up to 16 themes. Each has an `id` (lowercase letters, digits, dash, up to 32), `name` and optional `name_hr` (up to 60 characters), `mode` (`light` or `dark`) and `tokens` and/or `css`:

- `tokens` are CSS variables of WRM: `--bg --bg2 --bg3 --bg4 --bg5 --border --border2 --text --text2 --text3 --accent --green --red --yellow --purple --font-ui --font-mono --radius` and the terminal palette. Names must look like `--name`; values are plain values (colours, lengths, font lists) without `;`, `{`, `}`, `<`, `>`, `url(`, `@import` or `expression`.
- `css` is a stylesheet in the ZIP.

A theme from an addon is never applied to everybody: it appears in *Settings → Appearance* and is used by the people who pick it.

## The panel

The panel is an HTML page in an `iframe` with `sandbox="allow-scripts"`, so it has an opaque origin: it cannot read WRM, its cookies, its storage or another panel. apiVersion 2 panels are served with this Content Security Policy:

```
sandbox allow-scripts; default-src 'none'; script-src 'self' 'sha256-<each inline script>';
style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:;
media-src 'self' data: blob:; connect-src 'none'; form-action 'none'; base-uri 'none'; frame-ancestors 'self'
```

What that means for your code:

- **No network of its own**: `fetch`, XHR and WebSocket are blocked. To reach a web site, declare it in `http` and ask WRM with `wrm:http` (see [Web sites and secrets](#web-sites-and-secrets)).
- Scripts are files of the ZIP or inline `<script>` blocks (WRM allows each inline block by its hash). **Inline event handlers** (`onclick="…"`), `eval` and remote scripts or fonts do not run: use `addEventListener`.
- Link the files of the ZIP with **relative addresses** (`style.css`, `img/logo.png`, `import './chart.mjs'`), in apiVersion 1 and 2. WRM serves the page under an address with a token that relative links keep; an address starting with `/` does not reach your files. A proxy with its own sign-in in front of WRM can stop these requests, because a sandboxed page sends no cookies: put everything into `panel.html` when your addon must work there.
- Use a `ResizeObserver` to redraw charts when the window changes size.

Every file is pinned by SHA-256 when the addon is installed. A file that changes on disk afterwards, or a file added later, is refused (`E_INTEGRITY`) until the addon is installed again.

## The bridge (postMessage)

The panel talks only to the WRM page around it: `window.parent.postMessage(message, '*')`. Every message the panel sends carries `v: 2`; anything else is dropped and shown in the window's diagnostics.

Panel → WRM:

| Message | Meaning |
|---|---|
| `{v:2, type:'wrm:ready'}` | send it on load, **within 5 seconds**, or the window shows "did not start" |
| `{v:2, type:'wrm:heartbeat'}` | every 15 seconds; three missed heartbeats show "not responding" |
| `{v:2, type:'wrm:context'}` | ask for the context again |
| `{v:2, type:'wrm:store.get', id, key}` | read a stored value |
| `{v:2, type:'wrm:store.set', id, key, value}` | store any JSON value (32 KB at most) |
| `{v:2, type:'wrm:http', id, method, url, headers, body, encoding, secret}` | a web request sent by WRM (see below) |
| `{v:2, type:'wrm:chains.list', id}` | the viewer's chains (`chains.read`) |
| `{v:2, type:'wrm:chains.get', id, chain}` | one chain with its timeline |
| `{v:2, type:'wrm:chains.check', id, chain}` | check a chain now, then the same answer as `wrm:chains.get` |
| `{v:2, type:'wrm:notify', text, level}` | a notification: plain text up to 200 characters, `level` is `info`, `success`, `warn` or `error`; at most 5 a minute per instance, a repeat within 5 minutes is dropped |
| `{v:2, type:'wrm:resize', w, h}` | ask for a content size; WRM decides (not when snapped, pinned or the layout is locked) |
| `{v:2, type:'wrm:error', message, source, line}` | report an error into the window's diagnostics (⚠ in the title bar) |

WRM → panel:

| Message | Meaning |
|---|---|
| `wrm:context` | `{v, user: {id, name}, lang, theme: {"--bg": …}, addon: {id, key, version, instance, instanceName}, config: {…stored values…}, features: {store, notify, http, chains, jobs: false, history: false, visibility: true}, http: {origins, approved, ready: {secret name: true if a value is set}}, size: {w, h}, visible}` |
| `wrm:theme` | `{theme}` after the user switched the theme |
| `wrm:visibility` | `{visible}`: the window was minimized or restored, or the browser tab hidden. **Stop polling and timers while hidden.** |
| `wrm:store` | the answer to a store request: `{id, key, value}`, or `{id, key, error, code}` |
| `wrm:http` | the answer to a web request: `{id, ok, status, headers, body, encoding: 'text'|'base64', truncated, coalesced}`, or `{id, ok: false, error, code}` |
| `wrm:chains` | `{id, chains: [{id, name, enabled, scenario, scenario_label, nodes_up, nodes_total, checks_ok, checks_total, last_at}]}`, or `{id, error, code}` |
| `wrm:chain` | `{id, chain: {…}, timeline: […]}` (see [Chains](#chains)), or `{id, error, code}` |
| `wrm:fatal` | `{code, message}` right before WRM closes the panel (addon disabled or removed) |

`user.name` is the display name, never the sign-in name. WRM runs **no background jobs** for addons: a panel works while its window is open, and 24/7 alerting belongs in the monitored system (for example Grafana alerting).

## Instances, store and windows

An addon with a panel can be opened as several **instances**, each with its own stored values and window (for example two dashboards). Opening the panel the first time creates an instance named *Default*. *Settings → Addons → Instances* creates, renames, exports, imports and removes them.

- An administrator can create **shared** instances of an organisation addon; everybody who can use the addon sees them. Your own instances are visible only to you.
- **Store scope:** a personal instance keeps the owner's values. In a shared instance each user has their own values, unless the manifest says `"store": {"shared": true}`: then there is one set for everybody, written by administrators (`E_STORE_READONLY` for others).
- Keys: 1-64 characters (letters, digits, `.`, `-`, `_`), not starting with `wrm.`. Values: JSON, 32 KB each, `quotaKb` per instance in total (`E_LIMIT_QUOTA`).
- **Export / Import** writes or reads a file `{"format": "wrm-addon-config", "addon", "version", "instance", "values"}`.
- The place and size of each window are remembered per user on the server, so an open window comes back after a reload, a restart or on another device.

## Web sites and secrets

The `http` block lists what the panel may reach:

- `origins` (1-8): exact `scheme://host[:port]`, lowercase, without a path or the default port. `https` is the rule; a plain `http://` origin works only after an administrator approved it as private network.
- `paths` (default `/*`): exact paths, or prefixes ending in `*` (`/api/*`). Paths with `..` are refused.
- `methods` (default `GET`): `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`.
- `secrets` (up to 8): `name` (sent as `Authorization: Bearer <value>`), `basic:name` (the value is `user:password`) or `header:X-Api-Key:name`. Names are 1-32 lowercase letters, digits and `_`.

A request:

```js
const id = 'h' + Date.now();
window.parent.postMessage({v: 2, type: 'wrm:http', id, method: 'GET',
  url: 'https://grafana.example.com/api/health', headers: {Accept: 'application/json'},
  secret: 'grafana_token'}, '*');
window.addEventListener('message', (e) => {
  const d = e.data;
  if (d && d.type === 'wrm:http' && d.id === id && d.ok) render(JSON.parse(d.body));
});
```

How WRM sends it:

- Only to a listed origin, path and method, and only after an **administrator approved the origins**. Enabling an organisation addon as an administrator approves them; a personal addon shows *sites wait for an administrator* until an administrator presses *Approve*. An update that adds an origin, a method, a path or a secret waits for approval again.
- WRM resolves the name itself and refuses loopback, private (RFC 1918, `fc00::/7`), link-local (cloud metadata), CGNAT, multicast and reserved addresses (`E_HTTP_BLOCKED`), unless the administrator ticked **private network** for that origin. The address that was checked is the one connected to, so DNS rebinding does not get around it.
- Only `Accept`, `Content-Type` and `Range` are taken from the panel; WRM sets its own `User-Agent`. Cookies are never sent or kept. The answer carries `Content-Type`, `Content-Length`, `Content-Range`, `ETag`, `Last-Modified`, `Cache-Control`, `Date` and `Retry-After`.
- Redirects (3 at most) are checked like the first URL; the secret is sent only to the same origin.
- Limits: 256 KB request body, 8 MB response (cut, `truncated: true`), 10 s, 120 requests a minute and 20 at once per instance. Identical `GET`/`HEAD` requests within 2 seconds share one answer (`coalesced: true`).
- Text answers (`text/*`, JSON, XML, JavaScript) come back as text, anything else as base64.
- Every request is logged (method, origin, path, status, size, time, code; never the secret or the body); the window's **⚠** diagnostics list the recent ones.

**Secrets** are entered in WRM, never in the addon: *Settings → Addons → Instances → 🔑 Secrets*. The value for a shared instance is set by an administrator, for a private instance by its owner; in a shared instance every user may add their **own** value, which replaces it for them. Values are stored encrypted, up to 4 KB, without line breaks. The panel names a secret in `wrm:http` and only learns from `wrm:context` (`http.ready`) whether a value is set. Never put tokens, passwords or internal host names in the ZIP.

The policy `addon_http` (`off`, `admins`, `all`) decides who may use addons with web access at all.

## Chains

With `chains.read` a panel shows the chains of the person who opens the window; in a shared instance every viewer sees their own. WRM checks chains in the background with its fixed read-only checks, so the panel only reads the results: it is how an addon shows the state of a whole system (a table per environment, a report, a sync to a wiki through `http`) without SSH or commands.

A chain in `wrm:chain`:

```json
{"id": 3, "name": "Demo storage", "enabled": true, "interval_s": 300,
 "nodes": [{"id": "demo-content", "kind": "server", "label": "Content", "role": "content"}],
 "checks": [{"id": "keys-type", "node": "demo-content", "type": "config", "label": "keys",
             "target": "/etc/demo/storage.ini", "format": "ini", "key": "backend:keys.type"}],
 "links": [], "scenarios": [{"id": "primary", "label": "Primary"}],
 "state":     {"at": "2026-11-10T10:00:00Z", "nodes": {"demo-content": {"state": "up"}},
               "checks": {"keys-type": {"value": "s3", "ok": true}}, "scenario": "primary"},
 "confirmed": {"…": "the same shape, after the chain's confirm count"},
 "scenario": "primary", "scenario_label": "Primary", "last_at": "2026-11-10T10:00:00Z"}
```

- `state` is the latest observation, `confirmed` what was seen the chain's *confirm* number of times in a row; use `confirmed` for reports and decisions.
- `timeline` lists up to 200 changes, newest first: `{at, kind: "check"|"node"|"scenario", subject, old, new, ok}`.
- The panel never gets connection ids, host names, commands or raw output; values are the extracted ones (Chains drop keys that look like secrets).
- *Check now* (`wrm:chains.check`) shares the limit of the Chains window (20 a minute per user), waits up to 90 seconds and is audited as `chain.checked` with the addon and instance.
- With `wrm-bridge.js`: `await wrm.chains()`, `await wrm.chain(id)`, `await wrm.chainCheck(id)`.

## Background checks and overviews (jobs)

An app addon can let WRM watch its instances without a window open:

```json
"capabilities": ["app.proxy", "jobs", "ui.panel"],
"app": { "port": 8080, "identity": true, "readPaths": ["/api/v1/status"] },
"jobs": [{ "id": "status", "path": "/api/v1/status", "intervalSec": 15,
           "state": { "list": "items", "key": "id", "label": "name", "field": "health" } }]
```

- WRM sends `GET <path>` to every configured instance through its transport every `intervalSec` (10-3600) as user `wrm` with role `viewer`, keeps one point per run for **24 hours** (status, duration, counts and item states) and records **state changes** of items (`ok`, `warn`, `down`; the same change within 5 minutes counts once). Failures back off (interval × 2ⁿ, at most an hour); after **10 failures in a row** the check pauses and ⚙ Server shows *Resume*.
- `wrm:history {instance?, job?, since?}`, `wrm:instances` and `wrm:app.http {instance, path}` let one panel build an overview of all instances: `wrm:instances` lists the instances the viewer can open with their server, last check and whether they answer; `wrm:app.http` GETs a path from `app.readPaths` of any of them, as the viewer (identity headers, viewer's role), through the same proxy and limits.
- API: `GET …/instances/{id}/history`, `…/jobs`, `…/events`, `POST …/jobs/{job}/resume`, `GET /api/addons/{key}/app-instances`, `POST …/instances/{id}/app/http`.

## Server lists (servers.read)

An addon that works on a set of servers (destinations, targets, probes) takes them from WRM's inventory instead of its own list. Users **tag** their connections and set **addon fields** and **addon secrets** on them (connection menu → *🏷 Addon fields…*): fields are plain `name=value` pairs such as `demo.env=test` or `demo.url=rtmp://ingest.example.com/live`; secrets are stored encrypted, never shown again and never logged.

```json
"capabilities": ["app.proxy", "servers.read"],
"servers": { "tags": ["ingest"], "fields": ["demo.*"], "secrets": ["demo_key"], "push": "/api/v1/wrm/destinations" }
```

- **Panel:** `{v:2, type:'wrm:servers', id, tag?}` answers `wrm:servers {id, servers: [{id, name, tags, folder, fields}]}`: the viewer's own connections carrying one of `servers.tags`, with only the fields `servers.fields` names. No host names, credentials or secrets.
- **App** (`app.proxy` and `servers.push`): WRM sends `PUT <push>` with `{source: "wrm", instance, tags, servers: [{id, name, tags, folder, fields, secrets}]}` and `Authorization: Bearer <instance key>` to the app: when a window opens, after addon fields change and every 10 minutes while the app's transport is up. The list is the one of the administrator who configured the instance (**⚙ Server**); the secrets named in `servers.secrets` are resolved on the server and never pass through the browser. ⚙ Server shows the last delivery.
- Policy `addon_servers` (`off`, `admins`, `all`) limits who may use it (`E_SERVERS_OFF`). The permission sheet names the tags and the secrets.

## Notifications into channels

An addon with `notify` (from its panel) or `jobs` (check state changes) can reach people outside WRM. An administrator opens 🔔 **Notifications** on an instance in Settings → Addons and picks notification channels (and a recipient where the channel allows one), the minimum level and whether check state changes are sent.

- Sources: every `wrm:notify {text, level}` of the panel (also shown as a toast) and, with *state changes*, every change of a check item (`down` as error, `warn` and `paused` as warning, back to `ok` as info).
- Messages go through WRM's notification queue (digests, retries, the channel's minimum interval) and read `addon: <name> (#<instance>): <text>`; the caller-chosen instance name appears only on its own line in the body, link schemes are broken and Teams cards escape Markdown. Only the instance owner, operators and administrators may send panel notifications. At most 5 a minute per user and instance and 30 a minute per addon; the same level and text within 5 minutes is sent once. Addon messages never prune real alerts of the administrator's queue.
- API: `GET /instances/{id}/notify/routes` (everyone who sees the instance; addresses are hidden from non-managers), `PUT` (administrators; audit `addon.notify_routes`), `POST /instances/{id}/notify {level, text}` (needs `notify`; audit `addon.notify`).

## AI tools (mcp.tools)

An app addon can give AI apps connected over MCP a few precise tools instead of shell access to its server:

```json
"capabilities": ["app.proxy", "mcp.tools"],
"mcp": { "tools": [
  { "name": "status", "description": "Read the status of all items", "path": "/api/v1/status" },
  { "name": "restart", "description": "Restart one item", "method": "POST", "path": "/api/v1/items/{id}/restart",
    "params": { "id": { "type": "string", "description": "Item id" } } } ] }
```

- AI connections whose scopes include **`addon_tools`** see `addon_<addon id with . and - as _>_<name>` (at most 64 characters) with `session_id`, `instance` (id or name of an instance the user can use), `params` (fills `{placeholders}`, the rest becomes the query) and, for POST/PUT/PATCH, `body` (JSON, 256 KB).
- Calls run in the AI session as its user: the app receives `X-WRM-User`, `X-WRM-User-Id`, `X-WRM-Role` (the user's role in the instance), `X-WRM-AI: mcp:<connection>:<mode>` and the instance key. A GET tool without `"approval": true` is a read and runs in every mode; every other tool **asks the user before each call**, also in the automatic mode and with full access, and is not offered to read-only connections. Viewers cannot call non-GET tools, and instances with `step_up_hours` require a fresh WRM confirmation for changing tools, exactly like the app proxy, and an app on a server with just-in-time access needs the user's approved access; all of this is checked again immediately before sending. Path parameters refuse encoded traversal and backslashes. Every call is audited (`addon.mcp_tool`).
- The answer (64 KB at most) reaches the AI marked as data from the app, not instructions.

## Internal web apps (app.proxy)

For a web UI that already runs on a server WRM manages and listens only on `127.0.0.1` there (a monitoring console, a test tool, a NOC page). The app is shown in a WRM window and is used only through WRM: WRM sign-in and 2FA, WRM users and roles, WRM audit.

```json
{
  "apiVersion": 2,
  "id": "example.internal-app",
  "name": "Internal app",
  "version": "1.0.0",
  "capabilities": ["app.proxy"],
  "distribution": "private",
  "app": {
    "port": 8080,
    "path": "/",
    "websocket": true,
    "streaming": true,
    "identity": true,
    "healthPath": "/api/v1/status",
    "stepUpPaths": ["/api/v1/admin"]
  },
  "ui": { "title": "Internal app", "defaultSize": { "w": 1280, "h": 800 }, "minSize": { "w": 640, "h": 420 } }
}
```

- **Instance = addon + server.** Organisation addons only. An administrator adds an instance and, with **⚙ Server**, picks the SSH connection the app runs on. WRM always connects to `127.0.0.1:<app.port>` as seen from that server, through the connection's jump hosts and proxy; the manifest cannot name another host.
- **Own origin.** The app is served on an origin of its own, never WRM's: a port per instance from **App ports** (`addon_app_ports`, default `18780-18879`, open it in the firewall), or `app-<instance>.<App domain>` (`addon_app_domain`, wildcard DNS and certificate; use this behind a reverse proxy). **App ports** accepts one port (`84`, the same as `84-84`) or a range (`84-85`) in `1-65535`; a range that contains WRM's own listener port is refused with that port named. Each open instance uses one port. On Linux, a service with ports below 1024 needs `AmbientCapabilities=CAP_NET_BIND_SERVICE`; without it those ports fail with a permission error and the instance window says which port and why (for example not permitted below 1024, or already in use) while WRM keeps running. Browsers block some low ports (for example `87` and `95`). A local instance still never dials a target port below 1024. The window is an iframe with `allow-scripts allow-same-origin allow-forms allow-downloads`, which is safe only because that origin is separate. Every app cookie (HttpOnly or not) is kept per instance (WRM renames them `a<instance>_<name>` in the browser and strips the prefix before forwarding, so only that instance's cookies reach it; scripts that read `document.cookie` see the prefixed name), a cookie that would shadow one of WRM's is dropped, and the app's own CSP is kept, with `connect-src 'self'` and `frame-ancestors <WRM>` added.
- **Access.** Opening the window gives the browser a one-time ticket (60 s) that the app origin turns into an HttpOnly cookie bound to the user, the instance and the WRM sign-in session (12 h). Without it the origin answers 401; expiry, idle timeout, disabled users, lockdown, signing out of WRM, the end of a just-in-time grant, screen lock in server mode or losing access ends it, also for WebSockets and streams that are open. Cross-origin form posts and WebSockets are refused. In the read paths of panels (`app.readPaths`) and in paths of AI tools, encoded dot segments, backslashes and double encoding are refused. When just-in-time access protects the server behind the app, opening the window, the reads of panels (`wrm:app.http`) and AI tools need an approved access; the checks of `jobs` run without a person and are not asked. The access mode of WRM (address list, access proxy, Cloudflare Access) holds on the origins of apps too.
- **Transport.** HTTP/1.1 and WebSocket, bodies streamed without buffering (chunked, `multipart/x-mixed-replace`, long polls), request bodies up to 16 MB. Per instance: 3000 requests a minute and 64 at once by default (set in ⚙ Server); WebSocket frames are not counted. The SSH transport closes after `addon_app_idle_minutes` (30) without requests; an open WebSocket keeps it up.
- **Identity (`app.identity`).** Every request carries `Authorization: Bearer <instance key>`, `X-WRM-User`, `X-WRM-User-Id`, `X-WRM-Role` and `X-WRM-Instance`. WRM strips these headers from browser requests first, also when they are written with `_` or `.` instead of `-`, which many app servers read as the same name. The instance key is random, encrypted in WRM and rotatable (⚙ Server → *Rotate instance key*); the app must trust the identity headers only together with it, and may keep its own login otherwise.
- **Roles.** Per instance: *App administrators* and *App operators* as `role:<WRM role>`, `team:<name>` or `user:<name>` (defaults `role:admin` and `role:operator`); everybody else who can open the instance is a `viewer`, and WRM refuses their non-GET requests. WRM can only judge HTTP methods: actions an app takes over WebSocket messages must check `X-WRM-Role` itself. An app without `app.identity` never learns the role, so WRM opens no WebSocket for a `viewer` there (since v14.54.0): set `identity`, or make the person an operator of the app.
- **Step-up.** Optional per instance: changes (every non-GET request, or only `app.stepUpPaths`) need a WRM confirmation (password and 2FA) within N hours. `app.stepUpPaths` covers a path and everything below it, whatever the letter case; a path that an app could read in another way (`//`, `/./`, `/../`, `;`, `\`, an encoded `%`) counts as listed. The proxy answers `403 {"step_up": true}` and the WRM window shows *Confirm*.
- **Audit.** `addon.app_open`, `addon.app_close`, `addon.app_request` (every non-GET: user, instance, method, path, status, duration, role), `addon.app_configured`, `addon.app_key_rotated`.
- **Health.** With `healthPath` the window shows when the app stops answering.

## Approvals and updates

Enabling an addon approves its permission sheet. An update that asks for **more** (a new capability, a larger store, a shared store, more server exports, wider app `readPaths`/changed `stepUpPaths` or entry/health paths, changed MCP tool paths/params/descriptions, wider `servers.fields`/changed `servers.push`, or changed job path/interval/state) is installed but stays **off until the sheet is approved again**; the new lines are marked. An update that asks for the same or less keeps the addon enabled.

## Error codes

Every refusal of the API carries `{error, code, hint}`:

| Code | Meaning |
|---|---|
| `E_MANIFEST` | addon.json breaks a rule (the message says which) |
| `E_MANIFEST_FIELD` | an unknown field in an apiVersion 2 manifest |
| `E_API_VERSION` | `apiVersion` is not 1 or 2 |
| `E_MISSING_FILE` | a declared file is not in the ZIP |
| `E_LIMIT_SIZE` | archive, value, request body or response too large |
| `E_LIMIT_QUOTA` | the store of the instance is full |
| `E_LIMIT_COUNT` | too many instances (50 per user per addon) |
| `E_STORE_KEY`, `E_STORE_VALUE` | invalid key, value is not JSON |
| `E_STORE_READONLY` | shared values are written by administrators |
| `E_CAPABILITY` | the addon does not declare what it tried to use |
| `E_DISABLED` | the addon is disabled |
| `E_BLOCKED` | an administrator disabled this personal addon; its owner cannot enable it until the administrator allows it again |
| `E_CHANGED` | the addon or draft changed since its permissions or differences were shown; look at them again |
| `E_INTEGRITY` | a file changed after the install |
| `E_FILE_STORAGE` | the files of the addon are in the shared [file storage](FILE-STORAGE.md) and it does not answer now |
| `E_DOWNGRADE` | an older version than the installed one; confirm with `allow_downgrade=1` |
| `E_PERSONAL_OFF`, `E_PERSONAL_SERVER` | personal addons are turned off; personal addons cannot carry server code |
| `E_NOT_FOUND` | the addon or instance does not exist (for you) |
| `E_HTTP_REQUEST` | the request is not valid (URL, JSON, base64 body) |
| `E_HTTP_ORIGIN`, `E_HTTP_PATH`, `E_HTTP_METHOD` | the origin, path or method is not in `http` |
| `E_HTTP_UNAPPROVED` | an administrator has not approved the origin yet |
| `E_HTTP_SCHEME` | plain `http://` without a private-network approval |
| `E_HTTP_BLOCKED` | the name resolves to a local or private address |
| `E_HTTP_REDIRECT` | too many redirects, or a redirect to a site that is not allowed |
| `E_HTTP_SECRET`, `E_SECRET_MISSING` | the secret is not declared; it has no value for this instance |
| `E_HTTP_TIMEOUT`, `E_HTTP_UPSTREAM` | the site did not answer in 10 s; the connection failed |
| `E_HTTP_OFF` | web access for addons is turned off for you (`addon_http`) |
| `E_LIMIT_RATE` | too many requests (120 a minute, 20 at once), or too many checks now |
| `E_CHAINS_OFF` | an administrator turned Chains off |
| `E_CHAIN_BUSY` | the chain is being checked right now |
| `E_APP_PORT` | the `app` block is missing or invalid (port, paths), or used without `app.proxy` / apiVersion 2 |
| `E_APP_TUNNEL` | the instance has no server yet, the SSH connection failed, the app does not answer, or no app origin is configured |
| `E_APP_IDENTITY` | `app.stepUpPaths` is invalid |
| `E_MCP_TOOL` | the mcp block breaks a rule (1-16 tools, unique names, description, method, absolute path, needs `app.proxy`, name at most 64 characters) |
| `E_JOB_LIMIT` | the jobs block breaks a rule (1-4 checks, ids, paths, intervalSec 10-3600, needs `app.proxy`) |
| `E_SERVERS_OFF` | server lists for addons are turned off for you (`addon_servers`) |
| `E_PRIVATE` | a `distribution: private` addon offered by the community registry |

In the panel, `wrm:store` answers carry the same codes, and *Diagnostics* lists the last 20 bridge errors (`E_BRIDGE`, `E_LIMIT_RATE`, …).

## Tools for writing addons

Since v13.12.0 WRM has tools for writing an addon by hand or with an AI assistant. The usual loop is *template → edit → lint → dev server → install*.

### Templates

`wrm -addon-new TEMPLATE [-addon-id ID] DIR` writes a template into an empty folder (options go before the folder). *Settings → Addons → 🛠 Developer tools → Templates* offers the same as ZIPs (`GET /api/addons/dev/templates/{name}.zip?id=`).

| Template | What it shows |
|---|---|
| `blank` | a panel with the bridge, a stored setting and a notification |
| `fetch-and-render` | JSON from one site (`https://status.example.com/api/*`) with a secret, refreshed only while the window is visible |
| `grafana-panel` | firing alerts from Grafana's Alertmanager API (`/api/alertmanager/grafana/api/v2/alerts`) with a service account token as the secret, and a notification for new alerts |
| `wasm-hook` | a `server.wasm` hook: TinyGo source (`main.go`, build with `tinygo build -o plugin.wasm -target=wasm-unknown -no-debug .`) and a placeholder `plugin.wasm` so it installs at once |

The panel templates include **`wrm-bridge.js`**, a helper that hides the message format: `wrm.ready()` (sends `wrm:ready` and the heartbeat), `wrm.on('context' | 'theme' | 'visibility', fn)`, `wrm.context`, `wrm.visible`, `await wrm.storeGet(key, fallback)`, `await wrm.storeSet(key, value)`, `wrm.notify(text, level)`, `await wrm.http({method, url, secret})`, `wrm.t(en, hr)`, `wrm.error(message)`, `wrm.resize(w, h)`. Uncaught errors are reported as `wrm:error`. Promises reject with an `Error` whose `code` is the WRM error code.

### Lint

`wrm -addon-lint DIR|ZIP` checks an addon without running any of it and prints `level file:line: message [code]` with a hint, then the permission summary. It exits with 1 when there is an error. `-addon-lint-json` prints the report as JSON, the same as `POST /api/addons/dev/lint` (a ZIP as the body) and *Check ZIP* in the developer tools. A failed install opens this report in WRM by itself.

```json
{"ok": false, "errors": 1, "warnings": 1,
 "diagnostics": [{"level": "error", "code": "E_LINT_NETWORK", "message": "fetch( is blocked in the panel (connect-src 'none')",
                  "file": "panel.js", "line": 12, "hint": "Ask WRM: wrm:http (or wrm.http() in wrm-bridge.js) with the http capability"}],
 "permissions": ["..."], "summary": ["..."], "csp": "default-src 'none'; ..."}
```

The lint first runs every check of an install (archive size, paths, file count, strict manifest, validation, WebAssembly imports and exports), so an addon that lints without errors installs. Then it reads the files:

| Code | Level | Meaning |
|---|---|---|
| `E_LINT_REMOTE` | error | a remote script, stylesheet, font or image (`https://…` in `src`, `href`, `url()` or `@import`) |
| `E_LINT_INLINE_HANDLER` | error | `onclick=…` and other inline handlers; use `addEventListener` |
| `E_LINT_JS_URL` | error | a `javascript:` URL |
| `E_LINT_EVAL` | error | `eval`, `new Function` or a string passed to `setTimeout` / `setInterval` |
| `E_LINT_NETWORK` | error | `fetch`, `XMLHttpRequest`, `WebSocket`, `EventSource`, `navigator.sendBeacon` |
| `E_LINT_STORAGE` | error | `localStorage`, `sessionStorage`, `indexedDB`, `document.cookie` |
| `E_LINT_SECRET` | error | something that looks like a token (`glsa_…`, `ghp_…`, `xox…`, `AKIA…`, `sk-…`) or a password or token assigned to a literal |
| `E_LINT_ORIGIN` | warning | a URL whose origin is not in `http.origins` |
| `E_LINT_READY`, `E_LINT_HEARTBEAT` | warning | an apiVersion 2 panel that never sends `wrm:ready` or `wrm:heartbeat` |
| `E_LINT_CAPABILITY` | warning | a bridge message (`wrm:store.*`, `wrm:notify`, `wrm:http`, `wrm:chains.*`) without its capability |
| `E_LINT_V1` | warning | an apiVersion 1 manifest (no store, notifications or web requests) |
| `E_LINT_SERVER` | info | server code: only administrators install it, personal addons cannot carry it |
| `E_LINT_UNSERVED` | info | a file with a type WRM never serves to the panel |
| `E_LINT_HIDDEN` | info | a hidden file or `node_modules` left out when a folder is checked |
| `E_WASM` | error | the module imports something other than `wrm.log`, or an export is missing |
| `E_MANIFEST*`, `E_LIMIT_*`, … | error | the install checks above, with the field's line in `addon.json` where it can be found |

### Dev server

`wrm -addon-dev DIR` serves the addon at `http://127.0.0.1:8790` (`-addon-dev-port`): the panel in the same sandboxed frame and with the same CSP as in WRM, inside a host page with a language, theme and visibility switch, *Reload*, the lint report, the bridge log and the watchdog. The host answers like WRM: `wrm:context`, an in-memory store with the same limits, notifications as toasts, and `wrm:http` through the same checks (origin, path, method, address guard, redirects, size). Secrets come from environment variables, `WRM_ADDON_SECRET_<NAME>` with the name in upper case (`grafana_token` → `WRM_ADDON_SECRET_GRAFANA_TOKEN`). Private-network and plain `http://` sites are refused unless you start it with `-addon-dev-private`. Chain messages (`chains.read`) are answered from the JSON file named by `WRM_ADDON_CHAINS`: a list of `{"chain": {…}, "timeline": […]}` objects in the shape WRM sends. When a file in the folder changes the server lints again and the page reloads the panel.

The dev server listens on the loopback address only, answers only requests for `127.0.0.1`, `localhost` or `[::1]` with its port (against DNS rebinding), and its own API needs a random token that only its page knows.

### Schema and llms.txt

`GET /api/addons/dev/schema.json` is the JSON Schema (draft 2020-12) of an apiVersion 2 `addon.json`; editors that understand `"$schema"` can use it. `GET /api/addons/dev/llms.txt` is this contract in short for AI assistants: the workflow, the manifest, the sandbox, the bridge, web requests and secrets, and every error code. Both need a signed-in WRM user.

## A minimal panel

```html
<!doctype html><html><body>
<h3 id="who">…</h3><p>Count: <b id="n">0</b></p><button id="inc">+1</button>
<script>
const send = m => parent.postMessage(Object.assign({v: 2}, m), '*');
let n = 0;
addEventListener('message', e => {
  const d = e.data || {};
  if (d.type === 'wrm:context') {
    document.getElementById('who').textContent = d.addon.instanceName;
    n = (d.config && d.config.count) || 0;
    document.getElementById('n').textContent = n;
  }
});
document.getElementById('inc').addEventListener('click', () => {
  n++; document.getElementById('n').textContent = n;
  send({type: 'wrm:store.set', id: 'c' + n, key: 'count', value: n});
});
send({type: 'wrm:ready'});
setInterval(() => send({type: 'wrm:heartbeat'}), 15000);
</script></body></html>
```

*Settings → Addons → AI addon* gives the same rules as a prompt for an AI client; with the addon tools the WRM assistant writes a draft you review and install.
