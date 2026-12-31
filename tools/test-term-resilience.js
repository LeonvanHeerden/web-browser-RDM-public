#!/usr/bin/env node
'use strict';

// Terminal sockets on slow or unreliable links (remote-manager/static/index.html, "Health of an
// open terminal socket"). The server is replaced by a fake that answers "ping" with "pong" unless
// the test silences it, so a stalled link can be simulated. Time runs on Playwright's fake clock.
// Checks: a healthy link keeps its shell and sends pings only while the line is silent; a stalled
// link is closed after 45 s and reconnects; a probe after a resume keeps a live socket and
// reconnects a dead one; the retry delay is jittered and capped.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-term-resilience.js
//
// Skips when WRM_URL is not set. Creates the connection demo-resilience and deletes it.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;

// Advances the fake clock in steps of 1 s, and gives the fake socket a real moment to answer
// between the steps (its answers are not on the fake clock).
async function advance(page, ms) {
  for (let left = ms; left > 0; left -= 1000) {
    await page.clock.runFor(Math.min(1000, left));
    await page.waitForTimeout(50);
  }
}

// Opens the terminal of a connection with a real double-click, as the other browser tests do.
async function openTerminal(page, api, name) {
  name += '-' + Date.now().toString(36); // unique, so a leftover of an earlier run cannot match
  const c = await api('/api/connections', {name, protocol: 'SSH', host: '192.0.2.1', username: 'root', auth_method: 'PASSWORD'});
  assert.ok(c && c.id, 'connection created');
  await page.goto(url);
  const item = page.locator('.conn-item', {hasText: name}).first();
  await item.waitFor();
  const box = await item.boundingBox();
  await page.mouse.dblclick(box.x + 30, box.y + box.height / 2);
  await page.waitForFunction(cid => winObjects.some(w => w.connId === cid && w.socket && w.socket.readyState === 1), c.id);
  await page.waitForFunction(cid => winObjects.some(w => w.connId === cid && w.connState === 'connected'), c.id);
  return c.id;
}

// A fake /ws/ssh endpoint. Every socket is a record: pings answered, pings received, closed.
async function fakeSSH(page, state) {
  state.sockets = [];
  await page.routeWebSocket(/\/ws\/ssh\?/, ws => {
    const rec = {pings: 0, closed: false};
    state.sockets.push(rec);
    ws.send(JSON.stringify({type: 'status', state: 'connecting', host: '192.0.2.1', route: ''}));
    ws.send(JSON.stringify({type: 'status', state: 'connected', recording: false}));
    ws.send(Buffer.from('demo$ '));
    ws.onMessage(msg => {
      if (typeof msg !== 'string') return;
      let m = null;
      try { m = JSON.parse(msg); } catch (_) { return; }
      if (m.type === 'ping') {
        rec.pings++;
        if (!state.silent) ws.send('{"type":"pong"}');
      }
    });
    ws.onClose(() => { rec.closed = true; });
  });
}

async function setup(browser, state, name) {
  const page = await (await browser.newContext({viewport: {width: 1280, height: 800}})).newPage();
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  const api = (path, body, method) => page.evaluate(async ([p, b, m]) => {
    const r = await fetch(p, {method: m || (b ? 'POST' : 'GET'), headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
    return r.ok ? r.json().catch(() => ({})) : null;
  }, [path, body, method]);
  await page.clock.install();
  await page.goto(url);
  await api('/api/auth/login', {username: process.env.WRM_USER || 'admin', password: process.env.WRM_PASS || ''});
  await fakeSSH(page, state);
  const id = await openTerminal(page, api, name);
  const view = () => page.evaluate(cid => {
    const w = winObjects.find(x => x.connId === cid);
    const ov = document.getElementById('to-' + w.id);
    return {state: w.connState, overlay: ov && !ov.hidden ? ov.textContent : '', attempts: w.reconnectAttempts || 0};
  }, id);
  const cleanup = async () => { await api('/api/connections/' + id, null, 'DELETE').catch(() => {}); };
  return {page, api, id, view, errors, cleanup};
}

test('a healthy socket keeps its session and is pinged only when the line is silent', {skip: !url && 'WRM_URL not set'}, async () => {
  const browser = await require('./browser').launch();
  const state = {silent: false};
  const env = await setup(browser, state, 'demo-resilience-healthy');
  try {
    await advance(env.page, 60000);
    const v = await env.view();
    assert.equal(v.state, 'connected', 'still connected after a minute');
    assert.equal(state.sockets.length, 1, 'no new socket: the session was not replaced');
    assert.ok(state.sockets[0].pings >= 3, 'pings sent while the line was silent: ' + state.sockets[0].pings);
    assert.deepEqual(env.errors, []);
  } finally { await env.cleanup(); await browser.close(); }
});

test('a stalled socket is closed after 45 s and the terminal reconnects', {skip: !url && 'WRM_URL not set'}, async () => {
  const browser = await require('./browser').launch();
  const state = {silent: false};
  const env = await setup(browser, state, 'demo-resilience-stall');
  try {
    state.silent = true;
    await advance(env.page, 40000);
    assert.equal((await env.view()).state, 'connected', 'no decision before 45 s of silence');
    await advance(env.page, 10000);
    const stalled = await env.view();
    assert.equal(stalled.state, 'disconnected', 'the state matches the real health');
    assert.match(stalled.overlay, /No answer from the server/, 'the overlay names the stall');
    assert.equal(state.sockets[0].closed, true, 'the stalled socket is closed');

    state.silent = false;
    await advance(env.page, 2000);
    await env.page.waitForFunction(cid => winObjects.some(w => w.connId === cid && w.connState === 'connected'), env.id);
    assert.equal(state.sockets.length, 2, 'one automatic reconnect');
    assert.deepEqual(env.errors, []);
  } finally { await env.cleanup(); await browser.close(); }
});

test('a probe after a resume keeps a live socket', {skip: !url && 'WRM_URL not set'}, async () => {
  const browser = await require('./browser').launch();
  const state = {silent: false};
  const env = await setup(browser, state, 'demo-resilience-probe-ok');
  try {
    await advance(env.page, 2000);
    await env.page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await advance(env.page, 5000);
    assert.equal(state.sockets.length, 1, 'the live session was not replaced');
    assert.equal((await env.view()).state, 'connected');
    assert.ok(state.sockets[0].pings >= 1, 'the probe was sent');
    assert.deepEqual(env.errors, []);
  } finally { await env.cleanup(); await browser.close(); }
});

test('a probe after a resume reconnects a dead socket', {skip: !url && 'WRM_URL not set'}, async () => {
  const browser = await require('./browser').launch();
  const state = {silent: false};
  const env = await setup(browser, state, 'demo-resilience-probe-dead');
  try {
    state.silent = true;
    await env.page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await advance(env.page, 4000);
    assert.equal(state.sockets[0].closed, true, 'the dead socket was closed after the probe');
    state.silent = false;
    await advance(env.page, 2000);
    await env.page.waitForFunction(cid => winObjects.some(w => w.connId === cid && w.connState === 'connected'), env.id);
    assert.equal(state.sockets.length, 2, 'one reconnect');
    assert.deepEqual(env.errors, []);
  } finally { await env.cleanup(); await browser.close(); }
});

test('the retry delay is jittered and capped', {skip: !url && 'WRM_URL not set'}, async () => {
  const browser = await require('./browser').launch();
  const page = await (await browser.newContext()).newPage();
  try {
    await page.goto(url);
    const r = await page.evaluate(() => {
      const out = {};
      for (let n = 0; n <= 12; n++) {
        const ceil = Math.min(300000, 1000 * Math.pow(2, n));
        const samples = Array.from({length: 200}, () => termBackoffMs(n));
        out[n] = {min: Math.min(...samples), max: Math.max(...samples), ceil, distinct: new Set(samples).size};
      }
      return out;
    });
    for (const [n, s] of Object.entries(r)) {
      assert.ok(s.min >= s.ceil / 2 - 1 && s.max <= s.ceil, `attempt ${n} within the upper half of its ceiling: ${JSON.stringify(s)}`);
      assert.ok(s.distinct > 1, `attempt ${n} is jittered`);
    }
    assert.ok(r[12].max <= 300000, 'the delay never exceeds five minutes');
  } finally { await browser.close(); }
});
