#!/usr/bin/env node
'use strict';

// The first-run screen in a real browser when creating the administrator ends with an error:
// either the form can be sent again, or the page offers the sign-in because the account exists.
//
//   WRM_URL=http://localhost:8780 node --test tools/test-first-run.js
//
// The answers about accounts are made up in the browser, nothing is stored. Skips without WRM_URL.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.WRM_SHOTS;

test('first run: an error while the administrator is created', {skip: !url && 'WRM_URL not set', timeout: 60000}, async () => {
  const browser = await require('./browser').launch();
  const errors = [];
  try {
    for (const [name, lang, answer, existsThen, want] of [
      ['nothing stored', 'en', {status: 503, body: '{"error":"The database is not reachable, try again"}'}, false, /not reachable/],
      ['only the sign-in failed', 'hr', {status: 503, headers: {'X-WRM-Account-Created': '1', 'X-WRM-Restart-Required': '1'}, body: '{"error":"x"}'}, true, /Račun je stvoren.*HTTPS_SELF_SIGNED/],
      ['no answer', 'en', null, true, /exists already/],
      ['sent twice', 'hr', {status: 403, body: '{"error":"Registration is disabled."}'}, true, /već postoji/],
    ]) {
      const page = await (await browser.newContext({viewport: {width: 390, height: 800}})).newPage();
      page.setDefaultTimeout(10000);
      page.on('pageerror', e => errors.push(name + ': ' + e.message));
      let sent = false;
      await page.route('**/api/auth/config', async r => {
        const real = await (await r.fetch()).json(), first = !(sent && existsThen);
        await r.fulfill({json: {...real, first_run: first, registration_open: first, security_level: 'home', setup_code_required: false}});
      });
      await page.route('**/api/auth/register', r => { sent = true; return answer ? r.fulfill({contentType: 'application/json', ...answer}) : r.abort(); });
      await page.goto(url);
      await page.evaluate(l => changeLang(l), lang);
      await page.waitForSelector('#auth-level', {state: 'visible'});
      await page.fill('#auth-user', 'demo-boss');
      await page.fill('#auth-pass', 'First-Admin-Passw0rd');
      await page.click('input[name="auth-level"][value="business"]');
      await page.click('#auth-submit-btn');
      await page.waitForSelector('#auth-error', {state: 'visible'});
      assert.match(await page.textContent('#auth-error'), want, name);
      assert.equal(await page.evaluate(() => authMode), existsThen ? 'login' : 'register', name);
      assert.equal(await page.isVisible('#auth-level'), !existsThen, name);
      assert.equal(await page.isVisible('#auth-note'), !existsThen, name + ': the welcome text');
      if (!existsThen) assert.ok(await page.isChecked('input[name="auth-level"][value="business"]'), 'the choices stay');
      assert.equal(await page.inputValue('#auth-user'), 'demo-boss');
      if (shots) await page.screenshot({path: `${shots}/first-run-${name.replace(/ /g, '-')}.png`});
      await page.context().close();
    }
    assert.deepEqual(errors, []);
  } finally { await browser.close(); }
});
