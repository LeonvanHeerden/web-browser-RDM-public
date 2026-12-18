// WRM PRO Home dashboard and onboarding checklist (v14.33.0, UX-05 MVP).
// One panel with the daily overview: server health, pending approvals, running work,
// security posture, pinned connections, quick actions and a six-step setup checklist for
// administrators. Everything is read-only here: actions open the normal windows and keep
// their permissions and confirmations; checklist state stays per user in this browser.
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      home_title: 'Home', home_tab: 'Home', home_greet_morning: 'Good morning', home_greet_afternoon: 'Good afternoon',
      home_greet_evening: 'Good evening', home_welcome: '{greet}, {name}', home_sub: 'Here is what needs your attention today.',
      home_refresh: 'Refresh', home_servers: 'Servers', home_servers_sub: '{n} saved',
      home_up: '{n} up', home_down: '{n} down', home_no_status: 'Status checks are off',
      home_approvals: 'Pending approvals', home_approvals_sub: 'changes waiting for a decision',
      home_running: 'Running now', home_running_sub: 'AI sessions, AI apps and Git checks',
      home_security: 'Security posture', home_security_sub: '{n} checks',
      home_sec_ok: 'All checks passed', home_sec_warn: '{n} warnings', home_sec_bad: '{n} problems',
      home_sec_open: 'Open security', home_open_activity: 'Open Activity',
      home_favorites: 'Pinned connections', home_no_favorites: 'Pin a connection with the star in the sidebar to see it here.',
      home_quick: 'Quick actions', home_qa_add: 'New connection', home_qa_quick: 'Quick connect', home_qa_monitoring: 'Monitoring',
      home_qa_logs: 'Logs', home_qa_git: 'Git workspace', home_qa_activity: 'Activity',
      home_setup: 'Setup checklist', home_setup_progress: '{done} of {total} done', home_setup_hide: 'Hide checklist',
      home_setup_show: 'Setup checklist', home_setup_done: 'Setup complete', home_setup_manual: 'Mark done',
      home_setup_open: 'Open', home_setup_auto: 'Detected automatically',
      home_step_add: 'Add and test a server', home_step_add_d: 'Save your first SSH or remote desktop server and test the connection before you rely on it.',
      home_step_https: 'Put WRM behind HTTPS or a reverse proxy', home_step_https_d: 'Protect passwords, sessions and terminal traffic on the way to the browser.',
      home_step_backup: 'Set up backups', home_step_backup_d: 'Keep copies of the database, data folder and encryption key so a lost disk is not a lost installation.',
      home_step_invite: 'Invite a user or team', home_step_invite_d: 'Create separate accounts instead of sharing the administrator login; give only the access each person needs.',
      home_step_ai: 'Set the AI policy', home_step_ai_d: 'Decide who may use AI, which providers are allowed and in which mode; changes still ask unless you allow more.',
      home_step_mcp: 'Connect an AI app', home_step_mcp_d: 'Connect an AI app over MCP with scoped access; every change follows the same approval rules.',
      home_last: 'Updated {t}', home_load_failed: 'Some data could not be loaded; showing what is available.',
    });
    Object.assign(LANGS.hr, {
      home_title: 'Početna', home_tab: 'Početna', home_greet_morning: 'Dobro jutro', home_greet_afternoon: 'Dobar dan',
      home_greet_evening: 'Dobra večer', home_welcome: '{greet}, {name}', home_sub: 'Ovo danas treba tvoju pažnju.',
      home_refresh: 'Osvježi', home_servers: 'Poslužitelji', home_servers_sub: '{n} spremljeno',
      home_up: '{n} radi', home_down: '{n} ne radi', home_no_status: 'Provjere stanja su isključene',
      home_approvals: 'Odobrenja na čekanju', home_approvals_sub: 'promjene čekaju odluku',
      home_running: 'Sada radi', home_running_sub: 'AI sesije, AI aplikacije i Git provjere',
      home_security: 'Sigurnosno stanje', home_security_sub: '{n} provjera',
      home_sec_ok: 'Sve provjere su prošle', home_sec_warn: '{n} upozorenja', home_sec_bad: '{n} problema',
      home_sec_open: 'Otvori sigurnost', home_open_activity: 'Otvori Aktivnost',
      home_favorites: 'Pričvršćene veze', home_no_favorites: 'Pričvrsti vezu zvjezdicom u sidebaru i pojavit će se ovdje.',
      home_quick: 'Brze radnje', home_qa_add: 'Nova veza', home_qa_quick: 'Brzo spajanje', home_qa_monitoring: 'Nadzor',
      home_qa_logs: 'Logovi', home_qa_git: 'Git radni prostor', home_qa_activity: 'Aktivnost',
      home_setup: 'Kontrolna lista postavljanja', home_setup_progress: '{done} od {total} gotovo', home_setup_hide: 'Sakrij listu',
      home_setup_show: 'Kontrolna lista postavljanja', home_setup_done: 'Postavljanje je gotovo', home_setup_manual: 'Označi kao gotovo',
      home_setup_open: 'Otvori', home_setup_auto: 'Prepoznaje se automatski',
      home_step_add: 'Dodaj i testiraj poslužitelj', home_step_add_d: 'Spremi prvi SSH ili udaljeni poslužitelj i testiraj vezu prije nego se na nju osloniš.',
      home_step_https: 'Stavi WRM iza HTTPS-a ili reverse proxyja', home_step_https_d: 'Zaštiti lozinke, sesije i promet terminala na putu do preglednika.',
      home_step_backup: 'Postavi sigurnosne kopije', home_step_backup_d: 'Čuvaj kopije baze, mape podataka i ključa za šifriranje da izgubljeni disk ne znači izgubljenu instalaciju.',
      home_step_invite: 'Pozovi korisnika ili tim', home_step_invite_d: 'Otvori zasebne račune umjesto dijeljenja administratorske prijave; daj samo pristup koji osoba treba.',
      home_step_ai: 'Postavi AI politiku', home_step_ai_d: 'Odluči kome je AI dopušten, koji su pružatelji dozvoljeni i u kojem načinu; promjene i dalje pitaju osim ako dopustiš više.',
      home_step_mcp: 'Poveži AI aplikaciju', home_step_mcp_d: 'Poveži AI aplikaciju preko MCP-a s ograničenim pristupom; svaka promjena slijedi ista pravila odobrenja.',
      home_last: 'Osvježeno {t}', home_load_failed: 'Dio podataka nije se mogao učitati; prikazano je ono što je dostupno.',
    });
  }

  const $ = id => document.getElementById(id);
  const tf = (k, v) => { let s = t(k); for (const n in (v || {})) s = s.split('{' + n + '}').join(String(v[n])); return s; };
  async function api(method, url) {
    const r = await fetch(url, {method, headers: {}});
    if (!r.ok) throw new Error('HTTP ' + r.status);
    return r.json().catch(() => ({}));
  }
  function signedIn() { return typeof currentUser !== 'undefined' && !!currentUser && !(typeof isCollabMode !== 'undefined' && isCollabMode); }
  function isAdmin() { return signedIn() && !!currentUser.is_admin; }
  function ukey(prefix) { return prefix + ((typeof currentUser !== 'undefined' && currentUser && currentUser.id) || 0); }
  function readLocal(k, def) { try { const v = JSON.parse(localStorage.getItem(k) || 'null'); return v == null ? def : v; } catch (_) { return def; } }
  function writeLocal(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch (_) {} }
  function arr(v) { return Array.isArray(v) ? v : []; }

  // ── pure builders (also used by tests) ────────────────────────────────────
  const ONBOARDING = [
    {id: 'add_server', title: 'home_step_add', desc: 'home_step_add_d', action: 'add', manual: false},
    {id: 'https', title: 'home_step_https', desc: 'home_step_https_d', action: 'https', manual: true},
    {id: 'backup', title: 'home_step_backup', desc: 'home_step_backup_d', action: 'backup', manual: true},
    {id: 'invite', title: 'home_step_invite', desc: 'home_step_invite_d', action: 'invite', manual: true},
    {id: 'ai_policy', title: 'home_step_ai', desc: 'home_step_ai_d', action: 'ai_policy', manual: true},
    {id: 'connect_ai', title: 'home_step_mcp', desc: 'home_step_mcp_d', action: 'connect_ai', manual: true},
  ];
  function onboardingSteps(inp) {
    const x = inp || {}, manual = x.manual || {};
    const auto = {
      add_server: Number(x.savedConns) > 0,
      https: !!x.https,
      invite: Number(x.users) > 1,
      connect_ai: Number(x.aiLive) > 0,
    };
    const steps = ONBOARDING.map(s => Object.assign({}, s, {done: !!auto[s.id] || !!manual[s.id], auto: !!auto[s.id]}));
    return {steps, done: steps.filter(s => s.done).length, total: steps.length};
  }
  function healthSummary(inp) {
    const x = inp || {};
    const status = x.status && x.status.enabled ? (x.status.connections || {}) : null;
    const conns = arr(x.conns).filter(c => c && !c.temporary);
    let up = 0, down = 0;
    if (status) for (const c of conns) { const st = status[c.id]; if (st && st.state === 'up') up++; else if (st && st.state === 'down') down++; }
    const pending = arr(x.pending).length;
    const activeAI = arr(x.activeAI).length;
    const liveApps = arr(x.liveApps).length;
    const gitRun = !!(x.gitJob && x.gitJob.state === 'running');
    const secAll = x.security && Array.isArray(x.security.checks) ? x.security.checks : null;
    const sec = secAll ? secAll.filter(c => c && c.status !== 'info') : null;
    const secCount = sec ? {ok: sec.filter(c => c.status === 'ok').length, warn: sec.filter(c => c.status === 'warn').length,
      bad: sec.filter(c => c.status === 'bad' || c.status === 'fail').length, total: sec.length} : null;
    return {conns: conns.length, up, down, status: !!status, pending, activeAI, liveApps, gitRun,
      running: activeAI + liveApps + (gitRun ? 1 : 0), security: secCount};
  }
  function greetingKey(d) {
    const h = (d || new Date()).getHours();
    return h < 12 ? 'home_greet_morning' : h < 18 ? 'home_greet_afternoon' : 'home_greet_evening';
  }
  function stepAction(id) {
    if (id === 'add_server') { if (typeof openConnModal === 'function') openConnModal(null); return; }
    if (id === 'https' || id === 'backup') { if (typeof openHelp === 'function') openHelp('updates-backup'); return; }
    if (id === 'invite') { openAdmin('users'); return; }
    if (id === 'ai_policy') { openAdmin('ai'); return; }
    if (id === 'connect_ai') { openAdmin('mcp'); return; }
  }
  function openAdmin(tab) {
    if (!isAdmin()) return;
    try { adminTab = tab; } catch (_) {}
    if (typeof openAdminPanel === 'function') openAdminPanel();
  }
  function openHomeConn(c) {
    if (!c) return;
    if (typeof closeDrawers === 'function') closeDrawers();
    if (typeof markConnRecent === 'function') markConnRecent(c.id);
    if (typeof isWebConn === 'function' && isWebConn(c)) { if (typeof openWebConn === 'function') openWebConn(c); return; }
    if (typeof deskBlocked === 'function' && deskBlocked(c)) { if (typeof showToast === 'function') showToast(t('ux_desk_off'), 'warning', 6000); return; }
    if (typeof addWindow === 'function' && typeof setWinMode === 'function') {
      const wo = addWindow();
      wo.connId = c.id;
      setWinMode(wo.id, typeof defaultWinMode === 'function' ? defaultWinMode(c) : 'terminal');
    }
  }

  // ── panel ────────────────────────────────────────────────────────────────
  const state = {data: null, manual: {}, hidden: false, loaded: false, inflight: false, error: false, updated: '', timer: null};
  function root() { return $('pnl-home'); }
  function ensureDOM() {
    const el = root();
    if (!el) return null;
    if (!el.dataset.ready) {
      el.dataset.ready = '1';
      el.innerHTML = '<div class="home" id="home-main"></div>';
      el.addEventListener('click', onClick);
      el.addEventListener('change', onChange);
    }
    return el;
  }
  function loadPrefs() {
    state.manual = readLocal(ukey('wrm_onboarding_'), {});
    if (!state.manual || typeof state.manual !== 'object' || Array.isArray(state.manual)) state.manual = {};
    state.hidden = !!readLocal(ukey('wrm_onboarding_hidden_'), false);
  }
  function saveManual() { writeLocal(ukey('wrm_onboarding_'), state.manual); }
  function saveHidden(v) { state.hidden = !!v; writeLocal(ukey('wrm_onboarding_hidden_'), state.hidden); }

  function pageHead() {
    const name = (typeof currentUser !== 'undefined' && currentUser && (currentUser.display_name || currentUser.username)) || '';
    const greet = t(greetingKey());
    return `<div class="home-head"><div class="home-headtx"><b>🏠 ${esc(tf('home_welcome', {greet, name}))}</b><div class="home-sub">${esc(t('home_sub'))}</div></div>
      <span class="home-sp"></span><button type="button" class="icon-btn" data-home-act="refresh" title="${esc(t('home_refresh'))}" aria-label="${esc(t('home_refresh'))}">↻</button></div>`;
  }
  function cardsHTML(h) {
    const sec = h.security;
    const secText = !sec ? '' : (sec.bad ? tf('home_sec_bad', {n: sec.bad}) : sec.warn ? tf('home_sec_warn', {n: sec.warn}) : t('home_sec_ok'));
    const secCls = !sec ? '' : (sec.bad ? 'bad' : sec.warn ? 'warn' : 'ok');
    const serverSub = h.status ? [h.up ? tf('home_up', {n: h.up}) : '', h.down ? tf('home_down', {n: h.down}) : ''].filter(Boolean).join(' · ') || tf('home_servers_sub', {n: h.conns}) : tf('home_servers_sub', {n: h.conns});
    const serverHint = h.status ? '' : `<div class="home-card-hint">${esc(t('home_no_status'))}</div>`;
    const cards = [
      `<div class="home-card${h.down ? ' home-warn' : ''}"><div class="home-k">${esc(t('home_servers'))}</div><div class="home-v">${h.conns}</div><div class="home-s">${esc(serverSub)}</div>${serverHint}</div>`,
      `<div class="home-card${h.pending ? ' home-warn' : ''}"><div class="home-k">${esc(t('home_approvals'))}</div><div class="home-v">${h.pending}</div><div class="home-s">${esc(t('home_approvals_sub'))}</div></div>`,
      `<div class="home-card${h.running ? ' home-live' : ''}"><div class="home-k">${esc(t('home_running'))}</div><div class="home-v">${h.running}</div><div class="home-s">${esc(t('home_running_sub'))}</div></div>`,
    ];
    if (sec) cards.push(`<div class="home-card home-${secCls}"><div class="home-k">${esc(t('home_security'))}</div><div class="home-v">${sec.ok}/${sec.total}</div><div class="home-s">${esc(secText)}</div><button type="button" class="btn-sec btn-sm home-card-btn" data-home-act="security">${esc(t('home_sec_open'))}</button></div>`);
    return `<div class="home-cards">${cards.join('')}</div>`;
  }
  function setupHTML(s) {
    if (!isAdmin() || state.hidden) return '';
    const rows = s.steps.map(st => `<div class="home-step${st.done ? ' on' : ''}" data-step="${st.id}">
      <div class="home-step-ck">${st.manual
        ? `<input type="checkbox" data-step-toggle="${st.id}" ${st.done ? 'checked' : ''} aria-label="${esc(t('home_setup_manual'))}">`
        : `<span class="home-step-mark" title="${esc(t('home_setup_auto'))}">${st.done ? '✓' : '•'}</span>`}</div>
      <div class="home-step-tx"><div class="home-step-tt">${esc(t(st.title))}</div><div class="home-step-d">${esc(t(st.desc))}</div></div>
      <button type="button" class="btn-sec btn-sm" data-step-open="${st.id}">${esc(t('home_setup_open'))}</button></div>`).join('');
    return `<div class="home-card home-setup"><div class="home-setup-head"><b>${esc(t('home_setup'))}</b><span class="pill ${s.done === s.total ? 'ok' : ''}">${esc(tf('home_setup_progress', {done: s.done, total: s.total}))}</span>
      <span class="home-sp"></span><button type="button" class="btn-sec btn-sm" data-home-act="hide-setup">${esc(t('home_setup_hide'))}</button></div>
      ${s.done === s.total ? `<div class="hint-box ok" style="margin-bottom:6px;">${esc(t('home_setup_done'))}</div>` : ''}${rows}</div>`;
  }
  function favoritesHTML() {
    const pinned = typeof pinnedConns === 'function' ? pinnedConns() : [];
    const list = arr(state.data && state.data.conns).filter(c => c && pinned.includes(c.id));
    const body = list.length ? `<div class="home-favs">${list.slice(0, 12).map(c => {
      const st = typeof connStatusOf === 'function' ? connStatusOf(c) : null;
      return `<button type="button" class="home-fav" data-home-conn="${Number(c.id)}" title="${esc(c.name + ' · ' + c.host)}">
        <span class="home-fav-dot${st ? ' ' + (st.state === 'up' ? 'up' : 'down') : ''}"></span><span class="home-fav-name">${esc(c.name)}</span>
        <span class="home-fav-host">${esc(c.host)}</span></button>`;
    }).join('')}</div>` : `<div class="home-empty">${esc(t('home_no_favorites'))}</div>`;
    return `<div class="home-card"><div class="home-card-h"><b>${esc(t('home_favorites'))}</b></div>${body}</div>`;
  }
  function quickHTML() {
    const pol = (typeof currentUser !== 'undefined' && currentUser && currentUser.policy) || {};
    const acts = [['add', 'home_qa_add', '＋'], ['quick', 'home_qa_quick', '⚡'], ['monitoring', 'home_qa_monitoring', '📈'], ['logs', 'home_qa_logs', '📜']];
    if (pol.git) acts.push(['git', 'home_qa_git', '⎇']);
    acts.push(['activity', 'home_qa_activity', '🗂']);
    return `<div class="home-card"><div class="home-card-h"><b>${esc(t('home_quick'))}</b></div><div class="home-quick">${acts.map(([a, k, ico]) =>
      `<button type="button" class="btn-sec btn-sm" data-home-act="${a}">${esc(ico + ' ' + t(k))}</button>`).join('')}</div></div>`;
  }
  function render() {
    const el = ensureDOM();
    if (!el) return;
    const box = $('home-main');
    if (!box) return;
    if (!signedIn()) { box.innerHTML = ''; return; }
    loadPrefs();
    const d = state.data || {};
    const h = healthSummary(d);
    const s = onboardingSteps({savedConns: h.conns, https: d.https, users: d.users, aiLive: d.aiLive, manual: state.manual});
    const setupHidden = isAdmin() && state.hidden ? `<div class="home-card home-setup-hint"><span>${esc(t('home_setup'))}</span><span class="home-sp"></span><button type="button" class="btn-sec btn-sm" data-home-act="show-setup">${esc(t('home_setup_show'))}</button></div>` : '';
    box.innerHTML = `${pageHead()}${state.error ? `<div class="hint-box warn">${esc(t('home_load_failed'))}</div>` : ''}
      ${setupHidden}${setupHTML(s)}${cardsHTML(h)}${favoritesHTML()}${quickHTML()}
      ${state.updated ? `<div class="home-last">${esc(tf('home_last', {t: fmtTime(state.updated)}))}</div>` : ''}`;
  }

  async function refresh() {
    if (!signedIn()) { state.data = null; state.loaded = false; render(); updateTop(); return; }
    if (state.inflight) return;
    state.inflight = true;
    try {
      const admin = isAdmin();
      const reqs = [
        api('GET', '/api/connections').catch(() => null),
        api('GET', '/api/status').catch(() => null),
        api('GET', '/api/mcp/active').catch(() => null),
        api('GET', '/api/ai/config').catch(() => null),
        api('GET', '/api/git/check/jobs/current').catch(() => null),
      ];
      if (admin) reqs.push(api('GET', '/api/admin/security').catch(() => null), api('GET', '/api/admin/users').catch(() => null));
      const [connections, status, active, aiCfg, git, security, users] = await Promise.all(reqs);
      if (!signedIn()) return;
      const act = active || {};
      state.data = {
        conns: Array.isArray(connections) ? connections : (typeof conns !== 'undefined' ? conns : []),
        status: status || null,
        pending: arr(act.pending),
        liveApps: arr(act.live),
        activeAI: arr(aiCfg && aiCfg.active),
        aiLive: arr(act.live).length,
        gitJob: git && git.job ? git.job : null,
        security: admin ? security : null,
        users: admin && Array.isArray(users) ? users.length : 0,
        https: (typeof location !== 'undefined' && location.protocol === 'https:'),
      };
      state.updated = new Date().toISOString();
      state.error = !status;
      state.loaded = true;
      render();
      updateTop();
    } finally {
      state.inflight = false;
    }
  }
  function clearState() {
    state.data = null; state.loaded = false; state.error = false; state.updated = '';
    render(); updateTop();
  }
  function updateTop() {
    const btn = $('btn-home');
    if (btn) btn.style.display = signedIn() ? '' : 'none';
  }
  function open() {
    if (!signedIn()) return;
    if (window.wrmLayout && wrmLayout.ready && wrmLayout.ready()) {
      if (wrmLayout.isHidden && wrmLayout.isHidden('home')) wrmLayout.show('home');
      else wrmLayout.activate('home', {reveal: true});
    }
    ensureDOM();
    shown();
  }
  function shown() { ensureDOM(); render(); refresh(); }
  function langChanged() { render(); }
  function onClick(e) {
    const connBtn = e.target.closest('[data-home-conn]');
    if (connBtn) {
      const id = Number(connBtn.dataset.homeConn);
      const c = arr(state.data && state.data.conns).find(x => x && x.id === id);
      if (c) openHomeConn(c);
      return;
    }
    const stepBtn = e.target.closest('[data-step-open]');
    if (stepBtn) { stepAction(stepBtn.dataset.stepOpen); return; }
    const act = e.target.closest('[data-home-act]');
    if (!act) return;
    const a = act.dataset.homeAct;
    if (a === 'refresh') refresh();
    else if (a === 'add') { if (typeof openConnModal === 'function') openConnModal(null); }
    else if (a === 'quick') { if (typeof openQuickModal === 'function') openQuickModal(); }
    else if (a === 'monitoring') { if (typeof openMonitoring === 'function') openMonitoring(); }
    else if (a === 'logs') { if (typeof openMonitoring === 'function') openMonitoring('logs'); }
    else if (a === 'git') { if (typeof openGit === 'function') openGit(); }
    else if (a === 'activity') { if (window.wrmActivityCenter) wrmActivityCenter.open(); }
    else if (a === 'security') { if (isAdmin()) openAdmin('security'); }
    else if (a === 'hide-setup') { saveHidden(true); render(); }
    else if (a === 'show-setup') { saveHidden(false); render(); }
  }
  function onChange(e) {
    const cb = e.target.closest('[data-step-toggle]');
    if (!cb) return;
    const id = cb.dataset.stepToggle;
    if (!id) return;
    if (cb.checked) state.manual[id] = true; else delete state.manual[id];
    saveManual();
    render();
  }

  const CSS = `
  #pnl-home { display:flex; flex-direction:column; height:100%; min-height:0; overflow:hidden; }
  .home { flex:1; min-height:0; overflow-y:auto; padding:8px; display:flex; flex-direction:column; gap:8px; font-size:12px; }
  .home-head { display:flex; align-items:flex-start; gap:6px; }
  .home-headtx { flex:1; min-width:0; }
  .home-headtx b { display:block; font-size:13px; line-height:1.35; overflow-wrap:anywhere; }
  .home-sub { font-size:11px; color:var(--text2,#a7b3c4); margin-top:2px; }
  .home-sp { flex:1; }
  .home-card { border:1px solid var(--border,#2a3342); border-radius:9px; background:var(--bg,#11151c); padding:8px; min-width:0; }
  .home-card-h { display:flex; align-items:center; gap:6px; margin-bottom:6px; }
  .home-card-h b { flex:1; font-size:12px; }
  .home-cards { display:grid; grid-template-columns:repeat(auto-fit,minmax(118px,1fr)); gap:6px; }
  .home-card.home-warn { border-color:rgba(var(--yellow,#f59e0b),.6); }
  .home-card.home-bad { border-color:rgba(var(--red,#f87171),.65); }
  .home-card.home-live .home-v { color:var(--green,#34d399); }
  .home-k { font-size:10.5px; text-transform:uppercase; letter-spacing:.04em; color:var(--text3,#8b96a6); }
  .home-v { font-size:20px; font-weight:600; line-height:1.25; margin-top:2px; }
  .home-s { font-size:11px; color:var(--text2,#a7b3c4); overflow-wrap:anywhere; line-height:1.35; }
  .home-card-hint { font-size:10.5px; color:var(--text3,#8b96a6); margin-top:3px; }
  .home-card-btn { margin-top:6px; }
  .home-setup-head { display:flex; align-items:center; gap:6px; flex-wrap:wrap; margin-bottom:6px; }
  .home-setup-hint { display:flex; align-items:center; gap:6px; font-size:11.5px; }
  .home-step { display:flex; gap:7px; align-items:flex-start; padding:6px 0; border-top:1px solid var(--border,#2a3342); }
  .home-step:first-of-type { border-top:0; }
  .home-step-ck { flex:none; width:18px; padding-top:1px; text-align:center; }
  .home-step-ck input { width:auto; margin:0; }
  .home-step-mark { color:var(--text3,#8b96a6); font-weight:700; }
  .home-step.on .home-step-mark { color:var(--green,#34d399); }
  .home-step-tx { flex:1; min-width:0; }
  .home-step-tt { font-size:12px; font-weight:600; line-height:1.35; overflow-wrap:anywhere; }
  .home-step.on .home-step-tt { color:var(--text2,#a7b3c4); }
  .home-step-d { font-size:11px; color:var(--text2,#a7b3c4); line-height:1.4; overflow-wrap:anywhere; margin-top:1px; }
  .home-favs { display:flex; flex-direction:column; gap:4px; }
  .home-fav { display:flex; align-items:center; gap:6px; width:100%; text-align:left; background:var(--bg2,#171b22); border:1px solid var(--border,#2a3342); border-radius:7px; padding:5px 7px; color:var(--text,#e7edf5); cursor:pointer; font-size:11.5px; min-width:0; }
  .home-fav:hover { border-color:var(--border2,#3b475a); }
  .home-fav-dot { flex:none; width:7px; height:7px; border-radius:50%; background:var(--text3,#8b96a6); }
  .home-fav-dot.up { background:var(--green,#34d399); }
  .home-fav-dot.down { background:var(--red,#f87171); }
  .home-fav-name { flex:none; max-width:48%; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-weight:600; }
  .home-fav-host { flex:1; min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; color:var(--text3,#8b96a6); font-size:10.5px; }
  .home-empty { font-size:11px; color:var(--text3,#8b96a6); line-height:1.45; }
  .home-quick { display:flex; flex-wrap:wrap; gap:5px; }
  .home-last { font-size:10.5px; color:var(--text3,#8b96a6); text-align:right; }
  @media (max-width:600px) { .home-cards { grid-template-columns:repeat(2,minmax(0,1fr)); } }
  `;
  if (!$('home-style')) {
    const style = document.createElement('style');
    style.id = 'home-style'; style.textContent = CSS;
    document.head.appendChild(style);
  }

  window.wrmHome = {open, refresh, shown, langChanged, updateTop, stepAction, openHomeConn,
    _onboardingSteps: onboardingSteps, _healthSummary: healthSummary, _greetingKey: greetingKey, _state: state};
  document.addEventListener('visibilitychange', () => { if (!document.hidden && state.loaded) refresh(); });
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', () => { ensureDOM(); updateTop(); });
  else { ensureDOM(); updateTop(); }
  if (!state.timer) state.timer = setInterval(() => {
    const el = root();
    if (!el || document.hidden || !signedIn()) return;
    if (el.offsetParent !== null) refresh();
  }, 30000);
})();
