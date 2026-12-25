#!/usr/bin/env node
'use strict';

// Issue #209 in a real browser: the Share dialog lists folders and connections as one tree.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-share-picker.js
//
// Creates its own folders, connections and share and removes them. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.WRM_SHOTS; // a directory: keeps a screenshot of each step

test('share dialog: folders and connections as a tree', {skip: !url && 'WRM_URL not set', timeout: 60000}, async () => {
  const browser = await require('./browser').launch();
  const errors = [], made = [];
  const page = await (await browser.newContext({viewport: {width: 1280, height: 900}})).newPage();
  page.setDefaultTimeout(10000);
  page.on('pageerror', e => errors.push(e.message));
  page.on('console', m => { if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) errors.push(m.text()); });
  const call = (method, path, body) => page.evaluate(async ([m, p, b]) => {
    const r = await fetch(p, {method: m, headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
    const text = await r.text();
    if (!r.ok) throw new Error(m + ' ' + p + ': ' + r.status + ' ' + text);
    try { return JSON.parse(text); } catch (e) { return text; }
  }, [method, path, body]);
  const shot = async n => { if (shots) await page.screenshot({path: `${shots}/${n}.png`}); };
  const tag = 'zz' + Date.now().toString(36);
  try {
    await page.addInitScript(() => localStorage.setItem('wrm-safety-later', String(Date.now())));
    await page.goto(url);
    await call('POST', '/api/auth/login', {username: process.env.WRM_USER || 'admin', password: process.env.WRM_PASS || ''});
    const folder = async (name, parent) => { const f = await call('POST', '/api/folders', {name, parent_id: parent || null}); made.unshift('/api/folders/' + f.id); return f.id; };
    const conn = async (name, folder_id) => { const c = await call('POST', '/api/connections', {name: tag + name, host: '192.0.2.2:22', folder_id, protocol: 'SSH', username: 'demo', auth_method: 'PASSWORD', password: 'x', monitor: false}); made.unshift('/api/connections/' + c.id); return c.id; };
    // Made in another order than shown; the first name has markup, which must stay text.
    const site = await folder(tag + ' <b>site</b>'), racks = await folder('racks', site), other = await folder(tag + ' other');
    const loose = await conn('-loose', null), web10 = await conn('-web10', racks), web2 = await conn('-web2', racks), gw = await conn('-gw', site);
    await page.goto(url);
    await page.waitForFunction(id => typeof conns !== 'undefined' && conns.some(c => c.id === id), loose);

    const mine = new Set(['f' + site, 'f' + racks, 'f' + other, 'c' + web10, 'c' + web2, 'c' + gw, 'c' + loose]);
    const rows = async () => (await page.$$eval('#share-conn-list input', els => els.map(e => ({
      key: e.dataset.key, on: e.checked, off: e.disabled, x: Math.round(e.getBoundingClientRect().left)})))).filter(r => mine.has(r.key));
    const keys = async () => (await rows()).map(r => r.key).join(' ');
    const row = async key => (await rows()).find(r => r.key === key);
    const fold = id => page.click(`#share-conn-list [data-key="o${id}"]`);
    const tick = key => page.click(`#share-conn-list input[data-key="${key}"]`);

    await page.evaluate(() => openShareModal({}));
    await page.waitForSelector('#modal-share.open');
    assert.equal(await keys(), `f${site} f${other} c${loose}`, 'folders start closed, connections without a folder come last');
    await fold(site); await fold(racks);
    const list = (await keys()).split(' '), at = list.indexOf('f' + site);
    assert.deepEqual(list.slice(at, at + 5), ['f' + site, 'f' + racks, 'c' + web2, 'c' + web10, 'c' + gw], 'each folder holds its own content, sorted');
    assert.ok((await row('f' + site)).x < (await row('f' + racks)).x && (await row('f' + racks)).x < (await row('c' + web2)).x, 'deeper rows are indented');
    assert.equal(await page.$eval(`#share-conn-list input[data-key="f${site}"] ~ .share-name`, e => e.children.length), 0, 'names are text, not markup');
    await shot('1-open');

    // A whole folder covers everything below it, also the folders.
    await tick('f' + site);
    for (const k of ['f' + racks, 'c' + web2, 'c' + gw]) assert.deepEqual([(await row(k)).on, (await row(k)).off], [true, true], k + ' is covered');
    assert.equal(await page.evaluate(() => document.activeElement.dataset.key), 'f' + site, 'the keyboard stays on the checkbox');
    assert.equal(await page.evaluate(() => shareConnCount()), 3);
    await shot('2-covered');
    await tick('f' + site);
    assert.deepEqual([(await row('f' + racks)).on, (await row('c' + web2)).on], [false, false]);

    // Something chosen in a closed folder shows on the folder, also when the subfolder is empty.
    const partly = key => page.$eval(`#share-conn-list input[data-key="${key}"]`, e => e.indeterminate);
    assert.equal(await partly('f' + site), false);
    await tick('f' + racks);
    await fold(site);
    assert.deepEqual([await partly('f' + site), (await row('f' + site)).on], [true, false], 'a closed folder shows that something in it is chosen');
    await fold(site);
    await tick('f' + racks);
    assert.equal(await partly('f' + site), false);

    // One connection deep in the tree: saved, and shown again when the share is edited.
    await tick('c' + web10);
    await page.fill('#share-name', tag + ' share');
    await page.evaluate(() => setShareMode('users'));
    await page.click('#share-submit-btn');
    await page.waitForFunction(async n => (await (await fetch('/api/shares')).json()).some(s => s.name === n), tag + ' share');
    const share = (await call('GET', '/api/shares')).find(s => s.name === tag + ' share');
    made.unshift('/api/shares/' + share.id);
    assert.deepEqual([share.connection_ids, share.folder_ids], [[web10], []]);
    await page.evaluate(() => document.querySelectorAll('.modal-overlay.open').forEach(m => m.classList.remove('open')));
    await page.evaluate(s => openShareModal({share: s}), share);
    assert.equal((await row('c' + web10)).on, true, 'the folders above a chosen connection are open');
    assert.equal((await row('c' + web2)).on, false);

    // The dialog follows the lists; Escape asks before ticked boxes are lost.
    await call('PUT', '/api/connections/' + web2, {...await page.evaluate(id => conns.find(c => c.id === id), web2), name: tag + '-web3'});
    await page.evaluate(() => loadData());
    assert.match(await page.textContent('#share-conn-list'), new RegExp(tag + '-web3'));
    await tick('c' + web2);
    assert.equal(await page.evaluate(() => wrmDrafts.changed(document.getElementById('modal-share'))), true);
    await tick('c' + web2);

    // Keyboard and phone.
    await page.focus(`#share-conn-list [data-key="o${racks}"]`);
    await page.keyboard.press('Enter');
    assert.equal(await row('c' + web10), undefined, 'Enter closes the folder');
    await page.keyboard.press('Enter');
    assert.ok(await row('c' + web10), 'and opens it again');
    await page.setViewportSize({width: 390, height: 800});
    assert.ok(await page.$eval('#share-conn-list', e => e.scrollWidth <= e.clientWidth), 'no sideways scrolling on a phone');
    assert.ok(await page.$eval(`#share-conn-list input[data-key="f${racks}"] ~ .share-name`, e => e.scrollWidth <= e.clientWidth), 'the name is whole, the note gives way');
    await page.evaluate(() => openShareModal({}));
    assert.equal(await page.evaluate(() => wrmDrafts.changed(document.getElementById('modal-share'))), false, 'a new dialog has nothing to lose');
    await shot('3-phone');
    assert.deepEqual(errors, []);
  } finally {
    for (const p of made) await call('DELETE', p).catch(() => {});
    await browser.close();
  }
});
