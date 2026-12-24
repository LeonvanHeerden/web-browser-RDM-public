#!/usr/bin/env node
'use strict';

// Issue #292, #229 and #209 in a real browser: folders in the monitoring filters, "monitored
// only", the map, the panel, the Monitoring section of the connection dialog, sorted pickers
// and the shared tree.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-monitoring-view.js
//
// Creates its own folders and connections and removes them. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.WRM_SHOTS; // a directory: keeps a screenshot of each step

test('monitoring by folder, map, panel and connection dialog', {skip: !url && 'WRM_URL not set', timeout: 120000}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  const ctx = await browser.newContext({viewport: {width: 1440, height: 900}});
  const page = await ctx.newPage();
  const errors = [], made = {conns: [], folders: [], shares: []};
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
    await page.goto(url);
    await call('POST', '/api/auth/login', {username: process.env.WRM_USER || 'admin', password: process.env.WRM_PASS || ''});
    const folder = async (name, parent) => { const f = await call('POST', '/api/folders', {name, parent_id: parent || null}); made.folders.push(f.id); return f.id; };
    const conn = async o => { const c = await call('POST', '/api/connections', {protocol: 'SSH', username: 'demo', auth_method: 'PASSWORD', password: 'x', monitor: false, ...o}); made.conns.push(c.id); return c.id; };
    const site = await folder(tag + ' site'), racks = await folder('racks', site), other = await folder(tag + ' other');
    const web10 = await conn({name: tag + '-web10', host: '192.0.2.10:22', folder_id: racks});
    const web2 = await conn({name: tag + '-web2', host: '192.0.2.2:22', folder_id: racks});
    const gw = await conn({name: tag + '-gw', host: '192.0.2.1:22', folder_id: site});
    const db = await conn({name: tag + '-db', host: '192.0.2.3:22', folder_id: other, jump_id: gw});
    await page.goto(url);
    await page.waitForSelector('#top-bar', {state: 'visible'});
    await page.waitForFunction(id => conns.some(c => c.id === id), db);

    // Connection dialog: off by default, saved per connection, other settings kept.
    await page.evaluate(id => openConnModal(id), web2);
    await page.waitForSelector('#m-mon-body', {state: 'attached'});
    await page.waitForFunction(() => connMon.ready);
    assert.equal(await page.isChecked('#m-mon-on'), false);
    assert.equal(await page.isVisible('#m-mon-box'), true);
    await page.selectOption('#m-proto', 'RDP');
    assert.equal(await page.isVisible('#m-mon-box'), false, 'only SSH and SFTP can be monitored');
    await page.selectOption('#m-proto', 'SSH');
    await page.click('#m-mon-box summary');
    await page.check('#m-mon-on');
    await page.selectOption('#m-mon-every', '21600');
    await shot('dialog');
    const order = await page.evaluate(([a, b]) => { const v = [...document.querySelectorAll('#m-jump option')].map(o => Number(o.value)); return v.indexOf(a) < v.indexOf(b); }, [gw, web10]);
    assert.equal(order, true, 'jump hosts follow the folder path');
    await page.click('#conn-save-btn');
    await page.waitForSelector('#modal-conn', {state: 'hidden'});
    let cfg = await call('GET', '/api/monitoring/config?id=' + web2);
    assert.equal(cfg.enabled, true);
    assert.equal(cfg.interval, 21600);
    // Reopened: the saved values; the full settings open above the dialog.
    await page.evaluate(id => openConnModal(id), web2);
    await page.waitForFunction(() => connMon.ready);
    assert.equal(await page.isChecked('#m-mon-on'), true);
    assert.equal(await page.inputValue('#m-mon-every'), '21600');
    await page.click('#m-mon-box summary');
    await page.click('#m-mon-more');
    await page.waitForSelector('#monitor-modal');
    const top = await page.evaluate(() => { const r = document.querySelector('#monitor-modal .modal').getBoundingClientRect(); return !!document.elementFromPoint(r.left + r.width / 2, r.top + 30).closest('#monitor-modal'); });
    assert.equal(top, true, 'the settings are above the connection dialog');
    await page.click('#monitor-modal .modal-footer .btn-sec');
    await page.evaluate(() => closeModal('modal-conn'));

    // A slow save that ends after another connection was opened changes only its own connection.
    await page.route('**/api/connections/' + gw, async r => { await new Promise(ok => setTimeout(ok, 700)); await r.continue(); });
    await page.evaluate(id => openConnModal(id), gw);
    await page.waitForFunction(() => connMon.ready);
    await page.evaluate(() => { document.getElementById('m-mon-on').checked = true; connMonDirty(); saveConn(); closeModal('modal-conn'); });
    await page.evaluate(id => openConnModal(id), web10);
    await page.waitForTimeout(1300);
    assert.equal(await page.evaluate(() => document.getElementById('modal-conn').classList.contains('open') && document.getElementById('m-id').value), String(web10));
    assert.equal(await page.isChecked('#m-mon-on'), false);
    assert.equal((await call('GET', '/api/monitoring/config?id=' + gw)).enabled, true);
    assert.equal((await call('GET', '/api/monitoring/config?id=' + web10)).enabled, false);
    await page.unroute('**/api/connections/' + gw);
    await call('POST', '/api/monitoring/bulk', {ids: [gw], enabled: false, interval: 60});
    await page.evaluate(() => closeModal('modal-conn'));

    // Monitoring window: groups, folder filter with subfolders, monitored only.
    await page.evaluate(() => openMonitoring('overview'));
    await page.waitForSelector('#mon-folder');
    await page.evaluate(() => wrmMonitoring.setOnly(false));
    const groups = await page.evaluate(() => [...document.querySelectorAll('#mon-server optgroup')].map(g => g.label + '|' + [...g.children].map(o => o.textContent.split(' · ')[0]).join(',')));
    assert.ok(groups.includes(`📁 ${tag} site / racks|${tag}-web2,${tag}-web10`), groups.join('\n'));
    const cards = () => page.evaluate(() => [...document.querySelectorAll('#monitor-body .mon-card h3')].map(e => e.textContent.trim().split(' ').pop()).sort());
    await page.selectOption('#mon-folder', String(site));
    assert.deepEqual(await cards(), [tag + '-gw', tag + '-web10', tag + '-web2'].sort());
    await shot('folder');
    await page.check('#mon-only');
    assert.deepEqual(await cards(), [tag + '-web2']);
    await page.selectOption('#mon-folder', String(other));
    assert.deepEqual(await cards(), []);
    await page.click('#monitor-body .mon-grid button');
    assert.deepEqual(await cards(), [tag + '-db']);
    // Edit opens above Monitoring.
    await page.evaluate(id => wrmMonitoring.editConn(id), db);
    await page.waitForSelector('#modal-conn.open');
    await page.evaluate(() => closeModal('modal-conn'));

    // Map: db sits behind the gateway of another folder.
    await page.evaluate(() => wrmMonitoring.setTab('map'));
    const path = await page.evaluate(name => { const li = [...document.querySelectorAll('#mon-map .mm-conn')].find(n => n.querySelector('b').textContent === name).closest('li'); return li.parentElement.closest('li').querySelector('.mm-node b').textContent; }, tag + '-db');
    assert.equal(path, tag + '-gw');
    await page.selectOption('#mon-folder', '');
    await shot('map');

    // Panel: hidden until asked for, lists only monitored servers.
    assert.equal(await page.evaluate(() => wrmLayout.isHidden('mon')), true);
    await page.evaluate(() => wrmMonitoring.asPanel());
    await page.waitForSelector('#pnl-mon .mp-row');
    const rows = await page.$$eval('#pnl-mon .mp-row b', b => b.map(x => x.textContent));
    assert.ok(rows.includes(tag + '-web2') && !rows.includes(tag + '-web10'), rows.join());
    await shot('panel');
    await page.click('#pnl-mon .mp-row:has-text("' + tag + '-web2")');
    await page.waitForSelector('#monitor-ws .mon-card');
    assert.deepEqual(await cards(), [tag + '-web2']);
    await page.evaluate(() => { wrmMonitoring.close(); wrmLayout.hide('mon'); });

    // Transfer picker is sorted by the text it shows.
    const sorted = await page.evaluate(() => { const l = sortedConns(conns).map(c => connFolderPath(c) + '\u0000' + c.name); return l.every((x, i) => !i || byText(l[i - 1].split('\u0000')[0], x.split('\u0000')[0]) <= 0); });
    assert.equal(sorted, true);

    // Shared tree: folders start closed, have icons, and remember what was opened.
    await page.evaluate(([f, c]) => {
      const box = document.createElement('div'); box.id = 'zz-shared'; document.body.appendChild(box);
      window.zzShared = () => { box.innerHTML = ''; appendSharedFolderTree(box, [{id: f, name: 'site', parent_id: null, label: {icon: 'rack', color: '#ff0000'}}], [{id: c, name: 'web', folder_id: f, tunnels: 2, protocol: 'SSH'}],
        x => { const d = document.createElement('div'); d.innerHTML = x.name + sharedTunnelIcon(x, 'tok', {manage_tunnels: true}); return d; }, null, 'tok', false); };
      zzShared();
    }, [site, web2]);
    const tree = () => page.evaluate(() => ({open: !!document.querySelector('#zz-shared .folder-children.open'), icon: document.querySelector('#zz-shared .folder-row').textContent, tun: document.querySelectorAll('#zz-shared .conn-tun').length}));
    let st = await tree();
    assert.equal(st.open, false); assert.match(st.icon, /🗄/); assert.equal(st.tun, 1);
    await page.evaluate(() => { document.querySelector('#zz-shared .folder-row').click(); zzShared(); });
    assert.equal((await tree()).open, true, 'an open folder stays open when the tree is drawn again');
    await page.evaluate(() => document.getElementById('zz-shared').remove());

    // Phone width: nothing wider than the screen.
    await page.setViewportSize({width: 390, height: 844});
    await page.waitForTimeout(500); // the side panels slide away
    for (const tab of ['overview', 'map']) {
      await page.evaluate(x => openMonitoring(x), tab);
      await page.waitForSelector('#mon-folder');
      assert.equal(await page.evaluate(() => { const b = document.getElementById('monitor-body'); return b.scrollWidth <= b.clientWidth + 1; }), true, tab + ' fits a phone');
      await shot('phone-' + tab);
    }
    assert.deepEqual(errors, []);
  } finally {
    for (const id of made.conns) await call('DELETE', '/api/connections/' + id).catch(() => {});
    for (const id of made.folders.reverse()) await call('DELETE', '/api/folders/' + id).catch(() => {});
    await browser.close();
  }
});
