#!/usr/bin/env node
'use strict';
// Exercise the connection diagnostics renderer and saved-connection payload builder.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'conn_diag.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');

function fixture() {
  const ctx = {
    LANGS: {en: {}, hr: {}},
    currentLang: 'en',
    document: {
      readyState: 'complete',
      head: {appendChild() {}},
      getElementById() { return null; },
      createElement() { return {style: {}, setAttribute() {}, addEventListener() {}}; },
      addEventListener() {},
    },
    fmtTime: v => String(v),
    t: k => ctx.LANGS.en[k] || k,
  };
  ctx.window = ctx;
  ctx.LANGS.en.hostkey_accept_btn = 'Trust this key';
  ctx.LANGS.en.close = 'Close';
  vm.createContext(ctx);
  vm.runInContext(html.slice(html.indexOf('function esc(s)'), html.indexOf('function showToast(')), ctx);
  vm.runInContext(source, ctx);
  return ctx;
}

const SAMPLE = {
  ok: false, message: 'ssh: handshake failed: unable to authenticate', latency_ms: 42,
  route: {kind: 'jump', label: 'jump: bastion → gw', jumps: [{name: 'bastion', host: '10.0.0.1'}, {name: 'gw', host: '10.0.0.2'}]},
  credential: {source: 'key_store', label: 'SSH key store', username: 'deploy', key_name: 'prod-key', key_type: 'ssh-ed25519', key_last_used_at: '2026-12-16T10:00:00Z', key_created_at: '2026-01-01T00:00:00Z'},
  steps: [
    {id: 'route', status: 'ok', detail: 'jump: bastion → gw'},
    {id: 'dns', status: 'skip', detail: 'resolved on the route'},
    {id: 'ssh', status: 'ok', ms: 31, detail: 'SSH handshake OK'},
    {id: 'hostkey', status: 'ok', detail: 'Host key accepted'},
    {id: 'auth', status: 'fail', detail: 'unable to authenticate <script>x</script>', fix: 'Check the user name and key.'},
    {id: 'session', status: 'skip'},
  ],
};

test('inline diagnostics show the route, login source, timeline and a fix without a secret', () => {
  const f = fixture();
  const out = f.window.wrmConnDiag.inlineHTML(SAMPLE);
  assert.match(out, /jump: bastion → gw/);
  assert.match(out, /via jump host/);
  assert.match(out, /SSH key store/);
  assert.match(out, /prod-key/);
  assert.match(out, /bastion/);
  assert.match(out, /Authentication/);
  assert.match(out, /Failed/);
  assert.match(out, /Fix:/);
  assert.match(out, /Check the user name and key\./);
  assert.ok(out.includes('&lt;script&gt;x&lt;/script&gt;'));
  assert.ok(!out.includes('<script>x</script>'));
  assert.match(out, /Secrets are never shown here/);
  assert.match(out, /onclick="wrmConnDiag\.openModal\(\)"/);
});

test('host key failures offer the trust action', () => {
  const f = fixture();
  const out = f.window.wrmConnDiag.inlineHTML({ok: false, message: 'unknown host key', steps: [], hostkey: {kind: 'unknown', host: 'h:22', fingerprint: 'SHA256:x'}});
  assert.match(out, /wrmConnDiag\.trustLast\(\)/);
  assert.match(out, /Trust this key/);
});

test('saved connection payload keeps the stored route choice and auth references', () => {
  const f = fixture();
  const p = f.window.wrmConnDiag._connPayload({id: 7, name: 'db', protocol: 'SSH', host: '10.0.0.5:22', username: 'deploy', auth_method: 'KEY_REF',
    key_path: '', web_path: '', folder_id: 3, jump_choice: -1, proxy_choice: 4, jump_id: 9, proxy_id: 4, key_id: 12, credential_id: null, options: {x: '1'}});
  assert.equal(p.id, 7);
  assert.equal(p.jump_id, -1);
  assert.equal(p.proxy_id, 4);
  assert.equal(p.key_id, 12);
  assert.equal(p.credential_id, null);
  assert.equal(p.folder_id, 3);
  assert.deepEqual(p.options, {x: '1'});
  const p2 = f.window.wrmConnDiag._connPayload({id: 8, name: 'x', protocol: 'SSH', host: 'h', username: 'u', auth_method: 'PASSWORD', key_path: '', web_path: ''});
  assert.equal(p2.jump_id, null);
  assert.equal(p2.proxy_id, null);
  assert.equal(p2.options, undefined);
});

test('diagnostics translations and escaping are complete', () => {
  const f = fixture();
  for (const lang of ['en', 'hr']) {
    for (const k of ['cd_title', 'cd_route', 'cd_cred', 'cd_fix', 'cd_step_auth', 'cd_status_fail', 'cd_no_secret']) {
      assert.ok(f.LANGS[lang][k], `missing ${lang}.${k}`);
    }
  }
  const out = f.window.wrmConnDiag.inlineHTML(Object.assign({}, SAMPLE, {credential: {label: '<img src=x onerror=1>'}}));
  assert.ok(out.includes('&lt;img src=x onerror=1&gt;'));
});
