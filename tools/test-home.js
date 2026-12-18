#!/usr/bin/env node
'use strict';
// Exercise the Home dashboard builders, onboarding checklist and actions.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'home.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');
const layout = fs.readFileSync(path.join(dir, 'layout.js'), 'utf8');

function fixture() {
  const store = new Map();
  const ctx = {
    LANGS: {en: {}, hr: {}}, currentLang: 'en',
    currentUser: {id: 7, username: 'admin', display_name: 'Admin', is_admin: true, policy: {git: true}},
    isCollabMode: false, adminTab: '',
    document: {
      readyState: 'complete', hidden: false,
      getElementById: () => null, addEventListener() {},
      createElement: () => ({style: {}, setAttribute() {}, addEventListener() {}}),
      head: {appendChild() {}},
    },
    localStorage: {
      getItem: k => store.has(k) ? store.get(k) : null,
      setItem: (k, v) => store.set(k, String(v)),
    },
    location: {protocol: 'https:'},
    setTimeout: () => 0, setInterval: () => 0, clearInterval() {},
    fmtTime: v => String(v),
    fetch: async () => ({ok: true, json: async () => ({})}),
  };
  ctx.window = ctx;
  ctx.t = k => ctx.LANGS.en[k] || k;
  vm.createContext(ctx);
  vm.runInContext(html.slice(html.indexOf('function esc(s)'), html.indexOf('function showToast(')), ctx);
  ctx.openConnModal = id => { ctx.connModal = id; };
  ctx.openHelp = id => { ctx.help = id; };
  ctx.openAdminPanel = () => { ctx.adminOpened = true; };
  ctx.openMonitoring = tab => { ctx.monTab = tab; };
  ctx.openQuickModal = () => { ctx.quick = true; };
  ctx.openGit = () => { ctx.git = true; };
  ctx.openWebConn = c => { ctx.web = c.id; };
  ctx.addWindow = () => ({id: 5});
  ctx.setWinMode = (id, mode) => { ctx.winMode = mode; };
  ctx.defaultWinMode = () => 'terminal';
  ctx.markConnRecent = id => { ctx.recent = id; };
  ctx.pinnedConns = () => [1];
  vm.runInContext(source, ctx);
  return ctx;
}

test('onboarding checklist combines automatic checks and manual ticks', () => {
  const f = fixture();
  const b = f.wrmHome._onboardingSteps;
  let r = b({savedConns: 0, https: false, users: 1, aiLive: 0, manual: {}});
  assert.equal(r.total, 6);
  assert.equal(r.done, 0);
  r = b({savedConns: 2, https: true, users: 2, aiLive: 1, manual: {backup: true}});
  assert.equal(r.done, 5);
  assert.deepEqual(Array.from(r.steps.filter(s => !s.done).map(s => s.id)), ['ai_policy']);
  assert.equal(r.steps.find(s => s.id === 'https').done, true);
  assert.equal(r.steps.find(s => s.id === 'https').auto, true);
  r = b({savedConns: 2, https: true, users: 2, aiLive: 1, manual: {backup: true, ai_policy: true}});
  assert.equal(r.done, 6);
  // a manual tick on an automatic step is allowed and never breaks the count
  r = b({savedConns: 1, manual: {add_server: true}});
  assert.equal(r.steps.find(s => s.id === 'add_server').done, true);
});

test('health summary aggregates servers, approvals, running work and security posture', () => {
  const f = fixture();
  const b = f.wrmHome._healthSummary;
  const h = b({
    conns: [{id: 1, temporary: false}, {id: 2, temporary: false}, {id: 3, temporary: true}],
    status: {enabled: true, connections: {1: {state: 'up'}, 2: {state: 'down'}}},
    pending: [{}, {}], activeAI: [{}], liveApps: [{}],
    gitJob: {state: 'running'},
    security: {checks: [{status: 'ok'}, {status: 'warn'}, {status: 'bad'}, {status: 'info'}]},
  });
  assert.equal(h.conns, 2);
  assert.equal(h.up, 1);
  assert.equal(h.down, 1);
  assert.equal(h.status, true);
  assert.equal(h.pending, 2);
  assert.equal(h.running, 3);
  assert.deepEqual(JSON.parse(JSON.stringify(h.security)), {ok: 1, warn: 1, bad: 1, total: 3});
  const off = b({conns: [{id: 1}, {id: 2}], status: {enabled: false, connections: {1: {state: 'up'}}}, pending: []});
  assert.equal(off.status, false);
  assert.equal(off.up, 0);
  assert.equal(off.down, 0);
  assert.equal(off.security, null);
  assert.equal(off.running, 0);
});

test('greeting changes through the day', () => {
  const f = fixture();
  const g = f.wrmHome._greetingKey;
  assert.equal(g(new Date(2026, 11, 18, 8, 0)), 'home_greet_morning');
  assert.equal(g(new Date(2026, 11, 18, 14, 0)), 'home_greet_afternoon');
  assert.equal(g(new Date(2026, 11, 18, 20, 0)), 'home_greet_evening');
});

test('step actions open the exact screen or help article', () => {
  const f = fixture();
  const b = f.wrmHome;
  b.stepAction('add_server');
  assert.equal(f.connModal, null);
  b.stepAction('https');
  assert.equal(f.help, 'updates-backup');
  b.stepAction('backup');
  assert.equal(f.help, 'updates-backup');
  b.stepAction('invite');
  assert.equal(f.adminOpened, true);
  assert.equal(f.adminTab, 'users');
  b.stepAction('ai_policy');
  assert.equal(f.adminTab, 'ai');
  b.stepAction('connect_ai');
  assert.equal(f.adminTab, 'mcp');
  b.stepAction('unknown');
});

test('pinned connection opens like the sidebar and web connections use the web action', () => {
  const f = fixture();
  const b = f.wrmHome;
  b.openHomeConn({id: 1, protocol: 'SSH'});
  assert.equal(f.recent, 1);
  assert.equal(f.winMode, 'terminal');
  f.openWebConn = c => { f.web = c.id; };
  f.isWebConn = c => c.protocol === 'WEB';
  b.openHomeConn({id: 2, protocol: 'WEB'});
  assert.equal(f.web, 2);
});

test('Home panel, layout slot and translations are wired', () => {
  const f = fixture();
  assert.ok(html.includes('id="pnl-home"'));
  assert.ok(html.includes('/static/home.js'));
  assert.ok(layout.includes("home: {ico:"));
  assert.ok(layout.includes("'home', 'sess'"));
  for (const lang of ['en', 'hr']) {
    for (const k of ['home_title', 'home_setup', 'home_step_add', 'home_step_backup', 'home_approvals', 'home_favorites', 'home_qa_activity']) {
      assert.ok(f.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
});
