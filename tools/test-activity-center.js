#!/usr/bin/env node
'use strict';
// Exercise the Activity Center item builders and open actions (AI, approvals, Git, transfers).
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'activity_center.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');

function fixture() {
  const ctx = {
    LANGS: {en: {}, hr: {}}, currentLang: 'en',
    document: {
      readyState: 'complete', hidden: false,
      getElementById: () => null, addEventListener() {},
      createElement: () => ({style: {}, setAttribute() {}, addEventListener() {}}),
      head: {appendChild() {}},
    },
    localStorage: {getItem: () => null, setItem() {}},
    setTimeout: () => 0, setInterval: () => 0, clearInterval() {},
    fmtTime: v => String(v),
    fetch: async () => ({ok: true, json: async () => ({})}),
  };
  ctx.window = ctx;
  ctx.t = k => ctx.LANGS.en[k] || k;
  ctx.wrmAIRail = {openInbox: () => { ctx.inbox = true; }};
  ctx.wrmAISessions = {goto: id => { ctx.goto = id; }, open: id => { ctx.opened = id; }};
  vm.createContext(ctx);
  vm.runInContext(html.slice(html.indexOf('function esc(s)'), html.indexOf('function showToast(')), ctx);
  vm.runInContext(source, ctx);
  return ctx;
}

test('AI history items classify live, user-ended, failed and idle sessions', () => {
  const f = fixture();
  const b = f.wrmActivityCenter;
  const live = b._aiHistoryItem({id: 3, live: true, connection: 'demo-api', provider: 'P', model: 'M', mode: 'ask', started_at: '2026-12-18T10:00:00Z'});
  assert.equal(live.state, 'running');
  assert.equal(live.action, 'goto');
  assert.equal(live.id, 'ai:3');
  assert.match(live.title, /demo-api/);
  const ended = b._aiHistoryItem({id: 4, live: false, connection: 'demo-api', status: 'ended', end_reason: 'ended by the user', preview: 'check logs', started_at: 'x', ended_at: 'y'});
  assert.equal(ended.state, 'ok');
  assert.equal(ended.action, 'transcript');
  assert.equal(ended.title, 'check logs');
  const killed = b._aiHistoryItem({id: 5, live: false, connection: 'demo-api', status: 'killed', end_reason: 'killed by an administrator', preview: 'x'});
  assert.equal(killed.state, 'error');
  const idle = b._aiHistoryItem({id: 6, live: false, connection: 'demo-api', status: 'ended', end_reason: 'idle for more than 30 minutes', preview: 'x'});
  assert.equal(idle.state, 'ok');
  assert.equal(b._aiHistoryItem(null), null);
});

test('Git check jobs map to running, done, cancelled and attention items', () => {
  const f = fixture();
  const b = f.wrmActivityCenter;
  const run = b._gitJobActivity({id: 1, state: 'running', phase: 'checking', total: 5, done: 2, items: [], started: 's'});
  assert.equal(run.state, 'running');
  assert.equal(run.action, 'git');
  assert.match(run.sub, /2 of 5 installations/);
  assert.match(run.sub, /checking targets/);
  const bad = b._gitJobActivity({id: 2, state: 'done', total: 3, done: 3, items: [{state: 'error'}], started: 's', ended: 'e'});
  assert.equal(bad.state, 'attention');
  assert.match(bad.sub, /3 installations, 1 errors/);
  const ok = b._gitJobActivity({id: 3, state: 'done', total: 3, done: 3, items: [{state: 'done'}], started: 's', ended: 'e'});
  assert.equal(ok.state, 'ok');
  const cancel = b._gitJobActivity({id: 4, state: 'cancelled', total: 1, done: 0, items: [], started: 's'});
  assert.equal(cancel.state, 'cancelled');
  assert.equal(b._gitJobActivity(null), null);
  assert.equal(b._gitJobActivity({}), null);
});

test('opening activity items uses the normal AI, approval, transcript and Git actions', () => {
  const f = fixture();
  const b = f.wrmActivityCenter;
  const st = b._state;
  st.attention = [{id: 'ap:1', action: 'approval', sid: 7}];
  st.running = [{id: 'run:ai:8', action: 'goto', sid: 8}];
  st.history = [{id: 'ai:9', action: 'transcript', sid: 9}, {id: 'git:2', action: 'git'}];
  b.openItem('ap:1');
  assert.equal(f.inbox, true);
  b.openItem('run:ai:8');
  assert.equal(f.goto, 8);
  b.openItem('ai:9');
  assert.equal(f.opened, 9);
  b.openItem('missing');
});

test('activity translations exist in both languages', () => {
  const f = fixture();
  for (const lang of ['en', 'hr']) {
    for (const k of ['act_title', 'act_running', 'act_attention', 'act_history', 'act_none_running', 'act_kind_git', 'act_status_error']) {
      assert.ok(f.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
});
