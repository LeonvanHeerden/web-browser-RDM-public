#!/usr/bin/env node
'use strict';

// Signs in to a running WRM through an identity provider (OpenID Connect) in Chromium. The
// provider runs in this test at another site (127.0.0.1, WRM is at localhost), so that its page
// and the page of WRM are as separate as they are for real.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-directory-sign-in.js
//
// SHOTS=<folder> also saves pictures. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const crypto = require('node:crypto');
const http = require('node:http');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.SHOTS;

// provider is a small identity provider: one application, one person, codes with PKCE.
async function provider(person) {
  const {publicKey, privateKey} = crypto.generateKeyPairSync('rsa', {modulusLength: 2048});
  const codes = new Map(), b64 = v => Buffer.from(typeof v === 'string' ? v : JSON.stringify(v)).toString('base64url');
  const srv = http.createServer(async (req, res) => {
    const u = new URL(req.url, 'http://127.0.0.1');
    const json = (v, status = 200) => { res.writeHead(status, {'Content-Type': 'application/json'}); res.end(JSON.stringify(v)); };
    if (u.pathname === '/.well-known/openid-configuration') {
      return json({issuer: me.issuer, authorization_endpoint: me.issuer + '/authorize', token_endpoint: me.issuer + '/token', jwks_uri: me.issuer + '/jwks',
        code_challenge_methods_supported: ['S256'], scopes_supported: ['openid', 'profile', 'email', 'offline_access'], token_endpoint_auth_methods_supported: ['client_secret_post']});
    }
    if (u.pathname === '/favicon.ico') { res.writeHead(204); return res.end(); } // a Chrome with a window asks for it
    if (u.pathname === '/jwks') return json({keys: [{...publicKey.export({format: 'jwk'}), kid: 'k1', use: 'sig', alg: 'RS256'}]});
    if (u.pathname === '/authorize') { // the page where somebody signs in
      const code = crypto.randomBytes(16).toString('hex'), q = u.searchParams;
      codes.set(code, {challenge: q.get('code_challenge'), nonce: q.get('nonce'), redirect: q.get('redirect_uri')});
      const back = new URL(q.get('redirect_uri'));
      back.searchParams.set('code', code);
      back.searchParams.set('state', q.get('state'));
      res.writeHead(200, {'Content-Type': 'text/html'});
      return res.end(`<!DOCTYPE html><title>Demo provider</title><h1>Demo provider</h1><a id="go" href="${back.href.replace(/&/g, '&amp;')}">Continue as ${person.name}</a>`);
    }
    if (u.pathname === '/token') {
      let body = '';
      for await (const part of req) body += part;
      const f = new URLSearchParams(body), c = codes.get(f.get('code'));
      codes.delete(f.get('code'));
      if (!c || f.get('client_secret') !== me.secret || c.redirect !== f.get('redirect_uri') || crypto.createHash('sha256').update(f.get('code_verifier') || '').digest('base64url') !== c.challenge) return json({error: 'invalid_grant'}, 400);
      const now = Math.floor(Date.now() / 1000);
      const token = b64({alg: 'RS256', kid: 'k1', typ: 'JWT'}) + '.' + b64({iss: me.issuer, aud: 'wrm-demo', iat: now, exp: now + 600, auth_time: now, nonce: c.nonce, ...person});
      return json({access_token: 'a', token_type: 'Bearer', id_token: token + '.' + crypto.sign('RSA-SHA256', Buffer.from(token), privateKey).toString('base64url')});
    }
    json({error: 'not found'}, 404);
  });
  await new Promise(ok => srv.listen(0, '127.0.0.1', ok));
  const me = {issuer: 'http://127.0.0.1:' + srv.address().port, secret: crypto.randomBytes(12).toString('hex'), close: () => srv.close()};
  return me;
}

test('signing in through an identity provider', {skip: !url && 'WRM_URL not set'}, async () => {
  const name = 'demo-' + crypto.randomBytes(4).toString('hex');
  const idp = await provider({sub: name, name: 'Demo Person', preferred_username: name, groups: ['demo-ops']});
  const browser = await require('./browser').launch();
  try {
    const admin = await (await browser.newContext({viewport: {width: 1280, height: 800}})).newPage();
    const api = (method, path, body) => admin.evaluate(async ([m, p, b]) => {
      const r = await fetch(p, {method: m, headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
      return {status: r.status, body: await r.json().catch(() => null)};
    }, [method, path, body]);
    await admin.goto(url);
    const [user, pass] = [process.env.WRM_USER || 'admin', process.env.WRM_PASS || ''];
    await api('POST', '/api/auth/login', {username: user, password: pass});
    await api('POST', '/api/auth/step-up', {password: pass});
    const saved = await api('POST', '/api/admin/oidc', {name: 'Demo provider', issuer: idp.issuer, client_id: 'wrm-demo', client_secret: idp.secret, enabled: true, jit: true,
      rules: [{claim: 'groups', value: 'demo-ops', role: 'operator'}]});
    assert.equal(saved.status, 200, JSON.stringify(saved.body));
    try {
      await admin.goto(url);
      await admin.waitForFunction(() => typeof currentUser !== 'undefined' && currentUser);

      // The window of a test, a link or a confirmation: it opens the provider, comes back to
      // WRM and closes itself, and the page that opened it hears the result.
      const [win] = await Promise.all([admin.waitForEvent('popup'), admin.evaluate(id => { window.outcome = ssoPopup(id, 'test'); }, saved.body.id)]);
      const refused = [];
      win.on('console', m => { if (m.type() === 'error') refused.push(m.text() + ' ' + m.location().url); });
      const closed = win.waitForEvent('close', {timeout: 15000});
      await win.click('#go');
      await win.waitForURL('**/api/auth/oidc/callback**');
      if (shots) await win.screenshot({path: `${shots}/window.png`});
      await closed;
      assert.deepEqual(refused, []);
      const outcome = await admin.evaluate(() => window.outcome);
      assert.equal(outcome && outcome.done, true, JSON.stringify(outcome));
      assert.ok(!outcome.error, JSON.stringify(outcome));

      // The first sign-in creates the account with the role of its group.
      const page = await (await browser.newContext({viewport: {width: 390, height: 844}})).newPage();
      await page.goto(url);
      await page.click(`a[href*="/api/auth/oidc/start?provider=${saved.body.id}"], [onclick*="oidc/start?provider=${saved.body.id}"]`);
      await page.click('#go');
      await page.waitForFunction(() => typeof currentUser !== 'undefined' && currentUser);
      const who = await page.evaluate(() => [currentUser.username, currentUser.role]);
      assert.deepEqual(who, [name, 'operator']);
      const list = await api('GET', '/api/admin/users');
      const made = (Array.isArray(list.body) ? list.body : list.body.users).find(u => u.username === name);
      await api('DELETE', `/api/admin/users/${made.id}`);
    } finally {
      await api('DELETE', `/api/admin/oidc/${saved.body.id}`);
    }
  } finally {
    await browser.close();
    idp.close();
  }
});
