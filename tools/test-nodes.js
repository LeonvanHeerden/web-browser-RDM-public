#!/usr/bin/env node
'use strict';
// Admin → Nodes: what the page says about every node, and what the overview takes from it.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const dir = path.join(__dirname, '..', 'remote-manager', 'static');
const source = fs.readFileSync(path.join(dir, 'nodes.js'), 'utf8');
const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');

function fixture(lang = 'en', admin = true) {
  const ctx = {LANGS: {en: {}, hr: {}}, currentUser: {is_admin: admin}, adminTab: 'nodes', document: {}, fmtTime: v => 'at ' + Math.round(typeof v === 'number' ? 1 : 0)};
  ctx.window = ctx;
  ctx.t = k => ctx.LANGS[lang][k] || k;
  vm.createContext(ctx);
  vm.runInContext(html.slice(html.indexOf('function esc(s)'), html.indexOf('function showToast(')), ctx);
  vm.runInContext(source, ctx);
  return ctx;
}

const LIVE = {terminals: 2, desktops: 1, ai_sessions: 0, tunnels: 4, rooms: 0};
const node = (name, state, more) => Object.assign({name, state, address: '10.0.0.1:8444', version: 'v14.57.0', age_s: 3, started_at: 1700000000, host: 'srv', os: 'linux/amd64', key: 'file', users: 7, leader: false}, more);
const card = (out, name) => out.split('data-node="').find(x => x.startsWith(name + '"')) || '';

test('one server: two sentences and the help, no list', () => {
  const f = fixture();
  const lite = f.wrmNodes.pageHTML({enabled: false, postgres: false, nodes: []}), pg = f.wrmNodes.pageHTML({enabled: false, postgres: true, nodes: []});
  assert.match(lite, /runs as one server/);
  assert.match(lite, /SQLite/);
  assert.doesNotMatch(pg, /SQLite/);
  assert.match(pg, /data-help/);
  assert.doesNotMatch(pg, /share-card/);
});

test('every node shows its state, and what is wrong with it', () => {
  const f = fixture();
  const view = {enabled: true, node: 'a', leader: 'a', nodes: [node('a', 'running', {leader: true, live: LIVE}), node('b', 'silent', {address: '10.0.0.2:8444', differs: ['WRM_LOCKDOWN', 'WRM_TRUSTED_PROXIES']}),
    node('c', 'gone'), node('d', 'stopped'), node('e', 'foreign'), node('g', 'running', {version: 'v14.57.1', live: LIVE})]};
  const out = f.wrmNodes.pageHTML(view);
  assert.match(card(out, 'a'), /serves you[\s\S]*leader[\s\S]*running/);
  assert.match(card(out, 'a'), /Users <b>7<\/b>/);
  assert.match(card(out, 'a'), /Terminals <b>2<\/b>[\s\S]*Desktops <b>1<\/b>[\s\S]*AI sessions <b>0<\/b>[\s\S]*Tunnels <b>4<\/b>/);
  assert.doesNotMatch(card(out, 'a'), /hint-box/);
  assert.match(card(out, 'b'), /node a cannot reach it at 10\.0\.0\.2:8444/);
  assert.match(card(out, 'b'), /WRM_LOCKDOWN, WRM_TRUSTED_PROXIES/);
  assert.doesNotMatch(card(out, 'b'), /Terminals/);
  assert.match(card(out, 'e'), /encryption key/);
  assert.match(card(out, 'g'), /Runs v14\.57\.1, the leader runs v14\.57\.0/);
  for (const [name, removable] of [['a', false], ['b', false], ['c', true], ['d', true], ['e', true], ['g', false]]) assert.equal(card(out, name).includes('data-remove'), removable, name);
  assert.ok(!fixture('en', false).wrmNodes.pageHTML(view).includes('data-remove'), 'an auditor removes nothing');
});

test('warnings about the whole installation', () => {
  const f = fixture();
  const page = nodes => f.wrmNodes.pageHTML({enabled: true, node: 'a', leader: (nodes.find(n => n.leader) || {}).name || '', nodes});
  assert.match(page([node('a', 'running', {live: LIVE}), node('b', 'running', {live: LIVE})]), /No node leads now/);
  assert.match(page([node('a', 'running', {leader: true, live: LIVE}), node('b', 'gone')]), /Only one node runs/);
  assert.doesNotMatch(page([node('a', 'running', {leader: true, live: LIVE}), node('b', 'running', {live: LIVE})]), /Only one node|No node leads/);
});

test('what a node or the database says is escaped', () => {
  const bad = '"><img src=x onerror=alert(1)>';
  const f = fixture();
  const out = f.wrmNodes.pageHTML({enabled: true, node: 'a', leader: '', nodes: ['foreign', 'gone', 'silent'].map(s => node(bad, s, {address: bad, host: bad, os: bad, key: bad, version: bad, differs: [bad]}))});
  assert.ok(!out.includes('<img'));
  for (const x of [f.wrmNodes.tag({node: bad}), f.wrmNodes.silent({nodes_silent: [bad]}), f.wrmNodes.overview({node: bad, nodes_running: 2})]) assert.ok(x && !x.includes('<img'), x);
});

test('the overview shows nodes only when there are several', () => {
  const f = fixture('hr');
  assert.equal(f.wrmNodes.tag({}) + f.wrmNodes.silent({}) + f.wrmNodes.overview({}), '');
  assert.match(f.wrmNodes.overview({node: 'node-1', nodes_running: 3}), /node-1 · radi: 3/);
  assert.match(f.wrmNodes.overview({node: 'node-1', nodes_running: 3}), /showAdminTab\('nodes'\)/);
  f.wrmSimpleMode = {allowsAdminTab: () => false};
  assert.doesNotMatch(f.wrmNodes.overview({node: 'node-1', nodes_running: 3}), /showAdminTab/);
});

test('both languages have the same texts and placeholders', () => {
  const {en, hr} = fixture().LANGS;
  assert.deepEqual(Object.keys(en).sort(), Object.keys(hr).sort());
  const marks = s => (s.match(/\{\w\}/g) || []).sort().join();
  for (const k of Object.keys(en)) assert.equal(marks(en[k]), marks(hr[k]), k);
});
