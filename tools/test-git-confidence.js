#!/usr/bin/env node
'use strict';
// Exercise the Git deployment confidence summary, matrix rows and review risk summary.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'git.js'), 'utf8');

function fixture() {
  const document = {
    documentElement: {getAttribute: () => 'advanced'},
    addEventListener() {}, getElementById: () => null,
    createElement: () => ({style: {}, setAttribute() {}}),
    head: {appendChild() {}}, body: {appendChild() {}},
    querySelectorAll: () => [], querySelector: () => null,
  };
  const ctx = vm.createContext({
    document, LANGS: {en: {}, hr: {}}, currentUser: {id: 1},
    localStorage: {getItem: () => null, setItem() {}},
    setTimeout, clearTimeout, btoa: s => Buffer.from(s, 'binary').toString('base64'),
    console, JSON, Date, Math, Set, Map, Array, Object, String, Number, Boolean, RegExp, Error, Promise,
  });
  ctx.window = ctx;
  ctx.t = k => ctx.LANGS.en[k] || k;
  vm.runInContext(source, ctx);
  return ctx;
}

const ov = {services: [
  {app: 'demo-api', envs: [{name: 'prod', destinations: [{server: 'app-01', path: '/opt/demo'}]}, {name: 'stage', destinations: [{server: 'app-02', path: '/opt/demo'}]}]},
  {app: 'demo-web', envs: [{name: 'prod', destinations: []}, {name: 'qa', destinations: []}, {name: 'dev', destinations: []}]},
]};

function cells(f) {
  const envKey = (a, e) => a + '\u0000' + e;
  const out = {};
  out[envKey('demo-api', 'prod')] = {checkedAt: 1000, data: {target: {commit: 'abcdef123456', version: 'v2.0'}, dests: [{exists: true, behind: 0, current: {version: 'v2.0'}, detected: {state: 'exact', version: 'v2.0', commit: 'abcdef123456'}}]}};
  out[envKey('demo-api', 'stage')] = {checkedAt: 2000, data: {target: {commit: 'abcdef123456', version: 'v2.0'}, dests: [{exists: true, behind: 2, current: {version: 'v1.0'}, detected: {state: 'exact', version: 'v1.0', commit: '111111111111'}}]}};
  out[envKey('demo-web', 'prod')] = {checkedAt: 3000, data: {target: {commit: 'abcdef123456', version: 'v3.0'}, drift: true, dests: [{exists: true, behind: 0, current: {version: 'v3.0'}, detected: {state: 'mixed', commit: 'abcdef123456'}, lock: {user: 'ana', from: '2026-12-20'}}]}};
  out[envKey('demo-web', 'qa')] = {checkedAt: 4000, data: {target: {}, dests: [{exists: false, behind: 0}]}};
  out[envKey('demo-web', 'dev')] = {checkedAt: 5000, error: 'SSH failed'};
  return out;
}

test('confidence summary counts statuses, locks and checked environments', () => {
  const ctx = fixture(), b = ctx.gitWorkspace;
  const s = b._confidenceSummary(ov, cells());
  assert.equal(s.total, 5);
  assert.equal(s.ok, 1);
  assert.equal(s.update, 1);
  assert.equal(s.review, 1);
  assert.equal(s.missing, 1);
  assert.equal(s.error, 1);
  assert.equal(s.unknown, 0);
  assert.equal(s.locked, 1);
  assert.equal(s.checked, 5);
  // before any cell is loaded everything is unknown
  const empty = b._confidenceSummary(ov, {});
  assert.equal(empty.total, 5);
  assert.equal(empty.unknown, 5);
  assert.equal(empty.checked, 0);
});

test('matrix rows show what runs where, target version and lock owner', () => {
  const ctx = fixture(), b = ctx.gitWorkspace;
  const rows = b._confidenceRows(ov, cells());
  assert.equal(rows.length, 5);
  const ok = rows.find(r => r.app === 'demo-api' && r.env === 'prod');
  assert.equal(ok.status, 'ok');
  assert.deepEqual(Array.from(ok.deployed), ['v2.0']);
  assert.equal(ok.target, 'v2.0 abcdef1234');
  assert.equal(ok.lock, '');
  const drift = rows.find(r => r.app === 'demo-web' && r.env === 'prod');
  assert.equal(drift.status, 'review');
  assert.equal(drift.drift, true);
  assert.equal(drift.lock, 'ana');
  assert.equal(drift.lockFrom, '2026-12-20');
  const missing = rows.find(r => r.app === 'demo-web' && r.env === 'qa');
  assert.equal(missing.status, 'missing');
  const err = rows.find(r => r.app === 'demo-web' && r.env === 'dev');
  assert.equal(err.status, 'error');
});

test('plan risk summary aggregates selected destinations, warnings, confirmation and options', () => {
  const ctx = fixture(), b = ctx.gitWorkspace;
  const plan = {confirm: true, post_deploy: 'systemctl reload nginx', errors: [], dests: [
    {index: 0, counts: {new: 2, changed: 1, eol: 1, removed: 0}, warnings: ['w1']},
    {index: 1, counts: {new: 0, changed: 3, removed: 2}, warnings: [], errors: []},
  ]};
  const only = b._planRisk(plan, [plan.dests[0]], {post: true, restart: false}, 1);
  assert.equal(only.added, 2);
  assert.equal(only.changed, 2);
  assert.equal(only.removed, 0);
  assert.equal(only.destinations, 1);
  assert.equal(only.excluded, 1);
  assert.equal(only.warnings, 1);
  assert.equal(only.confirm, true);
  assert.deepEqual(Array.from(only.options), ['post']);
  const all = b._planRisk(plan, plan.dests, {post: true, restart: true}, 0);
  assert.equal(all.added, 2);
  assert.equal(all.changed, 5);
  assert.equal(all.removed, 2);
  assert.deepEqual(Array.from(all.options), ['post', 'restart']);
  const noPost = b._planRisk({confirm: false, errors: ['e'], dests: [{counts: {}, errors: ['bad']}]}, [{counts: {}, errors: ['bad']}], {post: true, restart: false}, 0);
  assert.equal(noPost.errors, 2);
  assert.deepEqual(Array.from(noPost.options), []);
});

test('confidence translations exist in both languages and UI hooks are wired', () => {
  const ctx = fixture();
  for (const lang of ['en', 'hr']) {
    for (const k of ['gc_title', 'gc_summary', 'gc_ok', 'gc_matrix_title', 'gc_risk_title', 'gc_risk_files', 'gc_risk_confirm']) {
      assert.ok(ctx.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
  assert.ok(source.includes('id="gs-confidence"'));
  assert.ok(source.includes('id="gs-risk"'));
  assert.ok(source.includes('simpleRiskUpdate'));
});

test('a shared source asks before it is used and is no silent choice', () => {
  const ctx = {LANGS: {en: {}, hr: {}}, window: {}, currentUser: {id: 1}, conns: [], sortedConns: x => x, localStorage: {getItem: () => null}, document: {getElementById: () => null},
    t: k => k, tf: (k, v) => k + JSON.stringify(v), esc: s => String(s ?? '').replace(/</g, '&lt;'), jsq: s => JSON.stringify(s), fmtTime: s => s};
  vm.createContext(ctx);
  vm.runInContext(source.replace('window.gitWorkspace = {', 'window.internal={G,settingsHTML};window.gitWorkspace = {'), ctx);
  const {G, settingsHTML} = ctx.window.internal;
  const own = {id: 7, kind: 'gitlab', name: 'mine', url: 'https://git.example.com', owned: true};
  const catalog = {apps: [], gitlab: {}};
  G.state = {can_check: true, settings: {source_id: 0}, catalog, sources: [{...own, id: 3, name: 'theirs', owned: false}, own], source_offers: [{id: 4, name: '<b>x', url: 'https://g.example.com', owner: 'ana'}]};
  let html = settingsHTML();
  assert.match(html, /answerOffer\(4,true\)/);
  assert.match(html, /answerOffer\(4,false\)/);
  assert.doesNotMatch(html, /<b><b>x/);
  assert.match(html, /<option value="0" selected>/);
  assert.match(html, /answerOffer\(3,false\)/); // stop using an accepted one
  G.state.settings.source_id = 4; // saved before the offer existed: saving other settings keeps it
  html = settingsHTML();
  assert.match(html, /<option value="4" selected>/);
  assert.match(html, /<option value="0" >/);
  G.state = {settings: {source_id: 7}, catalog, sources: [own], source_offers: []};
  html = settingsHTML();
  assert.doesNotMatch(html, /gso_title/);
  assert.match(html, /<option value="7" selected>/);
});
