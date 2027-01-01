/* Copyright 2026 vedranius and WRM contributors
   SPDX-License-Identifier: Apache-2.0 */

// Passkeys (v14.63.0, #286): signing in with the fingerprint, face or PIN of a device, a phone
// next to the computer or a security key. Here is the browser part: the button on the sign-in
// page, the second step, the lock screen, the step-up dialog and Settings → Security. The rules
// are on the server (passkeys.go).
Object.assign(LANGS.en, {
  pk_h: 'Passkeys',
  pk_intro: 'Sign in with your fingerprint, your face or the PIN of your device: Windows Hello, Touch ID, Face ID, Android, a phone next to this computer (the browser shows a QR code), a password manager or a security key. The fingerprint, face and PIN stay on your device; WRM gets only a public key. A passkey works only on the address where you added it, so a fake page cannot use it.',
  pk_add: 'Add a passkey',
  pk_none: 'No passkeys yet.',
  pk_name_q: 'Name of this passkey, for example "Work laptop"',
  pk_added: 'Passkey added',
  pk_removed: 'Passkey removed',
  pk_remove_q: 'Remove the passkey "{n}"? You can no longer sign in with it.',
  pk_rename: 'Rename',
  pk_remove: 'Remove',
  pk_synced: 'synced',
  pk_synced_d: 'Saved in your password manager or cloud keychain, available on your other devices.',
  pk_device: 'this device only',
  pk_created: 'Added {d}',
  pk_used: 'last used {d}',
  pk_never: 'never used',
  pk_off_admin: 'Your administrator turned passkeys off.',
  pk_browser_na: 'This browser does not support passkeys.',
  pk_cancelled: 'The passkey request was cancelled or timed out.',
  pk_sign_in: 'Sign in with a passkey',
  pk_sign_in_d: 'Fingerprint, face, device PIN or your phone',
  pk_use: 'Use a passkey',
  pk_or_code: 'or enter a code',
  pk_mfa_only: 'Confirm with your passkey to finish signing in.',
  pk_unlock: 'Unlock with a passkey',
  pk_login_mode: 'What your passkey does: {m}',
  pk_mode_passwordless: 'signs you in without a password, unlocks the screen and confirms sensitive actions.',
  pk_mode_second_factor: 'WRM asks for it after your password, at every sign-in; it also unlocks the screen and confirms sensitive actions.',
  pk_mode_off: 'unlocks the screen and confirms sensitive actions. You sign in with your password.',
  // Admin → Policies
  pg_passkeys: 'Passkeys',
  p_passkeys: 'Allow passkeys',
  p_passkeys_d: 'Users may add passkeys (Windows Hello, Touch ID, phone, password manager, security key). Browsers allow them only with HTTPS on a host name.',
  p_passkey_login: 'Passkeys at sign-in',
  p_passkey_login_d: 'Without a password: the device must check the person (fingerprint, face or its PIN), so this also counts as 2FA. Second step: only after the password, and then always asked from users who have one. Not for sign-in: only unlocking the screen and confirmations. A PIN alone never signs in.',
  po_passkey_login_passwordless: 'Without a password',
  po_passkey_login_second_factor: 'Second step only',
  po_passkey_login_off: 'Not for sign-in',
  pk_address_ip: 'This page is open by its IP address. Browsers allow passkeys only on a host name with HTTPS, for example https://wrm.example.com.',
  pk_address_http: 'This page is open without HTTPS. Browsers allow passkeys only with HTTPS (or on localhost).',
  pk_address_other: 'Not at this address: {a}',
  pk_sso: 'You sign in through your organisation. A passkey here unlocks the screen and confirms sensitive actions.',
  pk_mfa_counts: '2FA is required for your account, and a passkey counts as the second factor.',
  pk_instead: 'Use a passkey instead',
  p_passkey_synced: 'Allow synced passkeys',
  p_passkey_synced_d: 'Passkeys in a password manager or cloud account (Apple, Google, Microsoft), which also work on other devices of the user. Off: only new passkeys that stay on one device, such as a security key. Passkeys that were already added stay.',
  pk_exists: 'This device already has a passkey for your account.',
  pk_su_msg: 'This action needs a confirmation with your passkey. It counts for {m} minutes.',
  pk_reset_note: 'Passkeys of this account ({n}) stay and still sign in. If somebody else may have added one, also use "Reset two-factor", which removes them.',
});

Object.assign(LANGS.hr, {
  pk_h: 'Passkeyevi',
  pk_intro: 'Prijava otiskom prsta, licem ili PIN-om uređaja: Windows Hello, Touch ID, Face ID, Android, mobitel pokraj ovog računala (preglednik pokaže QR kod), upravitelj lozinki ili sigurnosni ključ. Otisak, lice i PIN ostaju na vašem uređaju; WRM dobiva samo javni ključ. Passkey radi samo na adresi na kojoj ste ga dodali, pa ga lažna stranica ne može iskoristiti.',
  pk_add: 'Dodaj passkey',
  pk_none: 'Još nema passkeyeva.',
  pk_name_q: 'Naziv ovog passkeya, na primjer "Poslovni laptop"',
  pk_added: 'Passkey dodan',
  pk_removed: 'Passkey uklonjen',
  pk_remove_q: 'Ukloniti passkey "{n}"? S njim se više nećete moći prijaviti.',
  pk_rename: 'Preimenuj',
  pk_remove: 'Ukloni',
  pk_synced: 'sinkroniziran',
  pk_synced_d: 'Spremljen u upravitelju lozinki ili cloud privjesku, dostupan i na vašim drugim uređajima.',
  pk_device: 'samo na ovom uređaju',
  pk_created: 'Dodan {d}',
  pk_used: 'zadnje korišten {d}',
  pk_never: 'još nije korišten',
  pk_off_admin: 'Administrator je isključio passkeyeve.',
  pk_browser_na: 'Ovaj preglednik ne podržava passkeyeve.',
  pk_cancelled: 'Zahtjev za passkey je otkazan ili je isteklo vrijeme.',
  pk_sign_in: 'Prijava passkeyem',
  pk_sign_in_d: 'Otisak prsta, lice, PIN uređaja ili mobitel',
  pk_use: 'Koristi passkey',
  pk_or_code: 'ili upišite kod',
  pk_mfa_only: 'Potvrdite passkeyem za završetak prijave.',
  pk_unlock: 'Otključaj passkeyem',
  pk_login_mode: 'Što vaš passkey radi: {m}',
  pk_mode_passwordless: 'prijavljuje vas bez lozinke, otključava zaslon i potvrđuje osjetljive radnje.',
  pk_mode_second_factor: 'WRM ga traži nakon lozinke, pri svakoj prijavi, otključava zaslon i potvrđuje osjetljive radnje.',
  pk_mode_off: 'otključava zaslon i potvrđuje osjetljive radnje. Prijavljujete se lozinkom.',
  pg_passkeys: 'Passkeyevi',
  p_passkeys: 'Dopusti passkeyeve',
  p_passkeys_d: 'Korisnici smiju dodati passkeyeve (Windows Hello, Touch ID, mobitel, upravitelj lozinki, sigurnosni ključ). Preglednici ih dopuštaju samo uz HTTPS na nazivu poslužitelja.',
  p_passkey_login: 'Passkeyevi pri prijavi',
  p_passkey_login_d: 'Bez lozinke: uređaj mora provjeriti osobu (otisak, lice ili svoj PIN), pa se to računa i kao 2FA. Drugi korak: samo nakon lozinke, i tada se uvijek traži od korisnika koji ga imaju. Ne za prijavu: samo otključavanje zaslona i potvrde. Sam PIN nikad ne prijavljuje.',
  po_passkey_login_passwordless: 'Bez lozinke',
  po_passkey_login_second_factor: 'Samo drugi korak',
  po_passkey_login_off: 'Ne za prijavu',
  pk_address_ip: 'Stranica je otvorena preko IP adrese. Preglednici dopuštaju passkeyeve samo na nazivu poslužitelja s HTTPS-om, na primjer https://wrm.example.com.',
  pk_address_http: 'Stranica je otvorena bez HTTPS-a. Preglednici dopuštaju passkeyeve samo uz HTTPS (ili na localhostu).',
  pk_address_other: 'Nije za ovu adresu: {a}',
  pk_sso: 'Prijavljujete se preko svoje organizacije. Passkey ovdje otključava zaslon i potvrđuje osjetljive radnje.',
  pk_mfa_counts: 'Za vaš je račun 2FA obavezan, a passkey se računa kao drugi faktor.',
  pk_instead: 'Umjesto toga koristi passkey',
  p_passkey_synced: 'Dopusti sinkronizirane passkeyeve',
  p_passkey_synced_d: 'Passkeyevi u upravitelju lozinki ili računu u oblaku (Apple, Google, Microsoft), koji rade i na drugim uređajima korisnika. Isključeno: samo novi passkeyevi koji ostaju na jednom uređaju, na primjer sigurnosni ključ. Već dodani passkeyevi ostaju.',
  pk_exists: 'Ovaj uređaj već ima passkey za vaš račun.',
  pk_su_msg: 'Za ovu radnju treba potvrda passkeyem. Vrijedi {m} minuta.',
  pk_reset_note: 'Passkeyevi ovog računa ({n}) ostaju i dalje prijavljuju. Ako je netko drugi mogao dodati svoj, upotrijebite i "Resetiraj dvofaktorsku", koja ih uklanja.',
});

(function () {
  'use strict';
  const $ = id => document.getElementById(id);
  const supported = () => !!(window.PublicKeyCredential && navigator.credentials && window.isSecureContext);

  function fromB64(s) {
    s = String(s).replace(/-/g, '+').replace(/_/g, '/');
    return Uint8Array.from(atob(s + '='.repeat((4 - s.length % 4) % 4)), c => c.charCodeAt(0));
  }
  function toB64(buf) {
    return btoa(Array.from(new Uint8Array(buf), b => String.fromCharCode(b)).join('')).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  }
  const withIDs = list => (list || []).map(c => ({...c, id: fromB64(c.id)}));

  async function post(url, body) {
    const res = await fetch(url, {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(body || {})});
    if (!res.ok) throw new Error(await apiError(res));
    return res.json();
  }
  const message = e => e && ['NotAllowedError', 'AbortError'].includes(e.name) ? t('pk_cancelled') : (e && e.message) || t('failed');

  // The browser allows one request at a time; a new one replaces the one that waits.
  let waiting = null;
  function signal() {
    if (waiting) waiting.abort();
    waiting = new AbortController();
    return waiting.signal;
  }
  async function ask(publicKey) {
    const o = {...publicKey, challenge: fromB64(publicKey.challenge)};
    if (o.allowCredentials) o.allowCredentials = withIDs(o.allowCredentials);
    const cred = await navigator.credentials.get({publicKey: o, signal: signal()}), r = cred.response;
    return {id: toB64(cred.rawId), response: {clientDataJSON: toB64(r.clientDataJSON), authenticatorData: toB64(r.authenticatorData),
      signature: toB64(r.signature), userHandle: r.userHandle ? toB64(r.userHandle) : ''}};
  }
  async function create(publicKey) {
    const o = {...publicKey, challenge: fromB64(publicKey.challenge), user: {...publicKey.user, id: fromB64(publicKey.user.id)},
      excludeCredentials: withIDs(publicKey.excludeCredentials)};
    const r = (await navigator.credentials.create({publicKey: o, signal: signal()})).response;
    return {response: {clientDataJSON: toB64(r.clientDataJSON), attestationObject: toB64(r.attestationObject),
      transports: r.getTransports ? r.getTransports() : []}};
  }

  // proof is an answer of the signed-in account for unlocking ('unlock') or confirming ('step_up').
  async function proof(purpose) {
    const b = await post('/api/auth/passkey/confirm', {purpose});
    return {ceremony: b.ceremony, credential: await ask(b.publicKey)};
  }

  // usable: the signed-in account can confirm with a passkey here, at this address.
  async function usable() {
    if (!supported()) return false;
    const d = await fetch('/api/auth/passkeys').then(r => r.ok ? r.json() : null).catch(() => null);
    return !!d && d.available && d.passkeys.some(p => p.origin === location.origin);
  }

  // ── sign-in ──
  let signingIn = 0;
  async function signIn(token) {
    const mine = ++signingIn, err = $(token ? 'auth-mfa-error' : 'auth-error');
    err.style.display = 'none';
    try {
      const body = token ? {mfa_token: token} : {};
      const b = await post('/api/auth/passkey/begin', body);
      const credential = await ask(b.publicKey);
      const me = await post('/api/auth/passkey/finish', {...body, ceremony: b.ceremony, credential});
      if (mine !== signingIn) { if (!currentUser) await fetch('/api/auth/logout', {method: 'POST'}); return; } // Back was pressed meanwhile
      $('auth-pass').value = '';
      onSignedIn(me);
    } catch (e) { if (mine === signingIn) authErr(err.id, message(e)); }
  }

  // The button above the password; renderAuthSSO calls it with the sign-in configuration.
  function signInButton(show) {
    const box = $('auth-passkey');
    show = show && supported();
    box.innerHTML = show ? `<button type="button" class="auth-btn auth-sso-btn" title="${esc(t('pk_sign_in_d'))}">🔑 ${esc(t('pk_sign_in'))}</button><div class="auth-or">${esc(t('sso_or'))}</div>` : '';
    if (show) box.querySelector('button').onclick = () => signIn('');
  }

  // The second step: the passkey next to the code, or alone.
  function secondStep(token, steps) {
    const pk = steps.includes('passkey'), code = !pk || steps.includes('totp'), box = $('auth-mfa-passkey');
    $('auth-mfa-code-box').style.display = code ? '' : 'none';
    $('auth-mfa-note').textContent = t(code ? 'mfa_prompt' : 'pk_mfa_only');
    box.innerHTML = !pk ? '' : !supported() ? (code ? '' : `<div class="auth-note bad">${esc(why())}</div>`)
      : `<button type="button" class="auth-btn${code ? ' auth-sso-btn' : ''}">🔑 ${esc(t('pk_use'))}</button>${code ? `<div class="auth-or">${esc(t('pk_or_code'))}</div>` : ''}`;
    const b = box.querySelector('button');
    if (b) b.onclick = () => signIn(token);
    if (b && !code) signIn(token);
  }
  function cancel() { signingIn++; if (waiting) waiting.abort(); }

  // Why passkeys do not work at the address in the browser.
  function why(answer) {
    const ip = /^[\d.]+$|^\[/.test(location.hostname);
    if (ip) return t('pk_address_ip');
    if (!window.isSecureContext) return t('pk_address_http');
    if (!supported()) return t('pk_browser_na');
    return answer ? t('pk_address_other').replace('{a}', () => answer) : '';
  }

  // ── lock screen and step-up ──
  // unlockButton adds the button to the lock screen; done runs after the server unlocked.
  function unlockButton(before, fail, done) {
    if (!supported()) return;
    const b = document.createElement('button');
    b.id = 'lock-passkey'; b.type = 'button'; b.className = 'btn-sec'; b.style.cssText = 'width:100%;padding:9px;margin-top:8px;';
    b.textContent = '🔑 ' + t('pk_unlock');
    b.onclick = async () => {
      fail('');
      try {
        const res = await fetch('/api/auth/lock/verify', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({passkey: await proof('unlock')})});
        if (res.status === 401 && (await res.clone().json().catch(() => ({}))).signed_out) { fail(t('lock_signed_out')); setTimeout(() => location.reload(), 1800); return; }
        if (!res.ok) throw new Error(await apiError(res));
        done();
      } catch (e) { fail(message(e)); }
    };
    before.before(b);
  }
  function stepUpButton(info) {
    const box = $('su-passkey');
    box.innerHTML = '';
    if (!info.passkey || !supported()) return;
    box.innerHTML = `<button type="button" class="btn-sec" style="width:100%;margin-bottom:8px;">🔑 ${esc(t('pk_use'))}</button>${info.password !== false || (info.sso || []).length ? `<div class="auth-or">${esc(t('sso_or'))}</div>` : ''}`;
    box.querySelector('button').onclick = async () => {
      const err = $('su-error');
      err.style.display = 'none';
      try {
        const passkey = await proof('step_up');
        const res = await fetch('/api/auth/step-up', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({passkey, action: info.action || ''})});
        if (res.status === 401 && (await res.clone().json().catch(() => ({}))).signed_out) { setTimeout(() => location.reload(), 1800); throw new Error(t('lock_signed_out')); }
        if (!res.ok) throw new Error(await apiError(res));
        stepUpDone(true);
      } catch (e) { err.textContent = message(e); err.style.display = ''; }
    };
  }

  // ── Settings → Security ──
  async function settings(box) {
    let d;
    try { const res = await fetch('/api/auth/passkeys'); if (!res.ok) throw new Error(await apiError(res)); d = await res.json(); } catch (e) { box.textContent = e.message; return; }
    const me = currentUser || {}, can = d.enabled && d.available && supported();
    const note = !d.enabled ? t('pk_off_admin') : can ? '' : why(d.reason);
    const mode = me.sso_only && !me.directory_password ? t('pk_sso') : t('pk_login_mode').replace('{m}', t('pk_mode_' + d.login));
    box.innerHTML = `<div class="adm-h">${esc(t('pk_h'))}</div>
      <div class="setting-desc" style="margin-bottom:8px;">${esc(t('pk_intro'))}</div>
      ${d.enabled ? `<div class="setting-desc" style="margin-bottom:8px;">${esc(mode)}${me.mfa_required && d.login !== 'off' ? ' ' + esc(t('pk_mfa_counts')) : ''}</div>` : ''}
      ${note ? `<div class="hint-box warn" style="margin-bottom:8px;">${esc(note)}</div>` : ''}
      ${d.passkeys.map(p => `<div class="setting-row" data-pk="${Number(p.id)}">
        <div style="min-width:0;"><div class="setting-label">🔑 ${esc(p.name)} <span class="pill" title="${p.synced ? esc(t('pk_synced_d')) : ''}">${esc(t(p.synced ? 'pk_synced' : 'pk_device'))}</span></div>
          <div class="setting-desc">${esc(p.origin)} · ${esc(t('pk_created').replace('{d}', fmtTime(p.created_at)))} · ${esc(p.last_used_at ? t('pk_used').replace('{d}', fmtTime(p.last_used_at)) : t('pk_never'))}</div></div>
        <div class="setting-control" style="display:flex;gap:6px;flex-wrap:wrap;justify-content:flex-end;">
          <button class="btn-sec btn-sm" data-act="rename">${esc(t('pk_rename'))}</button>
          <button class="btn-danger btn-sm" data-act="remove">${esc(t('pk_remove'))}</button></div></div>`).join('') || `<div class="setting-desc">${esc(t('pk_none'))}</div>`}
      ${d.enabled ? `<button class="btn-sm" id="pk-add" style="margin-top:8px;"${can ? '' : ' disabled'}>＋ ${esc(t('pk_add'))}</button>` : ''}`;
    if ($('pk-add')) $('pk-add').onclick = async () => { if (await add()) settings(box); };
    const send = async (p, method, body, done) => {
      const res = await fetch('/api/auth/passkeys/' + p.id, {method, headers: {'Content-Type': 'application/json'}, body: body && JSON.stringify(body)});
      if (!res.ok) { showToast(await apiError(res), 'error', 7000); return; }
      if (done) showToast(done, 'success', 2000);
      settings(box);
    };
    box.querySelectorAll('[data-pk]').forEach(row => {
      const p = d.passkeys.find(x => x.id === Number(row.dataset.pk));
      row.querySelector('[data-act=rename]').onclick = async () => { const name = await uiPrompt(t('pk_name_q'), p.name); if (name && name.trim()) send(p, 'PATCH', {name}); };
      row.querySelector('[data-act=remove]').onclick = async () => {
        if (await uiConfirm(t('pk_remove_q').replace('{n}', () => p.name), {okText: t('pk_remove'), danger: true})) send(p, 'DELETE', null, t('pk_removed'));
      };
    });
  }

  // add asks the browser for a new passkey; the page asks for a step-up by itself when needed.
  async function add() {
    if (!supported()) { showToast(why(), 'error', 8000); return false; }
    try {
      const b = await post('/api/auth/passkeys/begin');
      const credential = await create(b.publicKey);
      const d = await post('/api/auth/passkeys/finish', {ceremony: b.ceremony, credential});
      showToast(t('pk_added') + ': ' + d.name, 'success', 3000);
      return true;
    } catch (e) {
      showToast(e && e.name === 'InvalidStateError' ? t('pk_exists') : message(e), 'error', 7000);
      return false;
    }
  }

  window.wrmPasskeys = {supported, usable, proof, message, signInButton, secondStep, cancel, unlockButton, stepUpButton, settings, add};
})();
