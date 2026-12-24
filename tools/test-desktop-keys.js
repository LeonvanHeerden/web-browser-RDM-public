#!/usr/bin/env node
'use strict';
// Unit tests for the keyboard of the remote desktop: AltGr and the letters of a VNC server.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const {test} = require('node:test');
const html = fs.readFileSync(path.join(__dirname, '..', 'remote-manager', 'static', 'index.html'), 'utf8');
const between = (from, to) => { const i = html.indexOf(from); assert.ok(i > 0, from); return html.slice(i, html.indexOf(to, i) + to.length); };

const ALTGR = 0xFE03, F4 = 0xFFC1, SHIFT = 0xFFE1;
const {deskAltGr, VNC_KEYSYMS} = vm.runInNewContext(between('const VNC_KEYSYMS = {', '};') + between('function deskAltGr(kb) {', '\n}\n') + ';({deskAltGr, VNC_KEYSYMS})');
// typed sends key events (a keysym, negative when it is released) and returns what the server gets.
function typed(events, modifiers) {
  const send = deskAltGr({modifiers: Object.assign({alt: false, ctrl: false}, modifiers)});
  return events.flatMap(k => send(k > 0 ? 1 : 0, Math.abs(k))).map(([pressed, k]) => (pressed ? k : -k));
}
const at = '@'.charCodeAt(0), euro = 0x10020AC, f = 'f'.charCodeAt(0);

test('a character made with AltGr arrives without AltGr', () => {
  assert.deepEqual(typed([ALTGR, at, -at, euro, -euro, -ALTGR]), [at, -at, euro, -euro]);
  assert.deepEqual(typed([ALTGR, SHIFT, at, -at, -SHIFT, -ALTGR]), [SHIFT, at, -at, -SHIFT]);
  assert.deepEqual(typed([ALTGR, at, -at, -ALTGR], {alt: true, ctrl: true}), [at, -at], 'Windows holds Ctrl and Alt with AltGr');
});

test('AltGr reaches the server with a key that is no character, and as a plain right Alt', () => {
  assert.deepEqual(typed([ALTGR, F4, -F4, -ALTGR]), [ALTGR, F4, -F4, -ALTGR]);
  assert.deepEqual(typed([ALTGR, f, -f, -ALTGR], {alt: true}), [ALTGR, f, -f, -ALTGR]);
  assert.deepEqual(typed([ALTGR, -ALTGR, f, -f]), [f, -f], 'AltGr alone does nothing');
});

test('Croatian letters go to a VNC server under their X11 names', () => {
  for (const ch of 'čćšđžČĆŠĐŽ') assert.ok(VNC_KEYSYMS[0x1000000 + ch.codePointAt(0)] < 0x1FF, ch);
  assert.equal(Object.keys(VNC_KEYSYMS).length, 10);
});
