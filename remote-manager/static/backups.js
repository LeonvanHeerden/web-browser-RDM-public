/* Copyright 2026 vedranius and WRM contributors
   SPDX-License-Identifier: Apache-2.0 */

// Admin → Backups (v14.49.0): encrypted, immutable copies of the WRM database in an
// S3-compatible storage. The page never offers to create the private key: it must not touch
// this server, so the help article shows age-keygen instead.
(function () {
  'use strict';
  Object.assign(LANGS.en, {
    adm_backups: 'Backups',
    adin_backups: 'Encrypted copies of the WRM database in an S3 storage. Even someone who takes over this server can neither read nor delete them.',
    ne_backup_failed: 'A WRM backup or restore test failed',
    stg_act_src_backup: 'WRM backup',
    bk_setup: 'How to set this up', bk_state: 'State', bk_settings: 'Settings',
    bk_enabled: 'Protected backups', bk_enabled_d: 'WRM copies its database on the schedule below, encrypts the copy and stores it with S3 Object Lock.',
    bk_storage: 'Storage', bk_storage_d: 'An S3 storage of an administrator. The bucket needs versioning and Object Lock, and its key should only be allowed to write.',
    bk_storage_pick: 'Choose a storage…', bk_storage_none: 'No administrator has an S3 storage yet.', bk_storage_add: 'Open Storages',
    bk_prefix: 'Folder', bk_prefix_d: 'This installation writes to {f}.',
    bk_recipients: 'Public keys (age1…)', bk_recipients_d: 'Made with age-keygen on another computer. Only the matching private key opens the backups, so keep it offline and never enter it here. One key per line; any of them can restore.',
    bk_interval: 'Every (minutes)', bk_interval_d: 'One copy at this interval, and the first of each day is the daily one.',
    bk_lock: 'Locked for (days)', bk_lock_d: 'Until then nobody can delete a copy, not even the owner of the storage account.',
    bk_estimate: 'At the current size about {s} will be stored at a time.',
    bk_key: 'Include the encryption key', bk_key_d: 'The key that decrypts the stored passwords and keys.',
    bk_key_off: 'Off: keep a copy of the key somewhere else. A restore needs both that key and the age private key.',
    bk_key_off_ks: 'Off: the backup holds only the wrapped key. A restore needs the age private key and access to the key store. If the key in the key store is ever deleted, nobody can read the stored passwords in the backups.',
    bk_key_on: 'On: the age private key alone restores everything, so whoever gets it can read every stored password.',
    bk_save: 'Save and check the storage', bk_saving: 'Saving and checking the storage…', bk_saved: 'Saved', bk_check: 'Check the storage', bk_checking: 'Checking…', bk_run: 'Back up now', bk_started: 'The backup has started',
    bk_running: 'A backup is running…', bk_env: 'Set by {env}',
    bk_runs: 'Last backups', bk_none: 'No backup yet.', bk_when: 'Time', bk_kind: 'Type', bk_result: 'Result', bk_size: 'Size', bk_until: 'Locked until', bk_object: 'Object',
    bk_kind_interval: 'scheduled', bk_kind_daily: 'daily', bk_kind_manual: 'manual', bk_ok: 'stored', bk_failed: 'failed',
    bk_test: 'Restore test', bk_test_d: 'A backup counts only once it has been restored. Run this on a separate computer that holds the private key, never on the WRM server. It restores into a temporary folder, checks everything and deletes the copy again.',
    bk_restore_d: 'A real restore, with WRM stopped:', bk_copy: 'Copy', bk_copied: 'Copied',
    bk_report_d: 'The test computer can send its result here, so WRM warns when no test succeeded for 35 days. It needs a token that is good for nothing else.',
    bk_token_new: 'Create a report token', bk_token_replace: 'Replace the token', bk_token_del: 'Revoke', bk_token_q: 'Replace the report token? The test computer needs the new one.', bk_token_del_q: 'Revoke the report token? The test computer can no longer report.',
    bk_token_set: 'Token created {t} by {u}.', bk_token_once: 'Copy the token now, it is shown only once.', bk_token_send: 'Send the result:',
    bk_tests: 'Last restore tests', bk_tests_none: 'No restore test reported yet.', bk_backup_of: 'Backup from', bk_test_ok: 'restored', bk_test_partial: 'Audit entries were not checked: the encryption key was not available.',
    bk_age_day: 'less than a day ago', bk_age_min: '{n} min ago', bk_age_h: '{n} h ago', bk_age_d: '{n} days ago',
    sp_backup_missing: 'Backup of WRM', sp_backup_missing_off: 'off', sp_backup_missing_none: 'none yet', sp_backup_missing_ok: 'last one {a}', sp_backup_missing_stale: 'last one {a}', sp_backup_missing_unknown: 'not known, the database could not be read',
    sp_backup_missing_why: 'Without a fresh copy outside this server, a broken disk or ransomware takes every connection, user and setting with it.',
    sp_backup_missing_fix: 'Turn on protected backups in Admin → Backups, or look there for the error of the last run.',
    sp_backup_deletable: 'Backups cannot be deleted from here', sp_backup_deletable_no: 'the storage key may only write', sp_backup_deletable_yes: 'the storage key can delete', sp_backup_deletable_marker: 'the storage key can hide backups', sp_backup_deletable_unknown: 'not known',
    sp_backup_deletable_why: 'Whoever takes over WRM also has its storage key. If that key can delete or hide objects, the backups can go first.',
    sp_backup_deletable_fix: 'Give WRM a key that may only write (s3:PutObject, s3:PutObjectRetention and s3:GetBucketObjectLockConfiguration), then check the storage again in Admin → Backups.',
    sp_backup_no_lock: 'Backups are immutable', sp_backup_no_lock_yes: 'Object Lock is on', sp_backup_no_lock_no: 'the bucket has no Object Lock', sp_backup_no_lock_unknown: 'not known',
    sp_backup_no_lock_why: 'Object Lock in compliance mode keeps a backup until its date, whoever asks to delete it.',
    sp_backup_no_lock_fix: 'Use a bucket created with Object Lock and versioning, and let the key read that setting (s3:GetBucketObjectLockConfiguration).',
    sp_backup_overwrite: 'Old backups cannot get a newer version', sp_backup_overwrite_refused: 'the storage refuses it', sp_backup_overwrite_avoided: 'WRM never does it, but its storage key could', sp_backup_overwrite_possible: 'this storage cannot prevent it', sp_backup_overwrite_unknown: 'not known',
    sp_backup_overwrite_why: 'Object Lock keeps the old version, but a newer one on the same path hides it. Whoever takes over WRM could so slip in a false backup with an old date.',
    sp_backup_overwrite_fix: 'If the storage supports it, refuse writes without If-None-Match in the policy (Disaster recovery, section 3). In any case, after an incident choose a backup by the time at which the storage wrote it, and take the oldest version of a path.',
    sp_restore_test_stale: 'Restore test', sp_restore_test_stale_none: 'none reported', sp_restore_test_stale_ok: 'last one {a}', sp_restore_test_stale_stale: 'no recent success',
    sp_restore_test_stale_why: 'Only a restore proves that the file is complete and that the private key still exists.',
    sp_restore_test_stale_fix: 'Run wrm -restore-test on a separate computer with a backup of the last 35 days and send its report (Admin → Backups).',
  });
  Object.assign(LANGS.hr, {
    adm_backups: 'Backupovi',
    adin_backups: 'Šifrirane kopije WRM baze u S3 storageu. Ni netko tko preuzme ovaj poslužitelj ne može ih ni pročitati ni obrisati.',
    ne_backup_failed: 'WRM backup ili probno vraćanje nije uspjelo',
    stg_act_src_backup: 'WRM backup',
    bk_setup: 'Kako ovo postaviti', bk_state: 'Stanje', bk_settings: 'Postavke',
    bk_enabled: 'Zaštićeni backupovi', bk_enabled_d: 'WRM prema rasporedu ispod kopira svoju bazu, šifrira kopiju i sprema je uz S3 Object Lock.',
    bk_storage: 'Storage', bk_storage_d: 'S3 storage nekog administratora. Bucket treba verzioniranje i Object Lock, a njegov ključ smije samo pisati.',
    bk_storage_pick: 'Odaberi storage…', bk_storage_none: 'Nijedan administrator još nema S3 storage.', bk_storage_add: 'Otvori Storages',
    bk_prefix: 'Mapa', bk_prefix_d: 'Ova instalacija piše u {f}.',
    bk_recipients: 'Javni ključevi (age1…)', bk_recipients_d: 'Napravljeni naredbom age-keygen na drugom računalu. Backupove otvara samo pripadni privatni ključ, zato ga čuvaj offline i nikad ga ne upisuj ovdje. Jedan ključ po retku; svaki od njih može vratiti backup.',
    bk_interval: 'Svakih (minuta)', bk_interval_d: 'Jedna kopija u tom razmaku, a prva u danu je dnevna.',
    bk_lock: 'Zaključano (dana)', bk_lock_d: 'Do tada kopiju ne može obrisati nitko, pa ni vlasnik računa kod pružatelja storagea.',
    bk_estimate: 'Uz trenutnu veličinu istovremeno će biti spremljeno oko {s}.',
    bk_key: 'Uključi ključ za šifriranje', bk_key_d: 'Ključ koji dešifrira spremljene lozinke i ključeve.',
    bk_key_off: 'Isključeno: kopiju tog ključa čuvaj na drugom mjestu. Za vraćanje trebaju i taj ključ i age privatni ključ.',
    bk_key_off_ks: 'Isključeno: backup sadrži samo omotani ključ. Za vraćanje trebaju age privatni ključ i pristup spremištu ključeva. Ako se ključ u spremištu ikad obriše, spremljene lozinke iz backupa više nitko ne može pročitati.',
    bk_key_on: 'Uključeno: sam age privatni ključ vraća sve, pa onaj tko dođe do njega može pročitati svaku spremljenu lozinku.',
    bk_save: 'Spremi i provjeri storage', bk_saving: 'Spremam i provjeravam storage…', bk_saved: 'Spremljeno', bk_check: 'Provjeri storage', bk_checking: 'Provjeravam…', bk_run: 'Napravi backup sada', bk_started: 'Backup je pokrenut',
    bk_running: 'Backup je u tijeku…', bk_env: 'Postavlja {env}',
    bk_runs: 'Zadnji backupovi', bk_none: 'Još nema backupa.', bk_when: 'Vrijeme', bk_kind: 'Vrsta', bk_result: 'Rezultat', bk_size: 'Veličina', bk_until: 'Zaključano do', bk_object: 'Objekt',
    bk_kind_interval: 'po rasporedu', bk_kind_daily: 'dnevni', bk_kind_manual: 'ručni', bk_ok: 'spremljen', bk_failed: 'neuspješan',
    bk_test: 'Probno vraćanje', bk_test_d: 'Backup vrijedi tek kad je jednom vraćen. Ovo pokreni na zasebnom računalu koje čuva privatni ključ, nikad na WRM poslužitelju. Vraća u privremenu mapu, sve provjeri i zatim obriše kopiju.',
    bk_restore_d: 'Pravo vraćanje, dok je WRM zaustavljen:', bk_copy: 'Kopiraj', bk_copied: 'Kopirano',
    bk_report_d: 'Računalo za probu može ovamo poslati rezultat, pa WRM upozori kad 35 dana nema uspješne probe. Za to treba token koji ne služi ni za što drugo.',
    bk_token_new: 'Napravi token za izvještaje', bk_token_replace: 'Zamijeni token', bk_token_del: 'Opozovi', bk_token_q: 'Zamijeniti token za izvještaje? Računalo za probu treba novi.', bk_token_del_q: 'Opozvati token za izvještaje? Računalo za probu više neće moći javljati rezultat.',
    bk_token_set: 'Token je napravljen {t}, napravio/la: {u}.', bk_token_once: 'Kopiraj token odmah, prikazuje se samo jednom.', bk_token_send: 'Slanje rezultata:',
    bk_tests: 'Zadnja probna vraćanja', bk_tests_none: 'Još nema prijavljenog probnog vraćanja.', bk_backup_of: 'Backup od', bk_test_ok: 'vraćen', bk_test_partial: 'Zapisi revizije nisu provjereni: ključ za šifriranje nije bio dostupan.',
    bk_age_day: 'prije manje od jednog dana', bk_age_min: 'prije {n} min', bk_age_h: 'prije {n} h', bk_age_d: 'prije {n} dana',
    sp_backup_missing: 'Backup WRM-a', sp_backup_missing_off: 'isključen', sp_backup_missing_none: 'još ga nema', sp_backup_missing_ok: 'zadnji {a}', sp_backup_missing_stale: 'zadnji {a}', sp_backup_missing_unknown: 'nije poznato, baza se nije mogla pročitati',
    sp_backup_missing_why: 'Bez svježe kopije izvan ovog poslužitelja kvar diska ili ransomware odnosi sve veze, korisnike i postavke.',
    sp_backup_missing_fix: 'Uključi zaštićene backupove u Administracija → Backupovi ili ondje pogledaj grešku zadnjeg pokušaja.',
    sp_backup_deletable: 'Backupovi se odavde ne mogu obrisati', sp_backup_deletable_no: 'ključ storagea smije samo pisati', sp_backup_deletable_yes: 'ključ storagea može brisati', sp_backup_deletable_marker: 'ključ storagea može sakriti backupove', sp_backup_deletable_unknown: 'nije poznato',
    sp_backup_deletable_why: 'Tko preuzme WRM, ima i njegov ključ storagea. Ako taj ključ može brisati ili sakriti objekte, backupovi mogu nestati prvi.',
    sp_backup_deletable_fix: 'Daj WRM-u ključ koji smije samo pisati (s3:PutObject, s3:PutObjectRetention i s3:GetBucketObjectLockConfiguration), pa ponovno provjeri storage u Administracija → Backupovi.',
    sp_backup_no_lock: 'Backupovi su nepromjenjivi', sp_backup_no_lock_yes: 'Object Lock je uključen', sp_backup_no_lock_no: 'bucket nema Object Lock', sp_backup_no_lock_unknown: 'nije poznato',
    sp_backup_no_lock_why: 'Object Lock u načinu compliance čuva backup do zadanog datuma, tko god tražio brisanje.',
    sp_backup_no_lock_fix: 'Koristi bucket napravljen s Object Lockom i verzioniranjem, a ključu dopusti čitanje te postavke (s3:GetBucketObjectLockConfiguration).',
    sp_backup_overwrite: 'Stari backup ne može dobiti noviju verziju', sp_backup_overwrite_refused: 'storage to odbija', sp_backup_overwrite_avoided: 'WRM to nikad ne radi, ali njegov ključ storagea bi mogao', sp_backup_overwrite_possible: 'ovaj storage to ne može spriječiti', sp_backup_overwrite_unknown: 'nije poznato',
    sp_backup_overwrite_why: 'Object Lock čuva staru verziju, ali je novija na istoj putanji sakrije. Tko preuzme WRM, mogao bi tako podmetnuti lažni backup sa starim datumom.',
    sp_backup_overwrite_fix: 'Ako storage to podržava, u pravilima pristupa odbij upis bez zaglavlja If-None-Match (Disaster recovery, odjeljak 3). U svakom slučaju nakon incidenta biraj backup prema vremenu kad ga je storage zapisao i uzmi najstariju verziju putanje.',
    sp_restore_test_stale: 'Probno vraćanje', sp_restore_test_stale_none: 'nije prijavljeno', sp_restore_test_stale_ok: 'zadnje {a}', sp_restore_test_stale_stale: 'nema nedavnog uspješnog',
    sp_restore_test_stale_why: 'Samo vraćanje dokazuje da je datoteka cijela i da privatni ključ još postoji.',
    sp_restore_test_stale_fix: 'Na zasebnom računalu pokreni wrm -restore-test s backupom iz zadnjih 35 dana i pošalji izvještaj (Administracija → Backupovi).',
  });

  let view = null, token = null, poll = null;

  function age(minutes) {
    if (minutes < 120) return t('bk_age_min').replace('{n}', Math.max(1, minutes));
    if (minutes < 2880) return t('bk_age_h').replace('{n}', Math.floor(minutes / 60));
    return t('bk_age_d').replace('{n}', Math.floor(minutes / 1440));
  }
  // The value text of a backup check, here and in Admin → Security.
  function checkValue(c) {
    const n = c.count || 0; // minutes, for the restore test days
    const ago = c.id !== 'restore_test_stale' ? age(n) : n ? age(n * 1440) : t('bk_age_day');
    return t('sp_' + c.id + '_' + c.value).replace('{a}', ago);
  }

  const conf = k => view.config[k] || {value: ''};
  const lock = k => conf(k).locked ? ' disabled' : '';
  const envNote = k => conf(k).locked ? `<div class="locked-note">🔒 ${esc(t('bk_env').replace('{env}', conf(k).env))}</div>` : '';
  const field = (k, control, extra) => `<div class="field"><label for="${k.replace(/_/g, '-')}">${esc(t(LABEL[k]))}</label>${control}<div class="setting-desc">${esc(t(LABEL[k] + '_d'))}${extra || ''}</div>${envNote(k)}</div>`;
  const LABEL = {backup_enabled: 'bk_enabled', backup_storage_id: 'bk_storage', backup_prefix: 'bk_prefix', backup_recipients: 'bk_recipients',
    backup_interval_minutes: 'bk_interval', backup_lock_days: 'bk_lock', backup_include_key: 'bk_key'};

  const keyNote = on => t(on ? 'bk_key_on' : view.key_store ? 'bk_key_off_ks' : 'bk_key_off');

  function checksHTML() {
    return view.checks.map(c => {
      const i = secCheckInfo(c);
      return `<div class="sec-check ${esc(c.status)}"><div class="sec-ic" title="${esc(t('sec_st_' + c.status))}">${SEC_ICON[c.status]}</div><div class="grow">
        <div class="sec-ttl">${esc(i.title)} <span class="sec-val">${esc(i.value)}</span></div>
        <div class="setting-desc">${esc(i.why)}</div>${i.fix ? `<div class="sec-fix">${esc(i.fix)}</div>` : ''}${targetError(c)}</div></div>`;
    }).join('');
  }
  function targetError(c) {
    const e = c.value !== 'unknown' ? '' : c.id === 'backup_deletable' ? view.target.delete_error : c.id === 'backup_no_lock' ? view.target.lock_error : '';
    return e ? `<div class="setting-desc mono bk-wrap">${esc(e)}</div>` : '';
  }

  function formHTML() {
    const id = conf('backup_storage_id').value;
    const opts = [`<option value="0">${esc(t('bk_storage_pick'))}</option>`].concat(view.storages.map(s =>
      `<option value="${s.id}" ${String(s.id) === id ? 'selected' : ''}>${esc(s.name)} — ${esc(s.bucket)}${s.prefix ? '/' + esc(s.prefix) : ''} (${esc(s.owner)})</option>`)).join('');
    const none = view.storages.length ? '' : `<div class="hint-box warn">${esc(t('bk_storage_none'))} <button type="button" class="btn-sec btn-sm" data-bk="storages">${esc(t('bk_storage_add'))}</button></div>`;
    const includeKey = conf('backup_include_key').value === '1';
    const num = k => `<input type="number" id="${k.replace(/_/g, '-')}" min="${conf(k).min}" max="${conf(k).max}" value="${esc(conf(k).value)}"${lock(k)}>`;
    return `<form id="bk-form" class="bk-form">
      <label class="check-row"><input type="checkbox" id="backup-enabled" ${conf('backup_enabled').value === '1' ? 'checked' : ''}${lock('backup_enabled')}><span><b>${esc(t('bk_enabled'))}</b><br>${esc(t('bk_enabled_d'))}</span></label>${envNote('backup_enabled')}
      ${none}
      <div class="field-row">
        ${field('backup_storage_id', `<select id="backup-storage-id"${lock('backup_storage_id')}>${opts}</select>`)}
        ${field('backup_prefix', `<input type="text" id="backup-prefix" maxlength="200" spellcheck="false" value="${esc(conf('backup_prefix').value)}"${lock('backup_prefix')}>`).replace('{f}', `<span class="mono bk-wrap">${esc(view.folder)}/</span>`)}
      </div>
      ${field('backup_recipients', `<textarea id="backup-recipients" class="mono" rows="3" spellcheck="false" autocomplete="off" placeholder="age1…"${lock('backup_recipients')}>${esc(conf('backup_recipients').value.split(',').join('\n'))}</textarea>`)}
      <div class="field-row">
        ${field('backup_interval_minutes', num('backup_interval_minutes'))}
        ${field('backup_lock_days', num('backup_lock_days'), view.estimate_bytes ? ' ' + esc(t('bk_estimate').replace('{s}', fmtBytes(view.estimate_bytes))) : '')}
      </div>
      <label class="check-row"><input type="checkbox" id="backup-include-key" ${includeKey ? 'checked' : ''}${lock('backup_include_key')}><span><b>${esc(t('bk_key'))}</b><br>${esc(t('bk_key_d'))} <span id="bk-key-note">${esc(keyNote(includeKey))}</span></span></label>${envNote('backup_include_key')}
      <div class="bk-actions"><button type="submit" id="bk-save">${esc(t('bk_save'))}</button>
        <button type="button" class="btn-sec" data-bk="check" ${id === '0' ? 'disabled' : ''}>${esc(t('bk_check'))}</button></div>
    </form>`;
  }

  function runsHTML() {
    const rows = view.runs.map(r => `<tr><td class="bk-nowrap">${esc(fmtTime(r.started_at))}</td><td>${esc(t('bk_kind_' + r.kind))}</td>
      <td><span class="pill ${r.status === 'ok' ? 'ok' : 'bad'}">${esc(t(r.status === 'ok' ? 'bk_ok' : 'bk_failed'))}</span>${r.error ? `<div class="sub bk-wrap">${esc(r.error)}</div>` : ''}</td>
      <td class="bk-nowrap">${r.status === 'ok' ? esc(fmtBytes(r.size)) : '–'}</td><td class="bk-nowrap">${esc(fmtTime(r.retain_until))}</td><td class="mono bk-object">${esc(r.status === 'ok' ? r.object_key : '–')}</td></tr>`).join('');
    return `<div class="adm-h bk-head">${esc(t('bk_runs'))} <button type="button" class="btn-sec btn-sm" data-bk="run" ${view.running || conf('backup_enabled').value !== '1' ? 'disabled' : ''}>${esc(t('bk_run'))}</button></div>
      ${view.running ? `<div class="hint-box">⏳ ${esc(t('bk_running'))}</div>` : ''}
      ${rows ? `<div class="tbl-scroll"><table class="admin-table"><thead><tr><th>${esc(t('bk_when'))}</th><th>${esc(t('bk_kind'))}</th><th>${esc(t('bk_result'))}</th><th>${esc(t('bk_size'))}</th><th>${esc(t('bk_until'))}</th><th>${esc(t('bk_object'))}</th></tr></thead><tbody>${rows}</tbody></table></div>` : `<div class="muted-text">${esc(t('bk_none'))}</div>`}`;
  }

  const command = text => `<div class="bk-cmd"><code>${esc(text)}</code><button type="button" class="btn-sec btn-sm" data-bk="copy">${esc(t('bk_copy'))}</button></div>`;

  function testHTML() {
    const r = view.report;
    const rows = view.tests.map(x => `<tr><td class="bk-nowrap">${esc(fmtTime(x.tested_at))}</td><td class="bk-nowrap">${esc(fmtTime(x.backup_at))}</td>
      <td><span class="pill ${x.ok ? 'ok' : 'bad'}">${esc(t(x.ok ? 'bk_test_ok' : 'bk_failed'))}</span>${x.error ? `<div class="sub bk-wrap">${esc(x.error)}</div>` : ''}${x.ok && (x.checks || {}).audit_entries === 'not_checked' ? `<div class="sub">${esc(t('bk_test_partial'))}</div>` : ''}</td><td class="mono">${esc(x.ip)}</td></tr>`).join('');
    return `<div class="adm-h">${esc(t('bk_test'))}</div>
      <div class="setting-desc">${esc(t('bk_test_d'))}</div>
      ${command('wrm -restore-test BACKUP.wrmbak.age -age-identity identity.txt > report.json')}
      <div class="setting-desc">${esc(t('bk_restore_d'))}</div>
      ${command('wrm -restore BACKUP.wrmbak.age -age-identity identity.txt -data-dir DIR')}
      <div class="setting-desc">${esc(t('bk_report_d'))} ${r.set ? esc(t('bk_token_set').replace('{t}', fmtTime(r.created_at)).replace('{u}', r.created_by)) : ''}</div>
      ${token ? `<div class="hint-box warn">${esc(t('bk_token_once'))}</div>${command(token.token)}<div class="setting-desc">${esc(t('bk_token_send'))}</div>${command('curl -fsS -H "Authorization: Bearer $WRM_REPORT_TOKEN" --data-binary @report.json ' + token.url)}` : ''}
      <div class="bk-actions"><button type="button" class="btn-sec btn-sm" data-bk="token">${esc(t(r.set ? 'bk_token_replace' : 'bk_token_new'))}</button>
        ${r.set ? `<button type="button" class="btn-sec btn-sm" data-bk="revoke">${esc(t('bk_token_del'))}</button>` : ''}</div>
      <div class="adm-h">${esc(t('bk_tests'))}</div>
      ${rows ? `<div class="tbl-scroll"><table class="admin-table"><thead><tr><th>${esc(t('bk_when'))}</th><th>${esc(t('bk_backup_of'))}</th><th>${esc(t('bk_result'))}</th><th>IP</th></tr></thead><tbody>${rows}</tbody></table></div>` : `<div class="muted-text">${esc(t('bk_tests_none'))}</div>`}`;
  }

  const shown = () => adminTab === 'backups' && document.getElementById('modal-admin').classList.contains('open');

  // put draws one part of the page, when the page is still there after an answer.
  function put(id, html) {
    const el = document.getElementById(id);
    if (el) el.innerHTML = html;
  }

  function render() {
    const body = document.getElementById('admin-body');
    if (!body || !shown()) return;
    body.innerHTML = `<div class="bk-page"><div id="bk-safety"></div>
      <div class="adm-h bk-head">${esc(t('bk_state'))} <button type="button" class="btn-sec btn-sm" data-bk="help">${esc(t('bk_setup'))}</button></div>
      <div class="sec-checks" id="bk-checks">${checksHTML()}</div>
      <div class="adm-h">${esc(t('bk_settings'))}</div>${formHTML()}
      <div id="bk-runs">${runsHTML()}</div><div id="bk-test">${testHTML()}</div></div>`;
    const page = body.firstElementChild;
    page.addEventListener('click', onClick);
    wrmSafety.mount(document.getElementById('bk-safety'));
    document.getElementById('bk-form').addEventListener('submit', save);
    document.getElementById('backup-include-key').addEventListener('change', e => {
      document.getElementById('bk-key-note').textContent = keyNote(e.target.checked);
    });
    watch();
  }

  // While a backup runs only its own parts are redrawn, so a half-filled form stays.
  function watch() {
    clearTimeout(poll);
    if (!view.running) return;
    poll = setTimeout(async () => {
      if (!shown()) return;
      const res = await fetch('/api/admin/backups');
      if (!res.ok || !shown()) return;
      view = await res.json();
      put('bk-runs', runsHTML());
      put('bk-checks', checksHTML());
      watch();
    }, 1500);
  }

  async function call(method, path, body) {
    const o = {method};
    if (body) { o.headers = {'Content-Type': 'application/json'}; o.body = JSON.stringify(body); }
    const res = await fetch('/api/admin/backups' + path, o);
    if (!res.ok) { showToast(await apiError(res), 'error', 8000); return null; }
    return res.json();
  }

  async function busy(button, text, work) {
    const old = button.textContent;
    button.disabled = true;
    button.textContent = text;
    try { await work(); } finally { button.disabled = false; button.textContent = old; }
  }

  async function save(ev) {
    ev.preventDefault();
    const val = id => document.getElementById(id);
    const values = {backup_enabled: val('backup-enabled').checked ? '1' : '0', backup_storage_id: val('backup-storage-id').value, backup_prefix: val('backup-prefix').value,
      backup_recipients: val('backup-recipients').value, backup_interval_minutes: val('backup-interval-minutes').value,
      backup_lock_days: val('backup-lock-days').value, backup_include_key: val('backup-include-key').checked ? '1' : '0'};
    for (const k of Object.keys(values)) if (conf(k).locked) delete values[k];
    await busy(val('bk-save'), t('bk_saving'), async () => {
      const v = await call('PUT', '', values);
      if (!v) return;
      view = v;
      showToast(t('bk_saved'), 'success');
      render();
    });
  }

  async function onClick(ev) {
    const b = ev.target.closest('[data-bk]');
    if (!b) return;
    switch (b.dataset.bk) {
      case 'help': openHelp('backups'); break;
      case 'storages': closeModal('modal-admin'); openStorages(); break;
      case 'copy': copyText(b.previousElementSibling.textContent, true); showToast(t('bk_copied'), 'success', 1500); break;
      case 'check': await busy(b, t('bk_checking'), async () => {
        const v = await call('POST', '/check');
        if (!v) return;
        view = v;
        put('bk-checks', checksHTML());
      }); break;
      case 'run': if (await call('POST', '/run')) {
        showToast(t('bk_started'), 'info');
        view.running = true;
        put('bk-runs', runsHTML());
        watch();
      } break;
      case 'token': {
        if (view.report.set && !(await uiConfirm(t('bk_token_q'), {okText: t('bk_token_replace')}))) return;
        const made = await call('POST', '/report-token');
        if (made) { token = made; await reloadTest(); }
        break;
      }
      case 'revoke':
        if (!(await uiConfirm(t('bk_token_del_q'), {okText: t('bk_token_del'), danger: true}))) return;
        if (await call('DELETE', '/report-token')) { token = null; await reloadTest(); }
    }
  }

  async function reloadTest() {
    const v = await call('GET', '');
    if (!v || !shown()) return;
    view = v;
    put('bk-test', testHTML());
  }

  async function adminBackups() {
    token = null; // shown once: gone when the page is opened again
    const body = document.getElementById('admin-body');
    const res = await fetch('/api/admin/backups');
    if (!shown()) return;
    if (!res.ok) { body.innerHTML = `<div class="fm-error">${esc(await apiError(res))}</div>`; return; }
    view = await res.json();
    render();
  }

  window.adminBackups = adminBackups;
  window.wrmBackups = {checkValue};
})();
