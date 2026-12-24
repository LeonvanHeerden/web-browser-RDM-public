#!/usr/bin/env node
'use strict';

// The approval cards of AI apps in a real browser, with invented requests: a command of several
// lines stays as it is when it is edited, a refused change keeps the card and what was typed, and
// a request that can no longer be changed loses its editor.
//
//   WRM_URL=http://localhost:8780 WRM_USER=admin WRM_PASS=... node --test tools/test-mcp-cards.js
//
// Changes nothing. Skips when WRM_URL is not set.
const assert = require('node:assert/strict');
const {test} = require('node:test');

const url = process.env.WRM_URL;

test('approval cards keep what they show and what was typed', {skip: !url && 'WRM_URL not set', timeout: 120000}, async () => {
  const browser = await require('./browser').launch();
  try {
    const page = await (await browser.newContext({viewport: {width: 390, height: 844}})).newPage();
    const errors = [];
    page.on('pageerror', e => errors.push(e.stack));
    const command = '\ncat > ~/demo.conf <<EOF\nport=1\nEOF\nsystemctl --user restart demo';
    const soon = new Date(Date.now() + 600000).toISOString();
    const approval = {id: 'ap1', call_id: 'c1', tool: 'run_command', command, why: 'the command changes files', created: new Date().toISOString(), expires: soon, editable: true};
    const request = {session: 7, connection: 'demo-api', host: '192.0.2.10', client: 'Demo app', mode: 'ask', approval};
    const file = {session: 7, connection: 'demo-api', host: '192.0.2.10', client: 'Demo app', mode: 'ask',
      approval: {id: 'ap2', call_id: 'c2', tool: 'write_file', path: '/srv/demo.txt', diff: '+one\n+two', content: '\none\ntwo\n', created: approval.created, expires: soon, editable: true}};
    let pending = [request, file], sent = [], answer = {status: 200, body: {ok: true}};
    await page.route('**/api/mcp/active', route => route.fulfill({json: {live: [], pending}}));
    await page.route('**/api/ai/sessions/7/approvals/*', route => {
      sent.push(route.request().postDataJSON());
      return route.fulfill({status: answer.status, json: answer.body});
    });
    await page.goto(url);
    const status = await page.evaluate(async ([u, p]) => (await fetch('/api/auth/login', {method: 'POST',
      headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'}, body: JSON.stringify({username: u, password: p})})).status,
    [process.env.WRM_USER || 'admin', process.env.WRM_PASS || '']);
    assert.equal(status, 200, 'signed in');
    await page.goto(url);
    await page.waitForSelector('#top-bar', {state: 'visible'});
    await page.evaluate(() => loadMCP().then(() => wrmMCP.refresh()));
    await page.waitForSelector('#mcp-card-ap1', {state: 'attached'});
    // the button of the AI apps comes on top of the others: nothing may cover Lock
    for (const width of [320, 340, 360, 390, 430, 768, 1100]) {
      await page.setViewportSize({width, height: 844});
      await page.waitForTimeout(250);
      const covered = await page.evaluate(() => [...document.querySelectorAll('#top-bar button')].filter(b => {
        const r = b.getBoundingClientRect();
        if (!r.width) return false;
        const at = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
        return r.right > innerWidth + 1 || (at && !b.contains(at));
      }).map(b => b.id || b.className));
      assert.deepEqual(covered, [], `buttons of the top bar that something covers at ${width} px`);
      assert.ok(await page.isVisible('#btn-lock'), `Lock at ${width} px`);
    }
    await page.setViewportSize({width: 390, height: 844});
    if (process.env.SHOT) { await page.evaluate(() => wrmMCP.edit('ap1')); await page.screenshot({path: process.env.SHOT}); }

    // nothing typed: exactly the command of the AI, line by line
    answer = {status: 409, body: {error: 'WRM does not allow the changed version'}};
    await page.evaluate(() => { wrmMCP.edit('ap1'); return wrmMCP.decide(7, 'ap1', true); });
    assert.equal(sent.pop().command, command, 'the lines of the command');
    // refused: the card is still there with what was typed
    await page.evaluate(() => { document.getElementById('mcp-edv-ap1').value = 'one\ntwo'; return wrmMCP.decide(7, 'ap1', true); });
    assert.equal(sent.pop().command, 'one\ntwo');
    assert.equal(await page.evaluate(() => (document.getElementById('mcp-edv-ap1') || {}).value), 'one\ntwo', 'a refused change is lost');
    // the content of a file that starts with an empty line
    await page.evaluate(() => { wrmMCP.edit('ap2'); return wrmMCP.decide(7, 'ap2', true); });
    assert.equal(sent.pop().content, file.approval.content);

    // the approval inbox: what is typed for one request does not move into another
    await page.waitForFunction(() => window.wrmAIRail && wrmAIRail.openInbox);
    await page.evaluate(() => wrmAIRail.openInbox());
    const inInbox = (id, act) => `#air-inbox [data-aid="${id}"] ${act ? `[data-act="${act}"]` : '.rail-edit-input'}`;
    await page.click(inInbox('ap1', 'edit'));
    await page.fill(inInbox('ap1'), 'systemctl stop demo');
    await page.click('#air-inbox .rail-inbox-h [data-act="refresh"]');
    await page.waitForTimeout(300);
    assert.equal(await page.inputValue(inInbox('ap1')), 'systemctl stop demo', 'a refresh loses what was typed');
    await page.click(inInbox('ap2', 'edit'));
    assert.equal(await page.inputValue(inInbox('ap2')), file.approval.content, 'the text of another request');
    await page.click('#air-inbox [data-act="close-inbox"]');

    // kept for later: what was typed stays while WRM can still run it, and not when it cannot
    pending = [{...request, approval: {...approval, later: true, run_now: true}}];
    await page.evaluate(() => wrmMCP.refresh());
    await page.waitForFunction(() => document.querySelector('#mcp-card-ap1 .hint-box.warn'));
    assert.equal(await page.evaluate(() => (document.getElementById('mcp-edv-ap1') || {}).value), 'one\ntwo');
    pending = [{...request, session_ended: true, approval: {...approval, later: true}}];
    await page.evaluate(() => wrmMCP.refresh());
    await page.waitForFunction(() => document.getElementById('mcp-card-ap1') && !document.getElementById('mcp-edv-ap1'));

    answer = {status: 200, body: {ok: true}};
    pending = [];
    await page.evaluate(() => wrmMCP.decide(7, 'ap1', true));
    assert.equal(sent.pop().command, undefined, 'an approval without an editor sends no command');
    await page.waitForSelector('#mcp-card-ap1', {state: 'detached'});
    assert.deepEqual(errors, []);
  } finally {
    await browser.close();
  }
});
