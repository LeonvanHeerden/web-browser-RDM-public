// WRM PRO connection diagnostics (v14.27.0).
// Shows the stages of a connection test (route, DNS, TCP, SSH handshake, host key,
// authentication, shell/SFTP session), the route (direct, jump hosts, proxy, tunnel) and
// where the login comes from. It reuses POST /api/connections/test and never shows a secret.
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      cd_title: 'Connection diagnostics',
      cd_menu: 'Diagnose connection',
      cd_open: 'Details',
      cd_retry: 'Retry',
      cd_edit: 'Edit connection',
      cd_copy: 'Copy diagnostics',
      cd_copied: 'Diagnostics copied',
      cd_hostkeys: 'Host keys',
      cd_vault_keys: 'Key store',
      cd_vault_creds: 'Credential vault',
      cd_route: 'Route',
      cd_cred: 'Login source',
      cd_steps: 'Timeline',
      cd_ok: 'Connection works',
      cd_fail: 'Connection failed',
      cd_loading: 'Running diagnostics…',
      cd_load_failed: 'Diagnostics failed',
      cd_direct: 'direct',
      cd_jump: 'via jump host',
      cd_proxy: 'via proxy',
      cd_tunnel: 'via WRM tunnel',
      cd_username: 'User',
      cd_key: 'Key',
      cd_key_used: 'last used {t}',
      cd_key_never: 'not used yet',
      cd_key_created: 'created {t}',
      cd_rotate_due: 'rotation due',
      cd_rotate_days: 'rotate every {n} days',
      cd_fix: 'Fix',
      cd_no_secret: 'Secrets are never shown here.',
      cd_step_route: 'Route',
      cd_step_dns: 'DNS lookup',
      cd_step_tcp: 'TCP connect',
      cd_step_ssh: 'SSH handshake',
      cd_step_hostkey: 'Host key',
      cd_step_auth: 'Authentication',
      cd_step_session: 'Session',
      cd_step_ftp: 'FTP login',
      cd_step_serial: 'Serial device',
      cd_step_guacd: 'Remote desktop proxy (guacd)',
      cd_step_certificate: 'Server certificate',
      cd_status_ok: 'OK',
      cd_status_fail: 'Failed',
      cd_status_skip: 'Skipped',
      cd_status_warn: 'Warning',
      cd_copy_hint: 'Diagnostics copied (no secrets are included).',
      cd_wait: 'Checking…',
    });
    Object.assign(LANGS.hr, {
      cd_title: 'Dijagnostika veze',
      cd_menu: 'Dijagnostika veze',
      cd_open: 'Detalji',
      cd_retry: 'Pokušaj ponovno',
      cd_edit: 'Uredi vezu',
      cd_copy: 'Kopiraj dijagnostiku',
      cd_copied: 'Dijagnostika kopirana',
      cd_hostkeys: 'Ključevi hostova',
      cd_vault_keys: 'Spremište ključeva',
      cd_vault_creds: 'Spremište vjerodajnica',
      cd_route: 'Ruta',
      cd_cred: 'Izvor prijave',
      cd_steps: 'Tijek provjere',
      cd_ok: 'Veza radi',
      cd_fail: 'Veza nije uspjela',
      cd_loading: 'Pokrećem dijagnostiku…',
      cd_load_failed: 'Dijagnostika nije uspjela',
      cd_direct: 'izravno',
      cd_jump: 'preko jump hosta',
      cd_proxy: 'preko proxyja',
      cd_tunnel: 'preko WRM tunela',
      cd_username: 'Korisnik',
      cd_key: 'Ključ',
      cd_key_used: 'zadnje korišten {t}',
      cd_key_never: 'još nije korišten',
      cd_key_created: 'stvoren {t}',
      cd_rotate_due: 'rotacija je dospjela',
      cd_rotate_days: 'rotiraj svakih {n} dana',
      cd_fix: 'Rješenje',
      cd_no_secret: 'Tajne se ovdje nikad ne prikazuju.',
      cd_step_route: 'Ruta',
      cd_step_dns: 'DNS upit',
      cd_step_tcp: 'TCP veza',
      cd_step_ssh: 'SSH povezivanje',
      cd_step_hostkey: 'Ključ hosta',
      cd_step_auth: 'Prijava',
      cd_step_session: 'Sesija',
      cd_step_ftp: 'FTP prijava',
      cd_step_serial: 'Serijski uređaj',
      cd_step_guacd: 'Proxy za udaljene radne površine (guacd)',
      cd_step_certificate: 'Certifikat servera',
      cd_status_ok: 'OK',
      cd_status_fail: 'Neuspješno',
      cd_status_skip: 'Preskočeno',
      cd_status_warn: 'Upozorenje',
      cd_copy_hint: 'Dijagnostika kopirana (bez tajni).',
      cd_wait: 'Provjeravam…',
    });
  }

  const $ = id => document.getElementById(id);
  const tf = (k, v) => { let s = t(k); for (const n in (v || {})) s = s.split('{' + n + '}').join(String(v[n])); return s; };
  const STEP_KEYS = {route: 'cd_step_route', dns: 'cd_step_dns', tcp: 'cd_step_tcp', ssh: 'cd_step_ssh', hostkey: 'cd_step_hostkey',
    auth: 'cd_step_auth', session: 'cd_step_session', ftp: 'cd_step_ftp', serial: 'cd_step_serial', guacd: 'cd_step_guacd', certificate: 'cd_step_certificate'};
  const KIND_KEYS = {direct: 'cd_direct', jump: 'cd_jump', proxy: 'cd_proxy', tunnel: 'cd_tunnel', 'jump+proxy': 'cd_proxy'};

  function stepLabel(id) { return STEP_KEYS[id] ? t(STEP_KEYS[id]) : String(id || ''); }
  function timeText(v) {
    if (!v) return '';
    if (typeof fmtTime === 'function') return fmtTime(v);
    return String(v);
  }
  function routeHTML(d) {
    const r = d.route || {};
    const out = [];
    out.push(`<span class="cd-chip cd-chip-kind">${esc(t(KIND_KEYS[r.kind] || 'cd_direct'))}</span>`);
    if (r.label) out.push(`<span class="cd-route-label">${esc(r.label)}</span>`);
    for (const j of Array.isArray(r.jumps) ? r.jumps : []) {
      out.push(`<span class="cd-chip cd-chip-jump" title="${esc(j.host || '')}">${esc(j.name || j.host || '')}</span>`);
    }
    if (r.proxy) {
      const pr = r.proxy;
      const tip = [pr.kind, pr.host, pr.port].filter(v => v !== undefined && v !== null && v !== '').join(' ');
      out.push(`<span class="cd-chip cd-chip-proxy" title="${esc(tip)}">${esc(pr.name || pr.kind || 'proxy')}</span>`);
    }
    if (r.error) out.push(`<div class="cd-fix">${esc(r.error)}</div>`);
    return out.join(' ');
  }
  function credHTML(d) {
    const c = d.credential || {};
    const out = [];
    out.push(`<span class="cd-chip cd-chip-cred cd-src-${esc(c.source || 'none')}">${esc(c.label || c.source || '')}</span>`);
    if (c.credential_name) out.push(`<span><b>${esc(c.credential_name)}</b></span>`);
    if (c.key_name) out.push(`<span>${esc(t('cd_key'))}: <b>${esc(c.key_name)}</b>${c.key_type ? ' (' + esc(c.key_type) + ')' : ''}</span>`);
    if (c.key_path) out.push(`<code>${esc(c.key_path)}</code>`);
    if (c.key_last_used_at) out.push(`<span>${esc(tf('cd_key_used', {t: timeText(c.key_last_used_at)}))}</span>`);
    else if (c.source === 'key_store' && c.key_name) out.push(`<span>${esc(t('cd_key_never'))}</span>`);
    if (c.key_created_at) out.push(`<span>${esc(tf('cd_key_created', {t: timeText(c.key_created_at)}))}</span>`);
    if (c.rotation_due) out.push(`<span class="pill warn">${esc(t('cd_rotate_due'))}</span>`);
    else if (c.rotate_days) out.push(`<span>${esc(tf('cd_rotate_days', {n: c.rotate_days}))}</span>`);
    if (c.username) out.push(`<span>${esc(t('cd_username'))}: <b>${esc(c.username)}</b></span>`);
    return out.join(' ');
  }
  function stepsHTML(d) {
    const steps = Array.isArray(d.steps) ? d.steps : [];
    if (!steps.length) return '';
    return `<ol class="cd-steps">${steps.map(s => {
      const st = ['ok', 'fail', 'skip', 'warn'].includes(s.status) ? s.status : 'skip';
      return `<li class="cd-step cd-${st}">
        <span class="cd-dot" aria-hidden="true"></span>
        <div class="cd-step-body">
          <div class="cd-step-h"><b>${esc(stepLabel(s.id))}</b><span class="cd-state">${esc(t('cd_status_' + st))}</span>${s.ms ? `<span class="cd-ms">${esc(String(s.ms))} ms</span>` : ''}</div>
          ${s.detail ? `<div class="cd-detail">${esc(s.detail)}</div>` : ''}
          ${s.fix ? `<div class="cd-fix"><b>${esc(t('cd_fix'))}:</b> ${esc(s.fix)}</div>` : ''}
        </div></li>`;
    }).join('')}</ol>`;
  }
  function summaryText(d) {
    const msg = d.message || d.error || '';
    return t(d.ok ? 'cd_ok' : 'cd_fail') + (msg ? ' — ' + msg : '') + (d.latency_ms != null ? ' · ' + d.latency_ms + ' ms' : '');
  }
  function summaryHTML(d) {
    const ok = !!d.ok;
    const msg = d.message || d.error || '';
    return `<div class="cd-sum ${ok ? 'ok' : 'fail'}"><b>${esc(t(ok ? 'cd_ok' : 'cd_fail'))}</b>${msg ? ` — ${esc(msg)}` : ''}${d.latency_ms != null ? ` · ${esc(String(d.latency_ms))} ms` : ''}</div>`;
  }
  function inlineHTML(d) {
    return `${summaryHTML(d)}
      ${d.route ? `<div class="cd-row"><span class="cd-lbl">${esc(t('cd_route'))}</span> ${routeHTML(d)}</div>` : ''}
      ${d.credential ? `<div class="cd-row"><span class="cd-lbl">${esc(t('cd_cred'))}</span> ${credHTML(d)}</div>` : ''}
      ${stepsHTML(d)}
      <div class="cd-inline-foot"><span class="cd-note">${esc(t('cd_no_secret'))}</span>${d.hostkey ? `<button type="button" class="btn-sm" onclick="wrmConnDiag.trustLast()">${esc(t('hostkey_accept_btn'))}</button>` : ''}<button type="button" class="btn-sec btn-sm" onclick="wrmConnDiag.openModal()">${esc(t('cd_open'))}</button></div>`;
  }
  function diagText(d, opts) {
    const lines = [t('cd_title') + (opts && opts.name ? ': ' + opts.name : ''), summaryText(d)];
    if (d.route && d.route.label) lines.push(t('cd_route') + ': ' + d.route.label);
    if (d.credential && d.credential.label) lines.push(t('cd_cred') + ': ' + d.credential.label + (d.credential.username ? ' (' + d.credential.username + ')' : ''));
    for (const s of Array.isArray(d.steps) ? d.steps : []) {
      lines.push('- ' + stepLabel(s.id) + ': ' + (s.status || '') + (s.ms ? ' ' + s.ms + ' ms' : '') + (s.detail ? ' — ' + s.detail : '') + (s.fix ? ' | ' + t('cd_fix') + ': ' + s.fix : ''));
    }
    return lines.join('\n');
  }

  let last = null;
  let lastFocus = null;

  function ensureModal() {
    let m = $('conn-diag-modal');
    if (m) return m;
    m = document.createElement('div');
    m.id = 'conn-diag-modal'; m.className = 'modal-overlay'; m.style.zIndex = '9550';
    m.setAttribute('role', 'dialog'); m.setAttribute('aria-modal', 'true'); m.setAttribute('aria-label', t('cd_title'));
    m.addEventListener('click', e => {
      if (e.target === m) { closeModal(); return; }
      const btn = e.target.closest('[data-cd]');
      if (!btn) return;
      const act = btn.dataset.cd;
      if (act === 'close') { closeModal(); return; }
      if (act === 'retry') { const o = last && last.opts; if (o && typeof o.retry === 'function') o.retry(); return; }
      if (act === 'edit') { const id = last && last.opts && last.opts.connId; closeModal(); if (id && typeof openConnModal === 'function') openConnModal(id, false); return; }
      if (act === 'copy') { if (last) { if (typeof copyText === 'function') copyText(diagText(last.d, last.opts)); showToast(t('cd_copied'), 'info', 1800); } return; }
      if (act === 'trust') {
        if (!last || !last.d.hostkey) return;
        const o = last.opts;
        btn.disabled = true;
        Promise.resolve(typeof acceptHostKey === 'function' ? acceptHostKey(last.d.hostkey) : false).then(ok => {
          btn.disabled = false;
          if (ok) { closeModal(); if (o && typeof o.retry === 'function') o.retry(); }
        });
        return;
      }
      if (act === 'vault') {
        const src = (last && last.d.credential && last.d.credential.source) || '';
        closeModal();
        if (typeof openVault === 'function') openVault(src === 'credential' ? 'creds' : 'keys');
        return;
      }
      if (act === 'hostkeys') {
        closeModal();
        if (typeof openAdminPanel === 'function') { try { adminTab = 'hosts'; } catch (_) {} openAdminPanel(); }
        return;
      }
    });
    document.body.appendChild(m);
    return m;
  }

  function modalInner(d, opts, conn) {
    const ok = !!d.ok;
    const c = d.credential || {};
    const isAdmin = typeof currentUser !== 'undefined' && currentUser && currentUser.is_admin;
    const src = c.source || '';
    const vaultBtn = ['key_store', 'inline_key', 'key', 'key_file', 'key_auto', 'bitwarden'].includes(src)
      ? `<button type="button" class="btn-sec btn-sm" data-cd="vault">${esc(t(src === 'bitwarden' ? 'cd_vault_keys' : 'cd_vault_keys'))}</button>`
      : src === 'credential' ? `<button type="button" class="btn-sec btn-sm" data-cd="vault">${esc(t('cd_vault_creds'))}</button>` : '';
    const name = (conn && conn.name) || (opts && opts.name) || '';
    const host = (conn && conn.host) || (opts && opts.host) || '';
    return `<div class="modal cd-modal" role="document">
      <div class="cd-head"><h3>🩺 ${esc(t('cd_title'))}</h3><button type="button" class="icon-btn" data-cd="close" aria-label="${esc(t('close'))}" title="${esc(t('close'))}">✕</button></div>
      ${name || host ? `<div class="cd-target">${name ? `<b>${esc(name)}</b>` : ''}${host ? ` <span class="mono">${esc(host)}</span>` : ''}</div>` : ''}
      ${summaryHTML(d)}
      <div class="cd-grid">
        <div class="cd-sec"><div class="cd-sec-h">${esc(t('cd_route'))}</div><div class="cd-line">${routeHTML(d)}</div></div>
        <div class="cd-sec"><div class="cd-sec-h">${esc(t('cd_cred'))}</div><div class="cd-line">${credHTML(d)}</div></div>
      </div>
      <div class="cd-sec"><div class="cd-sec-h">${esc(t('cd_steps'))}</div>${stepsHTML(d) || `<div class="cd-note">${esc(t('cd_status_skip'))}</div>`}</div>
      <div class="cd-actions">
        ${d.hostkey ? `<button type="button" class="btn-sm" data-cd="trust">${esc(t('hostkey_accept_btn'))}</button>` : ''}
        <button type="button" class="btn-sec btn-sm" data-cd="retry">${esc(t('cd_retry'))}</button>
        ${opts && opts.connId ? `<button type="button" class="btn-sec btn-sm" data-cd="edit">${esc(t('cd_edit'))}</button>` : ''}
        <button type="button" class="btn-sec btn-sm" data-cd="copy">${esc(t('cd_copy'))}</button>
        ${vaultBtn}${isAdmin ? `<button type="button" class="btn-sec btn-sm" data-cd="hostkeys">${esc(t('cd_hostkeys'))}</button>` : ''}
        <span class="cd-note">${esc(t('cd_no_secret'))}</span>
      </div>
    </div>`;
  }

  function openModalFrom(d, opts, conn) {
    const m = ensureModal();
    if (!lastFocus || !lastFocus.isConnected) lastFocus = document.activeElement;
    m.innerHTML = modalInner(d, opts || {}, conn || null);
    m.classList.add('open');
    const first = m.querySelector('button:not([data-cd="close"])') || m.querySelector('button');
    if (first) try { first.focus(); } catch (_) {}
  }
  function openModal() {
    if (!last) return;
    openModalFrom(last.d, last.opts, last.conn);
  }
  function closeModal() {
    const m = $('conn-diag-modal');
    if (m) m.classList.remove('open');
    const f = lastFocus;
    lastFocus = null;
    if (f && f.focus && f.isConnected) try { f.focus(); } catch (_) {}
  }

  // renderResult shows the diagnostics inside #conn-test-result and remembers the result
  // for the Details modal. opts: {connId, name, host, retry, conn}.
  function renderResult(el, d, opts) {
    if (!el) return;
    opts = opts || {};
    last = {d: d, opts: opts, conn: opts.conn || null};
    el.innerHTML = inlineHTML(d);
  }

  function connPayload(conn) {
    const p = {
      id: conn.id, name: conn.name, protocol: conn.protocol, host: conn.host, username: conn.username || '',
      auth_method: conn.auth_method, key_path: conn.key_path || '', web_path: conn.web_path || '',
      folder_id: conn.folder_id != null ? conn.folder_id : null,
      jump_id: conn.jump_choice !== undefined ? conn.jump_choice : (conn.jump_id != null ? conn.jump_id : null),
      proxy_id: conn.proxy_choice !== undefined ? conn.proxy_choice : (conn.proxy_id != null ? conn.proxy_id : null),
      key_id: conn.key_id != null ? conn.key_id : null,
      credential_id: conn.credential_id != null ? conn.credential_id : null,
    };
    if (conn.options && typeof conn.options === 'object') p.options = conn.options;
    return p;
  }

  async function diagnose(conn) {
    if (!conn || !conn.id) { if (typeof showToast === 'function') showToast(t('cd_load_failed'), 'error'); return; }
    const opts = {connId: conn.id, name: conn.name, host: conn.host, conn: conn, retry: () => diagnose(conn)};
    const m = ensureModal();
    if (!lastFocus || !lastFocus.isConnected) lastFocus = document.activeElement;
    m.innerHTML = `<div class="modal cd-modal"><div class="cd-head"><h3>🩺 ${esc(t('cd_title'))}</h3><button type="button" class="icon-btn" data-cd="close" aria-label="${esc(t('close'))}">✕</button></div>
      <div class="cd-target"><b>${esc(conn.name || '')}</b> <span class="mono">${esc(conn.host || '')}</span></div>
      <div class="cd-loading">⏳ ${esc(t('cd_loading'))}</div></div>`;
    m.classList.add('open');
    try {
      const r = await fetch('/api/connections/test', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(connPayload(conn))});
      const d = await r.json().catch(() => ({}));
      if (!r.ok) throw new Error(d.error || r.statusText || ('HTTP ' + r.status));
      last = {d: d, opts: opts, conn: conn};
      openModalFrom(d, opts, conn);
    } catch (e) {
      m.innerHTML = `<div class="modal cd-modal"><div class="cd-head"><h3>🩺 ${esc(t('cd_title'))}</h3><button type="button" class="icon-btn" data-cd="close" aria-label="${esc(t('close'))}">✕</button></div>
        <div class="cd-target"><b>${esc(conn.name || '')}</b> <span class="mono">${esc(conn.host || '')}</span></div>
        <div class="cd-sum fail"><b>${esc(t('cd_load_failed'))}</b> — ${esc(e.message || String(e))}</div>
        <div class="cd-actions"><button type="button" class="btn-sec btn-sm" data-cd="retry">${esc(t('cd_retry'))}</button></div></div>`;
    }
  }

  const CSS = `
  .cd-modal { width: 720px; max-width: calc(calc(100vw / var(--uiz,1)) - 24px); max-height: calc(calc(100vh / var(--uiz,1)) - 32px); display:flex; flex-direction:column; gap:8px; overflow-y:auto; }
  .cd-head { display:flex; align-items:center; gap:8px; } .cd-head h3 { margin:0; flex:1; min-width:0; }
  .cd-target { font-size:11.5px; color:var(--text2,#a7b3c4); overflow-wrap:anywhere; }
  .cd-sum { padding:7px 9px; border-radius:8px; font-size:12px; border:1px solid var(--border2,#354052); background:var(--bg2,#171b22); overflow-wrap:anywhere; }
  .cd-sum.ok { border-color:rgba(var(--green-rgb,34,197,94),.45); background:rgba(var(--green-rgb,34,197,94),.1); }
  .cd-sum.fail { border-color:rgba(var(--red-rgb,239,68,68),.5); background:rgba(var(--red-rgb,239,68,68),.1); }
  .cd-loading { padding:16px 6px; font-size:12px; color:var(--text2,#a7b3c4); }
  .cd-grid { display:grid; grid-template-columns:1fr 1fr; gap:8px; }
  .cd-sec { border:1px solid var(--border,#2a3342); border-radius:8px; background:var(--bg,#11151c); padding:7px 8px; min-width:0; }
  .cd-sec-h { font-size:10.5px; text-transform:uppercase; letter-spacing:.08em; color:var(--text3,#8b96a6); font-weight:700; margin-bottom:4px; }
  .cd-line { display:flex; flex-wrap:wrap; gap:4px 6px; align-items:center; font-size:11.5px; color:var(--text2,#a7b3c4); overflow-wrap:anywhere; }
  .cd-chip { display:inline-block; padding:1px 7px; border-radius:999px; border:1px solid var(--border2,#354052); background:var(--bg3,#1d232d); font-size:11px; color:var(--text,#e7edf5); }
  .cd-chip-kind { border-color:var(--accent,#60a5fa); }
  .cd-chip-jump { border-color:var(--yellow,#f59e0b); }
  .cd-chip-proxy { border-color:var(--accent,#60a5fa); }
  .cd-route-label { font-family:var(--font-mono,ui-monospace,monospace); font-size:11px; }
  .cd-steps { list-style:none; margin:0; padding:0; display:flex; flex-direction:column; gap:5px; }
  .cd-step { display:flex; gap:7px; align-items:flex-start; padding:5px 7px; border:1px solid var(--border,#2a3342); border-radius:7px; background:var(--bg2,#171b22); min-width:0; }
  .cd-dot { flex:none; width:9px; height:9px; border-radius:50%; margin-top:4px; background:var(--text3,#8b96a6); }
  .cd-step.cd-ok .cd-dot { background:var(--green,#22c55e); }
  .cd-step.cd-fail { border-color:rgba(var(--red-rgb,239,68,68),.5); } .cd-step.cd-fail .cd-dot { background:var(--red,#ef4444); }
  .cd-step.cd-warn { border-color:rgba(var(--yellow,#f59e0b),.5); } .cd-step.cd-warn .cd-dot { background:var(--yellow,#f59e0b); }
  .cd-step.cd-skip { opacity:.68; }
  .cd-step-body { min-width:0; flex:1; }
  .cd-step-h { display:flex; align-items:center; gap:6px; flex-wrap:wrap; font-size:11.5px; }
  .cd-state { font-size:10px; color:var(--text3,#8b96a6); text-transform:uppercase; letter-spacing:.04em; }
  .cd-step.cd-fail .cd-state { color:var(--red,#ef4444); } .cd-step.cd-ok .cd-state { color:var(--green,#22c55e); } .cd-step.cd-warn .cd-state { color:var(--yellow,#f59e0b); }
  .cd-ms { margin-left:auto; font-size:10.5px; color:var(--text3,#8b96a6); font-variant-numeric:tabular-nums; }
  .cd-detail { font-size:11.5px; color:var(--text2,#a7b3c4); line-height:1.45; overflow-wrap:anywhere; }
  .cd-fix { font-size:11.5px; color:var(--text,#e7edf5); background:rgba(var(--yellow,#f59e0b),.1); border:1px solid rgba(var(--yellow,#f59e0b),.35); border-radius:6px; padding:4px 6px; margin-top:3px; overflow-wrap:anywhere; }
  .cd-actions { display:flex; flex-wrap:wrap; gap:5px; align-items:center; }
  .cd-note { font-size:10.5px; color:var(--text3,#8b96a6); }
  .cd-row { display:flex; flex-wrap:wrap; gap:4px 6px; align-items:center; margin:4px 0; font-size:11.5px; }
  .cd-lbl { font-size:10.5px; text-transform:uppercase; letter-spacing:.06em; color:var(--text3,#8b96a6); font-weight:700; }
  .cd-inline-foot { display:flex; align-items:center; gap:8px; margin-top:6px; flex-wrap:wrap; }
  .cd-inline-foot .cd-note { flex:1; }
  #conn-test-result .cd-steps { margin-top:6px; }
  #conn-test-result .cd-sum { background:transparent; border:0; padding:0; margin:0; font-size:11.5px; }
  @media (max-width: 560px) { .cd-grid { grid-template-columns:1fr; } .cd-modal { max-height:calc(calc(100vh / var(--uiz,1)) - 16px); } .cd-actions button { min-height:34px; } }
  `;
  const style = document.createElement('style');
  style.id = 'cd-style'; style.textContent = CSS;
  document.head.appendChild(style);

  function trustLast() {
    if (!last || !last.d.hostkey) return;
    const o = last.opts;
    Promise.resolve(typeof acceptHostKey === 'function' ? acceptHostKey(last.d.hostkey) : false).then(ok => {
      if (ok && o && typeof o.retry === 'function') o.retry();
    });
  }

  window.wrmConnDiag = {diagnose, renderResult, inlineHTML, openModal, closeModal, trustLast, _connPayload: connPayload};
})();
