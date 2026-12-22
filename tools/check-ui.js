#!/usr/bin/env node
// Checks the embedded web UI (remote-manager/static/index.html):
//   - JavaScript syntax of the main inline script
//   - every translation key used by t('…') and data-i18n* exists in English and Croatian
//   - both languages have the same keys
//   - every setting on a policy page and every rule of a security level has its texts (keys from the Go files)
// Usage: node tools/check-ui.js [path/to/index.html]     (exit code 1 on problems)
const fs = require('fs');
const path = require('path');
const vm = require('vm');

const file = process.argv[2] || path.join(__dirname, '..', 'remote-manager', 'static', 'index.html');
const html = fs.readFileSync(file, 'utf8');
const scripts = [...html.matchAll(/<script(?![^>]*\bsrc=)[^>]*>([\s\S]*?)<\/script>/g)].map(m => m[1]);
if (!scripts.length) { console.error('no inline script found'); process.exit(1); }
let js = scripts.reduce((a, b) => (b.length > a.length ? b : a));

let problems = 0;
function fail(msg) { problems++; console.error(msg); }
try { new vm.Script(js, { filename: 'index.html <script>' }); }
catch (e) { console.error('JavaScript syntax error:', e.message); process.exit(1); }
// Scripts loaded on demand (static/git.js, static/ai.js, static/mcp.js): syntax, and their translations and keys are checked with the page.
for (const extra of ['git.js', 'ai.js', 'mcp.js', 'monitoring.js', 'git_client.js', 'layout.js', 'workboard.js', 'logviewer.js', 'addons.js', 'addon_health.js', 'bitwarden_runtime.js', 'lock.js', 'appearance.js', 'aichat.js', 'fileeditor.js', 'aisessions.js', 'ai_rail.js', 'activity_center.js', 'home.js', 'simple_mode.js', 'conn_diag.js', 'admin_diag.js', 'backups.js', 'chains.js', 'shareteam.js', 'importer.js', 'serial.js', 'serial_terminal.js', 'help.js', 'command_palette.js', 'storages.js']) {
  const f = path.join(path.dirname(file), extra);
  if (!fs.existsSync(f)) continue;
  const src = fs.readFileSync(f, 'utf8');
  try { new vm.Script(src, { filename: extra }); }
  catch (e) { console.error(`JavaScript syntax error in ${extra}:`, e.message); process.exit(1); }
  js += '\n' + src;
}

// Evaluate only the translation tables: the LANGS literal and the later Object.assign(LANGS.xx, {…}) blocks.
const start = js.indexOf('const LANGS = {');
const end = js.indexOf('function t(k)');
if (start < 0 || end < 0) { console.error('LANGS or t() not found'); process.exit(1); }
const ctx = { localStorage: { getItem() { return null; }, setItem() {} } };
vm.runInNewContext(js.slice(start, end).replace('const LANGS', 'var LANGS'), ctx);
const L = ctx.LANGS;
const re = /Object\.assign\(LANGS\.(en|hr), \{/g;
let m;
while ((m = re.exec(js))) {
  if (m.index < end) continue;
  let i = js.indexOf('{', m.index + 18), depth = 0, k = i;
  for (; k < js.length; k++) {
    const c = js[k];
    if (c === '{') depth++;
    else if (c === '}') { if (--depth === 0) break; }
    else if (c === '"' || c === "'" || c === '`') { const q = c; k++; while (js[k] !== q) { if (js[k] === '\\') k++; k++; } }
  }
  Object.assign(L[m[1]], vm.runInNewContext('(' + js.slice(i, k + 1) + ')'));
}

// The settings pages build their keys (t('p_' + key)), so the literal check above does not see
// them. The settings come from settings.go and security_level.go.
function checkSettingTexts() {
  const dir = path.join(path.dirname(file), '..');
  const go = Object.fromEntries(fs.readdirSync(dir).filter(f => f.endsWith('.go') && !f.endsWith('_test.go')).map(f => [f, fs.readFileSync(path.join(dir, f), 'utf8')]));
  if (!go['settings.go'] || !go['security_level.go']) return;
  const all = Object.values(go).join('\n');
  // the values of []string{"a", someConst}, or of a variable that holds such a list
  const values = src => src.split(',').map(v => v.trim()).filter(Boolean).map(v => {
    if (v[0] === '"') return JSON.parse(v);
    const m = all.match(new RegExp('\\b' + v + '\\s*=\\s*("[^"]*")'));
    if (!m) fail(`the value ${v} of a setting is not understood`);
    return m ? JSON.parse(m[1]) : v;
  });
  const enumOf = (list, name) => {
    if (name) list = (all.match(new RegExp('\\b' + name + '\\s*=\\s*\\[\\]string\\{([^}]*)\\}')) || [])[1];
    return list == null ? [] : values(list);
  };
  const specs = {};
  for (const s of go['settings.go'].matchAll(/^\t\{Key: "(\w+)", Default: .*?Kind: "(\w+)"(?:, Enum: (?:\[\]string\{([^}]*)\}|(\w+)))?/gm)) {
    specs[s[1]] = s[2] === 'enum' ? enumOf(s[3], s[4]) : [];
    if (s[2] === 'enum' && !specs[s[1]].length) fail(`the values of ${s[1]} are not understood`);
  }
  const rules = [...go['security_level.go'].matchAll(/^\t\{Key: "(\w+)"/gm)].map(r => r[1]);
  if (Object.keys(specs).length < 100 || rules.length < 20) fail('settings.go or security_level.go is not understood');

  // Which settings are on a page: everything handed to settingRowHTML.
  const shown = new Set(rules);
  const add = src => { for (const k of src.matchAll(/'(\w+)'/g)) if (specs[k[1]]) shown.add(k[1]); };
  let rows = 0;
  for (const c of js.matchAll(/(\[[^\][]*\]|\b\w+)\.map\(k => settingRowHTML\(|\bsettingRowHTML\((?=st\(|adminSettingsCache)([^\n]*)/g)) {
    rows++;
    if (c[2]) { add(c[2]); continue; }
    if (c[1] === 'keys') { add(js.slice(js.indexOf('const POLICY_GROUPS = {'), js.indexOf('\n};', js.indexOf('const POLICY_GROUPS = {')))); continue; }
    const list = c[1][0] === '[' ? c[1] : (js.match(new RegExp('const ' + c[1] + ' = (\\[[^\\]]*\\])')) || [])[1];
    if (list) add(list); else fail(`the settings in ${c[1]} are not understood`);
  }
  if (!rows || shown.size < 100) fail('no settings found on the pages');

  const missing = [];
  const need = k => { for (const lang of ['en', 'hr']) if (!(k in L[lang])) missing.push(lang + ':' + k); };
  for (const k of shown) {
    need('p_' + k);
    need('p_' + k + '_d');
    for (const v of specs[k] || []) need('po_' + k + '_' + v);
  }
  for (const k of rules) need('slr_' + k);
  if (missing.length) fail('settings without a text: ' + missing.join(' '));
}

const used = new Set();
for (const mm of js.matchAll(/\b(?:t|tf)\(\s*(['"])([a-zA-Z0-9_]+)\1\s*[,)]/g)) used.add(mm[2]);
for (const mm of html.matchAll(/data-i18n(?:-[a-z]+)?="([a-zA-Z0-9_]+)"/g)) used.add(mm[1]);
for (const lang of ['en', 'hr']) {
  const missing = [...used].filter(k => !(k in L[lang]));
  if (missing.length) { problems++; console.error(`missing in ${lang}: ${missing.join(' ')}`); }
}
checkSettingTexts();
const onlyEn = Object.keys(L.en).filter(k => !(k in L.hr));
const onlyHr = Object.keys(L.hr).filter(k => !(k in L.en));
if (onlyEn.length) { problems++; console.error('only in en: ' + onlyEn.join(' ')); }
if (onlyHr.length) { problems++; console.error('only in hr: ' + onlyHr.join(' ')); }
console.log(`UI check: ${(js.length / 1024).toFixed(0)} KB script, ${Object.keys(L.en).length} keys per language, ${used.size} used — ${problems ? 'PROBLEMS' : 'ok'}`);
process.exit(problems ? 1 : 0);
