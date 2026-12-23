#!/usr/bin/env node
'use strict';

// Drives a running WRM in Chromium at phone, tablet, laptop and desktop sizes and at
// browser zoom levels, and checks that the top bar never overlaps or overflows, that
// buttons keep their labels where there is room, and that the page has no console errors.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-ui-sizes.js
//
// Skips when WRM_URL is not set (CI runs it only where a test server is started).
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const sizes = [
  // name, width, height, mobile, deviceScaleFactor (browser zoom = CSS width shrinks, DSF grows)
  ['phone-small', 320, 640, true, 2],
  ['phone', 390, 844, true, 3],
  ['phone-landscape', 844, 390, true, 3],
  ['tablet-portrait', 768, 1024, true, 2],
  ['tablet', 820, 1180, true, 2],
  ['tablet-landscape', 1180, 820, true, 2],
  ['laptop', 1280, 800, false, 1],
  ['desktop-1100', 1100, 800, false, 1],
  ['desktop', 1920, 1080, false, 1],
  ['zoom-200', 960, 540, false, 2],
  ['zoom-150', 1280, 720, false, 1.5],
  ['zoom-67', 2880, 1620, false, 0.67],
];

test('top bar fits at every screen size and zoom', {skip: !url && 'WRM_URL not set'}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  try {
    for (const [name, width, height, mobile, dsf] of sizes) {
      const ctx = await browser.newContext({viewport: {width, height}, isMobile: mobile, hasTouch: mobile, deviceScaleFactor: dsf});
      const page = await ctx.newPage();
      const errors = [];
      page.on('pageerror', e => errors.push(e.message));
      await page.goto(url);
      await page.evaluate(async ([u, p]) => {
        await fetch('/api/auth/login', {method: 'POST', headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({username: u, password: p})});
      }, [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '']);
      await page.goto(url);
      await page.waitForSelector('#top-bar', {state: 'visible'});
      await page.waitForTimeout(800);
      const r = await page.evaluate(() => {
        const tb = document.getElementById('top-bar');
        const vis = el => { const s = getComputedStyle(el); const b = el.getBoundingClientRect(); return s.display !== 'none' && s.visibility !== 'hidden' && b.width > 0; };
        const items = [...tb.querySelectorAll('#top-bar > *, #auth-info > *, #tb-canvas-grp > *')].filter(e => e.id !== 'auth-info' && e.id !== 'tb-canvas-grp' && vis(e));
        const boxes = items.map(e => ({id: e.id || e.className, r: e.getBoundingClientRect()}));
        const overlaps = [];
        for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
          const a = boxes[i].r, b = boxes[j].r;
          if (a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1) overlaps.push(boxes[i].id + ' × ' + boxes[j].id);
        }
        const outside = boxes.filter(b => b.r.right > window.innerWidth + 1 || b.r.left < -1).map(b => b.id);
        const labelled = [...tb.querySelectorAll('.btn-top .lbl')].filter(vis).length;
        return {overlaps, outside, labelled, hscroll: document.documentElement.scrollWidth > window.innerWidth + 1};
      });
      assert.deepEqual(r.overlaps, [], `${name}: top bar items overlap`);
      assert.deepEqual(r.outside, [], `${name}: top bar items outside the screen`);
      assert.equal(r.hscroll, false, `${name}: page scrolls sideways`);
      if (width >= 1280) assert.ok(r.labelled >= 3, `${name}: top bar buttons lost their labels (${r.labelled} shown)`);
      assert.deepEqual(errors, [], `${name}: page errors`);
      await ctx.close();
    }
  } finally {
    await browser.close();
  }
});

test('dialogs minimise to a chip and toasts are grouped', {skip: !url && 'WRM_URL not set'}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  try {
    const page = await browser.newPage({viewport: {width: 1400, height: 900}});
    const errors = [];
    page.on('pageerror', e => errors.push(e.message));
    await page.goto(url);
    await page.evaluate(async ([u, p]) => {
      await fetch('/api/auth/login', {method: 'POST', headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({username: u, password: p})});
    }, [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '']);
    await page.goto(url);
    await page.waitForSelector('#top-bar', {state: 'visible'});
    await page.evaluate(() => openSettings());
    await page.click('.wm-min-btn');
    const count = () => page.evaluate(() => [document.querySelectorAll('.modal-overlay.open').length, document.querySelectorAll('#wm-tray .wm-chip').length]);
    assert.deepEqual(await count(), [0, 1], 'minimised dialog leaves a chip');
    await page.click('.wm-chip-open');
    await page.waitForTimeout(100);
    assert.deepEqual(await count(), [1, 0], 'the chip opens the dialog again');
    await page.click('.wm-min-btn');
    await page.evaluate(() => openSettings());
    await page.waitForTimeout(100);
    assert.deepEqual(await count(), [1, 0], 'opening the dialog from the menu removes its chip');
    const toasts = await page.evaluate(() => {
      for (let i = 0; i < 3; i++) showToast('same', 'error', 20000);
      for (let i = 1; i <= 6; i++) showToast('server ' + i, 'error', 20000);
      const box = document.getElementById('toast-container');
      return {n: box.querySelectorAll('.toast').length, group: !!box.querySelector('.toast-group'), same: box.textContent.includes('×3')};
    });
    assert.deepEqual(toasts, {n: 5, group: true, same: true});
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
});

async function signedIn(browser, opts) {
  const ctx = await browser.newContext(opts);
  const page = await ctx.newPage();
  page.errors = [];
  page.on('pageerror', e => page.errors.push(e.message));
  await page.goto(url);
  await page.evaluate(async ([u, p]) => {
    localStorage.setItem('wrm_ui_mode', 'advanced');
    await fetch('/api/auth/login', {method: 'POST', headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({username: u, password: p})});
  }, [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '']);
  await page.goto(url);
  await page.waitForSelector('#top-bar', {state: 'visible'});
  await page.waitForTimeout(600);
  return page;
}

test('admin pages fit a phone', {skip: !url && 'WRM_URL not set'}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  try {
    const page = await signedIn(browser, {viewport: {width: 390, height: 844}, isMobile: true, hasTouch: true});
    await page.evaluate(() => openAdminPanel());
    // the keys of the SSH CA page come from here, so the test needs none on the server
    await page.route('**/api/admin/ssh-ca', r => r.fulfill({json: {
      keys: ['active', 'trusted'].map((state, i) => ({id: i + 1, state, fingerprint: 'SHA256:' + 'x'.repeat(43), public_key: 'ssh-ed25519 ' + 'A'.repeat(68) + ' wrm-ca', created_at: '2026-01-02T03:04:05Z', issued: 7})),
      connections: [{id: 1, name: 'db-1', host: 'server-with-a-long-name.example.com', username: 'root', auth_method: 'PASSWORD', owner: 'admin'}],
    }}));
    for (const tab of ['policies', 'sshca']) {
      await page.evaluate(x => showAdminTab(x), tab);
      await page.waitForFunction(() => document.querySelectorAll('#admin-body .setting-row').length > 3);
      const wide = await page.evaluate(() => {
        const body = document.getElementById('admin-body'), right = body.getBoundingClientRect().right + 1;
        const out = [...body.querySelectorAll('input, select, button, td')].filter(e => e.offsetParent && e.getBoundingClientRect().right > right).map(e => e.className + ' ' + e.textContent.trim().slice(0, 30));
        return body.scrollWidth > body.clientWidth + 1 ? [...out, `scrolls ${body.scrollWidth} > ${body.clientWidth}`] : out;
      });
      assert.deepEqual(wide, [], `${tab}: beyond the right edge`);
    }
    assert.equal(await page.locator('#admin-body .stack-table tbody tr').count(), 3, 'two keys and a connection');
    assert.deepEqual(page.errors, []);
  } finally {
    await browser.close();
  }
});

test('the name of a connection wins over its address, and the window bar over no field', {skip: !url && 'WRM_URL not set'}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  try {
    const page = await signedIn(browser, {viewport: {width: 1440, height: 900}});
    const tree = await page.evaluate(() => {
      const box = document.createElement('div');
      box.style.width = '227px';
      const row = more => {
        const c = Object.assign({id: 1, name: 'web-front-01', host: '192.0.2.10', protocol: 'SSH', username: 'root', tags: ['env:prod'], jit_protected: true}, more);
        box.replaceChildren(makeConnItem(c));
        return ['.conn-name', '.conn-host'].map(s => { const e = box.querySelector(s); return {cut: e.scrollWidth - e.clientWidth, width: e.clientWidth}; });
      };
      document.body.appendChild(box);
      const r = [{}, {has_notes: true}, {has_notes: true, route: 'x'}, {has_notes: true, route: 'x', tunnels: 1, name: 'db-1'}].map(row);
      box.remove();
      return r;
    });
    for (const [i, [name, host]] of tree.entries()) assert.ok(name.cut <= 1 || host.width === 0, `row ${i}: the name is cut while the address has room: ${JSON.stringify([name, host])}`);
    assert.ok(tree[0][0].cut <= 1 && tree[3][0].cut <= 1, `room for the name: ${JSON.stringify(tree)}`);

    await page.evaluate(() => openConnModal(null));
    for (const height of [900, 640]) {
      await page.setViewportSize({width: 1440, height});
      await page.waitForTimeout(500);
      const r = await page.evaluate(() => ({dialog: document.querySelector('#modal-conn .modal').getBoundingClientRect().top, bar: document.querySelector('.wm-bar').getBoundingClientRect().bottom}));
      assert.ok(r.bar <= r.dialog, `${height} px high: the window bar lies over the dialog: ${JSON.stringify(r)}`);
    }
    assert.deepEqual(page.errors, []);
  } finally {
    await browser.close();
  }
});
