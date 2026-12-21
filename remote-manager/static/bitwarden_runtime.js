// WRM PRO managed Bitwarden runtime UI (v14.39.0).
// The server prepares the pinned Node.js + official Bitwarden CLI once; the user only
// signs in to the vault. No terminal, no manual CLI installation.
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      bw_rt_preparing: 'Preparing the Bitwarden runtime automatically…',
      bw_rt_note: 'One-time download of the official Node.js runtime and Bitwarden CLI on this WRM server; no terminal or manual installation is needed.',
      bw_rt_failed: 'Automatic Bitwarden runtime preparation failed: {e}',
      bw_rt_retry: 'Try again',
      bw_rt_admin: 'An administrator needs to prepare the Bitwarden runtime once in this tab (Keys → Bitwarden).',
      bw_rt_unsupported: 'Automatic Bitwarden runtime is not available on this platform. Set WRM_BITWARDEN_CLI or use the Docker image, which includes the CLI.',
      bw_rt_log: 'Progress',
      bw_rt_need: 'The Bitwarden CLI is not prepared on this WRM server yet.',
      bw_rt_what: 'Prepare downloads Node.js {node} from nodejs.org (checked against its pinned SHA-256) and @bitwarden/cli {cli} with its dependencies from registry.npmjs.org (install scripts off), about 60 MB, into a private folder next to the database. Nothing is installed system-wide.',
      bw_rt_prepare: 'Prepare Bitwarden runtime',
    });
    Object.assign(LANGS.hr, {
      bw_rt_preparing: 'Automatski pripremam Bitwarden runtime…',
      bw_rt_note: 'Jednokratno preuzimanje službenog Node.js runtimea i Bitwarden CLI-ja na ovaj WRM poslužitelj; nije potreban terminal ni ručna instalacija.',
      bw_rt_failed: 'Automatska priprema Bitwarden runtimea nije uspjela: {e}',
      bw_rt_retry: 'Pokušaj ponovno',
      bw_rt_admin: 'Administrator jednom treba pripremiti Bitwarden runtime na ovoj kartici (Ključevi → Bitwarden).',
      bw_rt_unsupported: 'Automatski Bitwarden runtime nije dostupan na ovoj platformi. Postavi WRM_BITWARDEN_CLI ili koristi Docker sliku koja sadrži CLI.',
      bw_rt_log: 'Napredak',
      bw_rt_need: 'Bitwarden CLI još nije pripremljen na ovom WRM poslužitelju.',
      bw_rt_what: 'Pripremi preuzima Node.js {node} s nodejs.org (provjeren prema pinanom SHA-256) i @bitwarden/cli {cli} s ovisnostima s registry.npmjs.org (bez install skripti), oko 60 MB, u privatnu mapu pokraj baze. Ništa se ne instalira u sustav.',
      bw_rt_prepare: 'Pripremi Bitwarden runtime',
    });
  }

  // index.html has no global tf(); v14.39.0 threw a ReferenceError in the failed state.
  const tf = (k, v) => { let s = t(k); for (const n in (v || {})) s = s.split('{' + n + '}').join(String(v[n])); return s; };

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
      return `<div class="hint-box" role="status"><b>${esc(t('bw_rt_need'))}</b>
        <div class="muted-text" style="margin-top:4px;">${esc(tf('bw_rt_what', {node: rt.node_version || '', cli: rt.cli_version || ''}))}</div>
        <div style="margin-top:8px;"><button class="btn-sm" onclick="bitwardenRuntimeRetry()">${esc(t('bw_rt_prepare'))}</button></div></div>`;
    }
    return `<div class="hint-box warn">${esc(t('bw_rt_unsupported'))}</div>`;
  }

  window.wrmBwRuntimeHTML = html;
})();
