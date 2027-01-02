#!/usr/bin/env node
'use strict';

// The sudo access box of the connection dialog in a real browser: an account without sudo access
// never sees it and the server refuses its requests, the stored password is never echoed back,
// Prompt stores nothing and its question gives up after a time, an administrator can switch the
// feature off, the Croatian labels hold, the phone width fits, and the top bar keeps its shape at desktop widths.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-sudo-ui.js
//
// SHOTS=<folder> also saves pictures. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.SHOTS;

test('sudo access in the connection dialog', {skip: !url && 'WRM_URL not set', timeout: 240000}, async t => {
  const browser = await require('./browser').launch();
  const tag = 'zz' + Date.now().toString(36);
  const plainPass = 'Plain-pass-1';
  const madeConns = [], madeUsers = [];
  let cid = 0, bcid = 0;
  let adminPage = null;

  const api = (page, method, path, body) => page.evaluate(async ([m, p, b]) => {
    const r = await fetch(p, {method: m, headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
    const text = await r.text();
    let parsed = null;
    try { parsed = JSON.parse(text); } catch (e) { /* not JSON */ }
    return {status: r.status, body: parsed === null ? text : parsed};
  }, [method, path, body]);

  const newPage = async (user, pass, lang, width, height) => {
    const ctx = await browser.newContext({viewport: {width, height}});
    const page = await ctx.newPage();
    const errors = [];
    page.on('pageerror', e => errors.push(e.message));
    page.on('console', m => { if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) errors.push(m.text()); });
    await page.goto(url);
    await page.evaluate(async ([u, p, l]) => {
      const h = {'Content-Type': 'application/json', 'X-WRM-Request': '1'};
      await fetch('/api/auth/login', {method: 'POST', headers: h, body: JSON.stringify({username: u, password: p})});
      await fetch('/api/auth/step-up', {method: 'POST', headers: h, body: JSON.stringify({password: p})});
      localStorage.setItem('wrm_lang', l);
      // The post-upgrade safety notice opens for admins and would cover the dialog; mark it as handled.
      localStorage.setItem('wrm-safety-later', String(Date.now()));
    }, [user, pass, lang]);
    await page.goto(url);
    await page.waitForFunction(() => typeof currentUser !== 'undefined' && currentUser);
    errors.length = 0; // the sign-in page itself asks who is signed in: 401
    return {page, errors};
  };

  const admin = process.env.WRM_USER || 'admin';
  const adminPass = process.env.WRM_PASS || '';

  try {
    await t.test('the admin sees the box, saves it and the password never comes back', {timeout: 90000}, async () => {
      const {page, errors} = await newPage(admin, adminPass, 'en', 1280, 900);
      adminPage = page;
      const made = await api(page, 'POST', '/api/connections', {name: tag + '-sudo', host: '192.0.2.2:22', protocol: 'SSH', username: 'demo', auth_method: 'PASSWORD', password: 'x', monitor: false});
      assert.ok(made.status < 300, `connection create: ${made.status} ${JSON.stringify(made.body)}`);
      cid = made.body.id;
      madeConns.push(cid);
      // The app only lists what it loaded: a reload brings the new connection into view.
      await page.goto(url);
      await page.waitForFunction(id => typeof currentUser !== 'undefined' && currentUser && typeof conns !== 'undefined' && conns.some(c => c.id === id), cid);
      await page.evaluate(id => openConnModal(id, false, null), cid);
      await page.waitForSelector('#modal-conn.open');
      // An account with sudo access is offered the box; one without never sees it.
      assert.ok(await page.evaluate(() => getComputedStyle(document.getElementById('m-sudo-box')).display !== 'none'), 'the sudo box is hidden for an admin');
      await page.click('#m-sudo-box summary');
      await page.click('#m-sudo-on');
      await page.waitForFunction(() => getComputedStyle(document.getElementById('m-sudo-fields')).display !== 'none');
      await page.selectOption('#m-sudo-mode', 'specific');
      await page.waitForFunction(() => getComputedStyle(document.getElementById('field-sudo-pass')).display !== 'none');
      await page.fill('#m-sudo-pass', 'pw-' + tag);
      for (const f of ['scripts', 'security', 'monitoring']) await page.click('#m-sudo-fac-' + f);
      await page.selectOption('#m-sudo-os', 'linux');
      if (shots) await page.screenshot({path: `${shots}/en-sudo-filled.png`});
      await page.click('#conn-save-btn');
      await page.waitForSelector('#modal-conn.open', {state: 'detached'});
      // What came back holds no password: only the fact that one is stored.
      const s = await api(page, 'GET', `/api/connections/${cid}/sudo`);
      assert.equal(s.status, 200, `sudo read: ${s.status}`);
      assert.equal(s.body.enabled, true);
      assert.equal(s.body.mode, 'specific');
      assert.equal(s.body.has_password, true);
      assert.deepEqual(s.body.facilities, ['scripts', 'security', 'monitoring'], 'facilities come back in the canonical order');
      assert.equal(s.body.os_hint, 'linux');
      assert.ok(!('password' in s.body), 'the password never comes back from the server');
      // Reopen: the settings are restored, the password field stays empty.
      await page.evaluate(id => openConnModal(id, false, null), cid);
      await page.waitForSelector('#modal-conn.open');
      await page.waitForFunction(() => { const p = document.getElementById('m-sudo-pill'); return p && getComputedStyle(p).display !== 'none'; });
      assert.ok(await page.evaluate(() => document.getElementById('m-sudo-on').checked), 'enabled was not restored');
      assert.equal(await page.evaluate(() => document.getElementById('m-sudo-mode').value), 'specific');
      assert.equal(await page.evaluate(() => document.getElementById('m-sudo-pass').value), '', 'the stored password was echoed to the browser');
      assert.ok(await page.evaluate(() => getComputedStyle(document.getElementById('m-sudo-pass-note')).display !== 'none'), 'the stored-password note is missing');
      for (const f of ['scripts', 'security', 'monitoring']) assert.ok(await page.evaluate(f => document.getElementById('m-sudo-fac-' + f).checked, f), f + ' facility was not restored');
      assert.equal(await page.evaluate(() => document.getElementById('m-sudo-os').value), 'linux');
      if (shots) await page.screenshot({path: `${shots}/en-sudo-restored.png`});
      // The top bar keeps its shape at desktop widths.
      for (const w of [1100, 1920]) {
        await page.setViewportSize({width: w, height: 900});
        await page.waitForTimeout(200);
        const fit = await page.evaluate(() => {
          const bar = document.getElementById('top-bar');
          const r = bar.getBoundingClientRect();
          return {left: Math.round(r.left), right: Math.round(r.right), vw: innerWidth, inside: bar.scrollWidth <= bar.clientWidth + 1};
        });
        assert.ok(fit.left >= -1 && fit.right <= fit.vw + 1, `the top bar leaves the viewport at ${w} px: ${JSON.stringify(fit)}`);
        assert.ok(fit.inside, `the top bar content overflows at ${w} px: ${JSON.stringify(fit)}`);
        if (shots) await page.screenshot({path: `${shots}/en-topbar-${w}.png`});
      }
      assert.deepEqual(errors, [], 'console errors: ' + errors.join(' | '));
    });

    await t.test('Prompt stores nothing, and its question does not wait for ever', {timeout: 60000}, async () => {
      const {page, errors} = await newPage(admin, adminPass, 'en', 1280, 900);
      await page.waitForFunction(id => typeof conns !== 'undefined' && conns.some(c => c.id === id), cid);
      await page.evaluate(id => openConnModal(id, false, null), cid);
      await page.waitForSelector('#modal-conn.open');
      await page.waitForFunction(() => { const p = document.getElementById('m-sudo-pill'); return p && getComputedStyle(p).display !== 'none'; });
      await page.selectOption('#m-sudo-mode', 'prompt');
      for (const id of ['field-sudo-pass', 'field-sudo-facs', 'field-sudo-os']) {
        assert.ok(await page.evaluate(id => getComputedStyle(document.getElementById(id)).display === 'none', id), id + ' is shown in Prompt mode');
      }
      assert.match(await page.evaluate(() => document.getElementById('m-sudo-mode-help').textContent), /Nothing is stored/);
      if (shots) {
        await page.evaluate(() => { const b = document.getElementById('m-sudo-box'); b.open = true; b.scrollIntoView({block: 'center'}); });
        await page.screenshot({path: `${shots}/en-sudo-prompt.png`});
      }
      await page.click('#conn-save-btn');
      await page.waitForSelector('#modal-conn.open', {state: 'detached'});
      const s = await api(page, 'GET', `/api/connections/${cid}/sudo`);
      assert.equal(s.body.mode, 'prompt', JSON.stringify(s.body));
      assert.equal(s.body.has_password, false);
      // The question closes on its own, says so, and answers "cancelled".
      const answer = await page.evaluate(() => uiPrompt('sudo', '', {password: true, timeout: 400}));
      assert.equal(answer, null);
      assert.ok(await page.evaluate(() => !document.getElementById('modal-dialog').classList.contains('open')), 'the dialog stayed open');
      assert.ok(await page.evaluate(() => document.body.textContent.includes(t('sudo_prompt_expired'))), 'no message after the time limit');
      assert.deepEqual(errors, [], 'console errors: ' + errors.join(' | '));
    });

    await t.test('an administrator switches the feature off', {timeout: 60000}, async () => {
      const {page, errors} = await newPage(admin, adminPass, 'en', 1280, 900);
      const off = await api(page, 'PUT', '/api/admin/settings', {sudo_enabled: '0'});
      assert.ok(off.status < 300, `switch off: ${off.status} ${JSON.stringify(off.body)}`);
      try {
        await page.goto(url);
        await page.waitForFunction(id => typeof currentUser !== 'undefined' && currentUser && typeof conns !== 'undefined' && conns.some(c => c.id === id), cid);
        await page.evaluate(id => openConnModal(id, false, null), cid);
        await page.waitForSelector('#modal-conn.open');
        assert.ok(await page.evaluate(() => getComputedStyle(document.getElementById('m-sudo-box')).display === 'none'), 'the sudo box is shown while switched off');
        assert.equal((await api(page, 'GET', `/api/connections/${cid}/sudo`)).status, 403);
        assert.deepEqual(errors, [], 'console errors: ' + errors.join(' | '));
      } finally {
        await api(page, 'PUT', '/api/admin/settings', {sudo_enabled: '1'});
      }
    });

    await t.test('Croatian labels and the phone width', {timeout: 60000}, async () => {
      const {page, errors} = await newPage(admin, adminPass, 'hr', 390, 844);
      await page.waitForFunction(id => typeof conns !== 'undefined' && conns.some(c => c.id === id), cid);
      await page.evaluate(id => openConnModal(id, false, null), cid);
      await page.waitForSelector('#modal-conn.open');
      await page.waitForFunction(() => { const p = document.getElementById('m-sudo-pill'); return p && getComputedStyle(p).display !== 'none'; });
      const title = await page.evaluate(() => document.querySelector('#m-sudo-box summary').textContent);
      assert.ok(title.includes('Sudo pristup'), `hr title missing: ${title}`);
      const enable = await page.evaluate(() => document.querySelector('#m-sudo-box b[data-i18n="sudo_enable"]').textContent);
      assert.equal(enable, 'Uključi sudo na ovoj vezi');
      const specific = await page.evaluate(() => document.querySelector('#m-sudo-mode option[value="specific"]').textContent);
      assert.equal(specific, 'Postavi specifičnu lozinku');
      const prompt = await page.evaluate(() => document.querySelector('#m-sudo-mode option[value="prompt"]').textContent);
      assert.ok(prompt.startsWith('Upit'), `hr prompt option missing: ${prompt}`);
      const fit = await page.evaluate(() => ({doc: document.documentElement.scrollWidth, vw: innerWidth}));
      assert.ok(fit.doc <= fit.vw + 2, `horizontal overflow at 390 px: ${fit.doc} > ${fit.vw}`);
      if (shots) {
        await page.evaluate(() => { const b = document.getElementById('m-sudo-box'); b.open = true; b.scrollIntoView({block: 'center'}); });
        await page.screenshot({path: `${shots}/hr-sudo-390.png`});
      }
      assert.deepEqual(errors, [], 'console errors: ' + errors.join(' | '));
    });

    await t.test('an account without sudo access never sees the box', {timeout: 60000}, async () => {
      const {page} = await newPage(admin, adminPass, 'en', 1280, 800);
      const u = await api(page, 'POST', '/api/admin/users', {username: tag + '-plain', password: plainPass, role: 'user', must_change_password: false});
      assert.ok(u.status < 300, `user create: ${u.status} ${JSON.stringify(u.body)}`);
      const list = await api(page, 'GET', '/api/admin/users');
      const found = Array.isArray(list.body) ? list.body.find(x => x.username === tag + '-plain') : null;
      assert.ok(found, 'the plain user was not created');
      madeUsers.push(found.id);
      const {page: pageB, errors} = await newPage(tag + '-plain', plainPass, 'en', 1280, 800);
      const c = await api(pageB, 'POST', '/api/connections', {name: tag + '-bconn', host: '192.0.2.3:22', protocol: 'SSH', username: 'demo', auth_method: 'PASSWORD', password: 'x', monitor: false});
      assert.ok(c.status < 300, `plain connection create: ${c.status}`);
      bcid = c.body.id;
      madeConns.push(bcid);
      await pageB.goto(url); // the app only lists what it loaded
      await pageB.waitForFunction(id => typeof currentUser !== 'undefined' && currentUser && typeof conns !== 'undefined' && conns.some(x => x.id === id), bcid);
      await pageB.evaluate(id => openConnModal(id, false, null), bcid);
      await pageB.waitForSelector('#modal-conn.open');
      assert.ok(await pageB.evaluate(() => getComputedStyle(document.getElementById('m-sudo-box')).display === 'none'), 'the sudo box is visible to an account without sudo access');
      const g = await api(pageB, 'GET', `/api/connections/${bcid}/sudo`);
      assert.equal(g.status, 403, 'the server must refuse the sudo read of an account without sudo access');
      assert.ok(JSON.stringify(g.body).includes('sudo access'), `the refusal does not explain: ${JSON.stringify(g.body)}`);
      assert.deepEqual(errors, [], 'console errors: ' + errors.join(' | '));
    });
  } finally {
    try {
      if (adminPage) {
        for (const id of madeConns) await api(adminPage, 'DELETE', `/api/connections/${id}`);
        for (const id of madeUsers) await api(adminPage, 'DELETE', `/api/admin/users/${id}`);
      }
    } catch (e) { /* cleanup is best effort */ }
    await browser.close();
  }
});