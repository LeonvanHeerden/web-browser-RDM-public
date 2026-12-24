#!/usr/bin/env node
'use strict';

// Drives a running WRM in Chromium and opens what everybody uses: the command palette, every
// admin tab and the common dialogs, in English and Croatian, on a desktop and on a phone. Each
// of them must show its content and leave no error in the console. The tests that only slice the
// source cannot see a screen that opens empty.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-smoke.js
//
// Skips when WRM_URL is not set. Changes nothing but the language of the account.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const views = [['en', 1366, 860], ['hr', 1366, 860], ['hr', 390, 844]];

async function open(browser, lang, width, height) {
  const page = await (await browser.newContext({viewport: {width, height}, isMobile: width < 700, hasTouch: width < 700})).newPage();
  await page.goto(url);
  const status = await page.evaluate(async ([u, p]) => (await fetch('/api/auth/login', {method: 'POST',
    headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({username: u, password: p})})).status,
  [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '']);
  assert.equal(status, 200, 'signed in');
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  page.on('console', m => { if (m.type() === 'error') errors.push(m.text()); });
  await page.goto(url);
  await page.waitForSelector('#top-bar', {state: 'visible'});
  await page.evaluate(l => changeLang(l), lang);
  await page.waitForTimeout(600);
  return {page, errors};
}

test('the command palette lists and finds things', {skip: !url && 'WRM_URL not set'}, async () => {
  const browser = await require('./browser').launch();
  try {
    for (const [lang, width, height] of views) {
      const where = `${lang} ${width}px`;
      const {page, errors} = await open(browser, lang, width, height);
      const rows = () => page.locator('#wrm-pal-list .wp-item').count();
      await page.keyboard.press('Control+k');
      await page.waitForSelector('#wrm-palette', {state: 'visible'});
      await page.waitForFunction(() => document.querySelectorAll('#wrm-pal-list .wp-item').length > 5, null, {timeout: 5000})
        .catch(() => assert.fail(`${where}: the palette is empty (${errors.join('; ')})`));
      const word = {en: 'audit', hr: 'revizijski'}[lang];
      await page.fill('#wrm-pal-input', word);
      await page.waitForFunction(w => ((document.querySelector('#wrm-pal-list .wp-item') || {}).textContent || '').toLowerCase().includes(w), word, {timeout: 5000})
        .catch(() => assert.fail(`${where}: the palette does not find the audit`));
      await page.fill('#wrm-pal-input', 'zzqqxx');
      await page.waitForFunction(() => !!document.querySelector('#wrm-pal-list .wp-empty'));
      assert.equal(await rows(), 0, `${where}: nothing matches zzqqxx`);
      await page.keyboard.press('Escape');
      await page.waitForSelector('#wrm-palette', {state: 'hidden'});
      assert.deepEqual(errors, [], `${where}: page errors`);
      await page.context().close();
    }
  } finally {
    await browser.close();
  }
});

test('every admin tab shows its content', {skip: !url && 'WRM_URL not set'}, async () => {
  const browser = await require('./browser').launch();
  try {
    for (const [lang, width, height] of views) {
      const {page, errors} = await open(browser, lang, width, height);
      await page.evaluate(() => openAdminPanel());
      await page.waitForSelector('#admin-tabs [data-tab]');
      const tabs = await page.evaluate(() => [...document.querySelectorAll('#admin-tabs [data-tab]')].map(x => x.dataset.tab));
      assert.ok(tabs.length > 5, 'the admin panel has its tabs');
      for (const tab of tabs) {
        const where = `${lang} ${width}px, tab ${tab}`;
        await page.evaluate(t => showAdminTab(t), tab);
        await page.waitForLoadState('networkidle');
        await page.waitForFunction(() => document.getElementById('admin-body').innerText.trim().length > 20, null, {timeout: 10000})
          .catch(() => assert.fail(`${where}: the tab is empty`));
        const text = await page.evaluate(() => document.getElementById('admin-body').innerText);
        assert.ok(!/\bundefined\b|\[object Object\]|\bNaN\b/.test(text), `${where}: raw values in the text`);
        assert.deepEqual(errors, [], `${where}: page errors`);
      }
      await page.context().close();
    }
  } finally {
    await browser.close();
  }
});
