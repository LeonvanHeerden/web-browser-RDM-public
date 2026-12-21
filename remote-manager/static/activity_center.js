// WRM PRO Unified Activity Center (v14.32.0, UX-03 MVP).
// One place for background work: Running now, Needs attention and History, fed by existing
// endpoints (AI sessions and approvals, Git check jobs, file transfers in this browser).
// It never starts or cancels work by itself; "Open" jumps to the normal window, transcript
// or approval inbox, which keep their permissions and checks, and it does not fake cancel or
// retry where the underlying operation has no such action.
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      act_title: 'Activity', act_running: 'Running now', act_attention: 'Needs attention', act_history: 'History',
      act_refresh: 'Refresh', act_open: 'Open', act_none_running: 'Nothing is running in the background right now.',
      act_none_attention: 'Nothing needs your attention.', act_none_history: 'Recent activity will appear here.',
      act_top: 'Activity: running and failed background work', act_top_n: '{r} running · {a} need attention',
      act_ai_assistant: 'AI assistant', act_ai_app: 'AI app', act_ai_running: 'AI on {server}', act_ai_untitled: 'AI session',
      act_mode_read_only: 'Read-only', act_mode_ask: 'Ask', act_mode_auto: 'Auto within limits',
      act_st_running: 'running', act_working: 'working', act_idle: 'idle', act_waiting: 'waiting for approval',
      act_waiting_n: 'waiting for approval ({n})', act_approval_title: 'Approval: {tool}', act_action: 'action',
      act_mcp_connected: 'AI app connected', act_sessions_n: '{n} sessions',
      act_git_running: 'Git check running', act_git_done: 'Git check finished', act_git_cancelled: 'Git check cancelled',
      act_git_errors: 'Git check finished with {n} errors', act_git_progress: '{done} of {total} installations',
      act_git_items: '{n} installations, {e} errors', act_git_phase_targets: 'reading installations', act_git_phase_checking: 'checking targets',
      act_git_phase: 'phase', act_transfer_running: 'File transfer in progress', act_transfer_done: 'File transfer finished',
      act_kind_filter: 'Show', act_kind_all: 'All kinds', act_kind_ai: 'AI', act_kind_git: 'Git checks', act_kind_transfer: 'Transfers',
      act_status_running: 'running', act_status_ok: 'done', act_status_error: 'failed', act_status_attention: 'attention', act_status_cancelled: 'cancelled',
      act_kind_approval: 'approval', act_ai_ended: 'ended',
    });
    Object.assign(LANGS.hr, {
      act_title: 'Aktivnost', act_running: 'Sada radi', act_attention: 'Treba pažnju', act_history: 'Povijest',
      act_refresh: 'Osvježi', act_open: 'Otvori', act_none_running: 'Trenutačno ništa ne radi u pozadini.',
      act_none_attention: 'Ništa ne treba tvoju pažnju.', act_none_history: 'Nedavna aktivnost pojavit će se ovdje.',
      act_top: 'Aktivnost: pozadinski poslovi i greške', act_top_n: '{r} radi · {a} treba pažnju',
      act_ai_assistant: 'AI asistent', act_ai_app: 'AI aplikacija', act_ai_running: 'AI na {server}', act_ai_untitled: 'AI sesija',
      act_mode_read_only: 'Samo čitanje', act_mode_ask: 'Pitaj', act_mode_auto: 'Automatski u granicama',
      act_st_running: 'radi', act_working: 'radi', act_idle: 'mirno', act_waiting: 'čeka odobrenje',
      act_waiting_n: 'čeka odobrenje ({n})', act_approval_title: 'Odobrenje: {tool}', act_action: 'radnja',
      act_mcp_connected: 'AI aplikacija povezana', act_sessions_n: '{n} sesija',
      act_git_running: 'Git provjera radi', act_git_done: 'Git provjera završena', act_git_cancelled: 'Git provjera otkazana',
      act_git_errors: 'Git provjera završena s {n} grešaka', act_git_progress: '{done} od {total} instalacija',
      act_git_items: '{n} instalacija, {e} grešaka', act_git_phase_targets: 'čita instalacije', act_git_phase_checking: 'provjerava ciljeve',
      act_git_phase: 'faza', act_transfer_running: 'Prijenos datoteka u tijeku', act_transfer_done: 'Prijenos datoteka završen',
      act_kind_filter: 'Prikaži', act_kind_all: 'Sve vrste', act_kind_ai: 'AI', act_kind_git: 'Git provjere', act_kind_transfer: 'Prijenosi',
      act_status_running: 'radi', act_status_ok: 'završeno', act_status_error: 'greška', act_status_attention: 'pažnja', act_status_cancelled: 'otkazano',
      act_kind_approval: 'odobrenje', act_ai_ended: 'završena',
    });
  }

  const $ = id => document.getElementById(id);
  const tf = (k, v) => { let s = t(k); for (const n in (v || {})) s = s.split('{' + n + '}').join(String(v[n])); return s; };
  async function api(method, url, body) {
    const r = await fetch(url, {method, headers: body ? {'Content-Type': 'application/json'} : {}, body: body ? JSON.stringify(body) : undefined});
    if (!r.ok) { const txt = await r.text().catch(() => ''); let msg = txt; try { const j = JSON.parse(txt); if (j && j.error) msg = j.error; } catch (_) {} throw new Error(msg || ('HTTP ' + r.status)); }
    return r.json().catch(() => ({}));
  }
  function signedIn() { return typeof currentUser !== 'undefined' && !!currentUser && !(typeof isCollabMode !== 'undefined' && isCollabMode); }
  function ukey(prefix) { return prefix + ((typeof currentUser !== 'undefined' && currentUser && currentUser.id) || 0); }
  function readLocal(k, def) { try { const v = JSON.parse(localStorage.getItem(k) || 'null'); return v == null ? def : v; } catch (_) { return def; } }
  function writeLocal(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch (_) {} }
  function shortText(s, n) { s = String(s || '').replace(/\s+/g, ' ').trim(); return s.length > n ? s.slice(0, n - 1) + '…' : s; }
  function tsMs(v) { const n = new Date(v || '').getTime(); return isFinite(n) ? n : 0; }

  const state = {tab: 'running', histKind: 'all', running: [], attention: [], history: [], inflight: false, loaded: false, transferWas: false, transferStart: '', timer: null};

  // ── pure builders (also used by tests) ────────────────────────────────────
  function modeLabel(m) { return ['read_only', 'ask', 'auto'].includes(m) ? t('act_mode_' + m) : String(m || ''); }
  function aiHistoryItem(s) {
    if (!s || !s.id) return null;
    const live = !!s.live;
    const conn = s.connection || '';
    const title = s.title || (live ? tf('act_ai_running', {server: conn || t('act_ai_assistant')}) : (s.preview || conn || t('act_ai_untitled')));
    const reason = String(s.end_reason || '');
    const failed = !live && reason !== '' && !/^ended by the user|^idle/i.test(reason) && s.status !== 'ended';
    const sub = [s.provider || '', s.model && s.model !== s.provider ? s.model : '', live ? t('act_st_running') : (reason ? shortText(reason, 80) : '')].filter(Boolean).join(' · ');
    return {id: 'ai:' + s.id, sid: Number(s.id), kind: 'ai', icon: '🤖', title, server: conn, sub, state: live ? 'running' : (failed ? 'error' : 'ok'),
      started: s.started_at || '', ended: s.ended_at || '', action: live ? 'goto' : 'transcript'};
  }
  function gitJobActivity(job) {
    if (!job || !job.id) return null;
    const items = Array.isArray(job.items) ? job.items : [];
    const errors = items.filter(x => x.state === 'error').length;
    const running = job.state === 'running';
    const total = Number(job.total) || items.length || 0, done = Number(job.done) || 0;
    const state = running ? 'running' : (job.state === 'cancelled' ? 'cancelled' : (errors ? 'attention' : 'ok'));
    let title, sub;
    if (running) {
      title = t('act_git_running');
      sub = [tf('act_git_progress', {done, total}), job.phase ? t('act_git_phase_' + job.phase) || job.phase : ''].filter(Boolean).join(' · ');
    } else if (job.state === 'cancelled') {
      title = t('act_git_cancelled'); sub = tf('act_git_items', {n: total, e: errors});
    } else if (errors) {
      title = tf('act_git_errors', {n: errors}); sub = tf('act_git_items', {n: total, e: errors});
    } else {
      title = t('act_git_done'); sub = tf('act_git_items', {n: total, e: 0});
    }
    return {id: 'git:' + job.id, kind: 'git', icon: '⎇', title, sub, server: '', state, started: job.started || '', ended: job.ended || '', action: 'git'};
  }
  function statusLabel(st) { return ['running', 'ok', 'error', 'attention', 'cancelled'].includes(st) ? t('act_status_' + st) : ''; }

  // ── panel ────────────────────────────────────────────────────────────────
  function root() { return $('pnl-activity'); }
  function ensureDOM() {
    const el = root();
    if (!el) return null;
    if (!el.dataset.ready) {
      el.dataset.ready = '1';
      el.innerHTML = '<div class="act" id="act-main"></div>';
      el.addEventListener('click', onClick);
      el.addEventListener('change', e => { if (e.target && e.target.id === 'act-kind') { state.histKind = e.target.value; render(); } });
    }
    return el;
  }
  function emptyHTML(key) { return `<div class="act-empty">${esc(t(key))}</div>`; }
  function rowHTML(it) {
    const st = it.state || 'ok';
    const when = it.ended || it.started;
    const open = it.action ? `<button type="button" class="btn-sec btn-sm" data-open="${esc(it.id)}">${esc(t('act_open'))}</button>` : '';
    return `<div class="act-row act-${esc(st)}">
      <span class="act-ico" aria-hidden="true">${esc(it.icon || '•')}</span>
      <div class="act-tx">
        <div class="act-tt"><span class="pill ${st === 'running' ? 'ok' : st === 'ok' ? '' : st === 'cancelled' ? '' : 'warn'}">${esc(statusLabel(st))}</span> <b>${esc(it.title || '')}</b>${it.kind ? ` <span class="act-kind">${esc(kindLabel(it.kind))}</span>` : ''}</div>
        ${it.sub ? `<div class="act-sub">${esc(it.sub)}</div>` : ''}
        <div class="act-meta">${it.server ? `<span>${esc(it.server)}</span>` : ''}${when ? `<span>${esc(fmtTime(when))}</span>` : ''}</div>
      </div>${open}</div>`;
  }
  function kindLabel(k) {
    const map = {ai: 'act_kind_ai', approval: 'act_kind_approval', git: 'act_kind_git', transfer: 'act_kind_transfer'};
    return map[k] ? t(map[k]) : k;
  }
  function listHTML(list, emptyKey) {
    return list.length ? `<div class="act-list">${list.map(rowHTML).join('')}</div>` : emptyHTML(emptyKey);
  }
  function historyHTML() {
    const k = state.histKind;
    const list = state.history.filter(x => k === 'all' || x.kind === k).sort((a, b) => (tsMs(b.ended) || tsMs(b.started)) - (tsMs(a.ended) || tsMs(a.started)));
    const sel = ['all', 'ai', 'git', 'transfer'].map(x => `<option value="${x}" ${k === x ? 'selected' : ''}>${esc(t('act_kind_' + x))}</option>`).join('');
    return `<div class="act-tools"><label for="act-kind">${esc(t('act_kind_filter'))}</label><select id="act-kind">${sel}</select></div>` + listHTML(list, 'act_none_history');
  }
  function render() {
    const el = ensureDOM();
    if (!el) return;
    const box = $('act-main');
    if (!box) return;
    const tabs = [['running', state.running.length, 'act_running', ''], ['attention', state.attention.length, 'act_attention', 'warn'], ['history', state.history.length, 'act_history', '']];
    let body;
    if (state.tab === 'attention') body = listHTML(state.attention, 'act_none_attention');
    else if (state.tab === 'history') body = historyHTML();
    else body = listHTML(state.running, 'act_none_running');
    box.innerHTML = `<div class="act-head"><b>🧾 ${esc(t('act_title'))}</b><span class="act-sp"></span>
        <button type="button" class="icon-btn" data-act="refresh" title="${esc(t('act_refresh'))}" aria-label="${esc(t('act_refresh'))}">↻</button></div>
      <div class="act-tabs" role="tablist">${tabs.map(([id, n, key, cls]) => `<button type="button" role="tab" aria-selected="${state.tab === id}" class="act-tab${state.tab === id ? ' on' : ''}" data-tab="${id}">${esc(t(key))} <span class="pill ${cls}">${n}</span></button>`).join('')}</div>
      <div class="act-body">${body}</div>`;
  }
  function openItem(id) {
    const it = [...state.attention, ...state.running, ...state.history].find(x => x.id === id);
    if (!it) return;
    if (it.action === 'approval') {
      if (window.wrmAIRail && wrmAIRail.openInbox) wrmAIRail.openInbox();
      else if (it.sid && window.wrmAISessions) wrmAISessions.goto(it.sid);
    } else if (it.action === 'goto' && it.sid && window.wrmAISessions) wrmAISessions.goto(it.sid);
    else if (it.action === 'transcript' && it.sid && window.wrmAISessions) wrmAISessions.open(it.sid);
    else if (it.action === 'git') { if (typeof openGit === 'function') openGit(); }
    else if (it.action === 'ai-panel' && window.wrmLayout) {
      if (wrmLayout.isHidden && wrmLayout.isHidden('ai')) wrmLayout.show('ai');
      else wrmLayout.activate('ai', {reveal: true});
    }
  }
  function onClick(e) {
    const tab = e.target.closest('[data-tab]');
    if (tab) { state.tab = tab.dataset.tab; render(); return; }
    if (e.target.closest('[data-act="refresh"]')) { refresh(); return; }
    const op = e.target.closest('[data-open]');
    if (op) { openItem(op.dataset.open); return; }
  }

  // ── data ─────────────────────────────────────────────────────────────────
  function absorbGit(job) {
    const it = gitJobActivity(job);
    if (!it) return null;
    if (job.state === 'running') return it;
    const key = ukey('wrm_activity_git_');
    let store = readLocal(key, []);
    if (!Array.isArray(store)) store = [];
    const sig = String(job.started || '') + '|' + String(job.ended || '');
    const prev = store.find(x => x.id === it.id);
    if (!prev || prev.sig !== sig) {
      store = [{id: it.id, sig, kind: 'git', icon: '⎇', title: it.title, sub: it.sub, server: '', state: it.state === 'attention' ? 'error' : it.state, started: it.started, ended: it.ended, action: 'git'}].concat(store.filter(x => x.id !== it.id)).slice(0, 15);
      writeLocal(key, store);
    }
    return it;
  }
  async function refresh() {
    if (!signedIn()) { clearState(); return; }
    if (state.inflight) return;
    state.inflight = true;
    try {
      const [act, cfg, sessions, git] = await Promise.all([
        api('GET', '/api/mcp/active').catch(() => null),
        api('GET', '/api/ai/config').catch(() => null),
        api('GET', '/api/ai/sessions?view=all&limit=15').catch(() => null),
        api('GET', '/api/git/check/jobs/current').catch(() => null),
      ]);
      if (!signedIn()) return;
      const running = [], attention = [], history = [], seenRun = new Set();
      for (const s of (cfg && Array.isArray(cfg.active) ? cfg.active : [])) {
        const pend = (s.pending || []).length;
        running.push({id: 'run:ai:' + s.id, sid: Number(s.id), kind: 'ai', icon: '🤖',
          title: s.title || tf('act_ai_running', {server: s.connection || t('act_ai_assistant')}), server: s.connection || '',
          sub: [modeLabel(s.mode), s.provider || '', s.model && s.model !== s.provider ? s.model : '', pend ? tf('act_waiting_n', {n: pend}) : (s.busy ? t('act_working') : t('act_idle'))].filter(Boolean).join(' · '),
          state: pend ? 'attention' : 'running', started: s.started_at || '', action: 'goto'});
        seenRun.add('ai:' + s.id);
      }
      for (const g of (act && Array.isArray(act.live) ? act.live : [])) {
        const conns = (g.connections || []).map(c => c.name).join(', ');
        const n = (g.sessions || []).length;
        running.push({id: 'run:mcp:' + g.id, kind: 'ai', icon: '🛰', title: g.client_name || g.name || t('act_ai_app'), server: conns,
          sub: [t('act_mcp_connected'), n ? tf('act_sessions_n', {n}) : ''].filter(Boolean).join(' · '), state: 'running', action: 'ai-panel'});
      }
      for (const p of (act && Array.isArray(act.pending) ? act.pending : [])) {
        const a = p.approval || {};
        attention.push({id: 'ap:' + (a.id || ''), sid: Number(p.session) || 0, kind: 'approval', icon: '⚠',
          title: tf('act_approval_title', {tool: a.tool || t('act_action')}), server: p.connection || p.host || '',
          sub: [shortText(a.command || a.path || a.transfer || '', 140), p.client || ''].filter(Boolean).join(' · '),
          state: 'attention', started: a.created || '', action: 'approval'});
      }
      for (const s of (sessions && Array.isArray(sessions.sessions) ? sessions.sessions : [])) {
        const it = aiHistoryItem(s);
        if (!it) continue;
        if (s.live) {
          if (!seenRun.has('ai:' + s.id) && s.kind !== 'mcp' && !(s.transport === 'mcp')) { seenRun.add('ai:' + s.id); it.id = 'run:' + it.id; it.action = 'goto'; running.push(it); }
          continue;
        }
        history.push(it);
        if (it.state === 'error') attention.push(Object.assign({}, it, {id: 'att:' + it.id}));
      }
      let gitIt = null;
      if (git && git.job) {
        gitIt = absorbGit(git.job);
        if (gitIt) {
          if (git.job.state === 'running') running.push(Object.assign({}, gitIt, {id: 'run:' + gitIt.id}));
          else {
            const snap = {id: gitIt.id, kind: 'git', icon: '⎇', title: gitIt.title, sub: gitIt.sub, server: '', state: gitIt.state === 'attention' ? 'error' : gitIt.state, started: gitIt.started, ended: gitIt.ended, action: 'git'};
            history.push(snap);
            if (gitIt.state === 'attention') attention.push(Object.assign({}, snap, {id: 'att:' + gitIt.id}));
          }
        }
      }
      const gkey = ukey('wrm_activity_git_');
      let gstore = readLocal(gkey, []);
      if (!Array.isArray(gstore)) gstore = [];
      for (const g of gstore) {
        if (!g || !g.id) continue;
        if (gitIt && g.id === gitIt.id) continue; // current job already added above
        history.push(Object.assign({}, g));
        if (g.state === 'error') attention.push(Object.assign({}, g, {id: 'att:' + g.id}));
      }
      // local transfer history and the currently running transfer
      let local = readLocal(ukey('wrm_activity_local_'), []);
      if (!Array.isArray(local)) local = [];
      const tr = (typeof _transferRunning !== 'undefined') && !!_transferRunning;
      if (tr && !state.transferWas) state.transferStart = new Date().toISOString();
      if (!tr && state.transferWas) {
        local = [{id: 'xf:' + Date.now(), kind: 'transfer', icon: '⇄', title: t('act_transfer_done'), sub: '', server: '', state: 'ok', started: state.transferStart, ended: new Date().toISOString(), action: ''}].concat(local).slice(0, 10);
        writeLocal(ukey('wrm_activity_local_'), local);
      }
      state.transferWas = tr;
      if (tr) running.push({id: 'run:xf', kind: 'transfer', icon: '⇄', title: t('act_transfer_running'), sub: '', server: '', state: 'running', started: state.transferStart, action: ''});
      for (const l of local) if (l && l.id) history.push(l);
      state.running = running;
      state.attention = attention;
      state.history = history;
      state.loaded = true;
      render();
      updateTop();
    } finally {
      state.inflight = false;
    }
  }
  function clearState() {
    if (!state.loaded && !state.running.length && !state.attention.length) { updateTop(); return; }
    state.running = []; state.attention = []; state.history = []; state.loaded = false; state.transferWas = false;
    render(); updateTop();
  }
  function updateTop() {
    const btn = $('btn-activity');
    if (!btn) return;
    const on = signedIn();
    btn.style.display = on ? '' : 'none';
    const r = state.running.length, a = state.attention.length;
    const b = $('activity-badge');
    if (b) {
      const n = a ? a : r;
      b.textContent = n > 9 ? '9+' : (n ? String(n) : '');
      b.style.display = n ? '' : 'none';
      b.style.background = a ? 'var(--yellow)' : '';
    }
    const title = (a || r) ? tf('act_top_n', {r, a}) : t('act_top');
    if (btn.title !== title) { btn.title = title; btn.setAttribute('aria-label', title); }
  }
  function open() {
    if (!signedIn()) return;
    if (window.wrmLayout && wrmLayout.ready && wrmLayout.ready()) {
      if (wrmLayout.isHidden && wrmLayout.isHidden('activity')) wrmLayout.show('activity');
      else wrmLayout.activate('activity', {reveal: true});
    } else if (typeof openDrawer === 'function') openDrawer('sess-panel');
    ensureDOM();
    shown();
  }
  function shown() { ensureDOM(); render(); updateTop(); if (signedIn()) refresh(); }
  function langChanged() { render(); updateTop(); }
  function poll() {
    updateTop();
    if (!signedIn()) { clearState(); return; }
    if (!state.loaded || !document.hidden) refresh();
  }

  const CSS = `
  #pnl-activity { display:flex; flex-direction:column; height:100%; min-height:0; overflow:hidden; }
  .act { display:flex; flex-direction:column; height:100%; min-height:0; font-size:12px; }
  .act-head { display:flex; align-items:center; gap:6px; padding:7px 8px; border-bottom:1px solid var(--border,#2a3342); flex:none; }
  .act-head b { flex:1; min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-size:12.5px; }
  .act-sp { flex:1; }
  .act-tabs { display:flex; gap:4px; padding:6px 8px 0; flex-wrap:wrap; border-bottom:1px solid var(--border,#2a3342); flex:none; }
  .act-tab { background:transparent; border:1px solid transparent; border-bottom:0; border-radius:7px 7px 0 0; color:var(--text2,#a7b3c4); padding:5px 8px; font-size:11.5px; cursor:pointer; display:inline-flex; align-items:center; gap:5px; }
  .act-tab.on { background:var(--bg2,#171b22); border-color:var(--border,#2a3342); color:var(--text,#e7edf5); }
  .act-body { flex:1; min-height:0; overflow-y:auto; padding:8px; display:flex; flex-direction:column; gap:6px; }
  .act-tools { display:flex; align-items:center; gap:6px; font-size:11px; color:var(--text2,#a7b3c4); }
  .act-tools select { flex:1; min-width:0; font-size:11px; padding:3px 5px; }
  .act-list { display:flex; flex-direction:column; gap:5px; }
  .act-row { display:flex; gap:7px; align-items:flex-start; padding:6px 7px; border:1px solid var(--border,#2a3342); border-radius:8px; background:var(--bg,#11151c); min-width:0; }
  .act-row.act-attention, .act-row.act-error { border-color:rgba(var(--yellow,#f59e0b),.55); }
  .act-ico { flex:none; width:18px; text-align:center; font-size:13px; }
  .act-tx { flex:1; min-width:0; }
  .act-tt { font-size:12px; line-height:1.4; overflow-wrap:anywhere; }
  .act-kind { font-size:10px; color:var(--text3,#8b96a6); text-transform:uppercase; letter-spacing:.04em; }
  .act-sub { font-size:11px; color:var(--text2,#a7b3c4); overflow-wrap:anywhere; margin-top:2px; line-height:1.4; }
  .act-meta { display:flex; flex-wrap:wrap; gap:4px 8px; font-size:10.5px; color:var(--text3,#8b96a6); margin-top:2px; }
  .act-empty { font-size:11.5px; color:var(--text3,#8b96a6); padding:8px 4px; line-height:1.45; }
  `;
  const style = document.createElement('style');
  style.id = 'act-style'; style.textContent = CSS;
  document.head.appendChild(style);

  window.wrmActivityCenter = {open, refresh, shown, langChanged, updateTop, openItem, _aiHistoryItem: aiHistoryItem, _gitJobActivity: gitJobActivity, _state: state};
  document.addEventListener('visibilitychange', () => { if (!document.hidden) poll(); });
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', () => { ensureDOM(); updateTop(); });
  else { ensureDOM(); updateTop(); }
  setTimeout(() => poll(), 900);
  if (!state.timer) state.timer = setInterval(poll, 5000);
})();
