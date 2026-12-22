#!/usr/bin/env node
'use strict';

// Exercises the just-in-time access UI helpers from static/index.html without a browser
// (request dialog, approvals inbox, break-glass reason scoping, active-grants countdown).
// For a running WRM, the browser flows are covered by the Go API tests and can be driven
// with Playwright against /api/access/* like tools/test-help.js.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');

const html = fs.readFileSync(path.join(__dirname, '..', 'remote-manager', 'static', 'index.html'), 'utf8');
const begin = html.indexOf('// ══ JUST-IN-TIME ACCESS');
const end = html.indexOf('// ══ TREE RENDER', begin);
if (begin < 0 || end < 0) throw new Error('JIT UI block not found in static/index.html');
const source = html.slice(begin, end);

function el(id) {
  return {
    id, value: '', innerHTML: '', textContent: '', title: '', placeholder: '', checked: false, disabled: false,
    style: {}, dataset: {}, classList: {contains: () => false, add() {}, remove() {}, toggle() {}},
    querySelector: () => null, querySelectorAll: () => [], appendChild() {}, insertBefore() {}, scrollIntoView() {},
  };
}

function fixture(fetchImpl) {
  const els = {};
  const get = id => els[id] || (els[id] = el(id));
  const messages = [];
  const ctx = {
    fetch: fetchImpl || (async () => ({ok: true, json: async () => ({})})),
    showToast: (msg, type) => messages.push([msg, type]),
    apiError: async () => 'server refused',
    closeModal: () => {},
    loadData: () => {},
    uiConfirm: async () => true,
    fmtTime: v => String(v),
    t: (k, vars) => k + (vars ? ' ' + JSON.stringify(vars) : ''),
    esc: s => String(s),
    isCollabMode: false,
    currentUser: {break_glass: false},
    conns: [{id: 5, name: 'demo-web', jit_protected: true, jit_max_minutes: 90, jit_default_minutes: 30}],
    setInterval: () => 0, clearInterval: () => {}, setTimeout: (fn) => { fn(); return 0; }, clearTimeout: () => {},
    document: {
      getElementById: get,
      createElement: () => el('created'),
      querySelectorAll: () => [],
      addEventListener() {},
    },
  };
  ctx.window = ctx;
  vm.createContext(ctx);
  vm.runInContext(source, ctx);
  return {ctx, els, messages, get};
}

test('break-glass reason is bound to the connection and its short window', () => {
  const f = fixture();
  const w = f.ctx;
  w.wrmBreakGlassReason = 'incident check';
  w.wrmBreakGlassConn = 5;
  w.wrmBreakGlassUntil = Date.now() + 60000;
  assert.equal(w.jitBreakGlassFor(5), 'incident check');
  assert.equal(w.jitBreakGlassFor(6), '');
  w.wrmBreakGlassUntil = Date.now() - 1;
  assert.equal(w.wrmAccessBreakGlassReason(), '');
  assert.equal(w.jitBreakGlassFor(5), '');
});

test('request dialog uses the connection defaults and submits conn_id, minutes, reason and ticket', async () => {
  const calls = [];
  const f = fixture(async (url, opts) => { calls.push({url, opts}); return {ok: true, json: async () => ({id: 1, pending: []})}; });
  f.ctx.openAccessRequest(5, () => {});
  assert.equal(f.get('ar-conn-id').value, '5');
  assert.equal(f.get('ar-minutes').value, '30');
  assert.equal(f.get('ar-minutes').max, '90');
  assert.equal(f.get('ar-bg-wrap').style.display, 'none');
  f.get('ar-reason').value = 'fix deployment';
  f.get('ar-ticket').value = 'CHG-9';
  await f.ctx.submitAccessRequest();
  const sent = calls.find(c => c.url === '/api/access/requests');
  assert.ok(sent, 'POST /api/access/requests called');
  assert.equal(sent.opts.method, 'POST');
  assert.deepEqual(JSON.parse(sent.opts.body), {conn_id: 5, minutes: 30, reason: 'fix deployment', ticket: 'CHG-9'});
  assert.equal(f.messages.at(-1)[0], 'jit_requested');
});

test('approvals inbox renders waiting requests with recent grants and decides them', async () => {
  const calls = [];
  const pending = [{
    id: 7, user_id: 12, username: 'alice-demo', conn_id: 5, connection: 'demo-web', host: '127.0.0.1:22',
    reason: 'deploy', ticket: 'CHG-1', minutes: 30, status: 'pending', requested_at: '2026-12-22T10:00:00Z',
    approvers: 'operators', scope_kind: 'connection', scope_value: '5',
    recent_grants: [{connection: 'demo-web', status: 'denied', requested_at: '2026-12-21T10:00:00Z'}],
  }];
  const f = fixture(async (url, opts) => {
    calls.push({url, opts});
    if (url === '/api/access/pending') return {ok: true, json: async () => ({pending})};
    if (url === '/api/access/requests/7/approve') return {ok: true, json: async () => ({})};
    return {ok: true, json: async () => ({})};
  });
  f.get('modal-access-inbox').classList.contains = () => true;
  await f.ctx.openAccessInbox();
  const body = f.get('access-inbox-body').innerHTML;
  assert.match(body, /demo-web/);
  assert.match(body, /alice-demo/);
  assert.match(body, /CHG-1/);
  assert.match(body, /denied/);
  await f.ctx.decideAccessRequest(7, 'approve');
  const decide = calls.find(c => c.url === '/api/access/requests/7/approve');
  assert.ok(decide, 'approve endpoint called');
  assert.equal(decide.opts.method, 'POST');
  assert.doesNotMatch(f.get('access-inbox-body').innerHTML, /alice-demo/);
});

test('active grants are rendered with a remaining-time countdown', async () => {
  const f = fixture(async () => ({ok: true, json: async () => ({grants: [{id: 3, conn_id: 5, connection: 'demo-web',
    expires_at: new Date(Date.now() + 60000).toISOString(), remaining_seconds: 60}]})}));
  const menu = f.get('tb-user-menu');
  menu.classList.contains = () => true;
  menu.querySelector = () => null;
  await f.ctx.renderAccessMenuGrants();
  assert.match(f.get('tbm-access-grants').innerHTML, /jit_active_grants/);
  assert.match(f.get('tbm-access-grants').innerHTML, /demo-web/);
  assert.match(f.get('tbm-access-grants').innerHTML, /jit_remaining/);
});
