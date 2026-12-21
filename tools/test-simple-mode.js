#!/usr/bin/env node
'use strict';
// Exercise Simple / Advanced interface mode helpers, saving, lock and wiring.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'simple_mode.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');
const git = fs.readFileSync(path.join(dir, 'git.js'), 'utf8');
const palette = fs.readFileSync(path.join(dir, 'command_palette.js'), 'utf8');

function fixture(opts) {
  const o = opts || {};
  const store = new Map();
  const attrs = {};
  const classes = new Set();
  const events = [];
  const fetches = [];
  let serverValue = o.server === undefined ? null : o.server;
  let putStatus = o.putStatus || 200;
  const ctx = {
    LANGS: {en: {}, hr: {}}, currentLang: 'en',
    currentUser: null,
    isCollabMode: false,
    document: {
      readyState: 'complete', hidden: false, body: {classList: {toggle: (c, on) => on ? classes.add(c) : classes.delete(c)}},
      documentElement: {setAttribute: (k, v) => { attrs[k] = String(v); }, getAttribute: k => attrs[k] || ''},
      getElementById: id => o.els && o.els[id] || null,
      addEventListener() {},
      createElement: () => ({style: {}, setAttribute() {}, addEventListener() {}}),
      head: {appendChild() {}},
      dispatchEvent: ev => { events.push(ev); },
    },
    localStorage: {
      getItem: k => store.has(k) ? store.get(k) : null,
      setItem: (k, v) => store.set(k, String(v)),
    },
    CustomEvent: function (name, init) { this.type = name; this.detail = init && init.detail; },
    setTimeout: () => 0, setInterval: () => 0, clearInterval() {},
    fetch: async (url, init) => {
      fetches.push({url, init});
      if (url === '/api/me/ui/prefs' && (!init || init.method !== 'PUT')) {
        return o.getFail ? {ok: false, status: 500, json: async () => ({})} : {ok: true, json: async () => ({value: serverValue})};
      }
      if (url === '/api/me/ui/prefs' && init.method === 'PUT') {
        if (putStatus !== 200) return {ok: false, status: putStatus, json: async () => ({})};
        serverValue = JSON.parse(init.body).value;
        return {ok: true, json: async () => ({ok: true})};
      }
      return {ok: true, json: async () => ({})};
    },
  };
  ctx.window = ctx;
  ctx.t = k => ctx.LANGS.en[k] || k;
  ctx.showToast = (msg, kind) => { ctx.toasts.push({msg, kind}); };
  ctx.toasts = [];
  vm.createContext(ctx);
  vm.runInContext(source, ctx);
  ctx.currentUser = {id: 9, username: 'u', display_name: 'U', is_admin: !!o.admin, ui_mode_lock: !!o.locked};
  return {ctx, attrs, classes, store, events, fetches, getServerValue: () => serverValue};
}

test('resolveMode defaults to simple and an administrator lock forces simple', () => {
  const f = fixture();
  const r = f.ctx.wrmSimpleMode._resolveMode;
  assert.equal(r('', false), 'simple');
  assert.equal(r(null, false), 'simple');
  assert.equal(r('advanced', false), 'advanced');
  assert.equal(r('simple', false), 'simple');
  assert.equal(r('advanced', true), 'simple');
  assert.equal(r('weird', false), 'simple');
  // v14.39.1: administrators without a saved choice start in Advanced; a saved choice or the lock wins.
  assert.equal(r('', false, true), 'advanced');
  assert.equal(r('simple', false, true), 'simple');
  assert.equal(r('', true, true), 'simple');
});

test('applyMode sets the attribute, body class and dispatches the mode event', () => {
  const f = fixture();
  f.ctx.wrmSimpleMode.applyMode('advanced');
  assert.equal(f.attrs['data-ui-mode'], 'advanced');
  assert.equal(f.classes.has('ui-simple'), false);
  assert.equal(f.ctx.wrmSimpleMode.isSimple(), false);
  assert.equal(f.events[f.events.length - 1].type, 'wrm:uimode');
  assert.equal(f.events[f.events.length - 1].detail.mode, 'advanced');
  f.ctx.wrmSimpleMode.applyMode('simple');
  assert.equal(f.attrs['data-ui-mode'], 'simple');
  assert.equal(f.classes.has('ui-simple'), true);
  assert.equal(f.ctx.wrmSimpleMode.isSimple(), true);
  f.ctx.wrmSimpleMode.applyMode('nonsense');
  assert.equal(f.ctx.wrmSimpleMode.isSimple(), true);
});

test('setMode saves the preference on the server and caches it locally', async () => {
  const f = fixture();
  const ok = await f.ctx.wrmSimpleMode.setMode('advanced');
  assert.equal(ok, true);
  assert.equal(f.attrs['data-ui-mode'], 'advanced');
  assert.equal(f.store.get('wrm_ui_mode_9'), 'advanced');
  const put = f.fetches.find(x => x.init && x.init.method === 'PUT');
  assert.ok(put);
  assert.equal(put.url, '/api/me/ui/prefs');
  assert.equal(JSON.parse(put.init.body).value.mode, 'advanced');
  assert.equal(f.getServerValue().mode, 'advanced');
  assert.equal(f.ctx.toasts[f.ctx.toasts.length - 1].kind, 'success');
  assert.equal(await f.ctx.wrmSimpleMode.toggle(), true);
  assert.equal(f.attrs['data-ui-mode'], 'simple');
});

test('a server save failure keeps the local choice and warns', async () => {
  const f = fixture({putStatus: 500});
  const ok = await f.ctx.wrmSimpleMode.setMode('advanced');
  assert.equal(ok, false);
  assert.equal(f.store.get('wrm_ui_mode_9'), 'advanced');
  assert.equal(f.attrs['data-ui-mode'], 'advanced');
  assert.equal(f.ctx.toasts[f.ctx.toasts.length - 1].kind, 'error');
});

test('load reads the server preference and respects the cached value on failure', async () => {
  let f = fixture({server: {mode: 'advanced'}});
  await f.ctx.wrmSimpleMode.load();
  assert.equal(f.attrs['data-ui-mode'], 'advanced');
  assert.equal(f.store.get('wrm_ui_mode_9'), 'advanced');
  f = fixture({server: {mode: 'advanced'}, getFail: true});
  f.store.set('wrm_ui_mode_9', 'simple');
  await f.ctx.wrmSimpleMode.load();
  assert.equal(f.attrs['data-ui-mode'], 'simple');
});

test('the administrator lock forces Simple and refuses setMode', async () => {
  const f = fixture({locked: true, admin: true, server: {mode: 'advanced'}});
  await f.ctx.wrmSimpleMode.load();
  assert.equal(f.attrs['data-ui-mode'], 'simple');
  assert.equal(f.ctx.wrmSimpleMode.locked(), true);
  const ok = await f.ctx.wrmSimpleMode.setMode('advanced');
  assert.equal(ok, false);
  assert.equal(f.attrs['data-ui-mode'], 'simple');
  assert.equal(f.fetches.filter(x => x.init && x.init.method === 'PUT').length, 0);
  assert.equal(f.ctx.toasts[f.ctx.toasts.length - 1].kind, 'warning');
});

test('the switch row shows the mode and locks when an administrator locked Simple', async () => {
  const sel = {value: '', disabled: false};
  const desc = {textContent: ''};
  const row = {classList: {on: false, toggle(c, v) { this.on = !!v; }}};
  const f = fixture({admin: true, server: {mode: 'advanced'}, els: {'setting-ui-mode': sel, 'ui-mode-desc': desc, 'ui-mode-row': row}});
  await f.ctx.wrmSimpleMode.load();
  assert.equal(sel.value, 'advanced');
  assert.equal(sel.disabled, false);
  assert.equal(row.classList.on, false);
  assert.match(desc.textContent, /^Simple keeps daily work/);
  const f2 = fixture({locked: true, admin: true, els: {'setting-ui-mode': {value: '', disabled: false}, 'ui-mode-desc': {textContent: ''}, 'ui-mode-row': {classList: {toggle(c, v) { this.on = !!v; }}}}});
  await f2.ctx.wrmSimpleMode.load();
  assert.equal(f2.ctx.document.getElementById('setting-ui-mode').value, 'simple');
  assert.equal(f2.ctx.document.getElementById('setting-ui-mode').disabled, true);
  assert.equal(f2.ctx.document.getElementById('ui-mode-row').classList.on, true);
  assert.match(f2.ctx.document.getElementById('ui-mode-desc').textContent, /locked by an administrator/);
});

test('Simple mode hides advanced tabs, raw audit filters and the Git mode switch', () => {
  const f = fixture();
  const css = f.ctx.wrmSimpleMode._css;
  for (const sel of ['#st-history-btn', '#st-ai-btn', '#st-mcp-btn', '#st-addons-btn', '#st-data-btn', '[data-tab="policies"]', '#aud-user', '#aud-from', '#aud-to', '#aud-action', '#git-mode']) {
    assert.ok(css.includes(sel), `css missing ${sel}`);
  }
  assert.ok(f.ctx.LANGS.en.ui_mode_locked && f.ctx.LANGS.hr.ui_mode_locked);
  assert.ok(f.ctx.LANGS.en.p_ui_mode_lock && f.ctx.LANGS.hr.p_ui_mode_lock);
});

test('Simple mode redirects hidden settings and admin tabs with a hint', () => {
  const f = fixture();
  f.ctx.wrmSimpleMode.applyMode('simple');
  assert.equal(f.ctx.wrmSimpleMode.allowsSettingsTab('st-general'), true);
  assert.equal(f.ctx.wrmSimpleMode.allowsSettingsTab('st-ai'), false);
  assert.equal(f.ctx.wrmSimpleMode.allowsSettingsTab('st-addons'), false);
  assert.equal(f.ctx.wrmSimpleMode.allowsAdminTab('overview'), true);
  assert.equal(f.ctx.wrmSimpleMode.allowsAdminTab('policies'), false);
  f.ctx.wrmSimpleMode.applyMode('advanced');
  assert.equal(f.ctx.wrmSimpleMode.allowsSettingsTab('st-ai'), true);
  assert.equal(f.ctx.wrmSimpleMode.allowsAdminTab('policies'), true);
});

test('index, settings, git and palette are wired to the mode', () => {
  assert.ok(html.includes('id="setting-ui-mode"'));
  assert.ok(html.includes('/static/simple_mode.js'));
  assert.ok(html.includes('wrmSimpleMode.load()'));
  assert.ok(html.includes('wrmSimpleMode.toggle()'));
  assert.ok(git.includes("document.documentElement.getAttribute('data-ui-mode') === 'simple'"));
  assert.ok(git.includes("addEventListener('wrm:uimode'"));
  assert.ok(palette.includes("add('ui-mode'"));
});
