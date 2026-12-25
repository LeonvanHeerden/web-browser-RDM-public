#!/usr/bin/env node
'use strict';

// Drives the dialogs and the sign-out of a running WRM in Chromium: what somebody typed is not
// lost by one key, a double click saves once, Escape is an answer, a hidden link in a terminal asks, and a sign-out
// that did not reach the server says so.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node tools/test-dialogs.js
//
// SHOTS=<folder> also saves pictures. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;
const shots = process.env.SHOTS;

test('dialogs and signing out', {skip: !url && 'WRM_URL not set'}, async t => {
  const browser = await require('./browser').launch();
  try {
    for (const [lang, width, height] of [['en', 1280, 800], ['hr', 390, 844]]) {
      const ctx = await browser.newContext({viewport: {width, height}, permissions: ['clipboard-read', 'clipboard-write']});
      const page = await ctx.newPage();
      const errors = [];
      page.on('pageerror', e => errors.push(e.message));
      page.on('console', m => { if (m.type() === 'error') errors.push(m.text()); });
      const shot = name => shots && page.screenshot({path: `${shots}/${lang}-${width}-${name}.png`});
      const text = k => page.evaluate(key => window.t ? window.t(key) : t(key), k);
      const open = id => page.evaluate(i => { const e = document.getElementById(i); return !!e && e.classList.contains('open'); }, id);
      const asked = async what => {
        await page.waitForSelector('#modal-dialog.open');
        const got = await page.textContent('#modal-dialog');
        assert.ok(got.includes(await text(what)), `${what}: ${got}`);
      };
      const answer = async yes => {
        await page.click(yes ? '#dialog-ok' : '#dialog-cancel');
        await page.waitForSelector('#modal-dialog.open', {state: 'detached'});
      };
      const api = (method, path, body) => page.evaluate(async ([m, p, b]) => {
        const r = await fetch(p, {method: m, headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: b ? JSON.stringify(b) : undefined});
        return r.headers.get('content-type')?.includes('json') ? r.json() : null;
      }, [method, path, body]);
      const snippet = async () => {
        await page.evaluate(() => { document.activeElement?.blur(); openSnippetModal(0); });
        await page.waitForFunction(() => document.activeElement?.id === 'sn-name'); // it takes the focus a moment later
      };
      const step = (name, fn) => t.test(`${name} (${lang}, ${width} px)`, fn);

      await page.goto(url);
      await page.evaluate(async ([u, p, l]) => {
        const h = {'Content-Type': 'application/json', 'X-WRM-Request': '1'};
        await fetch('/api/auth/login', {method: 'POST', headers: h, body: JSON.stringify({username: u, password: p})});
        await fetch('/api/auth/step-up', {method: 'POST', headers: h, body: JSON.stringify({password: p})});
        localStorage.setItem('wrm_lang', l);
      }, [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '', lang]);
      await page.goto(url);
      await page.waitForFunction(() => typeof currentUser !== 'undefined' && currentUser && window.wrmDrafts);
      await page.waitForTimeout(800);
      errors.length = 0; // the sign-in page itself asks who is signed in: 401

      await step('Escape asks when typed text would be lost', async () => {
        await snippet();
        await page.keyboard.press('Escape');
        assert.equal(await open('modal-snippet'), false, 'nothing typed: Escape closes at once');

        await snippet();
        await page.fill('#sn-name', 'Restart the demo');
        await page.click('#sn-cmd');
        await page.keyboard.type('systemctl restart demo-api');
        await page.keyboard.press('Escape');
        await asked('draft_leave_q');
        await page.waitForTimeout(300);
        await shot('leave');
        await answer(false);
        assert.equal(await open('modal-snippet'), true);
        assert.equal(await page.inputValue('#sn-cmd'), 'systemctl restart demo-api');
        await page.mouse.click(3, height - 3); // next to the dialog
        assert.equal(await open('modal-snippet'), true);
        await page.keyboard.press('Escape');
        await asked('draft_leave_q');
        await page.keyboard.press('Escape'); // closes the question, not the dialog behind it
        await page.waitForTimeout(200);
        assert.equal(await open('modal-snippet'), true, 'Escape in the question keeps the dialog');
        await page.keyboard.press('Escape');
        await asked('draft_leave_q');
        await answer(true);
        assert.equal(await open('modal-snippet'), false);

        await snippet();
        await page.keyboard.press('Escape');
        assert.equal(await open('modal-snippet'), false, 'what was typed the last time does not count');
      });

      await step('only a save says that the typed text is stored', async () => {
        await snippet();
        await page.click('#sn-cmd');
        await page.keyboard.type('uptime');
        await page.evaluate(() => showToast('demo.pdf downloaded', 'success'));
        await page.keyboard.press('Escape');
        await asked('draft_leave_q');
        await answer(false);
        await page.evaluate(() => { // a dialog that stays open after its Save
          const b = document.createElement('button');
          b.id = 'demo-save';
          b.onclick = () => showToast('Saved', 'success');
          document.querySelector('#modal-snippet .modal').append(b);
          b.click();
        });
        await page.keyboard.press('Escape');
        await page.waitForTimeout(200);
        assert.equal(await open('modal-snippet'), false, 'saved: Escape closes');
        await page.evaluate(() => document.getElementById('demo-save').remove());
      });

      await step('copying is not saving', async () => {
        await page.evaluate(() => wrmAddons.aiPrompt());
        await page.click('#addon-ai-text');
        await page.keyboard.type('an idea ');
        await page.click('#addon-ai-modal button.btn-sec:first-of-type');
        await page.waitForTimeout(400);
        await page.keyboard.press('Escape');
        await page.waitForSelector('#modal-dialog.open');
        await answer(true);
        assert.equal(await open('addon-ai-modal'), false);
      });

      await step('the sign-in to Bitwarden stays while its runtime is prepared', async () => {
        let installing = true, whole = 0, polls = 0;
        const runtime = () => ({supported: true, installed: true, outdated: installing, installed_cli_version: '2025.1.0', installing, phase: 'npm', log: [], started_at: new Date().toISOString()});
        await page.route('**/api/bitwarden', r => { whole++; return r.fulfill({json: {available: true, managed: true, status: 'locked', unlocked: false, userEmail: 'a@example.com', runtime: runtime()}}); });
        await page.route('**/api/bitwarden/runtime', r => { polls++; return r.fulfill({json: {runtime: runtime()}}); });
        await page.evaluate(() => openVault('bitwarden'));
        await page.waitForSelector('#bw-password');
        await page.focus('#bw-password');
        await page.keyboard.type('half a pass');
        await page.waitForFunction(text => document.getElementById('bw-rt').textContent.includes(text), await text('bw_rt_preparing'));
        for (let i = 0; i < 40 && polls < 2; i++) await page.waitForTimeout(200);
        await shot('bitwarden');
        assert.ok(polls >= 2, 'the progress is asked for');
        assert.equal(whole, 1, 'the form is drawn once');
        await page.keyboard.type('word');
        assert.equal(await page.inputValue('#bw-password'), 'half a password');
        installing = false;
        await page.waitForFunction(() => document.getElementById('bw-rt').textContent.trim() === '');
        assert.equal(await page.inputValue('#bw-password'), 'half a password');
        await page.unroute('**/api/bitwarden');
        await page.unroute('**/api/bitwarden/runtime');
        await page.evaluate(() => { document.getElementById('bw-password').value = ''; closeModal('modal-vault'); });
      });

      await step('the Bitwarden box says why its state cannot be read and stops asking', async () => {
        let polls = 0;
        await page.route('**/api/bitwarden', r => r.fulfill({json: {available: true, managed: true, status: 'locked', unlocked: false, runtime: {supported: true, installed: true, outdated: true, installing: true, phase: 'npm', log: []}}}));
        await page.route('**/api/bitwarden/runtime', r => { polls++; return r.fulfill({status: 403, json: {error: 'not for this account'}}); });
        await page.evaluate(() => openVault('bitwarden'));
        await page.waitForSelector('#bw-password');
        await page.waitForFunction(() => document.getElementById('bw-rt').textContent.includes('not for this account'));
        await page.waitForTimeout(3500);
        assert.equal(polls, 1);
        await page.unroute('**/api/bitwarden');
        await page.unroute('**/api/bitwarden/runtime');
        await page.evaluate(() => closeModal('modal-vault'));
      });

      await step('Escape is a No for a dialog that waits for an answer', async () => {
        const answered = page.evaluate(() => new Promise(resolve => {
          const m = document.createElement('div');
          m.className = 'modal-overlay';
          m.innerHTML = '<div class="modal"><button data-act="no">No</button><button data-act="yes">Yes</button></div>';
          for (const b of m.querySelectorAll('button')) b.onclick = () => { m.remove(); resolve(b.dataset.act); };
          document.body.append(m);
          m.classList.add('open');
        }));
        await page.waitForTimeout(100);
        await page.keyboard.press('Escape');
        assert.equal(await Promise.race([answered, page.waitForTimeout(2000)]), 'no');
      });

      await step('a double click saves once', async () => {
        const name = `Double ${lang}`;
        await page.route('**/api/snippets', async route => { // a slow server
          if (route.request().method() === 'POST') await new Promise(r => setTimeout(r, 400));
          await route.continue();
        });
        await snippet();
        await page.fill('#sn-name', name);
        await page.fill('#sn-cmd', 'uptime');
        await page.dblclick('#modal-snippet button[onclick*="saveSnippet"]');
        await page.waitForSelector('#modal-snippet.open', {state: 'detached'});
        await page.waitForTimeout(900);
        await page.unroute('**/api/snippets');
        const mine = (await api('GET', '/api/snippets')).filter(s => s.name === name);
        for (const s of mine) await api('DELETE', `/api/snippets/${s.id}`);
        assert.equal(mine.length, 1);
      });

      await step('Escape in the question for the password refuses the action', async () => {
        const name = `Confirm ${lang}`;
        let asks = 0;
        await page.route('**/api/snippets', async route => {
          if (route.request().method() !== 'POST' || ++asks > 1) return route.continue();
          await route.fulfill({status: 403, contentType: 'application/json', body: JSON.stringify({error: 'demo', step_up: true, password: true})});
        });
        await snippet();
        await page.fill('#sn-name', name);
        await page.fill('#sn-cmd', 'uptime');
        await page.click('#modal-snippet button[onclick*="saveSnippet"]');
        await page.waitForSelector('#modal-stepup.open');
        errors.length = 0; // the 403 of this test
        await page.waitForFunction(() => document.activeElement?.id === 'su-password');
        await page.keyboard.press('Escape');
        await page.waitForTimeout(200);
        assert.deepEqual([await open('modal-stepup'), await open('modal-snippet')], [false, true]);
        await page.click('#modal-snippet button[onclick*="saveSnippet"]'); // Save works again
        await page.waitForSelector('#modal-snippet.open', {state: 'detached', timeout: 5000});
        await page.unroute('**/api/snippets');
        const mine = (await api('GET', '/api/snippets')).filter(s => s.name === name);
        for (const s of mine) await api('DELETE', `/api/snippets/${s.id}`);
        assert.equal(mine.length, 1);
      });

      await step('Escape does not leave a file transfer without an answer', async () => {
        for (const [show, id, button] of [[`showPrecheckConflictDialog([{name: 'demo.txt'}])`, 'modal-precheck-conflicts', 'resolvePrecheck'],
          [`showConflictDialog('demo.txt', 1, '/srv/demo.txt')`, 'modal-conflict', 'resolveConflict']]) {
          await page.evaluate(code => { window.zzAnswer = ''; (0, eval)(code).then(x => { window.zzAnswer = x; }); }, show);
          await page.keyboard.press('Escape');
          assert.equal(await open(id), true, `${id}: its buttons are the answer`);
          await page.evaluate(() => { window.loadTransferSrcFiles = () => {}; });
          await page.click(`#${id} button[onclick*="${button}('skip')"]`);
          assert.deepEqual([await open(id), await page.evaluate(() => window.zzAnswer)], [false, 'skip']);
        }
      });

      await step('the notes of a connection', async () => {
        const name = `demo-notes-${lang}`;
        await api('POST', '/api/connections', {name, host: 'demo.example.com', protocol: 'ssh', username: 'demo', auth_method: 'password'});
        await page.evaluate(() => loadData());
        const id = await page.evaluate(n => conns.find(c => c.name === n).id, name);
        await page.evaluate(i => openNotes(i), id);
        await page.waitForSelector('#modal-notes.open');
        await page.fill('#notes-edit', 'the backup runs at 02:00');
        await page.keyboard.press('Escape');
        await asked('draft_leave_q');
        await answer(false);
        await page.click('#notes-save-btn');
        await page.waitForSelector('#notes-save-btn', {state: 'hidden'});
        await page.keyboard.press('Escape');
        assert.equal(await open('modal-notes'), false, 'saved notes close without a question');
        await api('DELETE', `/api/connections/${id}`);
      });

      await step('the Medium configuration editor', async () => {
        const json = body => route => route.fulfill({contentType: 'application/json', body: JSON.stringify(body)});
        await page.route('**/api/git/medium/native/config/files', json({files: [{name: 'servers.yml'}], can_edit: true, valid: true}));
        await page.route('**/api/git/medium/native/config/git', json({available: false}));
        await page.route('**/api/git/medium/native/config/file?*', json({name: 'servers.yml', hash: 'x', text: 'servers: []\n'}));
        const questions = [];
        let yes = false;
        const onDialog = d => { questions.push(d.message()); return yes ? d.accept() : d.dismiss(); };
        page.on('dialog', onDialog);
        await page.evaluate(() => loadGitModule().then(() => gitWorkspace.open()));
        const shown = () => page.evaluate(() => !!document.getElementById('mc-text'));
        await page.evaluate(() => gitWorkspace.nativeConfig());
        await page.waitForSelector('#mc-text');
        await page.keyboard.press('Escape');
        assert.deepEqual([await shown(), questions.length], [false, 0], 'an unchanged file closes at once');
        await page.evaluate(() => gitWorkspace.nativeConfig());
        await page.click('#mc-text');
        await page.keyboard.type('# demo');
        await page.keyboard.press('Escape');
        assert.deepEqual([await shown(), questions.length], [true, 1], 'Escape asks');
        await page.mouse.click(3, 8); // next to the dialog
        assert.deepEqual([await shown(), questions.length], [true, 2], 'a click next to it asks');
        yes = true;
        await page.focus('#mc-text');
        await page.keyboard.press('Escape');
        assert.deepEqual([await shown(), questions.length], [false, 3]);
        page.off('dialog', onDialog);
        await page.unroute('**/api/git/medium/native/config/files');
        await page.unroute('**/api/git/medium/native/config/git');
        await page.unroute('**/api/git/medium/native/config/file?*');
      });

      await step('a hidden link of a terminal', async () => {
        const link = await page.evaluate(async () => {
          window.opened = [];
          window.open = u => { window.opened.push(u); return null; };
          const box = Object.assign(document.createElement('div'), {id: 'zz-term'});
          box.style.cssText = 'position:fixed;left:0;top:0;width:380px;height:200px;z-index:99999';
          document.body.append(box);
          const term = window.zzTerm = new Terminal(termOptions());
          term.open(box);
          await new Promise(r => term.write('\x1b]8;;https://example.com/other\x07https://bank.example.com\x1b]8;;\x07', r));
          const row = box.querySelector('.xterm-screen').getBoundingClientRect();
          return {x: row.left + 40, y: row.top + 8};
        });
        await page.mouse.move(link.x + 10, link.y);
        await page.waitForTimeout(150);
        await page.mouse.move(link.x, link.y);
        await page.waitForTimeout(150);
        await page.mouse.click(link.x, link.y);
        await page.waitForSelector('#modal-dialog.open');
        await page.evaluate(() => { document.getElementById('zz-term').style.display = 'none'; });
        assert.match(await page.textContent('#modal-dialog'), /https:\/\/example\.com\/other/, 'the question names the real address');
        await answer(false);
        assert.deepEqual(await page.evaluate(() => window.opened), []);
        await page.evaluate(() => { currentUser.policy.terminal_links = 'off'; termOptions().linkHandler.activate(null, 'https://example.com/other'); });
        await page.waitForTimeout(200);
        assert.equal(await open('modal-dialog'), false);
        assert.deepEqual(await page.evaluate(() => window.opened), [], 'links are off');
        await page.evaluate(() => { window.zzTerm.dispose(); document.getElementById('zz-term').remove(); });
      });

      assert.deepEqual(errors, []);
      await step('a list that could not be loaded does not say that it is empty', async () => {
        await page.route('**/api/access/**', route => route.abort());
        await page.evaluate(() => openAccessInbox());
        await page.waitForFunction(key => document.getElementById('access-inbox-body').textContent.includes(t(key)), 'home_load_failed');
        assert.ok(!(await page.textContent('#access-inbox-body')).includes(await text('jit_inbox_none')));
        await shot('inbox');
        await page.unroute('**/api/access/**');
        await page.evaluate(() => refreshAccessBadge());
        await page.waitForFunction(key => document.getElementById('access-inbox-body').textContent.includes(t(key)), 'jit_inbox_none');
        assert.ok(!(await page.textContent('#access-inbox-body')).includes(await text('home_load_failed')));
        await page.evaluate(() => closeModal('modal-access-inbox'));
      });
      await step('signing out without a connection', async () => {
        await page.route('**/api/auth/logout', route => route.abort());
        await page.evaluate(() => { doLogout(); });
        await asked('logout_failed');
        await page.waitForTimeout(300);
        await shot('logout');
        await answer(false);
        assert.equal((await api('GET', '/api/auth/me')).username, process.env.WRM_USER || 'admin', 'still signed in, and the page says so');
        await page.evaluate(() => { doLogout(); });
        await asked('logout_failed');
        await page.unroute('**/api/auth/logout');
        await Promise.all([page.waitForNavigation(), page.click('#dialog-ok')]);
        assert.equal(await page.evaluate(async () => (await fetch('/api/auth/me')).status), 401);
      });
      await ctx.close();
    }
  } finally {
    await browser.close();
  }
});
