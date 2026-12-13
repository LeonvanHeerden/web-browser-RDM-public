#!/usr/bin/env node
'use strict';

// Mouse selection in a terminal under the CSS zoom of Settings → Appearance → Size.
// xterm.js maps the pointer with its own unzoomed cell size, so before termUnzoom a drag near
// the bottom of a tall terminal selected rows further down (often empty ones). Also checks that
// a window drag follows the pointer and that the page cannot be scrolled under the zoom.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-term-zoom.js
//
// Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;

async function login(page) {
  await page.goto(url);
  await page.evaluate(async ([u, p]) => {
    await fetch('/api/auth/login', {method: 'POST', headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({username: u, password: p})});
  }, [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '']);
}

async function setSize(page, size) {
  await page.evaluate(async s => {
    const pr = window.wrmAppearance ? wrmAppearance.prefs() : {};
    pr.ui_size = s;
    await fetch('/api/me/ui/appearance', {method: 'PUT', headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({value: pr})});
  }, size);
}

test('terminal selection and window drag follow the pointer at every interface size', {skip: !url && 'WRM_URL not set'}, async () => {
  const {chromium} = require('playwright');
  const browser = await chromium.launch();
  const page = await browser.newPage({viewport: {width: 1366, height: 800}});
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  try {
    await login(page);
    for (const size of [80, 100, 125, 150]) {
      await setSize(page, size);
      await page.goto(url);
      await page.waitForSelector('#top-bar', {state: 'visible'});
      await page.waitForTimeout(800);
      // a terminal in a tall host, like a pane docked to the right
      const r = await page.evaluate(async () => {
        const host = document.createElement('div');
        host.className = 'term-host';
        host.style.cssText = 'position:fixed;left:200px;top:60px;width:500px;height:calc(100% - 80px);display:flex;flex-direction:column;z-index:99999;background:#000';
        document.body.appendChild(host);
        const wo = {id: 'zt', el: host};
        const term = createTerminal(wo, host);
        window._zt = {term, host, fit: wo.fitAddon};
        if (window.termUnzoom) termUnzoom(term, host, 13);
        wo.fitAddon.fit();
        await new Promise(res => term.write(Array.from({length: 120}, (_, i) => 'row' + i + ' abcdefghij').join('\r\n'), res));
        await new Promise(res => setTimeout(res, 100));
        const s = host.querySelector('.xterm-screen').getBoundingClientRect();
        return {x: s.x, y: s.y, h: s.height, rows: term.rows, zoom: document.body.style.zoom || '1',
          scrollable: document.scrollingElement.scrollHeight - innerHeight};
      });
      assert.ok(r.rows >= 10, `size ${size}: terminal too small (${r.rows} rows)`);
      assert.ok(r.scrollable <= 1, `size ${size}: the page can scroll by ${r.scrollable}px`);
      const rowH = r.h / r.rows, a = r.rows - 4;
      await page.mouse.move(r.x + 4, r.y + rowH * (a + 0.5));
      await page.mouse.down();
      await page.mouse.move(r.x + 120, r.y + rowH * (a + 2.5), {steps: 6});
      await page.mouse.up();
      const got = await page.evaluate(([a]) => {
        const t = window._zt.term, bf = t.buffer.active;
        const want = [a, a + 1, a + 2].map(i => bf.getLine(bf.viewportY + i).translateToString(true).trim());
        const sel = t.getSelection().split('\n').map(x => x.trim());
        window._zt.term.dispose(); window._zt.host.remove();
        return {want, sel};
      }, [a]);
      assert.equal(got.sel.length, 3, `size ${size}: selected ${JSON.stringify(got.sel)}`);
      assert.ok(got.want[0].endsWith(got.sel[0]), `size ${size}: first row ${JSON.stringify(got.sel[0])} is not in ${JSON.stringify(got.want[0])}`);
      assert.equal(got.sel[1], got.want[1], `size ${size}: middle row`);
      assert.ok(got.want[2].startsWith(got.sel[2]) && got.sel[2].length > 0, `size ${size}: last row ${JSON.stringify(got.sel[2])} vs ${JSON.stringify(got.want[2])}`);

      // a floating window moves exactly as far as the pointer
      const w = await page.evaluate(() => {
        const wo = addWindow(), el = document.getElementById('win-' + wo.id);
        wo.snap = null; wo.maximized = false; el.classList.remove('snapped', 'snapped-full');
        Object.assign(el.style, {width: '300px', height: '200px', left: '10px', top: '10px'});
        const hd = el.querySelector('.win-header').getBoundingClientRect(), b = el.getBoundingClientRect();
        return {id: wo.id, hx: hd.x + 60, hy: hd.y + hd.height / 2, x: b.x, y: b.y};
      });
      await page.mouse.move(w.hx, w.hy);
      await page.mouse.down();
      await page.mouse.move(w.hx + 60, w.hy + 40, {steps: 6});
      await page.mouse.up();
      const moved = await page.evaluate(id => { const b = document.getElementById('win-' + id).getBoundingClientRect(); return [b.x, b.y]; }, w.id);
      assert.ok(Math.abs(moved[0] - w.x - 60) <= 2 && Math.abs(moved[1] - w.y - 40) <= 2, `size ${size}: window moved ${moved[0] - w.x},${moved[1] - w.y} for a 60,40 drag`);
    }
    assert.deepEqual(errors, []);
  } finally {
    try { await setSize(page, 100); } catch (_) {}
    await browser.close();
  }
});
