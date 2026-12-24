/* Copyright 2026 vedranius and WRM contributors
   SPDX-License-Identifier: Apache-2.0 */

// Admin → File storage: where WRM keeps session recordings and addon files. On this server (the
// default), or encrypted in an S3-compatible storage that several WRM servers can share.
(function () {
  'use strict';
  Object.assign(LANGS.en, {
    adm_filestorage: 'File storage',
    adin_filestorage: 'Where WRM keeps session recordings and addon files: on this server, or encrypted in an S3 storage.',
    ne_file_storage_failed: 'WRM cannot store recordings in the file storage',
    stg_act_src_files: 'WRM files',
    fs_help: 'How this works', fs_state: 'State', fs_settings: 'Where new files go', fs_files: 'Files', fs_env: 'Set by {env}',
    fs_local_ok: 'Everything stays on the disk of this server. That is the default, and nothing needs to be set up.',
    fs_hands_off: 'WRM_FILE_STORAGE=local is set for this server. It can play what is in the storage, but it uploads and deletes nothing there. Use this for a test copy or a standby server.',
    fs_mode_local: 'On this server', fs_mode_local_d: 'Recordings and addon files stay on the local disk.',
    fs_mode_s3: 'In an S3 storage, encrypted', fs_mode_s3_d: 'A recording is written here first and uploaded when the session ends. WRM checks the uploaded copy and only then removes the local file. If the storage is down, sessions go on as usual and the files wait here.',
    fs_storage: 'Storage', fs_storage_d: 'An S3 storage of an administrator. WRM must be allowed to write, read and delete there.',
    fs_pick: 'Choose a storage…', fs_none: 'No administrator has an S3 storage yet.', fs_add: 'Open Storages',
    fs_prefix: 'Folder', fs_prefix_d: 'This installation writes to {f}. The names there are random and tell nothing about users or servers.',
    fs_save: 'Save', fs_saving: 'Checking the storage…', fs_saved: 'Saved', fs_check: 'Check the storage', fs_checking: 'Checking…', fs_checked: 'The storage works',
    fs_keep: 'To read these files WRM needs its database and its encryption key: without them nobody can open them, and WRM cannot either. So keep protected backups of the database, and a copy of the key.',
    fs_problem_gone: 'A storage with files of WRM was deleted. An administrator can add it again with the same address, bucket and prefix, choose it here and save; the files are then found again.',
    fs_problem_owner: 'A storage with files of WRM does not belong to an active administrator any more. Add it again as an administrator, with the same address, bucket and prefix, choose it here and save.',
    fs_problem_changed: 'The address, bucket or prefix of a storage was changed after it was confirmed here. Until you confirm it, WRM writes nothing there and reads nothing from there.',
    fs_changed_now: 'It now points to:', fs_confirm: 'This address is right', fs_confirm_q: 'Use the storage at this address from now on? If you did not change it yourself, first find out who did.', fs_confirmed: 'Confirmed',
    fs_failing: 'The storage has not worked since {t}. New recordings stay on this server for now and nothing is lost.', fs_next: 'Next try: {t}.', fs_retry: 'Try now', fs_retrying: 'Trying again…',
    fs_check_failed: 'The last check of the storage failed.',
    fs_no_delete: 'The key of this storage may not delete. Deleted and expired recordings become unreadable at once, but the objects stay there and take up space.',
    fs_versioned: 'The bucket keeps old versions. WRM deletes its objects by version, so deleted recordings go for good.',
    fs_what: 'What', fs_in_storage: 'In the storage', fs_here: 'On this server', fs_recordings: 'Session recordings', fs_addons: 'Addons', fs_drafts: 'Addon drafts',
    fs_copy: 'a working copy', fs_waiting: 'Waiting for upload: {n} ({s}), the oldest since {t}.',
    fs_deleting: 'Deleted files that still have to be removed from the storage: {n}.', fs_deleting_failed: 'WRM keeps trying. Last answer:',
    fs_give_up: 'Stop trying', fs_give_up_q: 'Stop trying to delete these objects? They are already unreadable, but WRM forgets them and they stay in the bucket until you remove them there.',
    fs_move: 'Move existing files',
    fs_move_up_d: 'Moves the recordings that are still on this server, and files in an earlier storage, to the storage chosen above. You can keep working; after a restart it goes on where it stopped.',
    fs_move_down_d: 'Brings everything in the storage back to the disk of this server. Do this before you go back to an older version of WRM, which cannot read the storage. Make sure there is enough space.',
    fs_move_up: 'Move to the storage', fs_move_down: 'Move back to this server', fs_move_none: 'There is nothing to move.', fs_move_started: 'Moving has started',
    fs_move_running: 'Moving: {d} of {n} files ({s})', fs_move_stop: 'Stop', fs_move_wait: 'The storage does not answer. Moving goes on by itself when it works again.',
    fs_run_done: 'The last move, {t} by {u}: {d} files ({s}).', fs_run_failed: 'The last move, {t} by {u}: {d} files moved ({s}), {f} not. The list below says why.', fs_run_stopped: 'The last move, {t} by {u}, was stopped after {d} files ({s}).',
    fs_run_missing: 'Recordings whose files are not on this server: {n}.',
    fs_damaged: 'Damaged files', fs_damaged_d: 'What came back from the storage is not what WRM wrote there, so it was refused. If the bucket keeps versions or has a backup, restore the object there; WRM notices when it is right again.',
    fs_problems: 'Files that could not be stored or moved', fs_problems_d: 'They stay where they are, nothing is lost. WRM retries an upload every hour; a move you start again.',
    fs_when: 'Time', fs_file: 'File', fs_reason: 'Reason', fs_kind_recording: 'Recording of session {n}', fs_kind_addon: 'Addon {n}', fs_kind_addon_draft: 'Addon draft {n}',
    fs_left: 'Unknown objects', fs_left_d: 'Objects in the folder of this WRM that its database does not know, for example after the database was restored from an older backup. Nobody can open them any more.',
    fs_left_find: 'Look for them', fs_left_looking: 'Looking…', fs_left_none: 'None found.', fs_left_found: 'Objects older than a day: {n}, {s}.', fs_left_del: 'Delete them',
    fs_left_q: 'Delete these objects ({n}) for good? Do this only if no other WRM with a copy of this database uses the same folder.', fs_left_done: 'Deleted',
    fs_node: 'Node {n}', fs_move_nodes: 'Files come back to the disk of one server. Stop the other WRM nodes first, or leave the files in the storage: every node can read them there.',
    sp_file_storage: 'File storage', sp_file_storage_ok: 'recordings are stored', sp_file_storage_failing: 'not working for {a}', sp_file_storage_backlog: '{n} recordings waiting for over an hour',
    sp_file_storage_damaged: 'damaged files: {n}', sp_file_storage_target: 'the storage must be confirmed or replaced', sp_file_storage_deletes: 'deleted files still in the storage: {n}', sp_file_storage_unknown: 'not known, the database could not be read',
    sp_file_storage_why: 'Recordings are evidence. They should reach the storage soon after a session, come back unchanged and go when their time is up.',
    sp_file_storage_fix: 'Open Admin → File storage. It shows the reason and what to do.',
    fs_min: '{n} min', fs_h: '{n} h', fs_d: '{n} days',
  });
  Object.assign(LANGS.hr, {
    adm_filestorage: 'Spremište datoteka',
    adin_filestorage: 'Gdje WRM čuva snimke sesija i datoteke addona: na ovom poslužitelju ili šifrirano u S3 storageu.',
    ne_file_storage_failed: 'WRM ne može spremati snimke u spremište datoteka',
    stg_act_src_files: 'WRM datoteke',
    fs_help: 'Kako ovo radi', fs_state: 'Stanje', fs_settings: 'Kamo idu nove datoteke', fs_files: 'Datoteke', fs_env: 'Postavlja {env}',
    fs_local_ok: 'Sve ostaje na disku ovog poslužitelja. To je zadano i ne treba ništa postavljati.',
    fs_hands_off: 'Za ovaj poslužitelj postavljen je WRM_FILE_STORAGE=local. Može reproducirati ono što je u spremištu, ali ondje ništa ne sprema i ne briše. Koristi to za probnu kopiju ili pričuvni poslužitelj.',
    fs_mode_local: 'Na ovom poslužitelju', fs_mode_local_d: 'Snimke i datoteke addona ostaju na lokalnom disku.',
    fs_mode_s3: 'U S3 storageu, šifrirano', fs_mode_s3_d: 'Snimka se prvo zapisuje ovdje, a šalje se kad sesija završi. WRM provjeri poslanu kopiju i tek tada briše lokalnu datoteku. Ako storage ne radi, sesije idu dalje kao i inače, a datoteke čekaju ovdje.',
    fs_storage: 'Storage', fs_storage_d: 'S3 storage nekog administratora. WRM ondje mora smjeti pisati, čitati i brisati.',
    fs_pick: 'Odaberi storage…', fs_none: 'Nijedan administrator još nema S3 storage.', fs_add: 'Otvori Storages',
    fs_prefix: 'Mapa', fs_prefix_d: 'Ova instalacija piše u {f}. Imena su ondje nasumična i ne govore ništa o korisnicima ni poslužiteljima.',
    fs_save: 'Spremi', fs_saving: 'Provjeravam storage…', fs_saved: 'Spremljeno', fs_check: 'Provjeri storage', fs_checking: 'Provjeravam…', fs_checked: 'Storage radi',
    fs_keep: 'Za čitanje tih datoteka WRM treba svoju bazu i svoj ključ za šifriranje: bez njih ih ne može otvoriti nitko, pa ni WRM. Zato imaj zaštićene backupove baze i kopiju ključa.',
    fs_problem_gone: 'Obrisan je storage u kojem su WRM-ove datoteke. Administrator ga može ponovno dodati s istom adresom, bucketom i prefiksom, odabrati ga ovdje i spremiti; datoteke se tada opet nađu.',
    fs_problem_owner: 'Storage u kojem su WRM-ove datoteke više ne pripada aktivnom administratoru. Dodaj ga ponovno kao administrator, s istom adresom, bucketom i prefiksom, odaberi ga ovdje i spremi.',
    fs_problem_changed: 'Adresa, bucket ili prefiks storagea promijenjeni su nakon što je ovdje potvrđen. Dok to ne potvrdiš, WRM ondje ništa ne piše i odande ništa ne čita.',
    fs_changed_now: 'Sada pokazuje na:', fs_confirm: 'Ova adresa je ispravna', fs_confirm_q: 'Koristiti storage na ovoj adresi ubuduće? Ako je nisi promijenio/la ti, prvo saznaj tko jest.', fs_confirmed: 'Potvrđeno',
    fs_failing: 'Storage ne radi od {t}. Nove snimke zasad ostaju na ovom poslužitelju i ništa se ne gubi.', fs_next: 'Sljedeći pokušaj: {t}.', fs_retry: 'Pokušaj sada', fs_retrying: 'Pokušavam ponovno…',
    fs_check_failed: 'Zadnja provjera storagea nije uspjela.',
    fs_no_delete: 'Ključ ovog storagea ne smije brisati. Obrisane i istekle snimke odmah postaju nečitljive, ali objekti ondje ostaju i zauzimaju prostor.',
    fs_versioned: 'Bucket čuva stare verzije. WRM svoje objekte briše po verziji, pa obrisane snimke nestaju zauvijek.',
    fs_what: 'Što', fs_in_storage: 'U spremištu', fs_here: 'Na ovom poslužitelju', fs_recordings: 'Snimke sesija', fs_addons: 'Addoni', fs_drafts: 'Nacrti addona',
    fs_copy: 'radna kopija', fs_waiting: 'Na slanje čeka: {n} ({s}), najstarija od {t}.',
    fs_deleting: 'Iz spremišta još treba ukloniti obrisane datoteke: {n}.', fs_deleting_failed: 'WRM pokušava i dalje. Zadnji odgovor:',
    fs_give_up: 'Prestani pokušavati', fs_give_up_q: 'Prestati s pokušajima brisanja tih objekata? Već su nečitljivi, ali WRM ih zaboravlja i ostaju u bucketu dok ih ondje ne obrišeš.',
    fs_move: 'Premjesti postojeće datoteke',
    fs_move_up_d: 'Premješta snimke koje su još na ovom poslužitelju i datoteke iz prijašnjeg storagea u storage odabran gore. Za to vrijeme možeš normalno raditi; nakon ponovnog pokretanja nastavlja gdje je stao.',
    fs_move_down_d: 'Vraća sve iz spremišta na disk ovog poslužitelja. Napravi to prije povratka na stariju verziju WRM-a, koja ne zna čitati spremište. Provjeri ima li dovoljno mjesta.',
    fs_move_up: 'Premjesti u spremište', fs_move_down: 'Vrati na ovaj poslužitelj', fs_move_none: 'Nema se što premjestiti.', fs_move_started: 'Premještanje je počelo',
    fs_move_running: 'Premještam: {d} od {n} datoteka ({s})', fs_move_stop: 'Zaustavi', fs_move_wait: 'Storage ne odgovara. Premještanje se samo nastavlja kad proradi.',
    fs_run_done: 'Zadnje premještanje, {t}, pokrenuo/la {u}. Premješteno: {d} ({s}).', fs_run_failed: 'Zadnje premještanje, {t}, pokrenuo/la {u}. Premješteno: {d} ({s}), neuspješno: {f}. Razlozi su na popisu niže.', fs_run_stopped: 'Zadnje premještanje, {t}, pokrenuo/la {u}, zaustavljeno je. Premješteno: {d} ({s}).',
    fs_run_missing: 'Snimke čije datoteke nisu na ovom poslužitelju: {n}.',
    fs_damaged: 'Oštećene datoteke', fs_damaged_d: 'Iz spremišta nije stiglo ono što je WRM ondje zapisao, pa je odbijeno. Ako bucket čuva verzije ili ima backup, ondje vrati objekt; WRM primijeti kad je opet ispravan.',
    fs_problems: 'Datoteke koje nije uspjelo spremiti ili premjestiti', fs_problems_d: 'Ostaju gdje jesu, ništa se ne gubi. Slanje WRM ponavlja svaki sat, a premještanje pokreni ponovno.',
    fs_when: 'Vrijeme', fs_file: 'Datoteka', fs_reason: 'Razlog', fs_kind_recording: 'Snimka sesije {n}', fs_kind_addon: 'Addon {n}', fs_kind_addon_draft: 'Nacrt addona {n}',
    fs_left: 'Nepoznati objekti', fs_left_d: 'Objekti u mapi ovog WRM-a koje njegova baza ne poznaje, na primjer nakon vraćanja baze iz starijeg backupa. Više ih nitko ne može otvoriti.',
    fs_left_find: 'Potraži ih', fs_left_looking: 'Tražim…', fs_left_none: 'Nema ih.', fs_left_found: 'Objekti stariji od jednog dana: {n}, {s}.', fs_left_del: 'Obriši ih',
    fs_left_q: 'Zauvijek obrisati objekte ({n})? Napravi to samo ako istu mapu ne koristi drugi WRM s kopijom ove baze.', fs_left_done: 'Obrisano',
    fs_node: 'Čvor {n}', fs_move_nodes: 'Datoteke se vraćaju na disk jednog servera. Prvo zaustavi ostale WRM čvorove ili ostavi datoteke u spremištu: ondje ih svaki čvor može čitati.',
    sp_file_storage: 'Spremište datoteka', sp_file_storage_ok: 'snimke se spremaju', sp_file_storage_failing: 'ne radi već {a}', sp_file_storage_backlog: 'snimke koje čekaju dulje od sat vremena: {n}',
    sp_file_storage_damaged: 'oštećene datoteke: {n}', sp_file_storage_target: 'storage treba potvrditi ili zamijeniti', sp_file_storage_deletes: 'obrisane datoteke koje su još u spremištu: {n}', sp_file_storage_unknown: 'nije poznato, baza se nije mogla pročitati',
    sp_file_storage_why: 'Snimke su dokaz. Trebaju stići u spremište ubrzo nakon sesije, vratiti se nepromijenjene i nestati kad im istekne rok.',
    sp_file_storage_fix: 'Otvori Administracija → Spremište datoteka. Ondje piše razlog i što napraviti.',
    fs_min: '{n} min', fs_h: '{n} h', fs_d: '{n} dana',
  });

  let view = null, leftovers = null, poll = null;

  const span = m => m < 120 ? t('fs_min').replace('{n}', m) : m < 2880 ? t('fs_h').replace('{n}', Math.floor(m / 60)) : t('fs_d').replace('{n}', Math.floor(m / 1440));
  // The value text of the check, here and in Admin → Security. count is a number of files, or of
  // minutes while the storage fails.
  const checkValue = c => t('sp_file_storage_' + c.value).replace('{n}', c.count || 0).replace('{a}', span(c.count || 0));

  const conf = k => view.config[k] || {value: ''};
  const lock = k => conf(k).locked ? ' disabled' : '';
  const envNote = k => conf(k).locked ? `<div class="locked-note">🔒 ${esc(t('fs_env').replace('{env}', conf(k).env))}</div>` : '';
  const fill = (key, v) => t(key).replace(/\{(\w)\}/g, (m, k) => k in v ? v[k] : m);
  const button = (act, key, cls) => `<button type="button" class="${cls || 'btn-sec btn-sm'}" data-fs="${act}">${esc(t(key))}</button>`;
  const warn = html => `<div class="hint-box warn">${html}</div>`;
  const reason = text => text ? `<div class="setting-desc mono bk-wrap">${esc(text)}</div>` : '';
  const fileName = f => t('fs_kind_' + f.kind).replace('{n}', f.name);
  const on = () => conf('file_storage').value === 's3';

  function stateHTML() {
    const s = view.state, c = view.counts, out = [];
    if (view.hands_off) out.push(`<div class="hint-box">${esc(t('fs_hands_off'))}</div>`);
    if (!view.checks || !view.checks.length) {
      if (!view.hands_off) out.push(`<div class="hint-box">${esc(t('fs_local_ok'))}</div>`);
      return out.join('');
    }
    out.push('<div class="sec-checks">' + view.checks.map(k => {
      const i = secCheckInfo(k);
      return `<div class="sec-check ${esc(k.status)}"><div class="sec-ic" title="${esc(t('sec_st_' + k.status))}">${SEC_ICON[k.status]}</div><div class="grow">
        <div class="sec-ttl">${esc(i.title)} <span class="sec-val">${esc(i.value)}</span></div><div class="setting-desc">${esc(i.why)}</div></div></div>`;
    }).join('') + '</div>');
    if (view.problem) {
      out.push(warn(esc(view.problem_code ? t('fs_problem_' + view.problem_code) : view.problem) + (view.changed.length ? `<div>${esc(t('fs_changed_now'))}</div>`
        + view.changed.map(x => `<div class="mono bk-wrap">${esc(x.name)}: ${esc(x.endpoint)} / ${esc(x.bucket)}${x.prefix ? '/' + esc(x.prefix) : ''}</div>`).join('') + `<div class="bk-actions">${button('confirm', 'fs_confirm')}</div>` : '')));
    } else if (s.failing_since) {
      out.push(warn(`${s.node ? esc(t('fs_node').replace('{n}', s.node)) + ': ' : ''}${esc(t('fs_failing').replace('{t}', fmtTime(s.failing_since)))} ${s.next_try ? esc(t('fs_next').replace('{t}', fmtTime(s.next_try))) : ''}${reason(s.last_error)}<div class="bk-actions">${button('retry', 'fs_retry')}</div>`));
    } else if (on() && s.check_error) {
      out.push(warn(esc(t('fs_check_failed')) + reason(s.check_error)));
    }
    if (on() && s.deletable === 'no') out.push(warn(esc(t('fs_no_delete')) + reason(s.delete_error)));
    else if (on() && s.versioned) out.push(`<div class="setting-desc">${esc(t('fs_versioned'))}</div>`);
    if (c.deleting.failed) {
      out.push(warn(`${esc(t('fs_deleting').replace('{n}', c.deleting.failed))} ${esc(t('fs_deleting_failed'))}${reason(c.deleting.error)}<div class="bk-actions">${button('retry', 'fs_retry')}${button('giveup', 'fs_give_up')}</div>`));
    }
    return out.join('');
  }

  function formHTML() {
    const id = conf('file_storage_id').value;
    const radio = v => `<label class="check-row"><input type="radio" name="fs-mode" value="${v}" ${conf('file_storage').value === v ? 'checked' : ''}${lock('file_storage')}><span><b>${esc(t('fs_mode_' + v))}</b><br>${esc(t('fs_mode_' + v + '_d'))}</span></label>`;
    const opts = [`<option value="0">${esc(t('fs_pick'))}</option>`].concat(view.storages.map(s =>
      `<option value="${s.id}" ${String(s.id) === id ? 'selected' : ''}>${esc(s.name)} — ${esc(s.bucket)}${s.prefix ? '/' + esc(s.prefix) : ''} (${esc(s.owner)})</option>`)).join('');
    return `<form id="fs-form" class="bk-form">${radio('local')}${radio('s3')}${envNote('file_storage')}
      <div id="fs-target" ${on() ? '' : 'hidden'}>
        ${view.storages.length ? '' : warn(`${esc(t('fs_none'))} ${button('storages', 'fs_add')}`)}
        <div class="field-row">
          <div class="field"><label for="fs-storage">${esc(t('fs_storage'))}</label><select id="fs-storage"${lock('file_storage_id')}>${opts}</select><div class="setting-desc">${esc(t('fs_storage_d'))}</div>${envNote('file_storage_id')}</div>
          <div class="field"><label for="fs-prefix">${esc(t('fs_prefix'))}</label><input type="text" id="fs-prefix" maxlength="200" spellcheck="false" value="${esc(conf('file_storage_prefix').value)}"${lock('file_storage_prefix')}>
            <div class="setting-desc">${esc(t('fs_prefix_d')).replace('{f}', `<span class="mono bk-wrap">${esc(view.folder)}/</span>`)}</div>${envNote('file_storage_prefix')}</div>
        </div>
        ${warn(esc(t('fs_keep')))}
      </div>
      <div class="bk-actions"><button type="submit" id="fs-save">${esc(t('fs_save'))}</button>${on() && !view.hands_off ? button('check', 'fs_check', 'btn-sec') : ''}</div></form>`;
  }

  function filesHTML() {
    const c = view.counts, cell = x => x.stored ? `${x.stored} (${esc(fmtBytes(x.bytes))})` : '0';
    const row = (name, stored, here) => `<tr><td>${esc(t(name))}</td><td class="bk-nowrap">${stored}</td><td>${here}</td></tr>`;
    return `<div class="adm-h">${esc(t('fs_files'))}</div><div class="tbl-scroll"><table class="admin-table"><thead><tr><th>${esc(t('fs_what'))}</th><th>${esc(t('fs_in_storage'))}</th><th>${esc(t('fs_here'))}</th></tr></thead><tbody>
      ${row('fs_recordings', cell(c.recording), c.local.recordings ? `${c.local.recordings} (${esc(fmtBytes(c.local.bytes))})` : '0')}
      ${row('fs_addons', cell(c.addon), esc(t('fs_copy')))}${row('fs_drafts', cell(c.addon_draft), esc(t('fs_copy')))}</tbody></table></div>
      ${c.waiting.recordings ? `<div class="setting-desc">⏳ ${esc(fill('fs_waiting', {n: c.waiting.recordings, s: fmtBytes(c.waiting.bytes), t: fmtTime(c.waiting.oldest)}))}</div>` : ''}
      ${c.deleting.objects > c.deleting.failed ? `<div class="setting-desc">${esc(t('fs_deleting').replace('{n}', c.deleting.objects - c.deleting.failed))}</div>` : ''}`;
  }

  function moveHTML() {
    const c = view.counts, m = view.move, stored = c.recording.stored + c.addon.stored + c.addon_draft.stored;
    if (!on() && !stored && !m) return '';
    let run = '';
    if (m && m.status === 'running') {
      const pct = m.total ? Math.min(100, Math.round((m.done + m.failed + m.missing) * 100 / m.total)) : 0;
      return `<div class="adm-h">${esc(t('fs_move'))}</div><div class="hint-box">⏳ ${esc(fill('fs_move_running', {d: m.done, n: m.total, s: fmtBytes(m.bytes)}))}
        <progress class="fs-bar" max="100" value="${pct}"></progress>${view.state.failing_since ? `<div>${esc(t('fs_move_wait'))}</div>` : ''}<div class="bk-actions">${button('stop', 'fs_move_stop')}</div></div>`;
    }
    if (m) {
      run = `<div class="setting-desc">${esc(fill('fs_run_' + m.status, {t: fmtTime(m.finished_at), u: m.by, d: m.done, s: fmtBytes(m.bytes), f: m.failed}))} ${m.missing ? esc(t('fs_run_missing').replace('{n}', m.missing)) : ''}</div>`;
    }
    const up = on(), nothing = !up && !stored;
    const act = view.hands_off ? '' : !up && stored && view.nodes ? `<div class="setting-desc">${esc(t('fs_move_nodes'))}</div>` : nothing ? `<div class="setting-desc">${esc(t('fs_move_none'))}</div>` : `<div class="setting-desc">${esc(t(up ? 'fs_move_up_d' : 'fs_move_down_d'))}</div>
      <div class="bk-actions">${button(up ? 'up' : 'down', up ? 'fs_move_up' : 'fs_move_down', 'btn-sec')}</div>`;
    return `<div class="adm-h">${esc(t('fs_move'))}</div>${act}${run}`;
  }

  function listHTML(title, note, list) {
    if (!list || !list.length) return '';
    return `<div class="adm-h">${esc(t(title))}</div><div class="setting-desc">${esc(t(note))}</div><div class="tbl-scroll"><table class="admin-table"><thead><tr><th>${esc(t('fs_when'))}</th><th>${esc(t('fs_file'))}</th><th>${esc(t('fs_reason'))}</th></tr></thead><tbody>
      ${list.map(f => `<tr><td class="bk-nowrap">${esc(fmtTime(f.at))}</td><td>${esc(fileName(f))}${f.node ? ` <span class="muted-text">· ${esc(t('fs_node').replace('{n}', f.node))}</span>` : ''}</td><td class="bk-wrap">${esc(f.error)}</td></tr>`).join('')}</tbody></table></div>`;
  }

  function leftHTML() {
    if (!on() || view.hands_off) return '';
    const found = !leftovers ? '' : leftovers.count ? warn(`${esc(fill('fs_left_found', {n: leftovers.count + (leftovers.truncated ? '+' : ''), s: fmtBytes(leftovers.bytes)}))}<div class="bk-actions">${button('leftdel', 'fs_left_del')}</div>`) : `<div class="hint-box">${esc(t('fs_left_none'))}</div>`;
    return `<div class="adm-h">${esc(t('fs_left'))}</div><div class="setting-desc">${esc(t('fs_left_d'))}</div><div class="bk-actions">${button('left', 'fs_left_find', 'btn-sec')}</div>${found}`;
  }

  const shown = () => adminTab === 'filestorage' && document.getElementById('modal-admin').classList.contains('open');

  // The form is drawn once; everything else again when something changes, so that a half-filled
  // form stays.
  function renderRest() {
    const state = document.getElementById('fs-state');
    if (!state) return; // the page is being read again
    state.innerHTML = stateHTML();
    document.getElementById('fs-rest').innerHTML = filesHTML() + moveHTML() + listHTML('fs_damaged', 'fs_damaged_d', view.damaged) + listHTML('fs_problems', 'fs_problems_d', view.problems.filter(p => !view.damaged.some(d => d.kind === p.kind && d.name === p.name))) + leftHTML();
    clearTimeout(poll);
    if (busyNow()) poll = setTimeout(refresh, 2000);
  }
  const busyNow = () => (view.move && view.move.status === 'running') || view.counts.waiting.recordings > 0 || view.counts.deleting.objects > view.counts.deleting.failed;

  async function refresh() {
    if (!shown()) return;
    const res = await fetch('/api/admin/file-storage');
    if (!res.ok || !shown()) return;
    view = await res.json();
    renderRest();
  }

  function render() {
    const body = document.getElementById('admin-body');
    if (!body || !shown()) return;
    body.innerHTML = `<div class="bk-page"><div class="adm-h bk-head">${esc(t('fs_state'))} ${button('help', 'fs_help')}</div><div id="fs-state"></div>
      <div class="adm-h">${esc(t('fs_settings'))}</div>${formHTML()}<div id="fs-rest"></div></div>`;
    body.firstElementChild.addEventListener('click', onClick);
    const form = document.getElementById('fs-form');
    form.addEventListener('submit', save);
    form.addEventListener('change', e => { if (e.target.name === 'fs-mode') document.getElementById('fs-target').hidden = e.target.value !== 's3'; });
    renderRest();
  }

  async function call(method, path, body) {
    const o = {method};
    if (body) { o.headers = {'Content-Type': 'application/json'}; o.body = JSON.stringify(body); }
    const res = await fetch('/api/admin/file-storage' + path, o);
    if (!res.ok) { showToast(await apiError(res), 'error', 8000); return null; }
    return res.json();
  }

  async function busy(b, text, work) {
    const old = b.textContent;
    b.disabled = true;
    b.textContent = text;
    try { await work(); } finally { b.disabled = false; b.textContent = old; }
  }

  async function save(ev) {
    ev.preventDefault();
    const mode = document.querySelector('input[name="fs-mode"]:checked');
    const values = {file_storage: mode ? mode.value : 'local', file_storage_id: document.getElementById('fs-storage').value, file_storage_prefix: document.getElementById('fs-prefix').value};
    for (const k of Object.keys(values)) if (conf(k).locked) delete values[k];
    await busy(document.getElementById('fs-save'), t(values.file_storage === 'local' ? 'fs_save' : 'fs_saving'), async () => {
      const v = await call('PUT', '', values);
      if (!v || !shown()) return;
      view = v;
      leftovers = null;
      showToast(t('fs_saved'), 'success');
      render();
    });
  }

  // act sends one request and draws the new state.
  async function act(b, text, done, method, path, body) {
    await busy(b, text || b.textContent, async () => {
      const v = await call(method, path, body);
      if (!v || !shown()) return;
      view = v;
      if (done) showToast(t(done), 'success');
      renderRest();
    });
  }

  async function onClick(ev) {
    const b = ev.target.closest('[data-fs]');
    if (!b) return;
    switch (b.dataset.fs) {
      case 'help': openHelp('file-storage'); break;
      case 'storages': closeModal('modal-admin'); openStorages(); break;
      case 'check': await act(b, t('fs_checking'), 'fs_checked', 'POST', '/check'); break;
      case 'retry': await act(b, t('fs_retrying'), '', 'POST', '/retry'); setTimeout(refresh, 3000); break;
      case 'confirm': if (await uiConfirm(t('fs_confirm_q'), {okText: t('fs_confirm')})) await act(b, '', 'fs_confirmed', 'POST', '/confirm'); break;
      case 'giveup': if (await uiConfirm(t('fs_give_up_q'), {okText: t('fs_give_up'), danger: true})) await act(b, '', '', 'DELETE', '/failed-deletes'); break;
      case 'up': case 'down': await act(b, '', 'fs_move_started', 'POST', '/move', {direction: b.dataset.fs}); break;
      case 'stop': await act(b, '', '', 'DELETE', '/move'); break;
      case 'left': await busy(b, t('fs_left_looking'), async () => {
        const v = await call('GET', '/leftovers');
        if (v && shown()) { leftovers = v; renderRest(); }
      }); break;
      case 'leftdel':
        if (!(await uiConfirm(t('fs_left_q').replace('{n}', leftovers.count), {okText: t('fs_left_del'), danger: true}))) return;
        await act(b, '', 'fs_left_done', 'DELETE', '/leftovers');
        leftovers = null;
        if (shown()) renderRest();
    }
  }

  async function adminFileStorage() {
    leftovers = null;
    const body = document.getElementById('admin-body');
    const res = await fetch('/api/admin/file-storage');
    if (!shown()) return;
    if (!res.ok) { body.innerHTML = `<div class="fm-error">${esc(await apiError(res))}</div>`; return; }
    view = await res.json();
    render();
  }

  window.adminFileStorage = adminFileStorage;
  window.wrmFileStorage = {checkValue};
})();
