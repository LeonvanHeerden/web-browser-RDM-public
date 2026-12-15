// Browser test of PowerShell remoting (WinRM) for the AI on RDP connections: the options in
// the connection editor (Croatian), the stored option, the AI button rule for RDP windows
// and the 🪟 mark in AI connections. Needs a running WRM:
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-ai-windows.js
// WRM_SHOTS=<dir> saves screenshots.
'use strict';
const test = require('node:test');
const assert = require('node:assert');
const path = require('path');

const url = process.env.WRM_URL;
const shots = process.env.WRM_SHOTS;

test('RDP connection: PowerShell remoting for the AI', {skip: !url && 'WRM_URL not set'}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  try {
    for (const vp of [{width: 1440, height: 900}, {width: 390, height: 844}]) {
      const ctx = await browser.newContext({viewport: vp});
      const page = await ctx.newPage();
      const errors = [];
      page.on('pageerror', e => errors.push(e.message));
      page.on('console', m => { if (m.type() === 'error' && !/favicon|status of 40[13]/.test(m.text())) errors.push(m.text()); });
      await page.goto(url);
      await page.evaluate(async ([u, p]) => {
        localStorage.setItem('wrm_lang', 'hr');
        await fetch('/api/auth/login', {method: 'POST', headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({username: u, password: p})});
      }, [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '']);
      await page.goto(url);
      await page.waitForSelector('#top-bar', {state: 'visible'});
      const name = 'demo-win-' + vp.width;
      const id = await page.evaluate(async n => {
        const r = await fetch('/api/connections', {method: 'POST', headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'},
          body: JSON.stringify({name: n, protocol: 'RDP', host: '192.0.2.10', username: 'admin', auth_method: 'PASSWORD', password: 'x', options: {winrm: 'http', domain: 'DEMO'}})});
        const d = await r.json(); return d.id;
      }, name);
      assert.ok(id, 'connection created');
      await page.evaluate(() => loadData());
      await page.waitForTimeout(500);
      await page.evaluate(i => openConnModal(i), id);
      await page.waitForSelector('#m-desk-fields [data-o="winrm"]', {state: 'attached'});
      assert.equal(await page.inputValue('#m-desk-fields [data-o="winrm"]'), 'http');
      const txt = await page.textContent('#m-desk-fields');
      assert.ok(txt.includes('PowerShell remoting za AI (WinRM)') && txt.includes('Remote Management Users'), 'Croatian texts');
      if (shots) {
        await page.evaluate(() => document.querySelector('#m-desk-fields [data-o="winrm"]').scrollIntoView({block: 'center'}));
        await page.screenshot({path: path.join(shots, `winrm-editor-${vp.width}.png`)});
      }
      // the AI button rule: RDP desktop windows with WinRM on, not without
      const rule = await page.evaluate(n => {
        const c = conns.find(x => x.name === n);
        const wo = {id: -1, connId: c.id, mode: 'desk'};
        winObjects.push(wo);
        const on = aiEligible(wo, 'desk');
        const off = aiEligible(wo, 'desk') && aiWinRM({options: {}});
        winObjects.pop();
        return {on, off};
      }, name);
      assert.deepEqual(rule, {on: true, off: false});
      await page.evaluate(() => closeModal('modal-conn'));
      const cfg = await page.evaluate(async () => (await fetch('/api/mcp/config')).json());
      const mine = cfg.connections.find(x => x.name === name);
      assert.ok(!cfg.enabled || (mine && mine.windows), 'AI connections offer the Windows server');
      assert.deepEqual(errors, []);
      await page.evaluate(i => fetch('/api/connections/' + i, {method: 'DELETE', headers: {'X-WRM-Request': '1'}}), id);
      await ctx.close();
    }
  } finally { await browser.close(); }
});
