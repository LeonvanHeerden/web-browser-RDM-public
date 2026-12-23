#!/usr/bin/env node
'use strict';
// The help panel shows the steps of an article with the numbers they have in the article, also
// when sub-points, code or a paragraph stand between two steps.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const wrm = path.join(__dirname, '..', 'remote-manager');

const el = () => ({appendChild() {}, style: {}, addEventListener() {}, setAttribute() {}});
const ctx = {LANGS: {en: {}, hr: {}}, document: Object.assign(el(), {getElementById: () => null, createElement: el, head: el(), body: el()}), addEventListener() {}, localStorage: {getItem: () => null}};
ctx.window = ctx;
ctx.t = k => k;
vm.createContext(ctx);
const html = fs.readFileSync(path.join(wrm, 'static', 'index.html'), 'utf8');
vm.runInContext(html.slice(html.indexOf('function esc(s)'), html.indexOf('function showToast(')), ctx);
vm.runInContext(fs.readFileSync(path.join(wrm, 'static', 'help.js'), 'utf8') + '\nthis.wrmHelp = wrmHelp;', ctx);

// shown returns the number a browser puts in front of every step.
function shown(out) {
  const numbers = [];
  for (const [, start, items] of out.matchAll(/<ol(?: start="(\d+)")?>(.*?)<\/ol>/gs)) {
    for (let i = 0, n = items.split('<li>').length - 1; i < n; i++) numbers.push(Number(start || 1) + i);
  }
  return numbers;
}

test('steps go on counting after sub-points, code and paragraphs', () => {
  const out = ctx.wrmHelp.mdHTML('1. one\n2. two\n   - a\n   - b\n3. three\n\n```\ncode\n```\n4. four\n\ntext\n\n1. a new list');
  assert.deepEqual(shown(out), [1, 2, 3, 4, 1]);
});

for (const lang of ['en', 'hr']) {
  test(`every help article (${lang}) keeps the numbers of its steps`, () => {
    const dir = path.join(wrm, 'help', lang);
    let steps = 0;
    for (const f of fs.readdirSync(dir)) {
      const src = fs.readFileSync(path.join(dir, f), 'utf8').replace(/^---\n[\s\S]*?\n---\n/, '');
      const written = [...src.replace(/```[\s\S]*?```/g, '').matchAll(/^\s*(\d+)[.)]\s/gm)].map(m => Number(m[1]));
      steps += written.length;
      assert.deepEqual(shown(ctx.wrmHelp.mdHTML(src)), written, f);
    }
    assert.ok(steps > 50, 'the articles have steps');
  });
}
