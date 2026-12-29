#!/usr/bin/env node
'use strict';

// Drives a running WRM in Chromium: a real mouse double-click on a connection in the tree
// opens it in a window (the first click re-renders the tree, so the browser's own dblclick
// never reaches the item), a single click opens nothing, and Ctrl+click still selects.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-conn-dblclick.js
//
// Skips when WRM_URL is not set. Creates the connection demo-dblclick and deletes it.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;

test('double-click on a connection opens it', {skip: !url && 'WRM_URL not set'}, async () => {
  const browser = await require('./browser').launch();
  let id = 0;
  const page = await (await browser.newContext({viewport: {width: 1280, height: 800}})).newPage();
  const api = (path, body, method) => page.evaluate(async ([p, b, m]) => {
    const r = await fetch(p, {method: m || (b ? 'POST' : 'GET'), headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
    return r.ok ? r.json().catch(() => ({})) : null;
  }, [path, body, method]);
  try {
    const errors = [];
    page.on('pageerror', e => errors.push(e.message));
    await page.goto(url);
    await api('/api/auth/login', {username: process.env.WRM_USER || 'admin', password: process.env.WRM_PASS || ''});
    const c = await api('/api/connections', {name: 'demo-dblclick', protocol: 'SSH', host: '192.0.2.1', username: 'root', auth_method: 'PASSWORD'});
    assert.ok(c && c.id, 'connection created');
    id = c.id;
    await page.goto(url);
    const item = page.locator('.conn-item', {hasText: 'demo-dblclick'}).first();
    await item.waitFor();
    const opened = () => page.evaluate(cid => winObjects.filter(w => w.connId === cid).length, id);
    // The tree is rebuilt several times while the page loads and after every change of the
    // selection or of the open windows, and a rebuild can move the row (the bulk-actions bar
    // replaces the standard one when a row is selected, and "Recent" gets a new row). So the
    // point is measured again before each click, and a row that is being rebuilt has no box
    // for a moment: wait for it instead of reading null.
    const rowPoint = async () => {
      for (let i = 0; i < 100; i++) {
        const box = await item.boundingBox();
        if (box) return {x: box.x + 30, y: box.y + box.height / 2};
        await page.waitForTimeout(50);
      }
      throw new Error('the connection row has no box');
    };

    // Real double-click as the first action on the page (two mouse clicks, the first one
    // re-renders the tree).
    let p = await rowPoint();
    await page.mouse.dblclick(p.x, p.y);
    await page.waitForFunction(cid => winObjects.some(w => w.connId === cid), id);
    assert.equal(await opened(), 1, 'double-click opens exactly one window');
    // Ctrl+click selects, a plain single click clears the selection and opens nothing.
    await page.keyboard.down('Control');
    p = await rowPoint();
    await page.mouse.click(p.x, p.y);
    await page.keyboard.up('Control');
    // an opened connection is listed under Recent too, so it may be marked in two places
    assert.ok(await page.locator('.conn-item.selected', {hasText: 'demo-dblclick'}).count() >= 1, 'ctrl+click selects');
    await page.waitForTimeout(600);
    p = await rowPoint();
    await page.mouse.click(p.x, p.y);
    await page.waitForTimeout(600);
    assert.equal(await page.locator('.conn-item.selected').count(), 0, 'click clears the selection');
    assert.equal(await opened(), 1, 'single click opens nothing more');

    assert.deepEqual(errors, []);
  } finally {
    if (id) await api('/api/connections/' + id, null, 'DELETE').catch(() => {});
    await browser.close();
  }
});
