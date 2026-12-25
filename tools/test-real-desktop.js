#!/usr/bin/env node
'use strict';

// Opens desktops on real servers in Chromium: signs in, types in a terminal with a Croatian
// keyboard, and sends a text through the clipboard there and back.
//
//   eval "$(sudo tools/real-systems/desktop.sh start)"      the servers, and WRM_GUACD_ADDRESS for WRM
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-real-desktop.js
//
// Skips when WRM_URL, or WRM_REAL_RDP / WRM_REAL_VNC, is not set. WRM_SHOTS names a directory for screenshots.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const headers = {'Content-Type': 'application/json', 'X-WRM-Request': '1'};

async function signIn(browser, opts) {
  const page = await (await browser.newContext(Object.assign({viewport: {width: 1300, height: 850}, permissions: ['clipboard-read', 'clipboard-write']}, opts))).newPage();
  page.api = (path, method, body) => page.evaluate(async ([p, m, h, b]) => (await fetch(p, {method: m, headers: h, body: b && JSON.stringify(b)})).json(), [path, method, headers, body]);
  await page.goto(url);
  const me = await page.api('/api/auth/login', 'POST', {username: process.env.WRM_USER || 'admin', password: process.env.WRM_PASS || ''});
  assert.ok(!me.error, me.error);
  await page.goto(url);
  await page.waitForSelector('#top-bar', {state: 'visible'});
  return page;
}

// openDesk opens the connection in a new window and gives its state once it is connected or has failed.
async function openDesk(page, id) {
  await page.evaluate(async i => {
    await loadData();
    const wo = window.deskWin = addWindow();
    wo.connId = i;
    setWinMode(wo.id, defaultWinMode(conns.find(c => c.id === i)));
  }, id);
  await page.waitForFunction(() => deskWin.desk && (deskWin.desk.connected || deskWin.desk.error), null, {timeout: 40000});
  return page.evaluate(() => ({connected: deskWin.desk.connected, text: document.getElementById('dov-' + deskWin.id).innerText}));
}

// typeText sends real key events: "|" is AltGr+W, as on a Croatian keyboard.
async function typeText(page, text) {
  const cdp = await page.context().newCDPSession(page);
  const key = (type, code, k, vk, extra) => cdp.send('Input.dispatchKeyEvent', Object.assign({type, code, key: k, windowsVirtualKeyCode: vk}, extra));
  for (const ch of text) {
    if (ch === '|') {
      await key('rawKeyDown', 'AltRight', 'AltGraph', 225, {location: 2});
      await key('keyDown', 'KeyW', ch, 87, {text: ch});
      await key('keyUp', 'KeyW', ch, 87);
      await key('keyUp', 'AltRight', 'AltGraph', 225, {location: 2});
    } else {
      await page.keyboard.press(ch === '\n' ? 'Enter' : ch);
    }
    await page.waitForTimeout(25);
  }
}

for (const [protocol, text, options] of [['RDP', 'čćšđž @€', {security: 'tls', ignore_cert: 'false'}], ['VNC', 'é ü @', {clipboard_encoding: 'ISO8859-1'}]]) {
  const target = process.env['WRM_REAL_' + protocol];
  test(protocol + ': sign in, keyboard, clipboard', {skip: (!url || !target) && `WRM_URL or WRM_REAL_${protocol} not set`}, async () => {
    const u = new URL(target);
    const browser = await require('./browser').launch();
    let id, page;
    const shot = name => process.env.WRM_SHOTS && page.screenshot({path: `${process.env.WRM_SHOTS}/${protocol}-${name}.png`});
    try {
      page = await signIn(browser);
      await page.api('/api/admin/settings', 'PUT', {desktop_clipboard: '1'}); // off on a new installation
      const c = await page.api('/api/connections', 'POST', {name: 'demo-' + protocol, protocol, host: u.host, username: u.username, auth_method: 'PASSWORD', password: u.password, options});
      assert.ok(c.id, JSON.stringify(c));
      id = c.id;
      const state = await openDesk(page, id);
      assert.ok(state.connected, state.text);
      let got = '';
      for (let attempt = 0; attempt < 5 && got !== 'ok:' + text; attempt++) {
        await page.waitForTimeout(6000); // the session starts its terminal; the first one of a server takes longer
        await shot('open');
        const box = await page.evaluate(() => { const r = deskWin.desk.client.getDisplay().getElement().getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; });
        await page.evaluate(s => { document.activeElement.blur(); return navigator.clipboard.writeText(s); }, text);
        await page.mouse.click(box[0], box[1], {delay: 80}); // the focus sends the clipboard
        await page.waitForTimeout(1500);
        await typeText(page, '\nxclip -o -sel c | sed s/^/ok:/ | xclip -sel c\n');
        for (let i = 0; i < 40 && got !== 'ok:' + text; i++) {
          await page.waitForTimeout(250);
          got = await page.evaluate(() => navigator.clipboard.readText());
        }
      }
      await shot('typed');
      assert.equal(got, 'ok:' + text);

      if (protocol === 'RDP') { // the server follows the window
        const width = () => page.evaluate(() => deskWin.desk.client.getDisplay().getWidth());
        const before = await width();
        await page.evaluate(() => toggleMaximize(deskWin.id));
        for (let i = 0; i < 40 && await width() <= before; i++) await page.waitForTimeout(250);
        assert.ok(await width() > before, `still ${before} pixels wide`);
        await shot('maximized');
      }
    } finally {
      if (page && id) {
        await page.evaluate(() => closeWindow(deskWin.id)).catch(() => {});
        await page.api('/api/connections/' + id, 'DELETE').catch(() => {});
      }
      await browser.close();
    }
  });
}

test('a VNC server that refuses the password says so, on a phone too', {skip: (!url || !process.env.WRM_REAL_VNC) && 'WRM_URL or WRM_REAL_VNC not set'}, async () => {
  const browser = await require('./browser').launch();
  try {
    const page = await signIn(browser, {viewport: {width: 390, height: 844}, isMobile: true, hasTouch: true});
    const c = await page.api('/api/connections', 'POST', {name: 'demo-wrong', protocol: 'VNC', host: new URL(process.env.WRM_REAL_VNC).host, auth_method: 'PASSWORD', password: 'wrong'});
    const state = await openDesk(page, c.id);
    assert.ok(!state.connected && state.text.length > 20, state.text);
    if (process.env.WRM_SHOTS) await page.screenshot({path: process.env.WRM_SHOTS + '/VNC-wrong.png'});
    await page.api('/api/connections/' + c.id, 'DELETE');
  } finally {
    await browser.close();
  }
});
