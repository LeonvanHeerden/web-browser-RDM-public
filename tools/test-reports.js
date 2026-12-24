#!/usr/bin/env node
'use strict';

// Issue #287 in a real browser: Admin → Reports with its three reports, print and CSV.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-reports.js
//
// WRM_USER must be an administrator. Creates one connection and removes it. Skips when
// WRM_URL is not set.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.WRM_SHOTS; // a directory: keeps a screenshot of each step

test('audit reports', {skip: !url && 'WRM_URL not set', timeout: 60000}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  const page = await (await browser.newContext({viewport: {width: 1440, height: 900}, acceptDownloads: true})).newPage();
  page.setDefaultTimeout(10000);
  const errors = [], user = process.env.WRM_USER || 'admin', name = 'zz' + Date.now().toString(36);
  page.on('pageerror', e => errors.push(e.message));
  page.on('console', m => { if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) errors.push(m.text()); });
  const call = (method, path, body) => page.evaluate(async ([m, p, b]) => {
    const r = await fetch(p, {method: m, headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
    if (!r.ok) throw new Error(m + ' ' + p + ': ' + r.status + ' ' + await r.text());
    return r.json().catch(() => ({}));
  }, [method, path, body]);
  const shot = async n => { if (shots) await page.screenshot({path: `${shots}/${n}.png`}); };
  const make = async () => { await page.click('#rep-go'); await page.waitForSelector('#rep-out .rep-sec'); };
  const text = sec => page.innerText(`.rep-sec[data-sec="${sec}"]`);
  await page.route('**/api/admin/safety', r => r.fulfill({status: 404, contentType: 'application/json', body: '{}'})); // no notice after an upgrade
  let id = 0;
  try {
    await page.goto(url);
    await call('POST', '/api/auth/login', {username: user, password: process.env.WRM_PASS || ''});
    id = (await call('POST', '/api/connections', {name, protocol: 'SSH', host: '192.0.2.5:22', username: 'demo', auth_method: 'PASSWORD', password: 'x', monitor: false})).id;
    await page.goto(url);
    await page.waitForFunction(i => conns.some(c => c.id === i), id);
    await page.evaluate(() => { openAdminPanel(); showAdminTab('reports'); });
    await page.waitForSelector('.rep-kind.on[data-kind="inventory"]');

    await make();
    assert.ok((await text('users')).includes(user));
    assert.ok((await text('access')).includes(name));
    await shot('reports-inventory');

    // Print: the report alone, in its own frame.
    await page.evaluate(() => {
      const add = document.body.appendChild.bind(document.body);
      document.body.appendChild = el => { const r = add(el); if (el.id === 'rep-frame') el.contentWindow.print = () => { window.printed = el.contentDocument.body.innerText; }; return r; };
    });
    await page.click('#rep-print');
    const printed = await page.evaluate(() => window.printed || '');
    assert.ok(printed.includes(name) && !printed.includes('CSV'), 'the printed report');

    await page.click('.rep-kind[data-kind="activity"]');
    assert.equal(await page.$('#rep-out .rep-sec'), null, 'the report of another kind stayed');
    await page.selectOption('#rep-user', {label: user});
    await make();
    assert.ok((await text('events')).includes('connection.created'));
    await shot('reports-activity');

    await page.click('.rep-kind[data-kind="incident"]');
    await page.fill('#rep-filter', name);
    await page.click('#rep-list input[type=checkbox]');
    await page.fill('#rep-filter', 'nothing-like-this');
    assert.equal(await page.locator('#rep-list input:checked').count(), 1, 'the filter hid a chosen server');
    await make();
    assert.ok((await text('events')).includes('connection.created'));
    const [dl] = await Promise.all([page.waitForEvent('download'), page.click('[data-csv="events"]')]);
    const csv = fs.readFileSync(await dl.path(), 'utf8');
    assert.ok(csv.startsWith('time_utc,user,event') && csv.includes(name), csv.slice(0, 200));

    await page.setViewportSize({width: 390, height: 800});
    await page.evaluate(() => { changeLang('hr'); showAdminTab('reports'); });
    await page.waitForSelector('#rep-list');
    await make();
    assert.ok(await page.evaluate(() => { const b = document.getElementById('admin-body'); return b.scrollWidth <= b.clientWidth + 1; }), 'the page overflows at 390 px');
    const raw = await page.evaluate(() => (document.getElementById('admin-body').innerText.match(/\b(rep|adm|adin)_[a-z_]+/g) || []));
    assert.deepEqual(raw, [], 'untranslated keys');
    await shot('reports-phone-hr');
    await page.evaluate(() => changeLang('en'));
    assert.deepEqual(errors, []);
  } finally {
    if (id) await call('DELETE', '/api/connections/' + id).catch(() => {});
    await browser.close();
  }
});
