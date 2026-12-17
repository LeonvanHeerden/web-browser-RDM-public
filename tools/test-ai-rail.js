#!/usr/bin/env node
'use strict';
// Exercise the AI activity rail card renderer: risk classes, exact commands, editing and
// kept-for-later requests. It runs the real static/ai_rail.js in a small VM fixture.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'ai_rail.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');

function fixture() {
  const ctx = {
    LANGS: {en: {}, hr: {}},
    currentLang: 'en',
    currentUser: {id: 1},
    isCollabMode: false,
    document: {
      readyState: 'complete',
      head: {appendChild() {}},
      createElement() { return {style: {}, setAttribute() {}, addEventListener() {}, classList: {add() {}, remove() {}, toggle() {}}}; },
      getElementById() { return null; },
      querySelectorAll() { return []; },
      querySelector() { return null; },
      addEventListener() {},
    },
    setTimeout() { return 0; },
    setInterval() { return 0; },
    clearInterval() {},
    fetch: async () => ({ok: true, json: async () => ({})}),
  };
  ctx.window = ctx;
  vm.createContext(ctx);
  ctx.t = k => ctx.LANGS.en[k] || k;
  vm.runInContext(html.slice(html.indexOf('function esc(s)'), html.indexOf('function showToast(')), ctx);
  vm.runInContext(source, ctx);
  return ctx;
}

function card(rail, approval, extra) {
  const ctx = rail;
  return ctx.window.wrmAIRail._cardHTML(Object.assign({
    session: 7, connection: 'demo-api', host: 'demo.example', client: 'WRM assistant', mode: 'ask',
    approval: Object.assign({id: 'ap1', tool: 'run_command', command: 'systemctl restart demo-api', reason: 'restart the service', why: 'runs a command that changes the server', expires: new Date(Date.now() + 60000).toISOString()}, approval || {}),
  }, extra || {}), 'inbox');
}

test('risk cards show the risk chip, exact command and edit action when editable', () => {
  const f = fixture();
  const out = card(f, {risk: 'destructive', rule: 'power', editable: true});
  assert.match(out, /class="rail-risk risk-destructive"/);
  assert.match(out, /Destructive/);
  assert.match(out, /systemctl restart demo-api/);
  assert.match(out, /data-act="approve"/);
  assert.match(out, /data-act="deny"/);
  assert.match(out, /data-act="edit"/);
  assert.match(out, /data-act="copy"/);
  assert.match(out, /data-act="transcript"/);
  assert.match(out, /Ask/);
});

test('commands are escaped and never truncated', () => {
  const f = fixture();
  const cmd = 'echo "' + 'x'.repeat(1200) + '" <script>alert(1)</script>';
  const out = card(f, {risk: 'change', command: cmd});
  assert.ok(out.includes('&lt;script&gt;alert(1)&lt;/script&gt;'));
  assert.ok(!out.includes('<script>alert(1)</script>'));
  assert.ok(out.includes('x'.repeat(1200)));
});

test('kept-for-later and opaque requests cannot be edited', () => {
  const f = fixture();
  const later = card(f, {risk: 'change', editable: true, later: true});
  assert.match(later, /Kept for later/);
  assert.doesNotMatch(later, /data-act="edit"/);
  const opaque = card(f, {risk: 'unknown', editable: false, tool: 'addon_call', command: 'update addon draft'});
  assert.match(opaque, /risk-unknown/);
  assert.match(opaque, /Opaque/);
  assert.doesNotMatch(opaque, /data-act="edit"/);
});

test('a write request shows its path and diff', () => {
  const f = fixture();
  const out = card(f, {risk: 'change', tool: 'edit_file', command: '', path: '/etc/demo.conf', content: 'a=2', diff: '--- a\n+++ b\n@@ -1 +1 @@\n-a=1\n+a=2', editable: true});
  assert.match(out, /\/etc\/demo\.conf/);
  assert.match(out, /rail-diff/);
  assert.match(out, /data-act="edit"/);
});

test('duration formatting stays readable', () => {
  const f = fixture();
  const d = f.window.wrmAIRail._duration;
  assert.equal(d(0), '0:00');
  assert.equal(d(65000), '1:05');
  assert.equal(d(3661000), '1:01:01');
});

test('the rail registers its translations in both languages', () => {
  const f = fixture();
  for (const lang of ['en', 'hr']) {
    for (const k of ['rail_tab', 'rail_inbox_title', 'rail_risk_destructive', 'rail_approve', 'rail_later']) {
      assert.ok(f.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
});
