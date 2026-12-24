#!/usr/bin/env node
'use strict';
// Exercise the Admin panel Diagnostics renderer (read-only checks, fixes, runtime info).
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'admin_diag.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');

function fixture() {
  const body = {innerHTML: '', isConnected: true};
  const ctx = {
    LANGS: {en: {}, hr: {}},
    currentLang: 'en',
    document: {getElementById: id => (id === 'admin-body' ? body : null), head: {appendChild() {}}},
    fmtTime: v => String(v), fmtDuration: s => s + ' s', fmtBytes: n => n + ' B',
    adminBody: tab => (tab === 'diagnostics' ? body : null),
    copyText: v => { ctx.copied = v; }, showToast() {},
    fetch: async () => ({ok: true, json: async () => ({})}),
  };
  ctx.window = ctx;
  ctx.t = k => ctx.LANGS.en[k] || k;
  vm.createContext(ctx);
  vm.runInContext(html.slice(html.indexOf('function esc(s)'), html.indexOf('function showToast(')), ctx);
  vm.runInContext(source, ctx);
  return {ctx, body};
}

const REPORT = {
  version: 'v14.28.0', ok: false, uptime_s: 65, db_size: 2048, data_dir: '/data',
  generated_at: '2026-12-17T10:00:00Z', runtime: {go: 'go1.26', os: 'linux', arch: 'amd64', goroutines: 12},
  checks: [
    {name: 'database', status: 'ok', detail: 'wrm.db (12 tables, quick_check ok)'},
    {name: 'encryption key', status: 'warn', detail: 'from file </script><script>alert(1)</script>', fix: 'chmod 600 /data/wrm.db.key'},
    {name: 'HTTPS', status: 'fail', detail: 'plain HTTP', fix: 'Put WRM behind HTTPS'},
  ],
};

test('diagnostics page shows checks, fixes, runtime and escapes details', () => {
  const f = fixture();
  f.ctx._renderAdminDiagnostics(REPORT);
  const out = f.body.innerHTML;
  assert.match(out, /Database/);
  assert.match(out, /Encryption key/);
  assert.match(out, /HTTPS/);
  assert.match(out, /chmod 600 \/data\/wrm\.db\.key/);
  assert.match(out, /Problems found/);
  assert.match(out, /go1\.26 · linux\/amd64/);
  assert.match(out, /65 s/);
  assert.match(out, /2048 B/);
  assert.ok(out.includes('&lt;/script&gt;&lt;script&gt;alert(1)&lt;/script&gt;'));
  assert.ok(!out.includes('</script><script>alert(1)</script>'));
});

test('copy exports valid json of the report', () => {
  const f = fixture();
  f.ctx._renderAdminDiagnostics(REPORT);
  f.ctx.adminDiagCopy();
  const parsed = JSON.parse(f.ctx.copied);
  assert.equal(parsed.version, 'v14.28.0');
  assert.equal(parsed.checks.length, 3);
});

test('translations exist in both languages', () => {
  const f = fixture();
  for (const lang of ['en', 'hr']) {
    for (const k of ['adm_diag', 'adin_diagnostics', 'diag_ok', 'diag_fix', 'diag_status_fail', 'diag_check_https', 'diag_no_secret']) {
      assert.ok(f.ctx.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
});

test('failing the API shows the error', async () => {
  const f = fixture();
  f.ctx.fetch = async () => ({ok: false, status: 403});
  f.ctx.apiError = async r => (r.status === 403 ? 'forbidden' : 'error');
  await f.ctx.adminDiagnostics();
  assert.match(f.body.innerHTML, /forbidden/);
});
