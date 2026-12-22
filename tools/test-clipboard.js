#!/usr/bin/env node
'use strict';
// Unit tests for the terminal clipboard history (pins, limit, old format, paste safety) and
// the clipboard and file transfer switches of the remote desktop toolbar.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const html = fs.readFileSync(path.join(__dirname, '..', 'remote-manager', 'static', 'index.html'), 'utf8');
const slice = (from, to) => html.slice(html.indexOf(from), html.indexOf(to));

function makeCtx(extra) {
  const store = {};
  const ctx = vm.createContext(Object.assign({
    CLIP_KEY: 'wrm_clipboard_v9', clipData: {}, currentSessionId: null, currentUser: {id: 7}, winObjects: [],
    localStorage: {getItem: k => (k in store ? store[k] : null), setItem: (k, v) => { store[k] = String(v); }, removeItem: k => { delete store[k]; }},
    document: {getElementById: () => null}, t: k => k, esc: s => String(s), jsq: s => JSON.stringify(s),
    winConn: () => null, copied: [], copyText(s) { ctx.copied.push(s); }, toasts: [], showToast(m) { ctx.toasts.push(m); },
    snippetTargetWin: () => null, isDangerousCommand: l => /rm -rf/.test(l), uiConfirm: async () => { ctx.confirms++; return ctx.confirmAnswer; }, confirms: 0, confirmAnswer: true,
    sent: [], termSend(wo, d) { ctx.sent.push(d); return true; }, opened: null, openSnippetModal(id, p) { ctx.opened = p; },
  }, extra || {}));
  vm.runInContext(slice('function sessionClipKey(', '// ══ WINDOWS ═'), ctx);
  ctx.store = store;
  return ctx;
}
const texts = ctx => JSON.parse(vm.runInContext('JSON.stringify((clipData.global || []).map(e => e.text))', ctx));

test('history keeps the newest entries, moves duplicates up and stays within the limit', () => {
  const ctx = makeCtx();
  for (let i = 0; i < 25; i++) ctx.addClip('cmd ' + i, '');
  ctx.addClip('cmd 10', '');
  const l = texts(ctx);
  assert.equal(l.length, 20);
  assert.equal(l[0], 'cmd 10');
  assert.equal(l.filter(x => x === 'cmd 10').length, 1);
  assert.ok(ctx.store['wrm_clipboard_v9:u7']);
});

test('pinned entries stay on top, survive the limit and Clear', () => {
  const ctx = makeCtx();
  ctx.addClip('keep me', 'web-1');
  ctx.clipTogglePin('global', 0);
  for (let i = 0; i < 30; i++) ctx.addClip('x' + i, '');
  let l = texts(ctx);
  assert.equal(l[0], 'keep me');
  assert.equal(l.length, 21);
  ctx.clearClipboard();
  assert.deepEqual(texts(ctx), ['keep me']);
  ctx.clearClipboard();
  assert.deepEqual(texts(ctx), []);
});

test('old plain-string history is converted and an expired history is dropped', () => {
  const ctx = makeCtx();
  ctx.store['wrm_clipboard_v9:u7'] = JSON.stringify({global: ['old one', 5, null]});
  ctx.loadClipboard();
  assert.deepEqual(texts(ctx), ['old one']);
  ctx.store['wrm_clipboard_v9:u7:at'] = String(Date.now() - 2 * 3600 * 1000);
  ctx.loadClipboard();
  assert.equal(vm.runInContext('Object.keys(clipData).length', ctx), 0);
});

test('paste asks before running several lines without bracketed paste or a dangerous command', async () => {
  const sock = {readyState: 1};
  const wo = {el: {classList: {contains: () => true}}, socket: sock, term: {modes: {bracketedPasteMode: false}, focus() {}}};
  const ctx = makeCtx({winObjects: [wo]});
  ctx.addClip('echo a\necho b', '');
  ctx.confirmAnswer = false;
  await ctx.pasteClipItem('global', 0);
  assert.equal(ctx.confirms, 1);
  assert.equal(ctx.sent.length, 0);
  wo.term.modes.bracketedPasteMode = true;
  await ctx.pasteClipItem('global', 0);
  assert.equal(ctx.confirms, 1);
  assert.deepEqual(ctx.sent, ['\x1b[200~echo a\recho b\x1b[201~']);
  ctx.addClip('rm -rf /tmp/x', '');
  await ctx.pasteClipItem('global', 0);
  assert.equal(ctx.confirms, 2);
  assert.equal(ctx.sent.length, 1);
});

test('paste without a terminal copies instead; save as snippet prefills the dialog', async () => {
  const ctx = makeCtx();
  ctx.addClip('systemctl status nginx', '');
  await ctx.pasteClipItem('global', 0);
  assert.deepEqual(ctx.copied, ['systemctl status nginx']);
  ctx.clipToSnippet('global', 0);
  assert.equal(ctx.opened.command, 'systemctl status nginx');
  assert.equal(ctx.opened.group, 'clip_snip_group');
});

// ── remote desktop toolbar ──
const htmlLang = (() => {
  const ctx = vm.createContext({LANGS: {en: {}, hr: {}}, Object});
  const from = html.lastIndexOf('Object.assign(LANGS.en, {', html.indexOf("desk_sw_policy: '"));
  vm.runInContext(html.slice(from, html.indexOf('\nfunction t(k) {')), ctx);
  return ctx.LANGS;
})();

function makeDesk(o) {
  const calls = [], toasts = [], slots = {};
  const conn = {id: 5, protocol: (o && o.protocol) || 'RDP', options: o && 'options' in o ? o.options : {domain: 'CORP'}};
  const wo = {id: 1, connId: 5, mode: 'desk', shareToken: (o && o.shareToken) || null, desk: {connected: true, sandbox: o && o.live}};
  const ctx = vm.createContext({
    currentUser: o && 'user' in o ? o.user : {policy: {desktop_clipboard: true, desktop_file_transfer: true}}, isCollabMode: !!(o && o.collab),
    winObjects: [wo], winConn: w => (w ? conn : null), t: k => k, esc: x => String(x).replace(/"/g, '&quot;'), calls, toasts, conn, wo,
    showToast: m => { toasts.push(m); }, apiError: async () => 'refused',
    document: {getElementById: id => (slots[id] = slots[id] || {innerHTML: '', hidden: true, scrollIntoView() {}})}, slots,
    fetch: async (url, init) => {
      calls.push([url, init.method, JSON.parse(init.body)]);
      if (o && o.fail) return {ok: false};
      const options = Object.assign({}, conn.options);
      for (const [k, v] of Object.entries(JSON.parse(init.body))) options[k] = String(v);
      return {ok: true, json: async () => ({ok: true, options})};
    },
  });
  vm.runInContext(slice('const DESK_SWITCHES = {', '// Files go through the "WRM" drive'), ctx);
  ctx.state = k => JSON.parse(vm.runInContext(`JSON.stringify(deskSwitchState(wo, '${k}'))`, ctx));
  ctx.html = () => vm.runInContext('deskSwitchesHTML(wo)', ctx);
  return ctx;
}
const sw = (markup, key) => markup.match(new RegExp('<button type="button" class="desk-sw[^>]*data-sw="' + key + '"[^>]*>'))[0];

test('desktop switches: defaults, stored choice and what the running session got', () => {
  const ctx = makeDesk({live: {clipboard: 'on', file_transfer: 'off'}});
  assert.deepEqual(ctx.state('clipboard'), {on: true, live: true, locked: '', next: false});
  assert.deepEqual(ctx.state('file_transfer'), {on: false, live: false, locked: '', next: false});
  const h = ctx.html();
  assert.match(sw(h, 'clipboard'), /aria-checked="true"/);
  assert.match(sw(h, 'file_transfer'), /aria-checked="false"/);
  assert.match(sw(h, 'clipboard'), /desk_sw_next_t/);
  ctx.renderDeskSwitches(ctx.wo);
  assert.equal(ctx.slots['dnext-1'].hidden, true);
});

test('desktop switch: a change is saved in the connection and applies on the next connect', async () => {
  const ctx = makeDesk({live: {clipboard: 'on', file_transfer: 'off'}});
  await ctx.deskToggleSwitch(1, 'clipboard');
  assert.deepEqual(ctx.calls, [['/api/connections/5/desktop-sandbox', 'PUT', {clipboard: false}]]);
  assert.deepEqual(ctx.conn.options, {domain: 'CORP', clipboard: 'false'});
  // The running session keeps what it has; the toolbar says when the change applies.
  assert.deepEqual(ctx.state('clipboard'), {on: false, live: true, locked: '', next: true});
  assert.equal(ctx.slots['dnext-1'].hidden, false);
  assert.match(sw(ctx.slots['dsw-1'].innerHTML, 'clipboard'), /aria-checked="false"/);
  assert.match(ctx.toasts[0], /desk_sw_off.*desk_sw_next_t/);
  ctx.wo.desk.sandbox = {clipboard: 'off', file_transfer: 'off'}; // after the reconnect
  assert.deepEqual(ctx.state('clipboard'), {on: false, live: false, locked: '', next: false});
  ctx.renderDeskSwitches(ctx.wo);
  assert.equal(ctx.slots['dnext-1'].hidden, true);
});

test('the desktop toolbar has the switches and the note about the next connect', () => {
  const ctx = vm.createContext({t: k => k, esc: x => String(x)});
  vm.runInContext(slice('function deskHTML(id) {', 'function deskOverlay('), ctx);
  const h = ctx.deskHTML(7);
  assert.match(h, /id="dsw-7"/);
  assert.match(h, /id="dnext-7" onclick="deskReconnect\(7\)"[^>]*hidden>[^<]*desk_sw_next</);
});

test('desktop switch: a failed save changes nothing', async () => {
  const ctx = makeDesk({live: {clipboard: 'on', file_transfer: 'off'}, fail: true});
  await ctx.deskToggleSwitch(1, 'file_transfer');
  assert.equal(ctx.calls.length, 1);
  assert.deepEqual(ctx.conn.options, {domain: 'CORP'});
  assert.deepEqual(ctx.toasts, ['refused']);
});

test('desktop switch: turned off by the administrator is grey, says why and sends nothing', async () => {
  for (const o of [
    {live: {clipboard: 'policy', file_transfer: 'policy'}, options: {clipboard: 'true', file_transfer: 'true'}},
    {live: undefined, user: {policy: {desktop_clipboard: false, desktop_file_transfer: false}}, options: {clipboard: 'true'}}, // not connected yet
  ]) {
    const ctx = makeDesk(o);
    for (const key of ['clipboard', 'file_transfer']) {
      assert.deepEqual(ctx.state(key), {on: false, live: false, locked: 'desk_sw_policy', next: false});
      const b = sw(ctx.html(), key);
      assert.match(b, /aria-disabled="true"/);
      assert.match(b, /title="[^"]*desk_sw_policy/);
      await ctx.deskToggleSwitch(1, key);
    }
    assert.equal(ctx.calls.length, 0);
    assert.match(ctx.toasts[0], /desk_sw_policy/);
  }
});

test('desktop switch: a team member and a share guest see the state but cannot change it', async () => {
  for (const o of [{shareToken: 'tok'}, {collab: true, user: null}, {collab: true}]) {
    const ctx = makeDesk(Object.assign({live: {clipboard: 'on', file_transfer: 'off'}, options: undefined}, o));
    assert.deepEqual(ctx.state('clipboard'), {on: true, live: true, locked: 'desk_sw_owner', next: false});
    assert.deepEqual(ctx.state('file_transfer'), {on: false, live: false, locked: 'desk_sw_owner', next: false});
    await ctx.deskToggleSwitch(1, 'clipboard');
    assert.equal(ctx.calls.length, 0);
  }
});

test('desktop switches: VNC and Telnet have the clipboard only', () => {
  for (const protocol of ['VNC', 'TELNET']) {
    const h = makeDesk({protocol, live: {clipboard: 'on', file_transfer: 'off'}}).html();
    assert.match(h, /data-sw="clipboard"/);
    assert.doesNotMatch(h, /file_transfer/);
  }
});

test('desktop switches: every text exists in English and Croatian', () => {
  for (const k of ['desk_files', 'desk_sw_on', 'desk_sw_off', 'desk_sw_next', 'desk_sw_next_t', 'desk_sw_policy', 'desk_sw_owner', 'desk_sw_turn_on', 'desk_file_send_t']) {
    assert.ok(htmlLang.en[k] && htmlLang.hr[k] && htmlLang.en[k] !== htmlLang.hr[k], k);
  }
});
