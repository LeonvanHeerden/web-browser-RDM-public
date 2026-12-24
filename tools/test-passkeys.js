#!/usr/bin/env node
'use strict';

// Passkeys (#286) in a real browser with the virtual authenticator of Chromium: add, sign in
// without a password, unlock, confirm an action, second step after the password, remove.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-passkeys.js
//
// The address must be localhost or HTTPS. WRM_USER must be an administrator. Creates a user and
// removes it, and changes the policy "Passkeys at sign-in" for a moment. Skips when WRM_URL is
// not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.WRM_SHOTS; // a directory: keeps a screenshot of each step

test('passkeys', {skip: !url && 'WRM_URL not set', timeout: 90000}, async () => {
  const browser = await require('./browser').launch();
  const errors = [], pass = process.env.WRM_PASS || '', name = 'zz' + Date.now().toString(36), userPass = 'Passkey-Test-' + name;
  const open = async () => {
    const page = await (await browser.newContext({viewport: {width: 1440, height: 900}})).newPage();
    page.setDefaultTimeout(10000);
    page.on('pageerror', e => errors.push(e.message));
    page.on('console', m => { if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) errors.push(m.text()); });
    await page.goto(url);
    return page;
  };
  const caller = page => (method, path, body) => page.evaluate(async ([m, p, b]) => {
    const r = await fetch(p, {method: m, headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
    if (!r.ok) throw new Error(m + ' ' + p + ': ' + r.status + ' ' + await r.text());
    return r.json().catch(() => ({}));
  }, [method, path, body]);
  let admin, id = 0, mode = '';
  try {
    const adminPage = await open();
    admin = caller(adminPage);
    await admin('POST', '/api/auth/login', {username: process.env.WRM_USER || 'admin', password: pass});
    await admin('POST', '/api/auth/step-up', {password: pass});
    mode = (await admin('GET', '/api/auth/me')).passkey_login;
    await admin('PUT', '/api/admin/settings', {passkey_login: 'passwordless'});
    await admin('POST', '/api/admin/users', {username: name, password: userPass, role: 'user', must_change_password: false});
    id = (await admin('GET', '/api/admin/users')).find(u => u.username === name).id;

    const page = await open();
    const shot = async n => { if (shots) await page.screenshot({path: `${shots}/${n}.png`}); };
    const cdp = await page.context().newCDPSession(page);
    await cdp.send('WebAuthn.enable');
    const {authenticatorId} = await cdp.send('WebAuthn.addVirtualAuthenticator', {options: {protocol: 'ctap2', transport: 'internal',
      hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true}});
    const signedIn = () => page.waitForFunction(() => currentUser && document.getElementById('app').style.display === 'flex');
    const signOut = async () => { await caller(page)('POST', '/api/auth/logout'); await page.goto(url); await page.waitForSelector('#auth-screen', {state: 'visible'}); };
    const password = async () => { await page.fill('#auth-user', name); await page.fill('#auth-pass', userPass); await page.press('#auth-pass', 'Enter'); };
    const settings = async () => { await page.evaluate(() => { openSettings('st-security'); }); await page.waitForSelector('#my-passkeys .adm-h'); };

    // The page puts the cursor into a field when it opens, but not away from the one in use.
    assert.deepEqual(await page.evaluate(async () => {
      const at = async before => { showAuthScreen(); before(); await new Promise(r => setTimeout(r, 150)); return document.activeElement.id; };
      return [await at(() => document.activeElement.blur()), await at(() => document.getElementById('auth-pass').focus())];
    }), ['auth-user', 'auth-pass']);

    await password();
    await signedIn();
    await settings();
    await page.click('#pk-add');
    await page.waitForSelector('#my-passkeys [data-pk]');
    await shot('passkeys-settings');

    // Without a password.
    await signOut();
    await page.waitForSelector('#auth-passkey button');
    await shot('passkeys-sign-in');
    await page.click('#auth-passkey button');
    await signedIn();
    assert.equal(await page.evaluate(() => currentUser.username), name);

    // The lock screen.
    await page.evaluate(() => wrmLock.lock());
    await page.waitForSelector('#lock-passkey');
    await shot('passkeys-lock');
    await page.click('#lock-passkey');
    await page.waitForSelector('#lock-passkey', {state: 'detached'});
    await caller(page)('GET', '/api/connections');

    // A person the device did not check: no sign-in, and the page says so.
    await signOut();
    await cdp.send('WebAuthn.setUserVerified', {authenticatorId, isUserVerified: false});
    await page.click('#auth-passkey button');
    await page.waitForSelector('#auth-error', {state: 'visible'});
    assert.equal((await page.evaluate(async () => (await fetch('/api/auth/me')).status)), 401);
    await cdp.send('WebAuthn.setUserVerified', {authenticatorId, isUserVerified: true});

    // The second step after the password.
    await admin('PUT', '/api/admin/settings', {passkey_login: 'second_factor'});
    await page.goto(url);
    await page.waitForSelector('#auth-user', {state: 'visible'});
    assert.equal(await page.locator('#auth-passkey button').count(), 0, 'sign-in without a password is off');
    await password();
    await signedIn();

    // Confirming a sensitive action. A fresh sign-in counts as a confirmation, so the page is asked directly.
    const confirmed = page.evaluate(() => wrmStepUp({step_up: true, action: 'passkey_remove', passkey: true, totp: false}));
    await page.waitForSelector('#su-passkey button', {state: 'visible'});
    await shot('passkeys-step-up');
    await page.click('#su-passkey button');
    assert.equal(await confirmed, true);

    await settings();
    await page.click('#my-passkeys [data-act=remove]');
    await page.click('#dialog-ok');
    await page.waitForSelector('#my-passkeys [data-pk]', {state: 'detached'});
    assert.deepEqual(errors, []);
  } finally {
    if (mode) await admin('PUT', '/api/admin/settings', {passkey_login: mode}).catch(() => {});
    if (id) await admin('DELETE', '/api/admin/users/' + id).catch(() => {});
    await browser.close();
  }
});
