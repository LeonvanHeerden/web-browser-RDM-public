// WRM PRO addon trust and health summary (v14.38.0, UX-09 MVP).
// Pure helpers used by static/addons.js; no secrets and no new server endpoint.
(function () {
  'use strict';
  const tf = (k, vars) => { let s = t(k); for (const [a, b] of Object.entries(vars || {})) s = s.split('{' + a + '}').join(String(b)); return s; };
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      ah_title: 'Addon health and trust',
      ah_summary: '{n} addons · {ok} OK · {warn} warning · {err} errors · {off} disabled · {wait} awaiting approval',
      ah_no_issues: 'No addon needs attention.',
      ah_issue_last_error: 'Last error: {e}',
      ah_issue_jobs_paused: '{n} background check(s) paused',
      ah_issue_approval: 'Update asks for more permissions',
      ah_status_ok: 'OK', ah_status_disabled: 'Disabled', ah_status_needs_approval: 'Needs approval',
      ah_status_warning: 'Warning', ah_status_error: 'Error',
      ah_jobs_n: '{n} background checks', ah_jobs_ok: '{ok} of {n} OK', ah_jobs_last: 'last run {t}',
      ah_permissions: 'Permissions', ah_source: 'Installed from',
      ah_src_local: 'Local program offer', ah_src_community: 'Community library', ah_src_upload: 'Uploaded archive',
      ah_cap_panel: 'shows its own panel in the WRM interface',
      ah_cap_theme: 'offers colour themes you can pick in Appearance',
      ah_cap_wasm: 'runs its WebAssembly hook inside a memory-only sandbox',
      ah_cap_store: 'keeps its settings per instance on the WRM server',
      ah_cap_notify: 'shows short notifications from its panel',
      ah_cap_http: 'reaches only the web origins listed in its manifest, after an administrator approved them',
      ah_cap_chains: 'reads your chain states and asks for a check, without commands or secrets',
      ah_cap_servers: 'lists your tagged connections with only the fields it names',
      ah_cap_jobs: 'lets WRM check its app in the background and keeps 24 hours of history',
      ah_cap_mcp: 'offers AI tools for its app; changes still ask for approval',
      ah_cap_app: 'shows an internal web app through WRM on its own origin',
    });
    Object.assign(LANGS.hr, {
      ah_title: 'Zdravlje i pouzdanost dodataka',
      ah_summary: '{n} dodataka · {ok} OK · {warn} upozorenja · {err} greške · {off} isključeno · {wait} čeka odobrenje',
      ah_no_issues: 'Nijedan dodatak ne treba pažnju.',
      ah_issue_last_error: 'Zadnja greška: {e}',
      ah_issue_jobs_paused: '{n} pozadinskih provjera pauzirano',
      ah_issue_approval: 'Ažuriranje traži više dozvola',
      ah_status_ok: 'OK', ah_status_disabled: 'Isključeno', ah_status_needs_approval: 'Čeka odobrenje',
      ah_status_warning: 'Upozorenje', ah_status_error: 'Greška',
      ah_jobs_n: '{n} pozadinskih provjera', ah_jobs_ok: '{ok} od {n} OK', ah_jobs_last: 'zadnje {t}',
      ah_permissions: 'Dozvole', ah_source: 'Instalirano iz',
      ah_src_local: 'Lokalna ponuda programa', ah_src_community: 'Zajednica', ah_src_upload: 'Uvezeni arhiv',
      ah_cap_panel: 'prikazuje vlastiti panel u WRM sučelju',
      ah_cap_theme: 'nudi teme boja koje možeš odabrati u Izgledu',
      ah_cap_wasm: 'pokreće svoj WebAssembly hook unutar izolacije samo s memorijom',
      ah_cap_store: 'čuva svoje postavke po instanci na WRM poslužitelju',
      ah_cap_notify: 'prikazuje kratke obavijesti iz svog panela',
      ah_cap_http: 'dolazi samo do web izvora navedenih u manifestu, nakon što ih je administrator odobrio',
      ah_cap_chains: 'čita stanje tvojih lanaca i traži provjeru, bez naredbi i tajni',
      ah_cap_servers: 'navodi tvoje označene veze sa samo poljima koja navede',
      ah_cap_jobs: 'dopušta WRM-u pozadinsku provjeru svoje aplikacije i čuva 24 sata povijesti',
      ah_cap_mcp: 'nudi AI alate za svoju aplikaciju; promjene i dalje traže odobrenje',
      ah_cap_app: 'prikazuje internu web aplikaciju kroz WRM na vlastitom izvoru',
    });
  }

  const CAP_KEYS = {
    'ui.panel': 'ah_cap_panel', 'ui.theme': 'ah_cap_theme', 'server.wasm': 'ah_cap_wasm', 'store': 'ah_cap_store',
    'notify': 'ah_cap_notify', 'http': 'ah_cap_http', 'chains.read': 'ah_cap_chains', 'servers.read': 'ah_cap_servers',
    'jobs': 'ah_cap_jobs', 'mcp.tools': 'ah_cap_mcp', 'app.proxy': 'ah_cap_app',
  };
  function capText(c) { const k = CAP_KEYS[c]; return k ? t(k) : String(c || ''); }
  function sourceKind(a) {
    const s = String((a && a.source) || '');
    if (s.startsWith('local-offer:')) return 'local';
    if (/^https?:/i.test(s) || /community/i.test(s)) return 'community';
    return 'upload';
  }
  function sourceLabel(a) { return t('ah_src_' + sourceKind(a)); }
  function jobSummary(h) {
    const js = Array.isArray(h && h.jobs) ? h.jobs : [];
    let last = 0, errors = 0, paused = 0, ok = 0, lastError = '';
    for (const j of js) {
      if (!j || typeof j !== 'object') continue;
      if (j.paused) paused++;
      if (j.last_error || Number(j.failures || 0) > 0) { errors++; if (!lastError && j.last_error) lastError = String(j.last_error); }
      if (j.last_ok) ok++;
      const at = j.last_at ? new Date(j.last_at).getTime() : 0;
      if (at > last) last = at;
    }
    return {jobs: js.length, ok, errors, paused, lastAt: last, lastError};
  }
  function addonStatus(a, h) {
    if (!a || !a.enabled) return 'disabled';
    if (a.needs_approval) return 'needs_approval';
    const j = jobSummary(h);
    if (j.errors || (h && h.error)) return 'error';
    if (j.paused) return 'warning';
    return 'ok';
  }
  function summarize(list, health) {
    const out = {total: 0, ok: 0, warning: 0, error: 0, disabled: 0, needs_approval: 0, issues: []};
    for (const a of (list || [])) {
      out.total++;
      const key = a && (a.key || a.id);
      const h = health && key ? health[key] : null;
      const st = addonStatus(a, h);
      out[st] = (out[st] || 0) + 1;
      if (st === 'error' || st === 'warning' || st === 'needs_approval') out.issues.push({a, st, h});
    }
    return out;
  }
  function renderSummary(list, health) {
    const s = summarize(list, health);
    if (!s.total) return '';
    const col = {ok: 'var(--green)', warning: 'var(--yellow)', error: 'var(--red)', needs_approval: 'var(--yellow)', disabled: 'var(--text3)'};
    const rows = s.issues.map(it => {
      const key = it.a.key || it.a.id, h = it.h, j = jobSummary(h);
      const err = (h && h.error) || j.lastError;
      const extra = [err ? tf('ah_issue_last_error', {e: err}) : '', j.paused ? tf('ah_issue_jobs_paused', {n: j.paused}) : '',
        it.st === 'needs_approval' ? t('ah_issue_approval') : ''].filter(Boolean).join(' · ');
      return `<div style="display:flex;gap:8px;align-items:baseline;flex-wrap:wrap;padding:4px 0;border-top:1px solid var(--border);">
        <b style="color:var(--text)">${esc(it.a.name || it.a.id)}</b><span class="pill ${it.st === 'error' ? 'bad' : 'warn'}">${esc(t('ah_status_' + it.st))}</span>
        <span style="color:var(--text2);font-size:11.5px;">${esc(extra || '')}</span></div>`;
    }).join('');
    return `<div class="g-card" style="padding:8px 10px;margin-bottom:8px;">
      <div style="display:flex;align-items:baseline;gap:8px;flex-wrap:wrap;"><b>${esc(t('ah_title'))}</b>
        <span style="color:var(--text3);font-size:11.5px;">${esc(tf('ah_summary', {n: s.total, ok: s.ok, warn: s.warning, err: s.error, off: s.disabled, wait: s.needs_approval}))}</span></div>
      ${rows || `<div style="color:var(--text3);font-size:11.5px;margin-top:4px;">${esc(t('ah_no_issues'))}</div>`}
    </div>`;
  }

  window.wrmAddonHealth = {sourceKind, sourceLabel, capText, jobSummary, addonStatus, summarize, renderSummary};
})();
