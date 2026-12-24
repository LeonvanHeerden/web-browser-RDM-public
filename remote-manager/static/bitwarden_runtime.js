// WRM PRO managed Bitwarden runtime UI (v14.40.0).
// Nothing is downloaded until the administrator explicitly clicks Prepare. The card then
// stays on the page with the current step, start time, elapsed time, download progress and
// an always-visible log until the runtime is ready or an error is shown.
(function () {
  'use strict';
  const tf = (k, vars) => { let s = t(k); for (const [a, b] of Object.entries(vars || {})) s = s.split('{' + a + '}').join(String(b)); return s; };
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      bw_rt_consent_title: 'Prepare the Bitwarden runtime?',
      bw_rt_consent_body: 'WRM can download the official Node.js runtime and Bitwarden CLI once onto this WRM server (several tens of MB, typically 1–3 minutes), verify the archive, and keep them privately in the WRM data folder. Nothing is downloaded or installed until you click the button below. No terminal or SSH is needed.',
      bw_rt_note: 'One-time automatic download of the official Node.js runtime and Bitwarden CLI on this WRM server; no terminal or manual installation is needed.',
      bw_rt_start: 'Prepare runtime',
      bw_rt_outdated: 'The Bitwarden runtime on this server was prepared by an earlier version of WRM (Bitwarden CLI {v}). It goes on working. This version of WRM brings newer, checked packages.',
      bw_rt_again: 'Prepare again',
      bw_rt_preparing: 'Preparing the Bitwarden runtime…',
      bw_rt_starting: 'Starting automatic Bitwarden runtime preparation…',
      bw_rt_failed: 'Bitwarden runtime preparation failed: {e}',
      bw_rt_retry: 'Try again',
      bw_rt_admin: 'An administrator needs to open this tab once to prepare the Bitwarden runtime.',
      bw_rt_unsupported: 'Automatic Bitwarden runtime is not available on this platform. Set WRM_BITWARDEN_CLI or use the Docker image, which includes the CLI.',
      bw_rt_progress_title: 'Progress',
      bw_rt_started: 'Started {t}',
      bw_rt_elapsed: '{s} elapsed',
      bw_rt_takes: 'Typically takes 1–3 minutes.',
      bw_rt_download: '{done} / {total} MB',
      bw_rt_log_empty: 'Waiting for the first step…',
      bw_phase_starting: 'Starting',
      bw_phase_download: 'Downloading Node.js',
      bw_phase_verify: 'Verifying archive checksum',
      bw_phase_extract: 'Extracting Node.js and npm',
      bw_phase_npm: 'Installing Bitwarden CLI',
      bw_phase_verify_cli: 'Verifying Bitwarden CLI',
      bw_phase_done: 'Runtime ready',
      bw_login_how: 'How to sign in: enter your Bitwarden server, email and master password. If your account uses an authenticator app (two-step login), also enter its current 6-digit code; otherwise leave the code empty. Personal API credentials are optional.',
      bw_code_lbl: 'Two-step code (authenticator app)',
      bw_code_ph: '6-digit code if 2FA is on',
      bw_code_hint: 'Leave the code empty when two-step login is off. With an authenticator app, enter its current code here.',
      bw_api_summary: 'Personal API key instead of a two-step code (optional)',
      bw_working_login: 'Signing in…',
      bw_working_unlock: 'Unlocking…',
      bw_login_failed: 'Sign-in failed: {e}',
      bw_login_timeout: 'Bitwarden did not answer in time. Check the server URL and network, then try again.',
      bw_login_code_required: 'Two-step login is required. Enter the current 6-digit code from your authenticator app in “Two-step code” and click Sign in and unlock again.',
      bw_master_required: 'Enter the master password.',
      bw_login_missing: 'Enter the Bitwarden server URL and email.',
    });
    Object.assign(LANGS.hr, {
      bw_rt_consent_title: 'Pripremiti Bitwarden runtime?',
      bw_rt_consent_body: 'WRM može jednom preuzeti službeni Node.js runtime i Bitwarden CLI na ovaj WRM poslužitelj (nekoliko desetaka MB, obično 1–3 minute), provjeriti arhivu i čuvati ih privatno u mapi podataka WRM-a. Ništa se ne preuzima ni instalira dok ne klikneš gumb ispod. Terminal ni SSH nisu potrebni.',
      bw_rt_note: 'Jednokratno automatsko preuzimanje službenog Node.js runtimea i Bitwarden CLI-ja na ovaj WRM poslužitelj; nije potreban terminal ni ručna instalacija.',
      bw_rt_start: 'Pripremi runtime',
      bw_rt_outdated: 'Bitwarden runtime na ovom serveru pripremila je starija verzija WRM-a (Bitwarden CLI {v}). I dalje radi. Ova verzija WRM-a donosi novije, provjerene pakete.',
      bw_rt_again: 'Pripremi ponovno',
      bw_rt_preparing: 'Pripremam Bitwarden runtime…',
      bw_rt_starting: 'Pokrećem automatsku pripremu Bitwarden runtimea…',
      bw_rt_failed: 'Priprema Bitwarden runtimea nije uspjela: {e}',
      bw_rt_retry: 'Pokušaj ponovno',
      bw_rt_admin: 'Administrator treba jednom otvoriti ovu karticu da pripremi Bitwarden runtime.',
      bw_rt_unsupported: 'Automatski Bitwarden runtime nije dostupan na ovoj platformi. Postavi WRM_BITWARDEN_CLI ili koristi Docker sliku koja sadrži CLI.',
      bw_rt_progress_title: 'Napredak',
      bw_rt_started: 'Započeto {t}',
      bw_rt_elapsed: 'proteklo {s}',
      bw_rt_takes: 'Obično traje 1–3 minute.',
      bw_rt_download: '{done} / {total} MB',
      bw_rt_log_empty: 'Čekam prvi korak…',
      bw_phase_starting: 'Pokretanje',
      bw_phase_download: 'Preuzimam Node.js',
      bw_phase_verify: 'Provjeravam kontrolni zbroj arhive',
      bw_phase_extract: 'Raspakiravam Node.js i npm',
      bw_phase_npm: 'Instaliram Bitwarden CLI',
      bw_phase_verify_cli: 'Provjeravam Bitwarden CLI',
      bw_phase_done: 'Runtime je spreman',
      bw_login_how: 'Kako se prijaviti: upiši adresu Bitwarden poslužitelja, email i master lozinku. Ako račun koristi auth aplikaciju (dvostruka prijava), upiši i njezin trenutni 6-znamenkasti kod; inače ostavi kod prazan. Osobni API ključ je neobavezan.',
      bw_code_lbl: 'Kod za dvostruku prijavu (auth aplikacija)',
      bw_code_ph: '6-znamenkasti kod ako je 2FA uključen',
      bw_code_hint: 'Ostavi kod prazno kad dvostruka prijava nije uključena. Uz auth aplikaciju ovdje upiši njezin trenutni kod.',
      bw_api_summary: 'Osobni API ključ umjesto koda za dvostruku prijavu (neobavezno)',
      bw_working_login: 'Prijavljujem se…',
      bw_working_unlock: 'Otključavam…',
      bw_login_failed: 'Prijava nije uspjela: {e}',
      bw_login_timeout: 'Bitwarden nije odgovorio na vrijeme. Provjeri adresu poslužitelja i mrežu, pa pokušaj ponovno.',
      bw_login_code_required: 'Potrebna je dvostruka prijava. Upiši trenutni 6-znamenkasti kod iz svoje auth aplikacije u polje „Kod za dvostruku prijavu” i ponovno klikni Prijavi se i otključaj.',
      bw_master_required: 'Upiši master lozinku.',
      bw_login_missing: 'Upiši adresu Bitwarden poslužitelja i email.',
    });
  }

  const PHASES = ['download', 'verify', 'extract', 'npm', 'verify_cli'];
  function phaseLabel(p) { return t('bw_phase_' + (p || 'starting')); }
  function elapsedText(rt) {
    if (!rt || !rt.started_at) return '';
    const start = new Date(rt.started_at).getTime();
    if (!isFinite(start)) return '';
    const end = rt.finished_at ? new Date(rt.finished_at).getTime() : Date.now();
    if (!isFinite(end)) return '';
    const s = Math.max(0, Math.round((end - start) / 1000));
    return s < 60 ? s + ' s' : Math.floor(s / 60) + ' min ' + (s % 60) + ' s';
  }
  function logHTML(rt) {
    const lines = (((rt && rt.log) || []).slice(-14)).map(String);
    return `<pre style="white-space:pre-wrap;font:11px var(--font-mono);max-height:160px;overflow:auto;background:var(--bg);border:1px solid var(--border);border-radius:6px;padding:6px;margin:6px 0 0;">${esc(lines.length ? lines.join('\n') : t('bw_rt_log_empty'))}</pre>`;
  }
  function barHTML(rt) {
    const done = Number(rt && rt.done_bytes) || 0, total = Number(rt && rt.total_bytes) || 0;
    if (rt && rt.phase === 'download' && total > 0) {
      const pct = Math.max(0, Math.min(100, Math.round(done * 100 / total)));
      return `<div style="height:8px;background:var(--bg3);border-radius:4px;overflow:hidden;margin:8px 0 3px;"><div style="height:100%;width:${pct}%;background:var(--accent);transition:width .3s;"></div></div>
        <div class="muted-text" style="font-size:11px;">${esc(tf('bw_rt_download', {done: (done / 1048576).toFixed(1), total: (total / 1048576).toFixed(1)}))}</div>`;
    }
    return `<div class="bwrt-indet" style="height:8px;background:var(--bg3);border-radius:4px;overflow:hidden;margin:8px 0 3px;"><div style="height:100%;width:35%;background:var(--accent);border-radius:4px;animation:bwrt-slide 1.3s ease-in-out infinite alternate;"></div></div>`;
  }
  function stepsHTML(rt) {
    const cur = rt && rt.phase || 'download';
    const idx = PHASES.indexOf(cur);
    const failed = !!(rt && rt.error);
    return `<ol style="margin:8px 0 0 18px;padding:0;font-size:12px;line-height:1.7;">${PHASES.map((p, i) => {
      let mark = '○';
      if (idx > i || cur === 'done') mark = '✓';
      else if (idx === i && !failed) mark = '●';
      else if (idx === i && failed) mark = '✕';
      const color = mark === '✓' ? 'var(--green)' : mark === '✕' ? 'var(--red)' : mark === '●' ? 'var(--accent)' : 'var(--text3)';
      const bold = idx === i && !failed ? 'font-weight:600;color:var(--text)' : '';
      return `<li style="color:${color};${bold}"><span aria-hidden="true">${mark}</span> ${esc(t('bw_phase_' + p))}</li>`;
    }).join('')}</ol>`;
  }
  function progressHTML(rt) {
    const failed = !!(rt && rt.error);
    const started = rt && rt.started_at ? tf('bw_rt_started', {t: fmtTime(rt.started_at)}) : '';
    const el = elapsedText(rt);
    const title = failed ? tf('bw_rt_failed', {e: rt.error}) : (rt && rt.phase === 'done' ? t('bw_phase_done') : t('bw_rt_preparing'));
    const cls = failed ? 'bad' : '';
    return `<div class="hint-box ${cls}" role="status" aria-live="polite">
      <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:baseline;"><b>${esc(title)}</b>
        <span class="muted-text" style="font-size:11.5px;">${esc([started, el ? tf('bw_rt_elapsed', {s: el}) : ''].filter(Boolean).join(' · '))}</span></div>
      ${failed ? '' : `<div class="muted-text" style="margin-top:3px;">${esc(t('bw_rt_takes'))}</div>`}
      ${failed ? '' : barHTML(rt)}
      ${failed ? '' : `<div style="font-size:11.5px;color:var(--text2);margin-top:4px;"><b>${esc(t('bw_rt_progress_title'))}:</b> ${esc(phaseLabel(rt && rt.phase))}</div>`}
      ${stepsHTML(rt)}
      ${failed ? `<div style="margin-top:8px;"><button class="btn-sec btn-sm" onclick="bitwardenRuntimeRetry()">${esc(t('bw_rt_retry'))}</button></div>` : ''}
      ${logHTML(rt)}
    </div>`;
  }
  const here = rt => typeof wrmNodes === 'undefined' ? '' : wrmNodes.here(rt.node); // several nodes: which one
  function html(s, admin) {
    const rt = (s && s.runtime) || {};
    if (rt.installing) return progressHTML(Object.assign({}, rt, {error: ''}));
    if (rt.supported) {
      if (!admin) return `<div class="hint-box warn">${esc(t('bw_rt_admin'))}${here(rt)}</div>`;
      if (rt.error) return progressHTML(rt);
      if (rt.phase === 'done' && rt.finished_at) return progressHTML(rt);
      return `<div class="hint-box"><b>${esc(t('bw_rt_consent_title'))}</b>
        <div class="muted-text" style="margin-top:5px;line-height:1.55;">${esc(t('bw_rt_consent_body'))}</div>
        <div style="margin-top:10px;"><button class="btn-sm" onclick="bitwardenRuntimeInstall()">${esc(t('bw_rt_start'))}</button></div>${here(rt)}</div>`;
    }
    return `<div class="hint-box warn">${esc(t('bw_rt_unsupported'))}${here(rt)}</div>`;
  }

  // The runtime works but an earlier WRM prepared it: an administrator can bring it up to date.
  function outdatedHTML(s, admin) {
    const rt = (s && s.runtime) || {};
    if (!admin || !rt.outdated) return '';
    if (rt.installing || rt.error) return html(s, admin);
    return `<div class="hint-box">${esc(tf('bw_rt_outdated', {v: rt.installed_cli_version || '?'}))}
      <div style="margin-top:8px;"><button class="btn-sec btn-sm" onclick="bitwardenRuntimeInstall()">${esc(t('bw_rt_again'))}</button></div>${here(rt)}</div>`;
  }

  if (typeof document !== 'undefined' && document.createElement && !document.getElementById('bwrt-style')) {
    const st = document.createElement('style');
    st.id = 'bwrt-style';
    st.textContent = '@keyframes bwrt-slide { from { margin-left: 0; } to { margin-left: 65%; } } @media (prefers-reduced-motion: reduce) { .bwrt-indet div { animation: none !important; width: 100% !important; opacity: .55; } }';
    document.head.appendChild(st);
  }
  window.wrmBwRuntimeHTML = html;
  window.wrmBwOutdatedHTML = outdatedHTML;
  window._bwRuntimeProgressHTML = progressHTML;
})();
