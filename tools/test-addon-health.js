#!/usr/bin/env node
'use strict';
// Exercise addon trust/source labels, capability explanations, health status and summary.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'addon_health.js'), 'utf8');
const addons = fs.readFileSync(path.join(dir, 'addons.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');

function fixture() {
  const ctx = {LANGS: {en: {}, hr: {}}, currentLang: 'en'};
  ctx.window = ctx;
  ctx.t = k => ctx.LANGS.en[k] || k;
  ctx.tf = (k, v) => { let s = ctx.t(k); for (const n in (v || {})) s = s.split('{' + n + '}').join(String(v[n])); return s; };
  ctx.esc = s => String(s == null ? '' : s).replace(/[&<>"']/g, c => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[c]));
  ctx.fmtTime = v => String(v);
  vm.createContext(ctx);
  vm.runInContext(source, ctx);
  return ctx;
}

test('source labels distinguish local offers, community and uploads', () => {
  const f = fixture(), h = f.wrmAddonHealth;
  assert.equal(h.sourceKind({source: 'local-offer:demo.studio'}), 'local');
  assert.equal(h.sourceKind({source: 'https://community.example.com/addons/demo.zip'}), 'community');
  assert.equal(h.sourceKind({source: 'demo.zip'}), 'upload');
  assert.equal(h.sourceKind({}), 'upload');
  assert.equal(h.sourceLabel({source: 'local-offer:demo.studio'}), 'Local program offer');
  assert.equal(h.sourceLabel({source: 'community'}), 'Community library');
  assert.equal(h.sourceLabel({}), 'Uploaded archive');
});

test('capabilities have plain-language text in both languages', () => {
  const f = fixture(), h = f.wrmAddonHealth;
  assert.match(h.capText('app.proxy'), /internal web app/);
  assert.match(h.capText('http'), /web origins/);
  assert.match(h.capText('jobs'), /background/);
  assert.equal(h.capText('unknown.cap'), 'unknown.cap');
  const hr = {LANGS: {en: {}, hr: f.LANGS.hr}, currentLang: 'hr'};
  hr.window = hr; hr.t = k => hr.LANGS.hr[k] || k; hr.tf = f.tf; hr.esc = f.esc; hr.fmtTime = f.fmtTime;
  vm.createContext(hr);
  vm.runInContext(source, hr);
  for (const c of ['app.proxy', 'http', 'jobs', 'ui.panel']) {
    assert.notEqual(hr.wrmAddonHealth.capText(c), f.wrmAddonHealth.capText(c), `hr should differ for ${c}`);
  }
});

test('job summary detects last error, failures, paused jobs and last run', () => {
  const f = fixture(), h = f.wrmAddonHealth;
  const s = h.jobSummary({jobs: [
    {id: 'health', last_ok: true, paused: false, last_at: '2026-12-20T10:00:00Z'},
    {id: 'sync', last_ok: false, paused: true, failures: 3, last_error: 'connection refused', last_at: '2026-12-21T10:00:00Z'},
  ]});
  assert.equal(s.jobs, 2);
  assert.equal(s.ok, 1);
  assert.equal(s.errors, 1);
  assert.equal(s.paused, 1);
  assert.equal(s.lastError, 'connection refused');
  assert.ok(s.lastAt > 0);
  assert.equal(h.jobSummary(null).jobs, 0);
});

test('addon status prioritises disabled, approval, job errors and paused jobs', () => {
  const f = fixture(), h = f.wrmAddonHealth;
  assert.equal(h.addonStatus({enabled: false}, {jobs: [{last_error: 'x'}]}), 'disabled');
  assert.equal(h.addonStatus({enabled: true, needs_approval: true}, {}), 'needs_approval');
  assert.equal(h.addonStatus({enabled: true}, {jobs: [{last_error: 'boom'}]}), 'error');
  assert.equal(h.addonStatus({enabled: true}, {error: 'cannot read instances'}), 'error');
  assert.equal(h.addonStatus({enabled: true}, {jobs: [{paused: true}]}), 'warning');
  assert.equal(h.addonStatus({enabled: true}, {jobs: [{last_ok: true}]}), 'ok');
  assert.equal(h.addonStatus({enabled: true}, null), 'ok');
});

test('summary counts statuses and lists only addons needing attention', () => {
  const f = fixture(), h = f.wrmAddonHealth;
  const list = [
    {id: 'a', key: 'a', name: 'Alpha', enabled: true},
    {id: 'b', key: 'b', name: 'Beta', enabled: true, needs_approval: true},
    {id: 'c', key: 'c', name: 'Gamma', enabled: true},
    {id: 'd', key: 'd', name: 'Delta', enabled: false},
    {id: 'e', key: 'e', name: 'Epsilon', enabled: true},
  ];
  const health = {c: {jobs: [{last_error: 'boom'}]}, e: {jobs: [{paused: true}]}};
  const s = h.summarize(list, health);
  assert.equal(s.total, 5);
  assert.equal(s.ok, 1);
  assert.equal(s.needs_approval, 1);
  assert.equal(s.error, 1);
  assert.equal(s.disabled, 1);
  assert.equal(s.warning, 1);
  assert.deepEqual(Array.from(s.issues.map(x => x.a.id)), ['b', 'c', 'e']);
  const page = h.renderSummary(list, health);
  assert.match(page, /Addon health and trust/);
  assert.match(page, /Gamma/);
  assert.match(page, /connection|boom/);
  assert.ok(!page.includes('Alpha'));
});

test('addon health UI is wired without calling unknown endpoints', () => {
  assert.ok(html.includes('/static/addon_health.js'));
  assert.ok(addons.includes('loadAddonHealth'));
  assert.ok(addons.includes("addonHealth[key] = {jobs}"));
  assert.ok(addons.includes('wrmAddonHealth.renderSummary'));
  assert.ok(addons.includes("'/instances/' + inst.id + '/jobs'"));
});
