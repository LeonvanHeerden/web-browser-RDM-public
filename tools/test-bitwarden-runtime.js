#!/usr/bin/env node
'use strict';
// Exercise the managed Bitwarden runtime UI states and translations.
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
  vm.createContext(ctx);
  vm.runInContext(source, ctx);
  return ctx;
}

test('preparing state shows the automatic download note and progress log', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {installing: true, log: ['10:00 Downloading', '10:01 verified']}}, true);
  assert.match(page, /Preparing the Bitwarden runtime automatically/);
  assert.match(page, /no terminal or manual installation/);
  assert.match(page, /10:01 verified/);
});

test('failed state shows the error, retry button and log; non-admin sees an admin hint', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {supported: true, error: 'checksum mismatch', log: ['npm failed']}}, true);
  assert.match(page, /checksum mismatch/);
  assert.match(page, /bitwardenRuntimeRetry\(\)/);
  assert.match(page, /npm failed/);
  const user = f.wrmBwRuntimeHTML({runtime: {supported: true}}, false);
  assert.match(user, /administrator needs to prepare/);
  assert.ok(!user.includes('bitwardenRuntimeRetry'));
});

test('unsupported platform explains the fallback instead of asking for manual install', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {supported: false}}, true);
  assert.match(page, /not available on this platform/);
  assert.match(page, /WRM_BITWARDEN_CLI/);
});

test('index starts the runtime download only from the Prepare button and polls', () => {
  assert.ok(html.includes('/static/bitwarden_runtime.js'));
  // v14.39.1: opening the tab never downloads anything; only bitwardenRuntimeRetry posts.
  assert.equal(html.split("/api/bitwarden/runtime/install").length - 1, 1);
  const fn = html.slice(html.indexOf('async function bitwardenRuntimeRetry'), html.indexOf('async function bitwardenRuntimeRetry') + 400);
  assert.ok(fn.includes("fetch('/api/bitwarden/runtime/install', {method: 'POST'})"));
  assert.ok(html.includes('bwRuntimePoll()'));
});

test('an administrator sees what Prepare downloads before anything starts', () => {
  const f = fixture();
  const page = f.wrmBwRuntimeHTML({runtime: {supported: true, node_version: '26.15.1', cli_version: '2026.9.1'}}, true);
  assert.match(page, /nodejs\.org/);
  assert.match(page, /registry\.npmjs\.org/);
  assert.match(page, /26\.15\.1/);
  assert.match(page, /bitwardenRuntimeRetry\(\)/);
  assert.match(page, /Prepare Bitwarden runtime/);
  assert.match(f.wrmBwRuntimeHTML({runtime: {supported: true}}, false), /administrator needs to prepare/);
});

test('managed runtime pins Node and CLI, verifies checksum and supports both archives', () => {
  for (const s of ['26.15.1', '2026.9.1', 'https://nodejs.org/dist', 'sha256', 'archive/tar', 'archive/zip', '--ignore-scripts', '"/runtime/install"', 'bitwarden.runtime_installed']) {
    assert.ok(go.includes(s), `missing ${s}`);
  }
});

test('translations exist in both languages', () => {
  const f = fixture();
  for (const lang of ['en', 'hr']) {
    for (const k of ['bw_rt_preparing', 'bw_rt_note', 'bw_rt_failed', 'bw_rt_retry', 'bw_rt_admin', 'bw_rt_unsupported', 'bw_rt_need', 'bw_rt_what', 'bw_rt_prepare']) {
      assert.ok(f.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
});
