// WRM PRO AI activity rail (v14.26.0).
// A panel of the page layout (static/layout.js) with three zones: Now (running sessions of
// the user), Needs you (every pending approval across all AI sessions, with risk cards) and
// History (recent sessions and their last tool calls, decisions and results). It reads the
// existing endpoints (/api/mcp/active, /api/ai/config, /api/ai/sessions) and decides through
// the same approval endpoint as the chat cards. It never changes permissions and never
// focuses an input on its own.
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      rail_tab: 'AI activity',
      rail_top_t: 'AI activity: running sessions and approvals',
      rail_top_n: '{n} approvals waiting',
      rail_title: 'AI activity',
      rail_refresh: 'Refresh',
      rail_inbox: 'Approvals',
      rail_inbox_title: 'AI approvals',
      rail_inbox_sub: 'Pending approvals across all AI sessions.',
      rail_inbox_none: 'No approval is waiting.',
      rail_inbox_deny_all: 'Deny all',
      rail_inbox_deny_q: 'Deny all {n} waiting approvals?',
      rail_now: 'Now',
      rail_needs: 'Needs you',
      rail_history: 'History',
      rail_none: 'No AI session. Open the assistant from a terminal or file window, or connect an AI app.',
      rail_empty_approvals: 'Nothing is waiting for your approval.',
      rail_empty_history: 'Recent AI sessions appear here.',
      rail_no_steps: 'No recorded steps yet.',
      rail_open_chat: 'Open chat',
      rail_open_live: 'Open live view',
      rail_transcript: 'Transcript',
      rail_stop: 'Stop',
      rail_stop_t: 'Stop the current request or command',
      rail_end: 'End session',
      rail_end_q: 'End this AI session?',
      rail_waiting: 'Waiting for approval',
      rail_busy: 'Working',
      rail_idle: 'Ready',
      rail_tokens: '{in} in / {out} out',
      rail_mode: 'Mode',
      rail_mode_read_only: 'Read-only',
      rail_mode_ask: 'Ask',
      rail_mode_auto: 'Auto within limits',
      rail_risk_read: 'Read',
      rail_risk_change: 'Change',
      rail_risk_destructive: 'Destructive',
      rail_risk_unknown: 'Opaque',
      rail_risk_read_t: 'Only reads; it does not change anything.',
      rail_risk_change_t: 'Changes files or runs a command on the server.',
      rail_risk_destructive_t: 'High-impact action: check the exact target and command.',
      rail_risk_unknown_t: 'WRM cannot inspect this action; check it carefully.',
      rail_approve: 'Approve once',
      rail_deny: 'Deny',
      rail_edit: 'Edit',
      rail_save_approve: 'Save & approve',
      rail_cancel: 'Cancel',
      rail_copy: 'Copy command',
      rail_copied: 'Copied',
      rail_reason: 'Why the model asks',
      rail_why: 'Why WRM asks',
      rail_server: 'Server',
      rail_client: 'Client',
      rail_expires: 'expires in {t}',
      rail_expired: 'expired',
      rail_later: 'Kept for later',
      rail_later_t: 'The AI stopped waiting; you can still approve or deny this request until it expires.',
      rail_mcp_connected: 'AI app connected',
      rail_mcp_client: 'AI app',
      rail_sessions_n: '{n} sessions',
      rail_untitled: 'Untitled session',
      rail_live: 'running',
      rail_steps: 'Recent steps',
      rail_k_tool_call: 'Tool call',
      rail_k_tool_result: 'Result',
      rail_k_decision: 'Decision',
      rail_k_approval: 'Approval',
      rail_k_error: 'Error',
      rail_k_end: 'End',
      rail_k_mode: 'Mode',
      rail_k_system: 'System',
    });
    Object.assign(LANGS.hr, {
      rail_tab: 'AI aktivnost',
      rail_top_t: 'AI aktivnost: aktivne sesije i odobrenja',
      rail_top_n: '{n} odobrenja čekaju',
      rail_title: 'AI aktivnost',
      rail_refresh: 'Osvježi',
      rail_inbox: 'Odobrenja',
      rail_inbox_title: 'AI odobrenja',
      rail_inbox_sub: 'Odobrenja koja čekaju u svim AI sesijama.',
      rail_inbox_none: 'Nijedno odobrenje ne čeka.',
      rail_inbox_deny_all: 'Odbij sve',
      rail_inbox_deny_q: 'Odbij sva {n} odobrenja koja čekaju?',
      rail_now: 'Sada',
      rail_needs: 'Treba te',
      rail_history: 'Povijest',
      rail_none: 'Nema AI sesije. Otvori asistenta iz terminala ili prozora datoteka ili poveži AI aplikaciju.',
      rail_empty_approvals: 'Ništa ne čeka tvoje odobrenje.',
      rail_empty_history: 'Nedavne AI sesije pojavljuju se ovdje.',
      rail_no_steps: 'Još nema zabilježenih koraka.',
      rail_open_chat: 'Otvori chat',
      rail_open_live: 'Otvori live prikaz',
      rail_transcript: 'Transkript',
      rail_stop: 'Zaustavi',
      rail_stop_t: 'Zaustavi trenutni zahtjev ili naredbu',
      rail_end: 'Završi sesiju',
      rail_end_q: 'Završiti ovu AI sesiju?',
      rail_waiting: 'Čeka odobrenje',
      rail_busy: 'Radi',
      rail_idle: 'Spremno',
      rail_tokens: '{in} ulaz / {out} izlaz',
      rail_mode: 'Način',
      rail_mode_read_only: 'Samo čitanje',
      rail_mode_ask: 'Pitaj',
      rail_mode_auto: 'Automatski u granicama',
      rail_risk_read: 'Čitanje',
      rail_risk_change: 'Promjena',
      rail_risk_destructive: 'Razorno',
      rail_risk_unknown: 'Neprozirno',
      rail_risk_read_t: 'Samo čita; ništa ne mijenja.',
      rail_risk_change_t: 'Mijenja datoteke ili izvršava naredbu na poslužitelju.',
      rail_risk_destructive_t: 'Rizna radnja: provjeri točnu metu i naredbu.',
      rail_risk_unknown_t: 'WRM ne može pregledati ovu radnju; pažljivo je provjeri.',
      rail_approve: 'Odobri jednom',
      rail_deny: 'Odbij',
      rail_edit: 'Uredi',
      rail_save_approve: 'Spremi i odobri',
      rail_cancel: 'Odustani',
      rail_copy: 'Kopiraj naredbu',
      rail_copied: 'Kopirano',
      rail_reason: 'Zašto model traži',
      rail_why: 'Zašto WRM pita',
      rail_server: 'Poslužitelj',
      rail_client: 'Klijent',
      rail_expires: 'ističe za {t}',
      rail_expired: 'isteklo',
      rail_later: 'Sačuvano za kasnije',
      rail_later_t: 'AI je prestao čekati; zahtjev možeš još odobriti ili odbiti dok ne istekne.',
      rail_mcp_connected: 'AI aplikacija povezana',
      rail_mcp_client: 'AI aplikacija',
      rail_sessions_n: '{n} sesija',
      rail_untitled: 'Sesija bez naslova',
      rail_live: 'aktivna',
      rail_steps: 'Nedavni koraci',
      rail_k_tool_call: 'Poziv alata',
      rail_k_tool_result: 'Rezultat',
      rail_k_decision: 'Odluka',
      rail_k_approval: 'Odobrenje',
      rail_k_error: 'Greška',
      rail_k_end: 'Kraj',
      rail_k_mode: 'Način',
      rail_k_system: 'Sustav',
    });
  }

  const $ = id => document.getElementById(id);
  const tf = (k, v) => { let s = t(k); for (const n in (v || {})) s = s.split('{' + n + '}').join(String(v[n])); return s; };
  async function api(method, url, body) {
    const r = await fetch(url, {method, headers: body ? {'Content-Type': 'application/json'} : {}, body: body ? JSON.stringify(body) : undefined});
    if (!r.ok) {
      const txt = await r.text().catch(() => '');
      let msg = txt;
      try { const j = JSON.parse(txt); if (j && j.error) msg = j.error; } catch (_) {}
      throw new Error(msg || ('HTTP ' + r.status));
    }
    return r.json().catch(() => ({}));
  }
  function signedIn() { return typeof currentUser !== 'undefined' && !!currentUser && !(typeof isCollabMode !== 'undefined' && isCollabMode); }

  const state = {
    pending: [], live: [], active: [], recent: [], loaded: false, inflight: false, seq: 0,
    seen: {}, editId: null, histSid: null, histMsgs: [], histFor: null,
    inboxOpen: false, lastFocus: null, timer: null,
  };

  const RISKS = ['read', 'change', 'destructive', 'unknown'];
  const KINDS = {tool_call: 'rail_k_tool_call', tool_result: 'rail_k_tool_result', decision: 'rail_k_decision', approval: 'rail_k_approval',
    error: 'rail_k_error', end: 'rail_k_end', mode: 'rail_k_mode', system: 'rail_k_system'};
  function riskOf(a) { const r = String((a && a.risk) || 'unknown'); return RISKS.includes(r) ? r : 'unknown'; }
  function riskLabel(r) { return t('rail_risk_' + r); }
  function riskTitle(r) { return t('rail_risk_' + r + '_t'); }
  function modeLabel(m) { return ['read_only', 'ask', 'auto'].includes(m) ? t('rail_mode_' + m) : String(m || ''); }
  function modeChip(m) { return m ? `<span class="pill rail-mode" title="${esc(t('rail_mode'))}">${esc(modeLabel(m))}</span>` : ''; }
  function kindLabel(k) { return KINDS[k] ? t(KINDS[k]) : String(k || ''); }
  function dur(ms) {
    const s = Math.max(0, Math.round((Number(ms) || 0) / 1000));
    const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = s % 60;
    return (h ? h + ':' + String(m).padStart(2, '0') : String(m)) + ':' + String(r).padStart(2, '0');
  }
  function startedMs(v) { const n = new Date(v || '').getTime(); return isFinite(n) ? n : 0; }
  function diffHTML(d) {
    if (window.wrmAI && wrmAI.diffHTML) return wrmAI.diffHTML(d);
    return '<pre class="ai-diff">' + String(d || '').split('\n').map(l => {
      const c = l.startsWith('@@') ? 'h' : l.startsWith('+') && !l.startsWith('+++') ? 'a' : l.startsWith('-') && !l.startsWith('---') ? 'd' : '';
      const s = esc(l);
      return c ? `<span class="${c}">${s}</span>` : s;
    }).join('\n') + '</pre>';
  }

  // ── rail panel ────────────────────────────────────────────────────────────
  function railRoot() { return $('pnl-airail'); }
  function ensureDOM() {
    const el = railRoot();
    if (!el) return null;
    if (el.dataset.ready) return el;
    el.dataset.ready = '1';
    el.innerHTML = '<div class="rail" id="rail-main"></div>';
    el.addEventListener('click', onClick);
    el.addEventListener('change', e => { if (e.target && e.target.id === 'rail-hist-sel') pickHist(Number(e.target.value)); });
    return el;
  }

  function activeRows() {
    const rows = [];
    for (const s of state.active || []) {
      const pend = (s.pending || []).length;
      const status = pend ? t('rail_waiting') : (s.busy ? t('rail_busy') : t('rail_idle'));
      const cls = pend ? 'warn' : (s.busy ? 'ok' : '');
      const st = startedMs(s.started_at);
      rows.push(`<div class="rail-run" data-run="${Number(s.id) || 0}">
        <div class="rail-run-h"><b>${esc(s.connection || ('#' + (s.id || '')))}</b>${s.host ? ` <span class="rail-host mono">${esc(s.host)}</span>` : ''}${modeChip(s.mode)}</div>
        <div class="rail-run-m"><span class="pill ${cls}">${esc(status)}</span><span class="rail-model">${esc(s.provider || '')}${s.model && s.model !== s.provider ? ' / ' + esc(s.model) : ''}</span>${st ? `<span class="rail-el" data-elapsed="${st}">${dur(Date.now() - st)}</span>` : ''}<span>${esc(tf('rail_tokens', {in: s.tokens_in || 0, out: s.tokens_out || 0}))}${s.cost_usd ? ' · $' + Number(s.cost_usd).toFixed(4) : ''}</span></div>
        <div class="rail-run-a">
          <button class="btn-sm btn-sec" data-act="goto" data-sid="${Number(s.id) || 0}">${esc(t('rail_open_chat'))}</button>
          ${s.busy ? `<button class="btn-sm btn-sec" data-act="stop" data-sid="${Number(s.id) || 0}" title="${esc(t('rail_stop_t'))}">${esc(t('rail_stop'))}</button>` : ''}
          <button class="btn-sm btn-sec" data-act="end" data-sid="${Number(s.id) || 0}">${esc(t('rail_end'))}</button>
        </div></div>`);
    }
    for (const g of state.live || []) {
      const conns = (g.connections || []).map(c => c.name).join(', ');
      const n = (g.sessions || []).length;
      rows.push(`<div class="rail-run">
        <div class="rail-run-h"><b>${esc(g.client_name || g.name || t('rail_mcp_client'))}</b><span class="pill ok">${esc(t('rail_mcp_connected'))}</span>${modeChip(g.mode)}</div>
        <div class="rail-run-m"><span>${esc(conns || '–')}</span>${n ? `<span>${esc(tf('rail_sessions_n', {n}))}</span>` : ''}</div>
        <div class="rail-run-a"><button class="btn-sm btn-sec" data-act="show-ai">${esc(t('rail_open_live'))}</button></div></div>`);
    }
    return rows.length ? rows.join('') : `<div class="rail-empty">${esc(t('rail_none'))}</div>`;
  }

  function cardHTML(p, scope) {
    const a = p.approval || {};
    const sid = Number(p.session || 0);
    const risk = riskOf(a);
    const later = !!a.later || !!p.session_ended;
    const editable = !!a.editable && !a.no_edit && (!later || !!a.run_now && !p.session_ended);
    const editing = state.editId === a.id && editable;
    const expires = a.expires ? new Date(a.expires).getTime() : 0;
    const target = [p.connection, p.host].filter(Boolean).join(' · ');
    let content = '';
    if (a.path && !a.command) content += `<div class="rail-path mono">${esc(a.path)}</div>`;
    if (a.diff) content += `<div class="rail-diff">${diffHTML(a.diff)}</div>`;
    else if (a.command || a.transfer) content += `<pre class="rail-cmd">${esc(a.command || a.transfer)}</pre>`;
    if (editing) {
      const val = a.command != null && a.command !== '' ? a.command : (a.content || '');
      content += `<textarea class="rail-edit-input" spellcheck="false" rows="${a.command ? 3 : 6}" aria-label="${esc(t('rail_edit'))}">\n${esc(val)}</textarea>`;
    }
    const acts = editing
      ? `<button class="btn-sm" data-act="save-approve">${esc(t('rail_save_approve'))}</button><button class="btn-sec btn-sm" data-act="cancel-edit">${esc(t('rail_cancel'))}</button>`
      : `<button class="btn-sm" data-act="approve">${esc(t('rail_approve'))}</button>
         <button class="btn-sec btn-sm" data-act="deny">${esc(t('rail_deny'))}</button>
         ${editable ? `<button class="btn-sec btn-sm" data-act="edit">${esc(t('rail_edit'))}</button>` : ''}
         ${(a.command || a.transfer) ? `<button class="btn-sec btn-sm" data-act="copy">${esc(t('rail_copy'))}</button>` : ''}
         <button class="btn-sec btn-sm" data-act="transcript" data-sid="${sid}">${esc(t('rail_transcript'))}</button>`;
    return `<div class="rail-card risk-${risk}" data-aid="${esc(a.id || '')}" data-sid="${sid}" data-scope="${scope}">
      <div class="rail-ch"><span class="rail-risk risk-${risk}" title="${esc(riskTitle(risk))}">${esc(riskLabel(risk))}</span><b>${esc(a.tool || '')}</b>${modeChip(p.mode)}${later ? `<span class="pill warn" title="${esc(t('rail_later_t'))}">${esc(t('rail_later'))}</span>` : ''}</div>
      <div class="rail-sub">${esc(t('rail_server'))}: <b>${esc(target || '–')}</b>${p.client ? ` · ${esc(t('rail_client'))}: ${esc(p.client)}` : ''}${p.title ? ` · ${esc(p.title)}` : ''}</div>
      ${a.reason ? `<div class="rail-why"><b>${esc(t('rail_reason'))}:</b> ${esc(a.reason)}</div>` : ''}
      ${a.why ? `<div class="rail-why"><b>${esc(t('rail_why'))}:</b> ${esc(a.why)}</div>` : ''}
      ${content}
      <div class="rail-acts">${acts}<span class="rail-exp" data-exp="${expires}"></span></div>
    </div>`;
  }

  function pendingCards(scope) {
    const list = (state.pending || []).slice().sort((x, y) => new Date((y.approval || {}).created || 0) - new Date((x.approval || {}).created || 0));
    return list.length ? list.map(p => cardHTML(p, scope)).join('') : `<div class="rail-empty">${esc(t('rail_empty_approvals'))}</div>`;
  }

  function historyHTML() {
    const rec = state.recent || [];
    if (!rec.length) return `<div class="rail-empty">${esc(t('rail_empty_history'))}</div>`;
    const opts = rec.map(s => `<option value="${Number(s.id) || 0}" ${s.id === state.histSid ? 'selected' : ''}>${esc((s.title || s.preview || t('rail_untitled')) + (s.connection ? ' · ' + s.connection : ''))}</option>`).join('');
    const sel = rec.find(s => s.id === state.histSid);
    const msgs = (state.histMsgs || []).filter(m => KINDS[m.kind]).slice(-10);
    return `<div class="rail-hist-tools"><select id="rail-hist-sel" aria-label="${esc(t('rail_history'))}">${opts}</select>${sel ? `<button class="btn-sec btn-sm" data-act="transcript" data-sid="${Number(sel.id) || 0}">${esc(t('rail_transcript'))}</button>` : ''}</div>
      ${msgs.length ? `<div class="rail-steps">${msgs.map(m => `<details class="rail-step k-${esc(m.kind)}"><summary><span class="rail-k">${esc(kindLabel(m.kind))}</span> ${esc(m.actor || '')} <span class="rail-ts">${esc(m.ts ? fmtTime(m.ts) : '')}</span></summary><pre>${esc(String(m.content || '').slice(0, 4000))}</pre></details>`).join('')}</div>` : `<div class="rail-empty">${esc(t(state.histFailed ? 'home_load_failed' : 'rail_no_steps'))}</div>`}`;
  }

  // An open editor keeps what was typed when the rail re-renders on the next poll.
  function snapEdit(box) {
    if (!state.editId || !box) return null;
    const ed = box.querySelector('.rail-edit-input');
    if (!ed) return null;
    return {aid: (ed.closest('[data-aid]') || {dataset: {}}).dataset.aid, val: ed.value, focus: document.activeElement === ed, start: ed.selectionStart, end: ed.selectionEnd};
  }
  function restoreEdit(box, saved) {
    if (!saved || !box) return;
    const ed = box.querySelector('.rail-edit-input');
    if (!ed || (ed.closest('[data-aid]') || {dataset: {}}).dataset.aid !== saved.aid) return; // another request is open now
    ed.value = saved.val;
    if (saved.focus) { try { ed.focus(); ed.setSelectionRange(saved.start, saved.end); } catch (_) {} }
  }

  function render() {
    const el = ensureDOM();
    if (!el) return;
    const box = $('rail-main');
    if (!box) return;
    const saved = snapEdit(box);
    const pend = (state.pending || []).length;
    const act = (state.active || []).length + (state.live || []).length;
    box.innerHTML = `<div class="rail-head"><b>📡 ${esc(t('rail_title'))}</b><span class="rail-sp"></span>
        <button class="btn-sec btn-sm" data-act="inbox" title="${esc(t('rail_inbox_title'))}">${esc(t('rail_inbox'))}${pend ? ` <span class="pill warn">${pend}</span>` : ''}</button>
        <button class="icon-btn" data-act="refresh" title="${esc(t('rail_refresh'))}" aria-label="${esc(t('rail_refresh'))}">↻</button></div>
      <div class="rail-body">
        <section class="rail-sec"><div class="rail-h"><span>${esc(t('rail_now'))}</span>${act ? `<span class="rail-n">${act}</span>` : ''}</div>${activeRows()}</section>
        <section class="rail-sec"><div class="rail-h"><span>${esc(t('rail_needs'))}</span>${pend ? `<span class="rail-n warn">${pend}</span>` : ''}</div>${pendingCards('rail')}</section>
        <section class="rail-sec"><div class="rail-h"><span>${esc(t('rail_history'))}</span>${(state.recent || []).length ? `<span class="rail-n">${(state.recent || []).length}</span>` : ''}</div>${historyHTML()}</section>
      </div>`;
    restoreEdit(box, saved);
    tickClocks();
    if (state.inboxOpen) renderInbox();
  }

  function tickClocks() {
    document.querySelectorAll('[data-exp]').forEach(el => {
      const t0 = Number(el.dataset.exp) || 0;
      if (!t0) { el.textContent = ''; return; }
      const left = t0 - Date.now();
      el.textContent = left > 0 ? tf('rail_expires', {t: dur(left)}) : t('rail_expired');
      el.classList.toggle('expired', left <= 0);
    });
    document.querySelectorAll('[data-elapsed]').forEach(el => {
      const t0 = Number(el.dataset.elapsed) || 0;
      if (t0) el.textContent = dur(Date.now() - t0);
    });
  }

  function focusEdit(aid) {
    const box = state.inboxOpen ? $('air-inbox') : railRoot();
    const card = box && box.querySelector(`[data-aid="${(window.CSS && CSS.escape) ? CSS.escape(aid) : aid}"]`);
    const ed = card && card.querySelector('.rail-edit-input');
    if (ed) { try { ed.focus(); } catch (_) {} }
  }

  // ── approval inbox (all sessions) ─────────────────────────────────────────
  function renderInbox() {
    const m = $('air-inbox');
    if (!m) return;
    const saved = snapEdit(m);
    const pend = state.pending || [];
    m.innerHTML = `<div class="modal rail-inbox" role="document">
      <div class="rail-inbox-h"><h3>📡 ${esc(t('rail_inbox_title'))} ${pend.length ? `<span class="pill warn">${pend.length}</span>` : ''}</h3>
        <button class="icon-btn" data-act="refresh" title="${esc(t('rail_refresh'))}" aria-label="${esc(t('rail_refresh'))}">↻</button>
        <button class="icon-btn" data-act="close-inbox" title="${esc(t('rail_cancel'))}" aria-label="${esc(t('rail_cancel'))}">✕</button></div>
      <div class="rail-inbox-sub">${esc(t('rail_inbox_sub'))}</div>
      ${pend.length ? `<div class="rail-inbox-list">${pendingCards('inbox')}</div>
        <div class="rail-inbox-f"><button class="btn-sec btn-sm" data-act="deny-all">${esc(t('rail_inbox_deny_all'))} (${pend.length})</button></div>`
        : `<div class="rail-empty" style="padding:24px;">${esc(t('rail_inbox_none'))}</div>`}
    </div>`;
    restoreEdit(m, saved);
    tickClocks();
  }

  function openInbox() {
    if (!signedIn()) return;
    let m = $('air-inbox');
    if (!m) {
      m = document.createElement('div');
      m.id = 'air-inbox'; m.className = 'modal-overlay'; m.style.zIndex = '9550';
      m.setAttribute('role', 'dialog'); m.setAttribute('aria-modal', 'true');
      m.addEventListener('click', e => { if (e.target === m) { closeInbox(); return; } onClick(e); });
      document.body.appendChild(m);
    }
    state.lastFocus = document.activeElement;
    state.inboxOpen = true;
    m.classList.add('open');
    renderInbox();
    refresh();
    const first = m.querySelector('button');
    if (first) try { first.focus(); } catch (_) {}
  }
  function closeInbox() {
    const m = $('air-inbox');
    if (m) m.classList.remove('open');
    state.inboxOpen = false;
    const f = state.lastFocus;
    state.lastFocus = null;
    if (f && f.focus && f.isConnected) try { f.focus(); } catch (_) {}
  }

  function openRail() {
    if (!signedIn()) return;
    if (window.wrmLayout && wrmLayout.ready && wrmLayout.ready()) {
      if (wrmLayout.where('airail') === 'hidden') wrmLayout.show('airail');
      else wrmLayout.activate('airail', {reveal: true});
    } else if (typeof openDrawer === 'function') openDrawer('sess-panel');
    ensureDOM();
    shown();
  }
  function showAIPanel() {
    if (window.wrmLayout && wrmLayout.ready && wrmLayout.ready()) {
      if (wrmLayout.isHidden && wrmLayout.isHidden('ai')) wrmLayout.show('ai');
      else wrmLayout.activate('ai', {reveal: true});
    } else if (typeof loadMCP === 'function') loadMCP().then(() => { if (window.wrmMCP && wrmMCP.togglePop) wrmMCP.togglePop(true); }).catch(() => {});
  }

  // ── decisions ─────────────────────────────────────────────────────────────
  async function decide(sid, aid, body) {
    if (!sid || !aid || !window.wrmAISessions || !wrmAISessions.decide) return;
    const r = await wrmAISessions.decide(`/api/ai/sessions/${sid}/approvals/${encodeURIComponent(aid)}`, body);
    if (r && (r.ok || r.decided)) {
      state.pending = state.pending.filter(p => !(p.approval && p.approval.id === aid));
      if (state.editId === aid) state.editId = null;
      render();
      if (state.inboxOpen) renderInbox();
      updateTop();
      if (window.wrmMCP && wrmMCP.refresh) wrmMCP.refresh();
      refresh();
    }
  }

  async function denyAll() {
    const list = (state.pending || []).slice();
    if (!list.length) return;
    const ok = typeof uiConfirm === 'function' ? await uiConfirm(tf('rail_inbox_deny_q', {n: list.length}), {okText: t('rail_inbox_deny_all'), danger: true}) : false;
    if (!ok) return;
    for (const p of list) {
      const a = p.approval || {};
      if (!a.id || !window.wrmAISessions || !wrmAISessions.decide) continue;
      await wrmAISessions.decide(`/api/ai/sessions/${p.session}/approvals/${encodeURIComponent(a.id)}`, {decision: 'deny'});
      state.pending = state.pending.filter(x => !(x.approval && x.approval.id === a.id));
    }
    state.editId = null;
    render();
    if (state.inboxOpen) renderInbox();
    updateTop();
    if (window.wrmMCP && wrmMCP.refresh) wrmMCP.refresh();
    refresh();
  }

  async function onClick(e) {
    const btn = e.target.closest('[data-act]');
    if (!btn) return;
    const act = btn.dataset.act;
    if (act === 'refresh') { refresh(); return; }
    if (act === 'inbox') { openInbox(); return; }
    if (act === 'close-inbox') { closeInbox(); return; }
    if (act === 'deny-all') { denyAll(); return; }
    if (act === 'show-ai') { showAIPanel(); return; }
    const card = btn.closest('[data-aid]');
    if (card && ['approve', 'deny', 'edit', 'save-approve', 'cancel-edit', 'copy'].includes(act)) {
      const sid = Number(card.dataset.sid);
      const aid = card.dataset.aid;
      const p = (state.pending || []).find(x => x.approval && x.approval.id === aid);
      if (!p) return;
      const a = p.approval || {};
      if (act === 'copy') { if (typeof copyText === 'function') copyText(a.command || a.transfer || ''); showToast(t('rail_copied'), 'info', 1500); return; }
      if (act === 'edit') { state.editId = aid; render(); if (state.inboxOpen) renderInbox(); focusEdit(aid); return; }
      if (act === 'cancel-edit') { state.editId = null; render(); if (state.inboxOpen) renderInbox(); return; }
      if (act === 'approve') { state.editId = null; decide(sid, aid, {decision: 'approve'}); return; }
      if (act === 'deny') { state.editId = null; decide(sid, aid, {decision: 'deny'}); return; }
      if (act === 'save-approve') {
        const ed = card.querySelector('.rail-edit-input');
        const body = {decision: 'approve'};
        if (ed) { if (a.command != null && a.command !== '') body.command = ed.value; else body.content = ed.value; }
        decide(sid, aid, body);
        return;
      }
    }
    if (act === 'goto') { const sid = Number(btn.dataset.sid); if (window.wrmAISessions && wrmAISessions.goto) wrmAISessions.goto(sid); return; }
    if (act === 'transcript') { const sid = Number(btn.dataset.sid); if (sid && window.wrmAISessions && wrmAISessions.open) wrmAISessions.open(sid); return; }
    if (act === 'stop') {
      const sid = Number(btn.dataset.sid);
      if (!sid) return;
      btn.disabled = true;
      try { await api('POST', `/api/ai/sessions/${sid}/stop`); } catch (err) { showToast(err.message, 'error', 5000); }
      refresh();
      return;
    }
    if (act === 'end') {
      const sid = Number(btn.dataset.sid);
      if (!sid) return;
      const ok = typeof uiConfirm === 'function' ? await uiConfirm(t('rail_end_q'), {okText: t('rail_end'), danger: true}) : false;
      if (!ok) return;
      try { await api('POST', `/api/ai/sessions/${sid}/kill`); } catch (err) { showToast(err.message, 'error', 5000); }
      refresh();
      return;
    }
  }

  // ── history ───────────────────────────────────────────────────────────────
  async function loadHistory(force) {
    const rec = state.recent || [];
    let sid = state.histSid;
    if (!sid || !rec.some(s => s.id === sid)) {
      const live = rec.find(s => s.live);
      sid = (live || rec[0] || {}).id || null;
    }
    state.histSid = sid || null;
    if (!sid) { state.histMsgs = []; state.histFor = null; return; }
    const cur = rec.find(s => s.id === sid);
    if (!force && !state.histFailed && state.histFor === sid && !(cur && cur.live)) return;
    try {
      const v = await api('GET', '/api/ai/sessions/' + sid);
      state.histMsgs = Array.isArray(v.messages) ? v.messages : [];
      state.histFor = sid; state.histFailed = false;
    } catch (_) { // the next poll asks again; until then the steps already read stay
      if (state.histFor !== sid) state.histMsgs = [];
      state.histFailed = true;
    }
  }
  function pickHist(sid) {
    if (!sid) return;
    state.histSid = sid;
    state.histMsgs = [];
    state.histFor = null;
    loadHistory(true).then(render);
  }

  // ── refresh / indicator / reveal ──────────────────────────────────────────
  function clearState() {
    state.pending = []; state.live = []; state.active = []; state.recent = [];
    state.loaded = false; state.seen = {}; state.editId = null; state.histSid = null; state.histMsgs = []; state.histFor = null;
    state.inflight = false;
    if (state.inboxOpen) closeInbox();
    const el = railRoot();
    const box = el && $('rail-main');
    if (box && el.dataset.ready) render();
    updateTop();
  }

  function updateTop() {
    const btn = $('btn-ai-act');
    if (!btn) return;
    const on = signedIn();
    const disp = on ? '' : 'none';
    if (btn.style.display !== disp) btn.style.display = disp;
    const n = (state.pending || []).length;
    const b = $('ai-act-badge');
    if (b) {
      const txt = n > 9 ? '9+' : String(n || '');
      if (b.textContent !== txt) b.textContent = txt;
      const bd = n ? '' : 'none';
      if (b.style.display !== bd) b.style.display = bd;
      b.style.background = n ? 'var(--yellow)' : '';
    }
    const title = n ? tf('rail_top_n', {n}) : t('rail_top_t');
    if (btn.title !== title) { btn.title = title; btn.setAttribute('aria-label', title); }
    btn.classList.toggle('has-work', n > 0);
  }

  function revealForApproval() {
    if (!signedIn()) return;
    if (typeof isCompact === 'function' && isCompact()) return;
    if (window.wrmLayout && wrmLayout.ready && wrmLayout.ready()) {
      if (wrmLayout.isShown && wrmLayout.isShown('airail')) return;
      if (wrmLayout.where('airail') === 'hidden') wrmLayout.show('airail');
      else wrmLayout.activate('airail', {reveal: true});
    }
  }

  async function refresh() {
    if (!signedIn()) { clearState(); return; }
    if (state.inflight) return;
    state.inflight = true;
    const seq = ++state.seq;
    try {
      const [act, cfg, recent] = await Promise.all([
        api('GET', '/api/mcp/active').catch(() => null),
        api('GET', '/api/ai/config').catch(() => null),
        api('GET', '/api/ai/sessions?view=all&limit=12').catch(() => null),
      ]);
      if (seq !== state.seq || !signedIn()) return;
      if (act) {
        state.pending = Array.isArray(act.pending) ? act.pending : [];
        state.live = Array.isArray(act.live) ? act.live : [];
      }
      if (cfg && Array.isArray(cfg.active)) state.active = cfg.active;
      if (recent && Array.isArray(recent.sessions)) state.recent = recent.sessions;
      if (state.editId && !state.pending.some(p => p.approval && p.approval.id === state.editId)) state.editId = null;
      const now = new Set(state.pending.map(p => p.approval && p.approval.id).filter(Boolean));
      const fresh = [];
      for (const id of now) {
        if (!state.seen[id]) { state.seen[id] = Date.now(); if (state.loaded) fresh.push(id); }
      }
      for (const id of Object.keys(state.seen)) if (!now.has(id)) delete state.seen[id];
      const wasLoaded = state.loaded;
      state.loaded = true;
      await loadHistory(false);
      render();
      updateTop();
      if (wasLoaded && fresh.length) revealForApproval();
    } finally {
      state.inflight = false;
    }
  }

  function shown() {
    ensureDOM();
    updateTop();
    if (signedIn()) refresh();
  }

  function langChanged() {
    updateTop();
    const el = railRoot();
    if (el) { delete el.dataset.ready; el.innerHTML = ''; }
    const m = $('air-inbox');
    if (m) { m.classList.remove('open'); m.innerHTML = ''; }
    state.inboxOpen = false;
    render();
  }

  function poll() {
    updateTop();
    if (signedIn()) {
      if (!state.loaded) refresh();
      else if (!document.hidden) refresh();
    } else if (state.loaded || state.pending.length) {
      clearState();
    }
  }

  const CSS = `
  #pnl-airail { display:flex; flex-direction:column; height:100%; min-height:0; overflow:hidden; }
  .rail { display:flex; flex-direction:column; height:100%; min-height:0; font-size:12px; }
  .rail-head { display:flex; align-items:center; gap:6px; padding:7px 8px; border-bottom:1px solid var(--border,#2a3342); flex:none; }
  .rail-head b { flex:1; min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; font-size:12.5px; }
  .rail-sp { flex:1; }
  .rail-body { flex:1; min-height:0; overflow-y:auto; overflow-x:hidden; padding:6px 8px 14px; display:flex; flex-direction:column; gap:10px; }
  .rail-sec { display:flex; flex-direction:column; gap:6px; min-width:0; }
  .rail-h { display:flex; align-items:center; gap:6px; font-size:10.5px; text-transform:uppercase; letter-spacing:.08em; color:var(--text3,#8b96a6); font-weight:700; margin-top:2px; }
  .rail-n { background:var(--bg4,#293241); color:var(--text2,#a7b3c4); border-radius:999px; padding:1px 7px; font-size:10.5px; letter-spacing:0; }
  .rail-n.warn { background:var(--yellow,#f59e0b); color:#111; }
  .rail-empty { font-size:11.5px; color:var(--text3,#8b96a6); padding:6px 4px; line-height:1.45; }
  .rail-run, .rail-card { border:1px solid var(--border2,#354052); border-radius:9px; background:var(--bg,#11151c); padding:7px 8px; min-width:0; display:flex; flex-direction:column; gap:5px; }
  .rail-card.risk-destructive { border-color:var(--red,#ef4444); }
  .rail-card.risk-unknown { border-color:var(--amber,#f59e0b); }
  .rail-run-h { display:flex; align-items:center; gap:6px; flex-wrap:wrap; min-width:0; }
  .rail-run-h b { overflow-wrap:anywhere; }
  .rail-host { font-size:11px; color:var(--text2,#a7b3c4); overflow-wrap:anywhere; }
  .rail-run-m { display:flex; flex-wrap:wrap; gap:4px 8px; align-items:center; font-size:11px; color:var(--text2,#a7b3c4); min-width:0; }
  .rail-run-a, .rail-acts { display:flex; flex-wrap:wrap; gap:4px; align-items:center; }
  .rail-el { font-variant-numeric:tabular-nums; }
  .rail-model { overflow-wrap:anywhere; }
  .rail-ch { display:flex; align-items:center; gap:6px; flex-wrap:wrap; min-width:0; }
  .rail-risk { font-size:10px; font-weight:700; text-transform:uppercase; letter-spacing:.04em; padding:1px 6px; border-radius:4px; border:1px solid currentColor; }
  .rail-risk.risk-read { color:var(--green,#22c55e); }
  .rail-risk.risk-change { color:var(--accent,#60a5fa); }
  .rail-risk.risk-destructive { color:var(--red,#ef4444); }
  .rail-risk.risk-unknown { color:var(--amber,#f59e0b); }
  .rail-mode { font-size:10px; }
  .rail-sub { font-size:11px; color:var(--text2,#a7b3c4); overflow-wrap:anywhere; }
  .rail-why { font-size:11px; color:var(--text2,#a7b3c4); line-height:1.45; overflow-wrap:anywhere; }
  .rail-why b { color:var(--text,#e7edf5); font-weight:600; }
  .rail-path { font-size:11px; color:var(--text2,#a7b3c4); overflow-wrap:anywhere; }
  .rail-cmd { margin:0; padding:6px 7px; max-height:190px; overflow:auto; background:var(--bg2,#171b22); border:1px solid var(--border,#2a3342); border-radius:6px; font:11.5px/1.45 'JetBrains Mono',ui-monospace,monospace; white-space:pre-wrap; overflow-wrap:anywhere; max-width:100%; box-sizing:border-box; }
  .rail-diff { max-height:190px; overflow:auto; border:1px solid var(--border,#2a3342); border-radius:6px; background:var(--bg2,#171b22); }
  .rail-diff pre { margin:0; padding:6px 7px; font:11.5px/1.45 'JetBrains Mono',ui-monospace,monospace; white-space:pre; }
  .rail-diff .a { color:var(--green,#22c55e); } .rail-diff .d { color:var(--red,#ef4444); } .rail-diff .h { color:var(--text3,#8b96a6); }
  .rail-edit-input { width:100%; box-sizing:border-box; min-height:64px; max-height:220px; resize:vertical; background:var(--bg3,#1d232d); color:var(--text,#e7edf5); border:1px solid var(--border2,#354052); border-radius:6px; padding:5px 7px; font:11.5px/1.45 'JetBrains Mono',ui-monospace,monospace; }
  .rail-exp { margin-left:auto; font-size:10.5px; color:var(--text3,#8b96a6); white-space:nowrap; }
  .rail-exp.expired { color:var(--red,#ef4444); }
  .rail-hist-tools { display:flex; gap:4px; align-items:center; min-width:0; }
  .rail-hist-tools select { flex:1; min-width:0; font-size:11px; padding:3px 4px; }
  .rail-steps { display:flex; flex-direction:column; gap:4px; }
  .rail-step { border:1px solid var(--border,#2a3342); border-radius:7px; background:var(--bg,#11151c); padding:5px 7px; font-size:11px; min-width:0; }
  .rail-step summary { cursor:pointer; color:var(--text2,#a7b3c4); overflow-wrap:anywhere; }
  .rail-step .rail-k { color:var(--text,#e7edf5); font-weight:700; }
  .rail-step .rail-ts { color:var(--text3,#8b96a6); font-size:10.5px; }
  .rail-step pre { margin:5px 0 0; max-height:180px; overflow:auto; white-space:pre-wrap; overflow-wrap:anywhere; font:11px/1.45 'JetBrains Mono',ui-monospace,monospace; }
  .rail-step.k-error .rail-k { color:var(--red,#ef4444); }
  .rail-inbox { width:760px; max-width:calc(calc(100vw / var(--uiz,1)) - 24px); max-height:calc(calc(100vh / var(--uiz,1)) - 32px); display:flex; flex-direction:column; }
  .rail-inbox-h { display:flex; align-items:center; gap:8px; flex:none; }
  .rail-inbox-h h3 { margin:0; flex:1; min-width:0; }
  .rail-inbox-sub { font-size:11.5px; color:var(--text2,#a7b3c4); margin:4px 0 8px; flex:none; }
  .rail-inbox-list { overflow-y:auto; min-height:0; flex:1; display:flex; flex-direction:column; gap:8px; padding-right:2px; }
  .rail-inbox-list .rail-card { font-size:12px; }
  .rail-inbox-f { display:flex; justify-content:flex-end; gap:6px; padding-top:8px; flex:none; }
  @media (max-width: 520px) {
    .rail-inbox { width:calc(calc(100vw / var(--uiz,1)) - 16px); max-height:calc(calc(100vh / var(--uiz,1)) - 16px); }
    .rail-acts button { min-height:34px; }
  }
  `;
  const style = document.createElement('style');
  style.id = 'air-style';
  style.textContent = CSS;
  document.head.appendChild(style);

  window.wrmAIRail = {
    refresh, openInbox, closeInbox, openRail, shown, langChanged, updateTop,
    get pendingCount() { return (state.pending || []).length; },
    get state() { return state; },
    _cardHTML: cardHTML, _riskOf: riskOf, _duration: dur,
  };

  document.addEventListener('keydown', e => { if (e.key === 'Escape' && state.inboxOpen) closeInbox(); });
  document.addEventListener('visibilitychange', () => { if (!document.hidden) poll(); });
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', () => { updateTop(); ensureDOM(); });
  else { updateTop(); ensureDOM(); }
  setTimeout(() => poll(), 700);
  if (!state.timer) state.timer = setInterval(poll, 4000);
})();
