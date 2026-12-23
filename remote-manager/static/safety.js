/* Copyright 2026 vedranius and WRM contributors
   SPDX-License-Identifier: Apache-2.0 */

// Copies and location (v14.59.0): the copy WRM makes before every upgrade, the recovery file for
// a place outside this computer, and on Windows the move into Program Files and ProgramData.
// Administrators see it once after an upgrade and always in Admin → Backups.
(function () {
  'use strict';
  Object.assign(LANGS.en, {
    sf_title: 'Keep the data of WRM safe', sf_title_ok: 'Copies and location of WRM',
    sf_up_ok: 'Copied before the upgrade', sf_up_ok_d: 'Before {v} changed anything, WRM copied the database and its encryption key. The last three copies stay here:',
    sf_up_nokey: 'Before {v} changed anything, WRM copied the database. The encryption key is kept somewhere else and is not in the copy. The last three copies stay here:',
    sf_up_bad: 'The copy before the upgrade failed', sf_up_bad_d: 'WRM tries again at the next start. Reason:',
    sf_rec: 'Copy outside this computer', sf_rec_none: 'If this computer breaks, everything in WRM is gone with it. Save one file with the database and the key, locked with a password. It takes a minute.',
    sf_rec_ok: 'Last saved {t} by {u}. Save a new one when you have added servers or passwords.',
    sf_rec_old: 'The encryption key has changed since the last recovery file ({t}). Save a new one.',
    sf_rec_policy: 'The policy "Allow export of passwords & keys" keeps secrets inside WRM, so there is no recovery file. Use protected backups.',
    sf_rec_key_store: 'The encryption key is in a key store and does not leave it, so there is no recovery file. Use protected backups.',
    sf_rec_btn: 'Save the recovery file…',
    sf_pw_title: 'Recovery file', sf_pw_d: 'WRM locks the file with this password. It is shown only now, and WRM does not keep it: without it nobody can open the file.',
    sf_pw_where: 'Put the password into your password manager, and the file on another computer, a USB stick or a cloud drive.',
    sf_pw_saved: 'I have saved the password', sf_pw_get: 'Download the file', sf_pw_busy: 'Making the file…', sf_pw_done: 'The recovery file was downloaded',
    sf_mv: 'WRM will be installed in its own folders', sf_mv_d: 'WRM now runs from a folder that other programs of this user can read and change. After your confirmation it installs itself here:',
    sf_mv_prog: 'Program', sf_mv_data: 'Database, key, addons and recordings', sf_mv_acl: 'Only Windows itself and administrators can open the data. WRM is away for a minute or longer, depending on the size of the recordings; open terminals are closed. The address stays the same, and the old files stay until you delete them.',
    sf_mv_program: 'WRM will then run as a Windows service: it starts with Windows, also when nobody is signed in. Windows asks for administrator rights on this screen; confirm with Yes.',
    sf_mv_btn: 'Install there now', sf_mv_q: 'Stop WRM now and install it in {p}, with its data in {d}?', sf_mv_never: 'Do not offer this again',
    sf_mv_failed: 'The last attempt did not work, and WRM went on in the old place. Reason:',
    sf_mv_local_only: 'Windows asks for permission on the screen of the computer WRM runs on. Open WRM there, at localhost, to do it.',
    sf_mv_data_exists: '{d} already has a WRM database, so WRM does not touch it. Look at whose it is, move it away and try again.',
    sf_mv_path: 'DB_PATH has extra options, so WRM cannot move the database by itself.',
    sf_old: 'Old copies are still there', sf_old_d: 'WRM now works with {d}. The old folder {f} still holds the database and its key, which other programs can read there. When everything works, delete them:',
    sf_old_btn: 'Delete the old copies', sf_old_q: 'Delete these {n} files and folders in {d} for good? WRM no longer uses them.', sf_old_done: 'The old copies are deleted',
    sf_later: 'Later', sf_close: 'Done', upd_move: 'Also install WRM in its own folders (recommended)', upd_move_d: 'Program: {p}. Database, key, addons and recordings: {d}. Only Windows itself and administrators can open the data.',
    upd_copy: 'Before the new version changes anything, WRM copies the database and its key by itself.',
    bk_kind_upgrade: 'upgrade', ne_backup_recovery: 'Somebody downloaded a WRM recovery file',
    sp_recovery_file: 'Copy outside this computer', sp_recovery_file_none: 'none yet', sp_recovery_file_old_key: 'holds an old key', sp_recovery_file_ok: 'last one {n} days ago', sp_recovery_file_unknown: 'not known',
    sp_recovery_file_why: 'Without the encryption key nobody can read the stored passwords again, and database and key are both on this computer.',
    sp_recovery_file_fix: 'Save the recovery file in Admin → Backups and keep its password in a password manager.',
  });
  Object.assign(LANGS.hr, {
    sf_title: 'Osiguraj podatke WRM-a', sf_title_ok: 'Kopije i mjesto WRM-a',
    sf_up_ok: 'Kopija prije nadogradnje je napravljena', sf_up_ok_d: 'Prije nego što je {v} išta promijenio, WRM je kopirao bazu i njezin ključ za šifriranje. Zadnje tri kopije ostaju ovdje:',
    sf_up_nokey: 'Prije nego što je {v} išta promijenio, WRM je kopirao bazu. Ključ za šifriranje čuva se na drugom mjestu i nije u kopiji. Zadnje tri kopije ostaju ovdje:',
    sf_up_bad: 'Kopija prije nadogradnje nije uspjela', sf_up_bad_d: 'WRM pokušava ponovno pri sljedećem pokretanju. Razlog:',
    sf_rec: 'Kopija izvan ovog računala', sf_rec_none: 'Ako se ovo računalo pokvari, s njim nestaje sve iz WRM-a. Spremi jednu datoteku s bazom i ključem, zaključanu lozinkom. Traje minutu.',
    sf_rec_ok: 'Zadnji put spremljeno {t}, korisnik {u}. Spremi novu kad dodaš servere ili lozinke.',
    sf_rec_old: 'Ključ za šifriranje promijenjen je nakon zadnje datoteke za oporavak ({t}). Spremi novu.',
    sf_rec_policy: 'Politika „Dopusti izvoz lozinki i ključeva” zadržava tajne u WRM-u, pa datoteke za oporavak nema. Koristi zaštićene backupove.',
    sf_rec_key_store: 'Ključ za šifriranje je u spremištu ključeva i ne izlazi iz njega, pa datoteke za oporavak nema. Koristi zaštićene backupove.',
    sf_rec_btn: 'Spremi datoteku za oporavak…',
    sf_pw_title: 'Datoteka za oporavak', sf_pw_d: 'WRM ovom lozinkom zaključava datoteku. Prikazuje se samo sada i WRM je ne čuva: bez nje datoteku ne može otvoriti nitko.',
    sf_pw_where: 'Lozinku spremi u password manager, a datoteku na drugo računalo, USB stick ili disk u oblaku.',
    sf_pw_saved: 'Lozinka je spremljena', sf_pw_get: 'Preuzmi datoteku', sf_pw_busy: 'Pripremam datoteku…', sf_pw_done: 'Datoteka za oporavak je preuzeta',
    sf_mv: 'WRM će se instalirati u vlastite mape', sf_mv_d: 'WRM sada radi iz mape koju drugi programi ovog korisnika mogu čitati i mijenjati. Nakon tvoje potvrde instalirat će se ovdje:',
    sf_mv_prog: 'Program', sf_mv_data: 'Baza, ključ, addoni i snimke', sf_mv_acl: 'Podatke mogu otvoriti samo Windows i administratori. WRM neće raditi minutu ili dulje, ovisno o veličini snimki, a otvoreni terminali se zatvaraju. Adresa ostaje ista, a stare datoteke ostaju dok ih ne obrišeš.',
    sf_mv_program: 'WRM će nakon toga raditi kao Windows servis: pokreće se s Windowsima, i kad nitko nije prijavljen. Windows na ovom ekranu traži administratorska prava; potvrdi s Da.',
    sf_mv_btn: 'Instaliraj tamo sada', sf_mv_q: 'Zaustaviti WRM sada i instalirati ga u {p}, a podatke u {d}?', sf_mv_never: 'Ne nudi više',
    sf_mv_failed: 'Zadnji pokušaj nije uspio i WRM je nastavio raditi na starom mjestu. Razlog:',
    sf_mv_local_only: 'Windows traži dopuštenje na ekranu računala na kojem WRM radi. Za ovo otvori WRM na tom računalu, na adresi localhost.',
    sf_mv_data_exists: 'U {d} već postoji WRM baza, pa je WRM ne dira. Provjeri čija je, premjesti je i pokušaj ponovno.',
    sf_mv_path: 'DB_PATH ima dodatne opcije, pa WRM ne može sam premjestiti bazu.',
    sf_old: 'Stare kopije su još tamo', sf_old_d: 'WRM sada radi s mapom {d}. U staroj mapi {f} još su baza i njezin ključ, a ondje ih mogu čitati i drugi programi. Kad se uvjeriš da sve radi, obriši ih:',
    sf_old_btn: 'Obriši stare kopije', sf_old_q: 'Trajno obrisati ovo u mapi {d} (datoteka i mapa: {n})? WRM ih više ne koristi.', sf_old_done: 'Stare kopije su obrisane',
    sf_later: 'Kasnije', sf_close: 'Gotovo', upd_move: 'Ujedno instaliraj WRM u vlastite mape (preporučeno)', upd_move_d: 'Program: {p}. Baza, ključ, addoni i snimke: {d}. Podatke mogu otvoriti samo Windows i administratori.',
    upd_copy: 'Prije nego što nova verzija išta promijeni, WRM sam kopira bazu i njezin ključ.',
    bk_kind_upgrade: 'nadogradnja', ne_backup_recovery: 'Netko je preuzeo datoteku za oporavak WRM-a',
    sp_recovery_file: 'Kopija izvan ovog računala', sp_recovery_file_none: 'još je nema', sp_recovery_file_old_key: 'sadrži stari ključ', sp_recovery_file_ok: 'zadnja prije {n} dana', sp_recovery_file_unknown: 'nije poznato',
    sp_recovery_file_why: 'Bez ključa za šifriranje spremljene lozinke više nitko ne može pročitati, a baza i ključ su oboje na ovom računalu.',
    sp_recovery_file_fix: 'Spremi datoteku za oporavak u Administracija → Backupovi i njezinu lozinku drži u password manageru.',
  });

  const LATER = 'wrm-safety-later', SEEN = 'wrm-safety-seen', DAY = 24 * 3600 * 1000;
  let view = null;

  const path = p => `<code class="sf-path">${esc(p)}</code>`;
  const item = (icon, title, html) => `<section class="sf-item"><div class="sf-ic" aria-hidden="true">${icon}</div><div class="grow"><b>${esc(title)}</b>${html}</div></section>`;
  const say = text => `<div class="setting-desc">${esc(text)}</div>`;
  const button = (act, key, sec) => `<button type="button" class="${sec ? 'btn-sec ' : ''}btn-sm" data-sf="${act}">${esc(t(key))}</button>`;

  function html() {
    const out = [], u = view.upgrade, r = view.recovery, m = view.move;
    if (m && !(view.never && !view.move_error)) out.push(item('📦', t('sf_mv'), moveHTML(m)));
    if (view.old) {
      out.push(item('🧹', t('sf_old'), say(t('sf_old_d').replace('{d}', view.old.to).replace('{f}', view.old.from)) + view.old.files.map(path).join('') + `<div class="sf-act">${button('old', 'sf_old_btn')}</div>`));
    }
    const saved = r.at ? fmtTime(r.at) : '';
    const text = r.blocked ? t('sf_rec_' + r.blocked) : !r.at ? t('sf_rec_none') : t(r.current ? 'sf_rec_ok' : 'sf_rec_old').replace('{t}', saved).replace('{u}', r.by);
    out.push(item(r.at && r.current ? '✅' : '💾', t('sf_rec'), say(text) + (r.blocked ? '' : `<div class="sf-act">${button('recovery', 'sf_rec_btn', r.at && r.current)}</div>`)));
    if (u && u.error) out.push(item('⚠️', t('sf_up_bad'), say(t('sf_up_bad_d')) + path(u.error)));
    else if (u) out.push(item('✅', t('sf_up_ok'), say(t(u.with_key ? 'sf_up_ok_d' : 'sf_up_nokey').replace('{v}', u.to)) + path(u.dir)));
    return out.join('');
  }

  function moveHTML(m) {
    let h = say(t('sf_mv_d')) + `<dl class="sf-where"><dt>${esc(t('sf_mv_prog'))}</dt><dd>${path(m.exe_to)}</dd><dt>${esc(t('sf_mv_data'))}</dt><dd>${path(m.data_to)}</dd></dl>` + say(t('sf_mv_acl'));
    if (m.mode === 'program') h += say(t('sf_mv_program'));
    if (view.move_error) h += `<div class="hint-box warn">${esc(t('sf_mv_failed'))} ${esc(view.move_error)}</div>`;
    if (m.blocked) return h + `<div class="hint-box warn">${esc(t('sf_mv_' + m.blocked).replace('{d}', m.data_to))}</div>`;
    return h + `<div class="sf-act">${button('move', 'sf_mv_btn')}${view.never ? '' : button('never', 'sf_mv_never', true)}</div>`;
  }

  async function post(what) {
    const res = await fetch('/api/admin/safety/' + what, {method: 'POST'});
    if (!res.ok) { showToast(await apiError(res), 'error', 8000); return null; }
    return res.json();
  }

  async function onClick(ev, redraw) {
    const b = ev.target.closest('[data-sf]');
    if (!b) return;
    const m = view.move;
    switch (b.dataset.sf) {
      case 'recovery': recovery(redraw); return;
      case 'move':
        if (!(await uiConfirm(t('sf_mv_q').replace('{p}', m.exe_to).replace('{d}', m.data_to), {okText: t('sf_mv_btn')}))) return;
        if (await post('move')) { closeNotice(); showUpdateReconnect(''); }
        return;
      case 'never': case 'old': {
        const old = b.dataset.sf === 'old';
        if (old && !(await uiConfirm(t('sf_old_q').replace('{n}', view.old.files.length).replace('{d}', view.old.from), {okText: t('sf_old_btn'), danger: true}))) return;
        const v = await post(old ? 'delete-old' : 'never');
        if (!v) return;
        view = v;
        if (old) showToast(t('sf_old_done'), 'success');
        redraw();
      }
    }
  }

  // ── the recovery file ──

  // makePassword: five groups of five random characters; the server accepts only this form.
  function makePassword() {
    const chars = 'abcdefghijkmnopqrstuvwxyz23456789';
    let out = '';
    while (out.length < 25) {
      for (const n of crypto.getRandomValues(new Uint8Array(40))) {
        if (n < 231 && out.length < 25) out += chars[n % 33]; // 231 = 7 × 33: every character is equally likely
      }
    }
    return out.match(/.{5}/g).join('-');
  }

  function recovery(done) {
    const password = makePassword();
    const box = dialog('modal-recovery', t('sf_pw_title'), `${say(t('sf_pw_d'))}
      <div class="sf-pw"><code id="sf-pw">${password}</code><button type="button" class="btn-sec btn-sm" id="sf-pw-copy">${esc(t('bk_copy'))}</button></div>
      ${say(t('sf_pw_where'))}
      <label class="check-row"><input type="checkbox" id="sf-pw-ok"><span>${esc(t('sf_pw_saved'))}</span></label>`,
      `<button type="button" class="btn-sec" id="sf-pw-cancel">${esc(t('cancel'))}</button><button type="button" id="sf-pw-get" disabled>${esc(t('sf_pw_get'))}</button>`);
    const el = id => box.querySelector('#' + id);
    const get = el('sf-pw-get');
    el('sf-pw-copy').addEventListener('click', () => { copyText(password, true); showToast(t('bk_copied'), 'success', 1500); });
    el('sf-pw-ok').addEventListener('change', e => { get.disabled = !e.target.checked; });
    el('sf-pw-cancel').addEventListener('click', () => box.remove());
    get.addEventListener('click', async () => {
      get.disabled = true;
      get.textContent = t('sf_pw_busy');
      try {
        const res = await fetch('/api/admin/backups/recovery', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({password})});
        if (!res.ok) { showToast(await apiError(res), 'error', 8000); return; }
        const name = ((res.headers.get('Content-Disposition') || '').match(/filename="([\w.-]+)"/) || [])[1] || 'wrm-recovery.wrmbak.age';
        const url = URL.createObjectURL(await res.blob());
        const a = document.createElement('a');
        a.href = url;
        a.download = name;
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 60000);
        box.remove();
        showToast(t('sf_pw_done'), 'success');
        if (await load()) done();
      } catch (_) {
        showToast(t('network_error_retry'), 'error');
      } finally {
        get.disabled = false;
        get.textContent = t('sf_pw_get');
      }
    });
  }

  function dialog(id, title, body, footer) {
    const old = document.getElementById(id);
    if (old) old.remove();
    const box = document.createElement('div');
    box.className = 'modal-overlay open';
    box.id = id;
    box.innerHTML = `<div class="modal sf-modal" role="dialog" aria-modal="true" aria-label="${esc(title)}"><h3>${esc(title)}</h3><div class="sf-body">${body}</div><div class="modal-footer">${footer}</div></div>`;
    document.body.appendChild(box);
    return box;
  }

  // ── the notice after an upgrade, and the part of Admin → Backups ──

  async function load() {
    try {
      const res = await fetch('/api/admin/safety');
      if (!res.ok) return false;
      view = await res.json();
      return true;
    } catch (_) { return false; }
  }

  function closeNotice() {
    const box = document.getElementById('modal-safety');
    if (box) box.remove();
  }

  const openMove = () => !!(view.move && !view.move.blocked && !view.never);

  async function start() {
    if (!currentUser || !currentUser.is_admin || currentUser.restricted || isCollabMode) return;
    if (Date.now() - Number(localStorage.getItem(LATER) || 0) < DAY || !(await load())) return;
    const upgraded = view.upgrade && localStorage.getItem(SEEN) !== view.upgrade.at;
    if (!openMove() && !view.old && !upgraded) return;
    const todo = () => openMove() || !!view.old || !view.recovery.blocked && !view.recovery.current;
    const draw = () => {
      const box = dialog('modal-safety', t(todo() ? 'sf_title' : 'sf_title_ok'), html(), `<button type="button" class="btn-sec" id="sf-later">${esc(t(todo() ? 'sf_later' : 'sf_close'))}</button>`);
      box.querySelector('.sf-body').addEventListener('click', ev => onClick(ev, draw));
      box.querySelector('#sf-later').addEventListener('click', () => {
        if (view.upgrade) localStorage.setItem(SEEN, view.upgrade.at);
        localStorage.setItem(LATER, String(Date.now()));
        closeNotice();
      });
    };
    draw();
  }

  async function mount(el) {
    if (!(await load()) || !el.isConnected) return;
    const draw = () => { if (el.isConnected) el.innerHTML = html(); };
    el.addEventListener('click', ev => onClick(ev, draw));
    draw();
  }

  window.wrmSafety = {start, mount, checkValue: c => t('sp_recovery_file_' + c.value).replace('{n}', c.count || 0)};
})();
