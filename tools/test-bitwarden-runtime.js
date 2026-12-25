#!/usr/bin/env node
'use strict';
// Exercise the managed Bitwarden runtime UI: consent, live progress, failures and translations.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'bitwarden_runtime.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');
const go = fs.readFileSync(path.join(__dirname, '..', 'remote-manager', 'bitwarden_runtime.go'), 'utf8') + '\n' + fs.readFileSync(path.join(__dirname, '..', 'remote-manager', 'bitwarden.go'), 'utf8');

function fixture() {
  const ctx = {LANGS: {en: {}, hr: {}}, currentLang: 'en'};
  ctx.window = ctx;
  ctx.t = k => ctx.LANGS.en[k] || k;
  ctx.esc = s => String(s == null ? '' : s).replace(/[&<>"']/g, c => ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'}[c]));
  ctx.fmtTime = v => 'T(' + v + ')';
  vm.createContext(ctx);
  vm.runInContext(source, ctx);
  return ctx;
}

test('supported admin gets an explicit consent card and nothing starts before the click', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {supported: true, installed: false}}, true);
  assert.match(page, /Prepare the Bitwarden runtime\?/);
  assert.match(page, /Nothing is downloaded or installed until you click/);
  assert.match(page, /bitwardenRuntimeInstall\(\)/);
  assert.match(page, /Prepare runtime/);
  assert.ok(!page.includes('Preparing the Bitwarden runtime'));
});

test('preparing shows phase, start time, elapsed time, always-visible log and no collapsing details', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {installing: true, phase: 'download', started_at: '2026-12-21T12:00:00Z', log: ['12:00:01 Downloading', '12:00:02 10 MB']}}, true);
  assert.match(page, /Preparing the Bitwarden runtime/);
  assert.match(page, /Started T\(2026-12-21T12:00:00Z\)/);
  assert.match(page, /elapsed/);
  assert.match(page, /Typically takes 1–3 minutes/);
  assert.match(page, /Downloading Node\.js/);
  assert.match(page, /12:00:02 10 MB/);
  assert.ok(!page.includes('<details'));
  assert.ok(!page.includes('<summary'));
  assert.match(page, /bwrt-slide/);
  assert.ok(!page.includes('bitwardenRuntimeRetry'));
});

test('download phase shows byte progress when the total is known', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {installing: true, phase: 'download', started_at: '2026-12-21T12:00:00Z', done_bytes: 10 * 1048576, total_bytes: 40 * 1048576, log: []}}, true);
  assert.match(page, /10\.0 \/ 40\.0 MB/);
  assert.match(page, /width:25%/);
  const emptyLog = f.wrmBwRuntimeHTML({runtime: {installing: true, phase: 'npm', started_at: '2026-12-21T12:00:00Z', log: []}}, true);
  assert.match(emptyLog, /Waiting for the first step/);
});

test('failed state shows the error, retry button and log; non-admin sees an admin hint', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {supported: true, error: 'checksum mismatch', phase: 'verify', started_at: '2026-12-21T12:00:00Z', finished_at: '2026-12-21T12:00:12Z', log: ['npm failed']}}, true);
  assert.match(page, /checksum mismatch/);
  assert.match(page, /bitwardenRuntimeRetry\(\)/);
  assert.match(page, /npm failed/);
  const user = f.wrmBwRuntimeHTML({runtime: {supported: true}}, false);
  assert.match(user, /administrator needs to open this tab/);
  assert.ok(!user.includes('bitwardenRuntimeInstall'));
});

test('unsupported platform explains the fallback instead of asking for manual install', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {supported: false}}, true);
  assert.match(page, /not available on this platform/);
  assert.match(page, /WRM_BITWARDEN_CLI/);
});

test('opening the tab never starts an install without a user click', () => {
  assert.ok(html.includes('/static/bitwarden_runtime.js'));
  assert.ok(html.includes('async function bitwardenRuntimeInstall()'));
  assert.ok(html.includes("fetch('/api/bitwarden/runtime/install', {method: 'POST'})"));
  const start = html.indexOf('async function bitwardenRefresh()');
  const seg = html.slice(start, start + 1800);
  assert.ok(!seg.includes("fetch('/api/bitwarden/runtime/install'"), 'refresh must not POST install automatically');
  assert.match(seg, /body\.innerHTML=window\.wrmBwRuntimeHTML \? wrmBwRuntimeHTML\(s, admin\)/);
  assert.match(seg, /if \(rt\.installing\) bwRuntimePoll\(\)/);
});

test('sign-in form explains the authenticator field and shows inline errors', () => {
  const idx = html.indexOf('async function bitwardenRefresh()');
  const seg = html.slice(idx, idx + 5200);
  assert.match(seg, /id="bw-code"/);
  assert.match(seg, /bw_code_lbl/);
  assert.match(seg, /bw_login_how/);
  assert.match(seg, /id="bw-login-error"/);
  const login = html.slice(idx, idx + 10000);
  assert.match(login, /bitwardenLogin\(false\)/);
  assert.match(login, /bw_login_code_required/);
  assert.match(login, /bw_login_timeout/);
  assert.match(login, /bw-login-error/);
  assert.match(login, /AbortController/);
  assert.match(login, /wrm_bw_login/);
});

test('managed runtime pins Node and CLI, exposes phases and tracks download progress', () => {
  for (const s of ['26.15.1', '2026.9.1', 'https://nodejs.org/dist', 'sha256', 'archive/tar', 'archive/zip', '--ignore-scripts', '"/runtime/install"', 'bitwarden.runtime_installed', 'started_at', 'finished_at', 'phase', 'done_bytes', 'total_bytes', 'bwProgressWriter', 'bitwardenRunError', 'two-step login']) {
    assert.ok(go.includes(s), `missing ${s}`);
  }
});

test('a runtime of an earlier WRM goes on working and an administrator can prepare it again', () => {
  const f = fixture(), s = {managed: true, runtime: {supported: true, installed: true, outdated: true, installed_cli_version: '2025.1.0'}};
  const page = f.wrmBwOutdatedHTML(s, true);
  assert.match(page, /Bitwarden CLI 2025\.1\.0/);
  assert.match(page, /bitwardenRuntimeInstall\(\)/);
  assert.equal(f.wrmBwOutdatedHTML(s, false), '');
  assert.equal(f.wrmBwOutdatedHTML({runtime: {supported: true, installed: true, outdated: false}}, true), '');
  assert.match(f.wrmBwOutdatedHTML({runtime: {...s.runtime, installing: true, log: []}}, true), /Preparing the Bitwarden runtime/);
});

test('translations exist in both languages', () => {
  const f = fixture();
  for (const lang of ['en', 'hr']) {
    for (const k of ['bw_rt_consent_title', 'bw_rt_consent_body', 'bw_rt_start', 'bw_rt_outdated', 'bw_rt_again', 'bw_rt_preparing', 'bw_rt_failed', 'bw_rt_retry', 'bw_rt_admin', 'bw_rt_unsupported', 'bw_rt_started', 'bw_rt_elapsed', 'bw_phase_download', 'bw_phase_npm', 'bw_login_how', 'bw_code_lbl', 'bw_code_hint', 'bw_login_code_required', 'bw_login_timeout', 'bw_master_required']) {
      assert.ok(f.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
});
