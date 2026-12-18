#!/usr/bin/env node
'use strict';
// Exercise the command palette window switcher and panel list (Ctrl+K → open window/panel).
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'command_palette.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');

function fixture() {
  const titles = {'wt-2': {textContent: ' My addon '}};
  const ctx = {
    LANGS: {en: {}, hr: {}}, currentLang: 'en',
    document: {
      readyState: 'complete',
      getElementById: id => titles[id] || null,
      addEventListener() {}, querySelector() { return null; },
      createElement() { return {style: {}, setAttribute() {}, addEventListener() {}, classList: {add() {}, remove() {}, toggle() {}}}; },
      head: {appendChild() {}}, body: {appendChild() {}},
    },
    winObjects: (() => {
      const cls = (...names) => ({contains: n => names.includes(n), [Symbol.iterator]: () => names[Symbol.iterator]()});
      return [
        {id: 1, connId: 5, mode: 'ssh', el: {classList: cls('focused', 'state-connected')}},
        {id: 2, connId: null, mode: 'addon', el: {classList: cls('state-reconnecting')}},
      ];
    })(),
    conns: [{id: 5, name: 'demo-api', host: '127.0.0.1', protocol: 'SSH'}],
    connLabel: c => c.name,
    winConn: wo => ctx.conns.find(c => c.id === wo.connId) || null,
    focusWindow: id => { ctx.focusedWin = id; },
    closeDrawers: () => { ctx.drawersClosed = true; },
    wrmLayout: {
      ready: () => true,
      catalogPanels: () => [
        {id: 'aisess', ico: '🧠', name: 'AI sessions', where: 'right'},
        {id: 'snip', ico: '⚡', name: 'Snippets', where: 'hidden'},
      ],
      isHidden: id => id === 'snip',
      show: id => { ctx.shownPanel = id; },
      activate: (id, opts) => { ctx.activatedPanel = {id, opts}; },
    },
  };
  ctx.window = ctx;
  Object.assign(ctx.LANGS.en, {dk_where_right: 'right', dk_where_hidden: 'hidden', dk_where_left: 'left', dk_where_bottom: 'bottom', dk_where_float: 'on the canvas'});
  ctx.t = k => ctx.LANGS.en[k] || k;
  vm.createContext(ctx);
  vm.runInContext(html.slice(html.indexOf('function esc(s)'), html.indexOf('function showToast(')), ctx);
  vm.runInContext(source, ctx);
  return ctx;
}

test('open windows are listed with mode, state and focus marker, and can be focused', () => {
  const f = fixture();
  const items = f.wrmPalette._windowItems();
  assert.equal(items.length, 2);
  const a = items[0];
  assert.equal(a.id, 'win:1');
  assert.equal(a.title, 'demo-api');
  assert.match(a.sub, /SSH/);
  assert.match(a.sub, /connected/);
  assert.match(a.sub, /focused/);
  a.run();
  assert.equal(f.focusedWin, 1);
  assert.equal(f.drawersClosed, true);
});

test('addon windows use their title and show reconnecting state', () => {
  const f = fixture();
  const b = f.wrmPalette._windowItems()[1];
  assert.equal(b.title, 'My addon');
  assert.match(b.sub, /Addon/);
  assert.match(b.sub, /reconnecting/);
});

test('panels are listed and choosing one shows or activates it', () => {
  const f = fixture();
  const items = f.wrmPalette._panelItems();
  assert.equal(items.length, 2);
  assert.equal(items[0].id, 'panel:aisess');
  assert.equal(items[0].group, 'pal_panel');
  assert.equal(items[1].sub, 'hidden');
  items[0].run();
  assert.equal(f.activatedPanel.id, 'aisess');
  assert.equal(f.activatedPanel.opts.reveal, true);
  items[1].run();
  assert.equal(f.shownPanel, 'snip');
});

test('without a ready layout no panel items are added', () => {
  const f = fixture();
  f.wrmLayout.ready = () => false;
  assert.equal(f.wrmPalette._panelItems().length, 0);
});

test('window switcher translations exist in both languages', () => {
  const f = fixture();
  for (const lang of ['en', 'hr']) {
    for (const k of ['pal_win', 'pal_panel', 'pal_win_ssh', 'pal_win_focused', 'pal_win_reconnecting', 'pal_win_blank']) {
      assert.ok(f.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
});
