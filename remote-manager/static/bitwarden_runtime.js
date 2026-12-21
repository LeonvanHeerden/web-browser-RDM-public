// WRM PRO managed Bitwarden runtime UI (v14.39.0).
// The server prepares the pinned Node.js + official Bitwarden CLI once; the user only
// signs in to the vault. No terminal, no manual CLI installation.
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      bw_rt_preparing: 'Preparing the Bitwarden runtime automatically…',
      bw_rt_note: 'One-time automatic download of the official Node.js runtime and Bitwarden CLI on this WRM server; no terminal or manual installation is needed.',
      bw_rt_starting: 'Starting automatic Bitwarden runtime preparation…',
      bw_rt_failed: 'Automatic Bitwarden runtime preparation failed: {e}',
      bw_rt_retry: 'Try again',
      bw_rt_admin: 'An administrator needs to open this tab once so WRM can prepare the Bitwarden runtime automatically.',
      bw_rt_unsupported: 'Automatic Bitwarden runtime is not available on this platform. Set WRM_BITWARDEN_CLI or use the Docker image, which includes the CLI.',
      bw_rt_log: 'Progress',
    });
    Object.assign(LANGS.hr, {
      bw_rt_preparing: 'Automatski pripremam Bitwarden runtime…',
      bw_rt_note: 'Jednokratno automatsko preuzimanje službenog Node.js runtimea i Bitwarden CLI-ja na ovaj WRM poslužitelj; nije potreban terminal ni ručna instalacija.',
      bw_rt_starting: 'Pokrećem automatsku pripremu Bitwarden runtimea…',
      bw_rt_failed: 'Automatska priprema Bitwarden runtimea nije uspjela: {e}',
      bw_rt_retry: 'Pokušaj ponovno',
      bw_rt_admin: 'Administrator treba jednom otvoriti ovu karticu da WRM automatski pripremi Bitwarden runtime.',
      bw_rt_unsupported: 'Automatski Bitwarden runtime nije dostupan na ovoj platformi. Postavi WRM_BITWARDEN_CLI ili koristi Docker sliku koja sadrži CLI.',
      bw_rt_log: 'Napredak',
    });
  }

  function logHTML(rt) {
    const lines = (((rt && rt.log) || []).slice(-8)).map(String);
    if (!lines.length) return '';
    return `<details style="margin-top:6px;"><summary style="cursor:pointer;">${esc(t('bw_rt_log'))}</summary>
      <pre style="white-space:pre-wrap;font:11px var(--font-mono);max-height:160px;overflow:auto;background:var(--bg);border:1px solid var(--border);border-radius:6px;padding:6px;">${esc(lines.join('\n'))}</pre></details>`;
  }

  function html(s, admin) {
    const rt = (s && s.runtime) || {};
    if (rt.installing) return `<div class="hint-box" role="status"><b>${esc(t('bw_rt_preparing'))}</b>
      <div class="muted-text" style="margin-top:4px;">${esc(t('bw_rt_note'))}</div></div>${logHTML(rt)}`;
    if (rt.supported) {
      if (!admin) return `<div class="hint-box warn">${esc(t('bw_rt_admin'))}</div>`;
      if (rt.error) return `<div class="hint-box bad"><b>${esc(tf('bw_rt_failed', {e: rt.error}))}</b>
        <div class="muted-text" style="margin-top:4px;">${esc(t('bw_rt_note'))}</div>
        <div style="margin-top:8px;"><button class="btn-sec btn-sm" onclick="bitwardenRuntimeRetry()">${esc(t('bw_rt_retry'))}</button></div></div>${logHTML(rt)}`;
      return `<div class="hint-box" role="status"><b>${esc(t('bw_rt_starting'))}</b>
        <div class="muted-text" style="margin-top:4px;">${esc(t('bw_rt_note'))}</div></div>`;
    }
    return `<div class="hint-box warn">${esc(t('bw_rt_unsupported'))}</div>`;
  }

  window.wrmBwRuntimeHTML = html;
})();
