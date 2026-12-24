#!/usr/bin/env node
'use strict';

// The admin panel in a real browser: a tab whose answer comes late must not write over the tab
// that was opened after it, and a list that is read again after a change stays in its own tab.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-admin-tabs.js
//
// Changes nothing. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;

const own = /\/api\/(admin|ai|mcp|recordings)\b/;

// panel opens the admin panel on a page of its own and hands over the names of its tabs.
async function panel(what, run) {
  await test(what, {skip: !url && 'WRM_URL not set', timeout: 120000}, async () => {
    const browser = await require('./browser').launch();
    try {
      const page = await (await browser.newContext({viewport: {width: 1440, height: 900}})).newPage();
      const errors = [];
      page.on('pageerror', e => errors.push(e.stack));
      await page.goto(url);
      const status = await page.evaluate(async ([u, p]) => (await fetch('/api/auth/login', {method: 'POST',
        headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({username: u, password: p})})).status,
      [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '']);
      assert.equal(status, 200, 'signed in');
      await page.goto(url);
      await page.waitForSelector('#top-bar', {state: 'visible'});
      await page.evaluate(() => openAdminPanel());
      await page.waitForSelector('#admin-tabs [data-tab]');
      const tabs = await page.evaluate(() => [...document.querySelectorAll('#admin-tabs .tab-btn')].map(b => b.dataset.tab).filter(x => x !== 'audit'));
      assert.ok(tabs.length > 15, 'tabs: ' + tabs);
      await run(page, tabs, errors);
    } finally {
      await browser.close();
    }
  });
}

const show = (page, tab) => page.evaluate(x => { showAdminTab(x); }, tab);

test('admin tabs', {concurrency: true}, () => Promise.all([
  panel('an answer that comes late', async (page, tabs, errors) => {
    // Every answer for the admin panel comes late, except those of the audit log.
    let late = 0, waiting = 0;
    await page.route(own, async route => {
      if (!late || route.request().url().includes('/api/admin/audit')) return route.continue();
      waiting++;
      await new Promise(r => setTimeout(r, late));
      await route.continue().catch(() => {});
      waiting--;
    });
    for (const tab of tabs) {
      late = 250;
      await show(page, tab);
      await page.waitForTimeout(40);
      await show(page, 'audit');
      await page.waitForTimeout(100);
      for (let i = 0; i < 100 && waiting; i++) await page.waitForTimeout(50);
      await page.waitForLoadState('networkidle');
      const now = await page.evaluate(() => ({log: !!document.querySelector('#admin-body #aud-table table, #admin-body #aud-q'), text: document.getElementById('admin-body').innerText.slice(0, 80)}));
      assert.ok(now.log, `${tab} wrote over the audit log: ${now.text}`);
    }
    // Reading a list again after a change, while another tab is open by now.
    late = 0;
    await page.evaluate(() => { showAdminTab('audit'); return Promise.all([adminUsers(), adminTeams(), adminShares(), adminHosts(), adminSecurity(), adminNotify(), adminPolicies('policies')]); });
    assert.ok(await page.$('#admin-body #aud-q'), 'a list that was read again covers the audit log');
    assert.deepEqual(errors, []);
  }),

  panel('an answer whose content comes late', async (page, tabs, errors) => {
    await page.evaluate(() => {
      const read = Response.prototype.json;
      Response.prototype.json = async function () { const v = await read.call(this); if (!this.url.includes('/admin/audit')) await new Promise(r => setTimeout(r, 250)); return v; };
    });
    for (const tab of tabs) {
      await show(page, tab);
      await page.waitForTimeout(100);
      await show(page, 'audit');
      await page.waitForTimeout(500);
      assert.ok(await page.$('#admin-body #aud-q'), tab + ' wrote over the audit log');
    }
    assert.deepEqual(errors, []);
  }),

  panel('every tab opens, and says so when there is no answer', async (page, tabs, errors) => {
    for (const tab of [...tabs, 'audit']) {
      await show(page, tab);
      await page.waitForFunction(() => { const b = document.getElementById('admin-body'); return b.innerText.trim().length > 20 && !b.querySelector(':scope > .fm-loading'); }, null, {timeout: 10000})
        .catch(() => assert.fail(tab + ' stays empty'));
    }
    assert.deepEqual(errors, []);
    const silent = [];
    await page.route(own, route => route.abort());
    for (const tab of [...tabs, 'audit']) {
      await show(page, tab);
      await page.waitForFunction(() => !document.querySelector('#admin-body .fm-loading'), null, {timeout: 5000}).catch(() => assert.fail(tab + ' stays at "Loading" without an answer'));
      await page.waitForFunction(() => document.querySelector('#admin-body .fm-error, .toast.error'), null, {timeout: 3000}).catch(() => silent.push(tab));
      await page.evaluate(() => document.querySelectorAll('.toast').forEach(x => x.remove()));
    }
    assert.deepEqual(silent, [], 'tabs that look empty without an answer');
  }),
]));
