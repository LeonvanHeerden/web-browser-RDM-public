#!/usr/bin/env node
'use strict';

// Issue #209 in a real browser: a share member edits a shared connection and its tunnels in
// the same dialog as the owner, without what belongs to the owner only.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-share-dialog.js
//
// WRM_USER must be an administrator (the test adds a user). Creates its own user, folders,
// connections and share and removes them. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.WRM_SHOTS; // a directory: keeps a screenshot of each step

test('shared connection in the connection dialog', {skip: !url && 'WRM_URL not set', timeout: 90000}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  const errors = [], made = {conns: [], folders: [], shares: [], users: [], creds: []};
  const open = async () => {
    const page = await (await browser.newContext({viewport: {width: 1440, height: 900}})).newPage();
    page.on('pageerror', e => errors.push(e.message));
    page.on('console', m => { if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) errors.push(m.text()); });
    await page.goto(url);
    page.call = (method, path, body) => page.evaluate(async ([m, p, b]) => {
      const r = await fetch(p, {method: m, headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
      const text = await r.text();
      if (!r.ok) throw new Error(m + ' ' + p + ': ' + r.status + ' ' + text);
      try { return JSON.parse(text); } catch (e) { return text; }
    }, [method, path, body]);
    return page;
  };
  const tag = 'zz' + Date.now().toString(36), pass = 'Demo-Pass-' + tag;
  const owner = await open(), member = await open();
  member.setDefaultTimeout(10000);
  const shot = async n => { if (shots) await member.screenshot({path: `${shots}/${n}.png`}); };
  try {
    await owner.call('POST', '/api/auth/login', {username: process.env.WRM_USER || 'admin', password: process.env.WRM_PASS || ''});
    await owner.call('POST', '/api/admin/users', {username: tag, password: pass, is_admin: false, must_change_password: false});
    made.users.push((await owner.call('GET', '/api/admin/users')).find(u => u.username === tag).id);
    const folder = async (name, parent) => { const f = await owner.call('POST', '/api/folders', {name, parent_id: parent || null}); made.folders.push(f.id); return f.id; };
    const conn = async o => { const c = await owner.call('POST', '/api/connections', {protocol: 'SSH', username: 'demo', auth_method: 'PASSWORD', password: 'x', monitor: false, ...o}); made.conns.push(c.id); return c.id; };
    const site = await folder(tag + ' site'), racks = await folder('racks', site);
    const api = await conn({name: tag + '-api', host: '192.0.2.2:22', folder_id: racks});
    const gw = await conn({name: tag + '-gw', host: '192.0.2.1:22', folder_id: site});
    const hidden = await conn({name: tag + '-private', host: '192.0.2.9:22'});
    const share = await owner.call('POST', '/api/shares', {name: tag + ' share', access_mode: 'members', folder_ids: [site], connection_ids: [],
      members: [{username: tag, role: 'operator'}], allow_edit: true, allow_tunnels: true, allow_tunnel_edit: true});
    made.shares.push(share.id);

    await member.call('POST', '/api/auth/login', {username: tag, password: pass});
    await member.goto(url);
    await member.waitForFunction(id => sharedGroups.some(g => (g.connections || []).some(c => c.id === id)), api);
    const token = await member.evaluate(() => sharedGroups[0].share.token);
    const visible = sel => member.evaluate(s => { const e = document.querySelector(s); return !!e && e.getClientRects().length > 0; }, sel);
    const edit = async (id, folderId, what) => {
      await member.evaluate(a => shareTeamEditConn(...a), [token, id, folderId, what]);
      await member.waitForSelector('#modal-conn.open.share-conn');
    };
    const save = async () => {
      await member.click('#conn-save-btn');
      await member.waitForFunction(() => !document.getElementById('modal-conn').classList.contains('open'));
    };

    // The whole dialog, without the owner's part.
    await edit(api);
    for (const s of ['#m-name', '#m-tags', '#m-visual', '#m-jump', '#m-user', '#m-auth', '#m-pass', '#m-notes-box', '#m-tun-box', '#m-folder']) assert.ok(await visible(s), s + ' is missing');
    for (const s of ['#m-proxy-field', '#m-reveal-row', '#m-mon-box', '#m-bmc-box', '#m-monitor-row', '#conn-test-btn', '#m-pass-clear', '#m-name-host']) assert.ok(!await visible(s), s + ' is shown');
    const options = sel => member.$$eval(sel + ' option', os => os.filter(o => !o.hidden).map(o => o.textContent.trim()));
    assert.equal((await options('#m-auth')).length, 2, 'password and pasted key only');
    const jumps = await options('#m-jump');
    assert.ok(jumps.some(x => x.endsWith(tag + '-gw')) && !jumps.some(x => x.includes('private')), jumps.join('|'));
    assert.ok((await options('#m-folder')).includes(`${tag} site / racks`));
    await shot('share-dialog');

    // Name, tag and a tunnel in one save; the owner's password stays.
    await member.fill('#m-name', tag + '-api2');
    await member.fill('#m-tags', 'env:test');
    await member.click('#m-tun-box > summary');
    await member.click('#m-tun-box .tun-add button');
    await member.fill('.tun-thost', '127.0.0.1'); await member.fill('.tun-tport', '8080');
    await save();
    let c = await owner.call('GET', '/api/connections/' + api);
    assert.equal(c.name, tag + '-api2'); assert.deepEqual(c.tags, ['env:test']); assert.equal(c.has_password, true); assert.equal(c.tunnels, 1);

    // Another jump host removes the saved login and says so.
    await edit(api);
    await member.selectOption('#m-jump', String(gw));
    await save();
    await member.waitForFunction(() => [...document.querySelectorAll('.toast')].some(x => x.textContent.includes(t('st_login_removed'))));
    c = await owner.call('GET', '/api/connections/' + api);
    assert.equal(c.jump_choice, gw); assert.equal(c.has_password, false);

    // A new connection in the shared folder.
    await edit(0, racks);
    assert.equal(await member.inputValue('#m-folder'), String(racks));
    await member.fill('#m-name', tag + '-new'); await member.fill('#m-host', '192.0.2.7:22');
    await save();
    const n = (await owner.call('GET', '/api/connections')).find(x => x.name === tag + '-new');
    made.conns.push(n.id);
    assert.equal(n.folder_id, racks);

    // The owner's jump host outside the share is kept and never named.
    await owner.call('PUT', '/api/connections/' + gw, {...await owner.call('GET', '/api/connections/' + gw), jump_id: hidden, options: undefined, bmc: undefined, password: 'x'});
    await edit(gw);
    assert.equal(await member.inputValue('#m-jump'), '__keep');
    assert.ok(!(await member.innerText('#modal-conn')).includes(tag + '-private'));
    await member.evaluate(() => { document.getElementById('m-notes-box').open = true; });
    await member.fill('#m-notes', 'demo');
    await save();
    c = await owner.call('GET', '/api/connections/' + gw);
    assert.equal(c.notes, 'demo'); assert.equal(c.jump_choice, hidden); assert.equal(c.has_password, true);

    // An open dialog does not write back what the owner changed meanwhile.
    await edit(gw);
    await owner.call('PUT', '/api/connections/' + gw, {...await owner.call('GET', '/api/connections/' + gw), host: '192.0.2.99:22', password: 'y', options: undefined, bmc: undefined, notes: undefined});
    await member.fill('#m-name', tag + '-gw2');
    await save();
    c = await owner.call('GET', '/api/connections/' + gw);
    assert.equal(c.name, tag + '-gw2'); assert.equal(c.host, '192.0.2.99:22'); assert.equal(c.has_password, true);

    // The owner's vault credential: kept, also after a look at another protocol.
    const cred = await owner.call('POST', '/api/credentials', {name: tag + '-credential', username: 'demo', password: 'x', hosts: '192.0.2.*'});
    made.creds.push(cred.id);
    await owner.call('PUT', '/api/connections/' + gw, {...c, auth_method: 'CREDENTIAL', credential_id: cred.id, options: undefined, bmc: undefined});
    await edit(gw);
    assert.equal(await member.inputValue('#m-auth'), 'SHARE_KEEP');
    assert.ok(!(await member.innerText('#modal-conn')).includes(tag + '-credential'));
    await member.selectOption('#m-proto', 'SFTP'); await member.selectOption('#m-proto', 'SSH');
    assert.equal(await member.inputValue('#m-auth'), 'SHARE_KEEP');
    await member.fill('#m-name', tag + '-gw3');
    await save();
    c = await owner.call('GET', '/api/connections/' + gw);
    assert.equal(c.auth_method, 'CREDENTIAL'); assert.equal(c.credential_id, cred.id);

    // Tunnels that did not load cannot be edited, so they are not replaced.
    await member.route('**/connections/' + api + '/tunnels', r => r.fulfill({status: 500, contentType: 'application/json', body: '{"error":"demo"}'}));
    await edit(api, null, 'tunnels');
    await member.waitForFunction(() => document.getElementById('m-tun-rows').textContent.includes(t('tun_load_failed')));
    assert.ok(!await visible('#m-tun-box .tun-add'));
    await member.unroute('**/connections/' + api + '/tunnels');
    await member.evaluate(() => closeModal('modal-conn'));

    // The room of the share uses the same dialog.
    const home = member.url();
    await member.goto(new URL('/share/' + token, url).href);
    await member.waitForFunction(id => isCollabMode && collabConns.some(x => x.id === id), api);
    await edit(api);
    assert.ok(await visible('#m-host')); assert.ok(await visible('#m-tun-box'));
    await member.evaluate(() => closeModal('modal-conn'));
    await member.goto(home);
    await member.waitForFunction(id => sharedGroups.some(g => (g.connections || []).some(x => x.id === id)), api);

    // Croatian at phone width.
    await member.setViewportSize({width: 390, height: 800});
    await member.evaluate(() => { changeLang('hr'); });
    await edit(api);
    assert.ok(await member.evaluate(() => { const m = document.querySelector('#modal-conn .modal'); return m.scrollWidth <= m.clientWidth + 1; }), 'the dialog overflows at 390 px');
    await shot('share-dialog-phone-hr');
    await member.evaluate(() => { closeModal('modal-conn'); changeLang('en'); });
    await member.setViewportSize({width: 1440, height: 900});

    // An own connection right after a shared one shows the full dialog again.
    await edit(api);
    await member.evaluate(() => { closeModal('modal-conn'); openConnModal(null); });
    for (const s of ['#m-proxy-field', '#m-mon-box', '#m-bmc-box', '#conn-test-btn', '#m-tun-box']) assert.ok(await visible(s), s + ' stayed hidden');
    assert.ok((await options('#m-auth')).length > 2);
    assert.ok(!(await options('#m-auth')).includes(await member.evaluate(() => t('st_keep'))));
    assert.ok(!(await options('#m-folder')).some(x => x.includes(tag)), 'folders of the share stayed in the list');
    await member.evaluate(() => closeModal('modal-conn'));

    // Only "add and edit tunnels": the same tunnel editor and nothing else.
    await owner.call('PUT', '/api/shares/' + share.id, {allow_edit: false, allow_tunnels: false});
    await member.reload();
    await member.waitForFunction(id => sharedGroups.some(g => (g.connections || []).some(x => x.id === id)), api);
    await member.evaluate(a => shareTeamEditTunnels(...a), [token, api]);
    await member.waitForSelector('#modal-conn.open.share-tun-only .tun-row');
    for (const s of ['#m-name', '#m-host', '#m-auth', '#m-notes-box']) assert.ok(!await visible(s), s + ' is shown');
    await shot('share-dialog-tunnels');
    await member.fill('.tun-tport', '8081');
    await save();
    assert.equal((await owner.call('GET', '/api/connections/' + api + '/tunnels'))[0].target_port, 8081);
    assert.deepEqual(errors, []);
  } finally {
    const del = async p => { try { await owner.call('DELETE', p); } catch (e) { /* already gone */ } };
    for (const id of made.shares) await del('/api/shares/' + id);
    for (const id of made.conns) await del('/api/connections/' + id);
    for (const id of made.creds) await del('/api/credentials/' + id);
    for (const id of made.folders.reverse()) await del('/api/folders/' + id);
    for (const id of made.users) await del('/api/admin/users/' + id);
    await browser.close();
  }
});
