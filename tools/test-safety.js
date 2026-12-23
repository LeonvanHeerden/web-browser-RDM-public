#!/usr/bin/env node
'use strict';

// Drives "Copies and location" (static/safety.js) in Chromium: the notice after an upgrade with
// the move into Program Files, the recovery file, and the checkbox in the update dialog. The
// answers of a Windows computer are made up here; the recovery file comes from the server.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-safety.js
//
// SHOTS=<folder> also saves pictures. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.SHOTS;
const move = {mode: 'service', exe_from: 'C:\\Tools\\wrm\\wrm-pro.exe', exe_to: 'C:\\Program Files\\WRM\\wrm-pro.exe', data_from: 'C:\\Tools\\wrm', data_to: 'C:\\ProgramData\\WRM'};
const upgrade = {at: '2026-12-23T20:00:00Z', from: 'v14.58.0', to: 'v14.59.0', dir: 'C:\\Tools\\wrm\\remote_manager.db.copies\\20261223-200000_v14.58.0_to_v14.59.0', with_key: true};

test('copies and location', {skip: !url && 'WRM_URL not set'}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  try {
    for (const [lang, width, height] of [['en', 1280, 800], ['hr', 390, 844], ['hr', 1920, 1080]]) {
      const ctx = await browser.newContext({viewport: {width, height}, acceptDownloads: true});
      const page = await ctx.newPage();
      const errors = [];
      page.on('pageerror', e => errors.push(e.message));
      page.on('console', m => { if (m.type() === 'error') errors.push(m.text()); });
      const shot = name => shots && page.screenshot({path: `${shots}/${lang}-${width}-${name}.png`});
      const fits = async sel => {
        const r = await page.evaluate(s => {
          const m = document.querySelector(s), b = m.getBoundingClientRect();
          return {inside: b.left >= -1 && b.right <= innerWidth + 1 && b.top >= -1 && b.bottom <= innerHeight + 1, wide: m.scrollWidth - m.clientWidth};
        }, sel);
        assert.ok(r.inside && r.wide <= 1, `${sel} at ${width}: ${JSON.stringify(r)}`);
      };
      await page.goto(url);
      await page.evaluate(async ([u, p, l]) => {
        const h = {'Content-Type': 'application/json', 'X-WRM-Request': '1'};
        await fetch('/api/auth/login', {method: 'POST', headers: h, body: JSON.stringify({username: u, password: p})});
        await fetch('/api/auth/step-up', {method: 'POST', headers: h, body: JSON.stringify({password: p})});
        localStorage.setItem('wrm_lang', l);
      }, [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '', lang]);

      errors.length = 0; // the sign-in page itself asks who is signed in: 401
      let state = {move, upgrade, recovery: {}, old: null, never: false}, posted = [];
      const windows = async route => {
        const what = new URL(route.request().url()).pathname.split('/').pop();
        if (what !== 'safety') posted.push(what);
        if (what === 'never') state = {...state, never: true};
        await route.fulfill({status: what === 'move' ? 202 : 200, contentType: 'application/json', body: JSON.stringify(state)});
      };
      await page.route('**/api/admin/safety**', windows);
      await page.goto(url);
      await page.waitForSelector('#modal-safety .sf-item');
      await page.waitForTimeout(500);
      await shot('notice');
      await fits('#modal-safety .modal');
      const text = await page.textContent('#modal-safety');
      for (const want of [move.exe_to, move.data_to, upgrade.dir]) assert.ok(text.includes(want), want);

      // The recovery file, from the real server.
      await page.click('[data-sf=recovery]');
      assert.equal(await page.isDisabled('#sf-pw-get'), true);
      assert.match(await page.textContent('#sf-pw'), /^[a-km-z2-9]{5}(-[a-km-z2-9]{5}){4}$/);
      await page.waitForTimeout(400);
      await shot('recovery');
      await fits('#modal-recovery .modal');
      await page.check('#sf-pw-ok');
      const [file] = await Promise.all([page.waitForEvent('download', {timeout: 60000}), page.click('#sf-pw-get')]);
      assert.match(file.suggestedFilename(), /\.wrmbak\.age$/);
      assert.ok(fs.readFileSync(await file.path()).subarray(0, 21).equals(Buffer.from('age-encryption.org/v1')));
      await page.waitForSelector('#modal-recovery', {state: 'detached'});

      await page.click('[data-sf=never]');
      await page.waitForSelector('[data-sf=move]', {state: 'detached'});
      assert.deepEqual(posted, ['never']);
      await page.click('#sf-later');

      // Old files after a move, and a move that did not work, in Admin → Backups' own part.
      state = {upgrade: {...upgrade, error: 'disk full'}, recovery: {at: upgrade.at, by: 'admin', current: true},
        old: {from: move.data_from, to: move.data_to, files: ['remote_manager.db', 'remote_manager.db.key', 'recordings'].map(n => move.data_from + '\\' + n)}};
      await page.evaluate(() => { localStorage.removeItem('wrm-safety-later'); return wrmSafety.start(); });
      await page.waitForSelector('[data-sf=old]');
      await page.waitForTimeout(400);
      await shot('old');
      await fits('#modal-safety .modal');
      state = {move: {...move, mode: 'program', blocked: 'local_only'}, move_error: 'access denied', recovery: {blocked: 'policy'}, upgrade: null};
      await page.evaluate(() => { localStorage.removeItem('wrm-safety-later'); const b = document.createElement('div'); b.id = 'sf-test'; document.getElementById('modal-safety').remove(); document.body.appendChild(b); return wrmSafety.mount(b); });
      assert.equal(await page.locator('#sf-test [data-sf=move]').count(), 0);
      assert.ok((await page.textContent('#sf-test')).includes('access denied'));

      // The update dialog offers the move along with the new version.
      await page.evaluate(() => document.getElementById('sf-test').remove());
      let applied = null;
      await page.route('**/api/update**', async route => {
        const what = new URL(route.request().url()).pathname.split('/').pop();
        if (what === 'apply') applied = route.request().postDataJSON();
        await route.fulfill({contentType: 'application/json', body: JSON.stringify({current: 'v14.59.0', latest: 'v14.60.0', available: true, can_update: true, check_enabled: true, signature_keys: 1, service: 'windows', move, progress: {state: 'idle'}})});
      });
      await page.evaluate(() => openUpdateModal());
      await page.waitForSelector('#upd-move');
      assert.equal(await page.isChecked('#upd-move'), true);
      await page.waitForTimeout(400);
      await shot('update');
      await fits('#modal-update .modal');
      page.evaluate(() => updPost('apply', {version: updState.latest, move: !!updState.move && updMove}));
      await page.waitForResponse(r => r.url().endsWith('/api/update/apply'));
      assert.deepEqual(applied, {version: 'v14.60.0', move: true});
      await page.evaluate(() => closeUpdateModal());

      // Admin → Backups with the server's own answer.
      await page.unroute('**/api/admin/safety**');
      await page.evaluate(() => { adminTab = 'backups'; openAdminPanel(); });
      await page.waitForSelector('#bk-safety .sf-item');
      await page.waitForTimeout(400);
      await shot('backups');
      assert.deepEqual(errors, [], `${lang} ${width}`);
      await ctx.close();
    }
  } finally {
    await browser.close();
  }
});
