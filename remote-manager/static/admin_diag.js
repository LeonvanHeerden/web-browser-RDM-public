// WRM PRO Admin panel — Diagnostics tab (v14.28.0).
// Shows the read-only checks of `wrm doctor` inside the running server: data directory,
// database quick_check, encryption key, web server, HTTPS, guacd, plus runtime info.
// Every failing check carries a fix. Secrets are never shown; the copied report has none.
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      adm_diag: 'Diagnostics',
      adin_diagnostics: 'Read-only health checks of this WRM installation: data directory, database, encryption key, HTTPS, guacd and runtime. Every problem comes with a fix; secrets are never shown.',
      diag_check_col: 'Check',
      diag_status_col: 'Status',
      diag_details_col: 'Details',
      diag_refresh: 'Run checks again',
      diag_copy: 'Copy JSON',
      diag_copied: 'Diagnostics copied',
      diag_ok: 'All checks passed',
      diag_warn: 'Needs attention',
      diag_fail: 'Problems found',
      diag_status_ok: 'OK',
      diag_status_warn: 'Warning',
      diag_status_fail: 'Failed',
      diag_fix: 'Fix',
      diag_generated: 'Checked {t}',
      diag_uptime: 'Uptime',
      diag_db_size: 'Database size',
      diag_runtime: 'Runtime',
      diag_goroutines: 'Goroutines',
      diag_data_dir: 'Data directory',
      diag_version: 'Version',
      diag_no_secret: 'Secrets are never shown here.',
      diag_check_version: 'Version',
      diag_check_data_directory: 'Data directory',
      diag_check_database: 'Database',
      diag_check_encryption_key: 'Encryption key',
      diag_check_web_server: 'Web server',
      diag_check_https: 'HTTPS',
      diag_check_guacd: 'guacd',
      diag_check_nodes: 'Nodes',
    });
    Object.assign(LANGS.hr, {
      adm_diag: 'Dijagnostika',
      adin_diagnostics: 'Provjere zdravlja ove WRM instalacije samo za čitanje: mapa podataka, baza, ključ za šifriranje, HTTPS, guacd i vrijeme rada. Svaki problem dolazi s rješenjem; tajne se nikad ne prikazuju.',
      diag_check_col: 'Provjera',
      diag_status_col: 'Status',
      diag_details_col: 'Detalji',
      diag_refresh: 'Pokreni provjere ponovno',
      diag_copy: 'Kopiraj JSON',
      diag_copied: 'Dijagnostika kopirana',
      diag_ok: 'Sve provjere su prošle',
      diag_warn: 'Treba pažnju',
      diag_fail: 'Pronađeni problemi',
      diag_status_ok: 'OK',
      diag_status_warn: 'Upozorenje',
      diag_status_fail: 'Neuspješno',
      diag_fix: 'Rješenje',
      diag_generated: 'Provjereno {t}',
      diag_uptime: 'Vrijeme rada',
      diag_db_size: 'Veličina baze',
      diag_runtime: 'Izvršno okruženje',
      diag_goroutines: 'Gorutine',
      diag_data_dir: 'Mapa podataka',
      diag_version: 'Verzija',
      diag_no_secret: 'Tajne se ovdje nikad ne prikazuju.',
      diag_check_version: 'Verzija',
      diag_check_data_directory: 'Mapa podataka',
      diag_check_database: 'Baza podataka',
      diag_check_encryption_key: 'Ključ za šifriranje',
      diag_check_web_server: 'Web poslužitelj',
      diag_check_https: 'HTTPS',
      diag_check_guacd: 'guacd',
      diag_check_nodes: 'Čvorovi',
    });
  }

  const CHECK_KEYS = {version: 'diag_check_version', 'data directory': 'diag_check_data_directory', database: 'diag_check_database',
    'encryption key': 'diag_check_encryption_key', 'web server': 'diag_check_web_server', HTTPS: 'diag_check_https', guacd: 'diag_check_guacd', nodes: 'diag_check_nodes'};
  function checkLabel(n) { const k = CHECK_KEYS[n]; return k ? t(k) : String(n || ''); }
  function diagStatus(s) { return ['ok', 'warn', 'fail'].includes(s) ? s : 'warn'; }

  function renderAdminDiagnostics(d) {
    window.__wrmAdminDiag = d;
    const body = document.getElementById('admin-body');
    if (!body) return;
    const checks = Array.isArray(d.checks) ? d.checks : [];
    const fails = checks.filter(c => c.status === 'fail').length;
    const warns = checks.filter(c => c.status === 'warn').length;
    const summary = fails ? t('diag_fail') : warns ? t('diag_warn') : t('diag_ok');
    const boxCls = fails || warns ? 'warn' : 'ok';
    const rows = checks.map(c => {
      const st = diagStatus(c.status);
      const pill = st === 'ok' ? 'ok' : st === 'fail' ? 'bad' : 'warn';
      return `<tr class="diag-row diag-${st}"><td><b>${esc(checkLabel(c.name))}</b></td>
        <td><span class="pill ${pill}">${esc(t('diag_status_' + st))}</span></td>
        <td><div>${esc(c.detail || '')}</div>${c.fix ? `<div class="hint-box warn" style="margin-top:5px;">${esc(t('diag_fix'))}: ${esc(c.fix)}</div>` : ''}</td></tr>`;
    }).join('');
    const rt = d.runtime || {};
    body.innerHTML = `<div class="hint-box ${boxCls}"><b>${esc(summary)}</b>${fails ? ` — ${fails} ${esc(t('diag_status_fail'))}` : ''}${warns ? ` — ${warns} ${esc(t('diag_status_warn'))}` : ''}</div>
      <div class="adm-toolbar">
        <button class="btn-sec btn-sm" onclick="adminDiagnostics()">↻ ${esc(t('diag_refresh'))}</button>
        <button class="btn-sec btn-sm" onclick="adminDiagCopy()">📋 ${esc(t('diag_copy'))}</button>
        <span class="muted-text">${esc(t('diag_no_secret'))}</span>
      </div>
      <table class="admin-table diag-table"><thead><tr><th>${esc(t('diag_check_col'))}</th><th>${esc(t('diag_status_col'))}</th><th>${esc(t('diag_details_col'))}</th></tr></thead><tbody>${rows}</tbody></table>
      <div class="kv-grid" style="margin-top:10px;">
        <div class="kv"><div class="k">${esc(t('diag_version'))}</div><div class="v">${esc(d.version || '')}</div></div>
        <div class="kv"><div class="k">${esc(t('diag_uptime'))}</div><div class="v">${esc(fmtDuration(d.uptime_s || 0))}</div></div>
        ${d.db_size != null ? `<div class="kv"><div class="k">${esc(t('diag_db_size'))}</div><div class="v">${esc(fmtBytes(d.db_size))}</div></div>` : ''}
        ${d.data_dir ? `<div class="kv"><div class="k">${esc(t('diag_data_dir'))}</div><div class="v small mono">${esc(d.data_dir)}</div></div>` : ''}
        <div class="kv"><div class="k">${esc(t('diag_runtime'))}</div><div class="v small">${esc(rt.go || '')} · ${esc(rt.os || '')}/${esc(rt.arch || '')}</div></div>
        <div class="kv"><div class="k">${esc(t('diag_goroutines'))}</div><div class="v">${esc(String(rt.goroutines || 0))}</div></div>
      </div>
      ${d.generated_at ? `<div class="muted-text" style="margin-top:6px;">${esc(t('diag_generated').replace('{t}', fmtTime(d.generated_at)))}</div>` : ''}`;
  }

  async function adminDiagnostics() {
    const body = document.getElementById('admin-body');
    if (!body) return;
    body.innerHTML = `<div class="fm-loading">${esc(t('loading'))}</div>`;
    try {
      const r = await fetch('/api/admin/diagnostics');
      if (!r.ok) throw new Error(await apiError(r));
      const d = await r.json();
      if (document.getElementById('admin-body') !== body) return;
      renderAdminDiagnostics(d);
    } catch (e) {
      body.innerHTML = `<div class="fm-error">${esc(e.message || String(e))}</div>`;
    }
  }

  function adminDiagCopy() {
    if (!window.__wrmAdminDiag) return;
    if (typeof copyText === 'function') copyText(JSON.stringify(window.__wrmAdminDiag, null, 2));
    if (typeof showToast === 'function') showToast(t('diag_copied'), 'info', 1800);
  }

  window.adminDiagnostics = adminDiagnostics;
  window.adminDiagCopy = adminDiagCopy;
  window._renderAdminDiagnostics = renderAdminDiagnostics;
})();
