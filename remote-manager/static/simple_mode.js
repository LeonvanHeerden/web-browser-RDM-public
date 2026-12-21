// WRM PRO global Simple / Advanced interface mode (v14.34.0, UX-05).
// Simple keeps daily operations (terminals, files, deploys, logs, monitoring, home)
// and hides advanced tabs, rare settings and raw audit filters; everything stays
// reachable by switching to Advanced. The choice is per user: cached in this browser
// for an instant start and stored on the server in user_ui key "prefs", so it follows
// the user across browsers. Administrators can lock Simple (setting ui_mode_lock).
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      ui_mode_lbl: 'Interface mode', ui_mode_simple: 'Simple', ui_mode_advanced: 'Advanced',
      ui_mode_desc: 'Simple keeps daily work and hides advanced tabs, rare settings and raw audit filters; Advanced shows everything.',
      ui_mode_locked: 'Simple mode is locked by an administrator. Ask an administrator to switch it off in Admin → Policies → Appearance.',
      ui_mode_switch_adv: 'Switch to Advanced', ui_mode_switch_simple: 'Switch to Simple',
      ui_mode_saved: 'Interface switched to {mode}', ui_mode_save_failed: 'Interface mode applied here, but saving it to the server failed: {e}',
      ui_mode_need_adv: 'That screen is in Advanced mode. Switch the interface to Advanced first.',
      p_ui_mode_lock: 'Lock Simple interface mode', p_ui_mode_lock_d: 'Everyone uses Simple mode: advanced tabs, rare settings and raw audit filters are hidden. Users can still do daily work and administrators can switch this off here.',
    });
    Object.assign(LANGS.hr, {
      ui_mode_lbl: 'Način sučelja', ui_mode_simple: 'Jednostavno', ui_mode_advanced: 'Napredno',
      ui_mode_desc: 'Jednostavno zadržava svakodnevni rad i skriva napredne kartice, rijetke postavke i sirove filtre revizije; Napredno prikazuje sve.',
      ui_mode_locked: 'Administrator je zaključao jednostavan način. Zamoli administratora da ga isključi u Admin → Policies → Appearance.',
      ui_mode_switch_adv: 'Prebaci na napredno', ui_mode_switch_simple: 'Prebaci na jednostavno',
      ui_mode_saved: 'Sučelje je prebačeno na: {mode}', ui_mode_save_failed: 'Način sučelja je primijenjen ovdje, ali spremanje na poslužitelj nije uspjelo: {e}',
      ui_mode_need_adv: 'Taj je ekran u naprednom načinu. Prvo prebaci sučelje na napredno.',
      p_ui_mode_lock: 'Zaključaj jednostavan način sučelja', p_ui_mode_lock_d: 'Svi koriste jednostavan način: napredne kartice, rijetke postavke i sirovi filtri revizije su skriveni. Korisnici i dalje rade svakodnevne poslove, a administratori ovo mogu isključiti ovdje.',
    });
  }

  const $ = id => document.getElementById(id);
  const tf = (k, v) => { let s = t(k); for (const n in (v || {})) s = s.split('{' + n + '}').join(String(v[n])); return s; };
  function signedIn() { return typeof currentUser !== 'undefined' && !!currentUser && !(typeof isCollabMode !== 'undefined' && isCollabMode); }
  function uid() { return (typeof currentUser !== 'undefined' && currentUser && currentUser.id) || 0; }
  function cacheKey() { return 'wrm_ui_mode_' + uid(); }
  function locked() { return !!(typeof currentUser !== 'undefined' && currentUser && currentUser.ui_mode_lock); }
  function currentAttr() { return (typeof document !== 'undefined' && document.documentElement && document.documentElement.getAttribute('data-ui-mode')) || ''; }
  function isSimple() { return currentAttr() === 'simple'; }
  const HIDDEN_SETTINGS = ['st-history', 'st-addons', 'st-data', 'st-ai', 'st-mcp'];
  const HIDDEN_ADMIN = ['policies', 'voice', 'hosts', 'mail', 'notify', 'transfers', 'edits'];
  function allowsSettingsTab(id) { return !isSimple() || !HIDDEN_SETTINGS.includes(id); }
  function allowsAdminTab(tab) { return !isSimple() || !HIDDEN_ADMIN.includes(tab); }

  // ── pure helpers (also used by tests) ────────────────────────────────────
  // Without a saved choice administrators start in Advanced (v14.39.1), so an upgrade does
  // not hide the AI, Policies or Addons tabs they already use; everyone else starts Simple.
  function resolveMode(pref, isLocked, isAdmin) {
    if (isLocked) return 'simple';
    if (pref === 'advanced' || pref === 'simple') return pref;
    return isAdmin ? 'advanced' : 'simple';
  }
  function admin() { return !!(typeof currentUser !== 'undefined' && currentUser && currentUser.is_admin); }
  function applyMode(mode) {
    const m = mode === 'advanced' ? 'advanced' : 'simple';
    if (typeof document !== 'undefined' && document.documentElement) document.documentElement.setAttribute('data-ui-mode', m);
    if (typeof document !== 'undefined' && document.body) document.body.classList.toggle('ui-simple', m === 'simple');
    if (typeof document !== 'undefined' && typeof document.dispatchEvent === 'function') {
      let ev;
      try { ev = typeof CustomEvent === 'function' ? new CustomEvent('wrm:uimode', {detail: {mode: m}}) : {type: 'wrm:uimode', detail: {mode: m}}; }
      catch (_) { ev = {type: 'wrm:uimode', detail: {mode: m}}; }
      try { document.dispatchEvent(ev); } catch (_) {}
    }
    syncSwitch();
    return m;
  }
  function syncSwitch() {
    if (typeof document === 'undefined') return;
    const sel = $('setting-ui-mode'), row = $('ui-mode-row'), desc = $('ui-mode-desc');
    const lk = locked();
    if (sel) { sel.value = isSimple() ? 'simple' : 'advanced'; sel.disabled = lk; }
    if (desc) desc.textContent = lk ? t('ui_mode_locked') : t('ui_mode_desc');
    if (row) row.classList.toggle('ui-mode-locked', lk);
  }
  function readCache() {
    try { const v = localStorage.getItem(cacheKey()); return v === 'advanced' || v === 'simple' ? v : ''; } catch (_) { return ''; }
  }
  function writeCache(v) { try { localStorage.setItem(cacheKey(), v); } catch (_) {} }

  let loadedFor = -1;
  async function load() {
    if (!signedIn()) return;
    const id = uid();
    // Apply the cached choice at once so the page does not flash the wrong mode.
    if (loadedFor !== id) {
      const cached = readCache();
      applyMode(resolveMode(cached, locked(), admin()));
      loadedFor = id;
    }
    if (locked()) { applyMode('simple'); return; }
    try {
      const r = await fetch('/api/me/ui/prefs');
      if (!r.ok) return;
      const j = await r.json().catch(() => ({}));
      const pref = j && j.value && typeof j.value.mode === 'string' ? j.value.mode : '';
      if (pref === 'advanced' || pref === 'simple') writeCache(pref);
      if (!signedIn() || uid() !== id) return;
      applyMode(resolveMode(pref || readCache(), locked(), admin()));
    } catch (_) {}
  }

  async function setMode(mode, opts) {
    if (!signedIn()) return false;
    const m = mode === 'advanced' ? 'advanced' : 'simple';
    if (locked()) {
      applyMode('simple');
      if (!(opts && opts.quiet) && typeof showToast === 'function') showToast(t('ui_mode_locked'), 'warning', 5000);
      return false;
    }
    writeCache(m);
    applyMode(m);
    if (opts && opts.noSave) return true;
    try {
      const r = await fetch('/api/me/ui/prefs', {method: 'PUT', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({value: {mode: m}})});
      if (!r.ok) throw new Error('HTTP ' + r.status);
      if (!(opts && opts.quiet) && typeof showToast === 'function') showToast(tf('ui_mode_saved', {mode: t(m === 'advanced' ? 'ui_mode_advanced' : 'ui_mode_simple')}), 'success', 2200);
      return true;
    } catch (e) {
      if (typeof showToast === 'function') showToast(tf('ui_mode_save_failed', {e: e && e.message ? e.message : String(e)}), 'error', 5000);
      return false;
    }
  }
  function toggle() { return setMode(isSimple() ? 'advanced' : 'simple'); }

  const CSS = `
  html[data-ui-mode="simple"] #st-history-btn, html[data-ui-mode="simple"] #st-addons-btn,
  html[data-ui-mode="simple"] #st-data-btn, html[data-ui-mode="simple"] #st-ai-btn,
  html[data-ui-mode="simple"] #st-mcp-btn,
  html[data-ui-mode="simple"] #admin-tabs [data-tab="policies"], html[data-ui-mode="simple"] #admin-tabs [data-tab="voice"],
  html[data-ui-mode="simple"] #admin-tabs [data-tab="hosts"], html[data-ui-mode="simple"] #admin-tabs [data-tab="mail"],
  html[data-ui-mode="simple"] #admin-tabs [data-tab="notify"], html[data-ui-mode="simple"] #admin-tabs [data-tab="transfers"],
  html[data-ui-mode="simple"] #admin-tabs [data-tab="edits"],
  html[data-ui-mode="simple"] #aud-user, html[data-ui-mode="simple"] #aud-from, html[data-ui-mode="simple"] #aud-to,
  html[data-ui-mode="simple"] #aud-action, html[data-ui-mode="simple"] #git-mode { display:none !important; }
  #ui-mode-row.ui-mode-locked #ui-mode-desc { color:var(--yellow,#fbbf24); }
  `;
  if (typeof document !== 'undefined' && $ && !$('ui-mode-style')) {
    const style = document.createElement('style');
    style.id = 'ui-mode-style'; style.textContent = CSS;
    document.head.appendChild(style);
  }

  window.wrmSimpleMode = {load, setMode, toggle, isSimple, locked, applyMode, syncSwitch, allowsSettingsTab, allowsAdminTab,
    _resolveMode: resolveMode, _applyMode: applyMode, _css: CSS};
  if (typeof document !== 'undefined' && typeof document.addEventListener === 'function') {
    document.addEventListener('DOMContentLoaded', () => { if (signedIn()) load(); else applyMode('simple'); });
  }
  if (signedIn()) load();
})();
