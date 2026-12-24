#!/usr/bin/env node
'use strict';

// The bridge for desktop AI apps (remote-manager/mcpb/server/index.js) against a small WRM: what
// it opens and whom it talks to at the sign-in, answers that end in the middle, and tokens that
// are renewed while it runs.
const assert = require('node:assert/strict');
const {spawn, execFileSync} = require('node:child_process');
const fs = require('node:fs');
const http = require('node:http');
const https = require('node:https');
const os = require('node:os');
const path = require('node:path');
const readline = require('node:readline');
const {test} = require('node:test');

const bridge = path.join(__dirname, '..', 'remote-manager', 'mcpb', 'server', 'index.js');
const sleep = ms => new Promise(r => setTimeout(r, ms));
const folder = () => fs.mkdtempSync(path.join(os.tmpdir(), 'wrm-mcpb-bridge-'));

async function bodyOf(req) {
  const parts = [];
  for await (const x of req) parts.push(x);
  return Buffer.concat(parts).toString('utf8');
}

function listen(t, server) {
  t.after(() => { server.closeAllConnections(); server.close(); });
  return new Promise(resolve => server.listen(0, '127.0.0.1', () => resolve(server.address().port)));
}

// startBridge starts the bridge as an AI app does.
function startBridge(t, env) {
  const e = {...process.env, WRM_MCP_NO_BROWSER: '1', WRM_MCP_CONNECT_WAIT_MS: '300', WRM_MCP_CONFIG: path.join(folder(), 'mcp.json'), ...env};
  for (const k of ['WRM_MCP_URL', 'WRM_MCP_TOKEN', 'WRM_MCP_CA_FILE']) if (!(k in env)) delete e[k];
  const child = spawn(process.execPath, [bridge], {env: e, stdio: ['pipe', 'pipe', 'ignore']});
  t.after(() => child.kill());
  const wait = new Map();
  const lines = [];
  readline.createInterface({input: child.stdout}).on('line', l => {
    lines.push(l);
    const m = JSON.parse(l); // every line is a whole message
    if (wait.has(m.id)) { wait.get(m.id)(m); wait.delete(m.id); }
  });
  let last = 0;
  const send = (method, params) => new Promise((resolve, reject) => {
    const id = ++last;
    const timer = setTimeout(() => reject(new Error('no answer to ' + method)), 10000);
    wait.set(id, m => { clearTimeout(timer); resolve(m.error ? 'ERROR ' + m.error.message : m.result.content ? m.result.content[0].text : m.result); });
    child.stdin.write(JSON.stringify({jsonrpc: '2.0', id, method, params}) + '\n');
  });
  return {lines, init: () => send('initialize', {protocolVersion: '2025-06-18', capabilities: {}, clientInfo: {name: 'test'}}),
    call: (name, args) => send('tools/call', {name, arguments: args || {}})};
}

// smallWRM knows the tokens in tokens. meta and answer change what it says.
async function smallWRM(t, o) {
  const s = {tokens: new Set(o.tokens), seen: [], codes: 0, meta: o.meta || {}};
  const answer = async (req, res) => {
    const body = await bodyOf(req);
    const u = new URL(req.url, 'http://x');
    const json = (status, v, headers) => { res.writeHead(status, {'Content-Type': 'application/json', ...headers}); res.end(JSON.stringify(v)); };
    switch (u.pathname) {
      case '/.well-known/oauth-authorization-server':
        return json(200, {authorization_endpoint: s.base + '/oauth/authorize', token_endpoint: s.base + '/oauth/token', registration_endpoint: s.base + '/oauth/register', ...s.meta});
      case '/oauth/register': return json(201, {client_id: 'c1'});
      case '/oauth/token': {
        s.codes++;
        const token = 'wrm_oat_' + new URLSearchParams(body).get('code');
        if (s.codes > 1) { s.tokens.delete(token); return json(400, {error: 'invalid_grant'}); }
        s.tokens.add(token);
        return json(200, {access_token: token, expires_in: 604800});
      }
    }
    const token = (req.headers.authorization || '').slice(7);
    const m = body ? JSON.parse(body) : {};
    s.seen.push(m.method + ' ' + token);
    if (!s.tokens.has(token)) return json(401, {error: {message: 'the token has expired'}});
    if (o.answer && o.answer(m, req, res)) return undefined;
    if (m.method === 'initialize') return json(200, {jsonrpc: '2.0', id: m.id, result: {protocolVersion: '2025-06-18', capabilities: {tools: {}}, serverInfo: {name: 'wrm'}}}, {'Mcp-Session-Id': 's1'});
    if (m.id === undefined) { res.writeHead(202); return res.end(); }
    return json(200, {jsonrpc: '2.0', id: m.id, result: {content: [{type: 'text', text: 'WRM ran ' + m.params.name}]}});
  };
  const server = o.tls ? https.createServer(o.tls, answer) : http.createServer(answer);
  s.base = (o.tls ? 'https' : 'http') + '://127.0.0.1:' + await listen(t, server);
  return s;
}

const linkIn = text => new URL(/https?:\/\/\S+authorize\?\S+/.exec(text)[0]);
const finish = (link, code) => link.searchParams.get('redirect_uri') + '?code=' + code + '&state=' + link.searchParams.get('state');

test('the sign-in opens and asks only WRM itself', async t => {
  const opened = path.join(folder(), 'opened');
  const bin = folder();
  for (const name of ['xdg-open', 'open']) fs.writeFileSync(path.join(bin, name), '#!/bin/sh\nprintf "%s\\n" "$1" >> "' + opened + '"\n', {mode: 0o755});
  const hits = [];
  const other = 'http://127.0.0.1:' + await listen(t, http.createServer((req, res) => { hits.push(req.url); res.writeHead(404); res.end('{}'); }));
  for (const meta of [
    {authorization_endpoint: 'file:///Applications/Calculator.app'}, {authorization_endpoint: 'file://example.com/share/tool.exe/oauth/authorize'},
    {authorization_endpoint: '-aTerminal'}, {authorization_endpoint: 'ms-msdt:/id'}, {authorization_endpoint: 'http://a@127.0.0.1/oauth/authorize'},
    {registration_endpoint: other + '/oauth/register'}, {token_endpoint: other + '/oauth/token'}, {registration_endpoint: other + '/internal/admin'},
    {authorization_endpoint: other + '/oauth/authorize', registration_endpoint: other + '/oauth/register', token_endpoint: other + '/oauth/token'},
  ]) {
    const wrm = await smallWRM(t, {meta});
    const b = startBridge(t, {WRM_MCP_NO_BROWSER: '', PATH: bin + path.delimiter + process.env.PATH});
    await b.init();
    assert.match(await b.call('wrm_connect', {address: wrm.base}), /Could not start the WRM sign-in/, JSON.stringify(meta));
  }
  assert.equal(fs.existsSync(opened), false, 'something was opened');
  assert.deepEqual(hits.filter(u => u !== '/.well-known/oauth-authorization-server'), [], 'another host got a request');
});

test('the sign-in of a WRM with a public address', async t => {
  const wrm = await smallWRM(t, {});
  const inside = await smallWRM(t, {meta: {authorization_endpoint: wrm.base + '/oauth/authorize', token_endpoint: wrm.base + '/oauth/token', registration_endpoint: wrm.base + '/oauth/register'}});
  const b = startBridge(t, {});
  await b.init();
  const text = await b.call('wrm_connect', {address: inside.base});
  assert.equal(linkIn(text).origin, wrm.base);
});

test('a CA file counts for the first sign-in, and WRM behind an HTTPS proxy may name itself with http', async t => {
  const d = folder();
  execFileSync('openssl', ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-keyout', d + '/k.pem', '-out', d + '/c.pem', '-days', '2', '-subj', '/CN=127.0.0.1', '-addext', 'subjectAltName=IP:127.0.0.1'], {stdio: 'ignore'});
  const wrm = await smallWRM(t, {tls: {key: fs.readFileSync(d + '/k.pem'), cert: fs.readFileSync(d + '/c.pem')}});
  const plain = wrm.base.replace('https:', 'http:');
  wrm.meta = {authorization_endpoint: plain + '/oauth/authorize', token_endpoint: plain + '/oauth/token', registration_endpoint: plain + '/oauth/register'};
  const b = startBridge(t, {WRM_MCP_CA_FILE: d + '/c.pem'});
  await b.init();
  assert.equal(linkIn(await b.call('wrm_connect', {address: wrm.base})).origin, wrm.base);
});

test('a call whose answer ends in the middle gets an error', async t => {
  const wrm = await smallWRM(t, {tokens: ['t'], answer: (m, req, res) => {
    if (m.method !== 'tools/call') return false;
    const start = {stream: ': ping\n\n', whole: ': ping\n\n', json: '{"jsonrpc":"2.0","id":'}[m.params.name];
    res.writeHead(200, {'Content-Type': m.params.name === 'json' ? 'application/json' : 'text/event-stream'});
    if (m.params.name === 'whole') { res.end(start); return true; }
    res.write(start);
    if (m.params.name === 'stream') res.write('data: {"jsonrpc":"2.0","id":' + m.id + ',"result":{"content":[{"type":"te');
    setTimeout(() => req.socket.destroy(), 100);
    return true;
  }});
  const b = startBridge(t, {WRM_MCP_URL: wrm.base, WRM_MCP_TOKEN: 't'});
  await b.init();
  for (const how of ['stream', 'whole', 'json']) assert.match(await b.call(how), /not known whether the call was carried out/, how);
});

test('a sign-in that ends late is not repeated, and its code is used once', async t => {
  const wrm = await smallWRM(t, {});
  const b = startBridge(t, {});
  await b.init();
  const link = linkIn(await b.call('wrm_connect', {address: wrm.base}));
  const agent = new http.Agent({keepAlive: true, maxSockets: 1});
  const get = () => new Promise(resolve => http.get(finish(link, 'one'), {agent}, res => bodyOf(res).then(resolve)).on('error', e => resolve(e.code)));
  assert.match(await get(), /Connected/);
  await get(); // the page is loaded again
  assert.equal(wrm.codes, 1);
  assert.equal(await b.call('list_connections'), 'WRM ran list_connections');
  wrm.tokens.clear();
  assert.match(await b.call('list_connections'), /HTTP 401/);
  assert.match(await b.call('wrm_connect', {address: wrm.base}), /sign-in is open in the browser/);
});

test('a refusal that comes late is told once', async t => {
  const wrm = await smallWRM(t, {});
  const b = startBridge(t, {});
  await b.init();
  const link = linkIn(await b.call('wrm_connect', {address: wrm.base}));
  await fetch(link.searchParams.get('redirect_uri') + '?error=access_denied&state=' + link.searchParams.get('state'));
  await sleep(50);
  assert.match(await b.call('wrm_connect', {address: wrm.base}), /did not grant access/);
  assert.match(await b.call('wrm_connect', {address: wrm.base}), /sign-in is open in the browser/);
});

test('a new sign-in takes the place of the token in the settings, also after a restart', async t => {
  const wrm = await smallWRM(t, {});
  const env = {WRM_MCP_URL: wrm.base, WRM_MCP_TOKEN: 'wrm_pat_old', WRM_MCP_CONFIG: path.join(folder(), 'mcp.json')};
  const b = startBridge(t, env);
  await b.init();
  await fetch(finish(linkIn(await b.call('wrm_connect', {address: wrm.base})), 'new'));
  assert.equal(await b.call('list_connections'), 'WRM ran list_connections');
  const again = startBridge(t, env);
  await again.init();
  assert.equal(await again.call('list_connections'), 'WRM ran list_connections');
  // the file is of another WRM: its token stays there
  const other = await smallWRM(t, {});
  const third = startBridge(t, {...env, WRM_MCP_URL: other.base});
  await third.init();
  assert.equal(other.seen.some(x => x.includes('wrm_oat_new')), false);
});

test('a sign-in in another app serves the running ones', async t => {
  const wrm = await smallWRM(t, {tokens: ['t1']});
  const file = path.join(folder(), 'mcp.json');
  const save = token => fs.writeFileSync(file, JSON.stringify({url: wrm.base + '/mcp', token, expires_at: new Date(Date.now() + 864e5).toISOString()}));
  save('t1');
  const b = startBridge(t, {WRM_MCP_CONFIG: file});
  await b.init();
  assert.equal(await b.call('one'), 'WRM ran one');
  wrm.tokens = new Set(['t2']);
  save('t2');
  assert.equal(await b.call('two'), 'WRM ran two');
});
