/* Copyright 2026 vedranius and WRM contributors
   SPDX-License-Identifier: Apache-2.0 */

// Storages: S3-compatible object storage as a section of its own (docs/rfcs/0008).
// Loaded on demand by openStorages() in index.html; uses its helpers (t, esc, showToast).
'use strict';

Object.assign(LANGS.en, {
  stg_search_ph: 'Search this folder…', stg_sort: 'Sort',
  stg_sort_name: 'Name', stg_sort_size: 'Size', stg_sort_date: 'Date', stg_sort_asc: 'Ascending', stg_sort_desc: 'Descending',
  stg_col_sort: 'Sort by this column (again: reverse)', stg_col_drag: 'Drag to change the width', stg_col_drag_fit: 'Drag to change the width, double-click to fit the longest name',
  stg_select_all: 'Select all', stg_total: 'Objects: {n} · Folders: {m} · {size}', stg_loading_n: 'Loaded: {n} objects…',
  stg_act_title: 'S3 activity', stg_act_toggle: 'Show or hide the S3 requests WRM sends',
  stg_act_hide: 'Hide the activity panel (the 📡 button shows it again)',
  stg_act_none: 'No request to this storage yet.', stg_act_since: 'Counted since {t} (WRM start or first request).',
  stg_act_today: 'today', stg_act_total: 'total', stg_act_free: 'free', stg_act_billed: 'billed',
  stg_act_not_listed: 'no request fee in the price list', stg_act_unknown: 'unknown',
  stg_act_cost: 'Requests counted here: about {c} {cur} in total, {d} today (before free allowances; storage and egress are billed separately).',
  stg_act_src_user: 'you', stg_act_src_background: 'background check', stg_act_src_chain: 'chain', stg_act_src_ai: 'AI connection', stg_act_src_check: 'connection check',
  stg_act_sources: 'Source', stg_act_checked: 'checked {d}',
  stg_provider: 'Provider',
  stg_pricing_title: 'What this provider bills for the requests WRM sends',
  stg_all_shown: 'all objects in this folder are shown', stg_filtered: 'Showing {x} of {y} objects',
  stg_no_match: 'No objects match the search.', stg_delete_selected: 'Delete selected ({n})',
  stg_delete_selected_q: 'Delete {n} selected objects? This cannot be undone.', stg_deleted_some: 'Deleted {n} objects.',
  stg_load_more: 'Load more', stg_partial: 'Showing {n} objects; the folder has more — press Load more.',
  stg_copy_path: 'Copy path', stg_copied: 'Copied.',
  stg_title: 'Storages', stg_add: 'Add storage', stg_none: 'No storages yet. Add an S3-compatible endpoint (Hetzner, DigitalOcean, AWS, MinIO).',
  stg_name: 'Name', stg_endpoint: 'Endpoint', stg_region: 'Region', stg_bucket: 'Bucket', stg_prefix: 'Prefix (folder inside the bucket)',
  stg_access: 'Access key', stg_secret: 'Secret key', stg_secret_keep: 'Leave empty to keep the current key',
  stg_pathstyle: 'Path-style addressing (Hetzner, DigitalOcean, MinIO)', stg_sse: 'Server-side encryption', stg_sse_none: 'None',
  stg_ca: 'TLS certificate fingerprint (only for a self-signed endpoint)', stg_write: 'Allow editing files', stg_allow_upload: 'Allow adding new files',
  stg_delete: 'Allow deleting files', stg_delete_hint: 'Deleting is permanent and asks for a confirmation.',
  stg_test: 'Test connection', stg_testing: 'Testing…', stg_test_ok: 'The bucket answered.', stg_test_writeonly: 'The bucket answered. This key may only write, which is right for backups; the files cannot be listed here.', stg_save: 'Save', stg_cancel: 'Cancel', stg_edit: 'Edit',
  stg_delete_storage: 'Remove storage', stg_storage_removed: 'Storage removed. The files in the bucket stay.', stg_delete_storage_q: 'Remove the storage {name}? The files in the bucket stay where they are.',
  stg_empty_bucket: 'This folder is empty.', stg_upload: 'Upload', stg_new_folder: 'New folder', stg_folder_name: 'Folder name',
  stg_delete_dir: 'Delete the empty folder', stg_new_name: 'New name', stg_rename: 'Rename', stg_download: 'Download', stg_delete_file: 'Delete', stg_delete_file_q: 'Delete {key}? This cannot be undone.',
  stg_edit_file: 'Edit', stg_play: 'Play', stg_saved: 'Saved', stg_conflict: 'The file changed in the meantime. Reload it, or overwrite anyway.',
  stg_reload: 'Reload', stg_overwrite: 'Overwrite', stg_too_big: 'This file is too large for the editor; download it instead.',
  stg_binary: 'This file is not text and cannot be edited here.', stg_json_format: 'Format JSON', stg_json_check: 'Check JSON',
  stg_json_ok: 'The JSON is valid.', stg_json_bad: 'JSON error: {e}', stg_subs_check: 'Check timings', stg_subs_shift: 'Shift by', stg_subs_renumber: 'Renumber',
  stg_subs_ms: 'ms', stg_subs_ok: 'Timings look consistent.', stg_subs_bad: '{n} timing problem(s).', stg_subs_shifted: 'Timings shifted by {n} ms.',
  stg_no_preview: 'No preview for this type; download it instead.', stg_readonly: 'Read only', stg_play_unsupported: 'The browser cannot play this video codec; download it instead.',
  stg_loading: 'Loading…', stg_failed: 'The storage request failed.', stg_storage: 'Storage', stg_files: 'Files',
  stg_upload_done: 'Uploaded.', stg_deleted: 'Deleted.', stg_moved: 'Renamed.',
  stg_provider_hetzner: 'Hetzner Object Storage', stg_provider_do: 'DigitalOcean Spaces', stg_provider_aws: 'Amazon S3', stg_provider_minio: 'MinIO',
});
Object.assign(LANGS.hr, {
  stg_search_ph: 'Pretraži ovu mapu…', stg_sort: 'Sortiraj',
  stg_sort_name: 'Naziv', stg_sort_size: 'Veličina', stg_sort_date: 'Datum', stg_sort_asc: 'Uzlazno', stg_sort_desc: 'Silazno',
  stg_col_sort: 'Sortiraj po ovom stupcu (ponovno: obrnuto)', stg_col_drag: 'Povuci za promjenu širine', stg_col_drag_fit: 'Povuci za promjenu širine, dvoklik za širinu najduljeg naziva',
  stg_select_all: 'Odaberi sve', stg_total: 'Objekti: {n} · Mape: {m} · {size}', stg_loading_n: 'Učitano: {n} objekata…',
  stg_act_title: 'S3 aktivnost', stg_act_toggle: 'Prikaži ili sakrij S3 zahtjeve koje WRM šalje',
  stg_act_hide: 'Sakrij panel aktivnosti (gumb 📡 ga ponovno prikazuje)',
  stg_act_none: 'Još nema zahtjeva prema ovom storageu.', stg_act_since: 'Broji se od {t} (pokretanje WRM-a ili prvi zahtjev).',
  stg_act_today: 'danas', stg_act_total: 'ukupno', stg_act_free: 'besplatno', stg_act_billed: 'naplaćuje se',
  stg_act_not_listed: 'u cjeniku nema naknade po zahtjevu', stg_act_unknown: 'nepoznato',
  stg_act_cost: 'Ovdje izbrojani zahtjevi: oko {c} {cur} ukupno, {d} danas (prije besplatnih kvota; prostor i promet naplaćuju se posebno).',
  stg_act_src_user: 'vi', stg_act_src_background: 'provjera u pozadini', stg_act_src_chain: 'lanac', stg_act_src_ai: 'AI veza', stg_act_src_check: 'provjera veze',
  stg_act_sources: 'Izvor', stg_act_checked: 'provjereno {d}',
  stg_provider: 'Provider',
  stg_pricing_title: 'Što ovaj provider naplaćuje za zahtjeve koje WRM šalje',
  stg_all_shown: 'prikazani su svi objekti ove mape', stg_filtered: 'Prikazano {x} od {y} objekata',
  stg_no_match: 'Nijedan objekt ne odgovara pretrazi.', stg_delete_selected: 'Obriši odabrano ({n})',
  stg_delete_selected_q: 'Obrisati {n} odabranih objekata? To se ne može poništiti.', stg_deleted_some: 'Obrisano {n} objekata.',
  stg_load_more: 'Učitaj još', stg_partial: 'Prikazano {n}; mapa ima još — pritisnite Učitaj još.',
  stg_copy_path: 'Kopiraj putanju', stg_copied: 'Kopirano.',
  stg_title: 'Storage', stg_add: 'Dodaj storage', stg_none: 'Nema storagea. Dodajte S3-kompatibilni endpoint (Hetzner, DigitalOcean, AWS, MinIO).',
  stg_name: 'Naziv', stg_endpoint: 'Endpoint', stg_region: 'Regija', stg_bucket: 'Bucket', stg_prefix: 'Prefiks (mapa unutar bucketa)',
  stg_access: 'Access key', stg_secret: 'Secret key', stg_secret_keep: 'Ostavite prazno da ostane postojeći ključ',
  stg_pathstyle: 'Path-style adresiranje (Hetzner, DigitalOcean, MinIO)', stg_sse: 'Šifriranje na strani poslužitelja', stg_sse_none: 'Bez',
  stg_ca: 'Fingerprint TLS certifikata (samo za self-signed endpoint)', stg_write: 'Dopusti uređivanje datoteka', stg_allow_upload: 'Dopusti dodavanje novih datoteka',
  stg_delete: 'Dopusti brisanje datoteka', stg_delete_hint: 'Brisanje je trajno i traži potvrdu.',
  stg_test: 'Testiraj vezu', stg_testing: 'Testiram…', stg_test_ok: 'Bucket je odgovorio.', stg_test_writeonly: 'Bucket je odgovorio. Ovaj ključ smije samo pisati, što je ispravno za backupove; datoteke se ovdje ne mogu ispisati.', stg_save: 'Spremi', stg_cancel: 'Odustani', stg_edit: 'Uredi',
  stg_delete_storage: 'Ukloni storage', stg_storage_removed: 'Storage je uklonjen. Datoteke u bucketu ostaju.', stg_delete_storage_q: 'Ukloniti storage {name}? Datoteke u bucketu ostaju gdje jesu.',
  stg_empty_bucket: 'Ova mapa je prazna.', stg_upload: 'Pošalji', stg_new_folder: 'Nova mapa', stg_folder_name: 'Naziv mape',
  stg_delete_dir: 'Obriši praznu mapu', stg_new_name: 'Novi naziv', stg_rename: 'Preimenuj', stg_download: 'Preuzmi', stg_delete_file: 'Obriši', stg_delete_file_q: 'Obrisati {key}? To se ne može poništiti.',
  stg_edit_file: 'Uredi', stg_play: 'Pusti', stg_saved: 'Spremljeno', stg_conflict: 'Datoteka je u međuvremenu promijenjena. Učitajte ponovno ili svejedno prepišite.',
  stg_reload: 'Učitaj ponovno', stg_overwrite: 'Prepiši', stg_too_big: 'Datoteka je prevelika za editor; preuzmite je.',
  stg_binary: 'Ovo nije tekstualna datoteka i ne može se ovdje uređivati.', stg_json_format: 'Formatiraj JSON', stg_json_check: 'Provjeri JSON',
  stg_json_ok: 'JSON je ispravan.', stg_json_bad: 'JSON greška: {e}', stg_subs_check: 'Provjeri vremena', stg_subs_shift: 'Pomakni za', stg_subs_renumber: 'Renumeriraj',
  stg_subs_ms: 'ms', stg_subs_ok: 'Vremena izgledaju ispravno.', stg_subs_bad: '{n} problem(a) s vremenima.', stg_subs_shifted: 'Vremena pomaknuta za {n} ms.',
  stg_no_preview: 'Nema pregleda za ovaj tip; preuzmite datoteku.', stg_readonly: 'Samo čitanje', stg_play_unsupported: 'Browser ne može pustiti ovaj video kodek; preuzmite datoteku.',
  stg_loading: 'Učitavam…', stg_failed: 'Zahtjev prema storageu nije uspio.', stg_storage: 'Storage', stg_files: 'Datoteke',
  stg_upload_done: 'Poslano.', stg_deleted: 'Obrisano.', stg_moved: 'Preimenovano.',
  stg_provider_hetzner: 'Hetzner Object Storage', stg_provider_do: 'DigitalOcean Spaces', stg_provider_aws: 'Amazon S3', stg_provider_minio: 'MinIO',
});

(function () {
  const state = { list: [], current: null, prefix: '', entries: [], prefixes: [], next: '', loading: false, more: false, loadToken: 0, pages: 0, filter: '', sort: 'name', dir: 1, selected: new Set(), totalBytes: 0, complete: true, editor: null, styleAdded: false };
  const VIDEO_EXT = ['.mp4', '.webm', '.m4v', '.mov', '.ogv'];
  const TEXT_EXT = ['.json', '.txt', '.md', '.yaml', '.yml', '.xml', '.ini', '.conf', '.cfg', '.env', '.sh', '.go', '.py', '.js', '.ts', '.css', '.html', '.srt', '.vtt', '.ass', '.ssa', '.log', '.csv'];
  const IMAGE_EXT = ['.png', '.jpg', '.jpeg', '.gif', '.webp', '.bmp', '.avif'];

  const $ = (sel) => document.querySelector(sel);
  const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; };
  const ext = (k) => { const i = k.lastIndexOf('.'); return i < 0 ? '' : k.slice(i).toLowerCase(); };
  const fmt = (s, v) => s.replace(/\{(\w+)\}/g, (_, k) => (v[k] != null ? String(v[k]) : ''));

  function css() {
    if (state.styleAdded) return;
    state.styleAdded = true;
    const s = document.createElement('style');
    s.textContent = `
.stg-wrap { display:flex; width:min(1180px,calc(96vw / var(--uiz, 1))); height:calc(86vh / var(--uiz, 1)); padding:0; overflow:hidden; }
.stg-side { width:var(--stg-side,250px); min-width:160px; flex:none; border-right:1px solid var(--border2); display:flex; flex-direction:column; }
.stg-side-head { padding:14px 14px 8px; display:flex; align-items:center; justify-content:space-between; gap:8px; }
.stg-side-head h3 { margin:0; font-size:14px; }
.stg-list { flex:1; overflow:auto; padding:6px; }
.stg-item { position:relative; padding:9px 52px 9px 10px; border-radius:8px; cursor:pointer; border:1px solid transparent; margin-bottom:4px; }
.stg-edit { position:absolute; right:5px; top:8px; border:0; background:transparent; color:var(--text3); cursor:pointer; padding:2px 4px; font-size:12px; border-radius:4px; }
.stg-edit:hover { background:var(--bg4); color:var(--text); }
.stg-del { right:27px; }
.stg-item:hover { background:var(--bg3); }
.stg-item.sel { background:var(--bg3); border-color:var(--accent); }
.stg-item .n { font-size:12.5px; font-weight:600; }
.stg-item .m { font-size:10.5px; color:var(--text3); margin-top:2px; }
.stg-dot { display:inline-block; width:7px; height:7px; border-radius:50%; background:var(--text3); margin-right:7px; vertical-align:middle; opacity:.5; }
.stg-dot.ok { background:#3fb950; opacity:1; }
.stg-dot.bad { background:#f85149; opacity:1; }
.stg-main { flex:1; display:flex; flex-direction:column; min-width:0; }
.stg-head { padding:10px 14px; border-bottom:1px solid var(--border2); display:flex; align-items:center; gap:10px; flex-wrap:wrap; }
.stg-crumbs { font-size:12px; color:var(--text2); flex:1; min-width:120px; }
.stg-crumbs a { color:var(--accent); cursor:pointer; text-decoration:none; }
.stg-crumbs span { color:var(--text3); }
.stg-tools { display:flex; align-items:center; gap:8px; padding:7px 14px; border-bottom:1px solid var(--border2); flex-wrap:wrap; }
.stg-tools input[type=search] { flex:1; min-width:150px; max-width:320px; }
.stg-tools select { width:auto; }
.stg-all { display:flex; align-items:center; gap:5px; font-size:11px; color:var(--text2); white-space:nowrap; }
.stg-count { font-size:10.5px; color:var(--text3); margin-left:auto; }
.stg-more { padding:8px 14px 12px; text-align:center; }
.stg-row input[type=checkbox] { margin:0; flex:none; }
.stg-rows { flex:1; overflow:auto; padding:6px 10px; }
.stg-row { display:flex; align-items:center; gap:10px; padding:7px 8px; border-radius:6px; font-size:12.5px; }
.stg-row:hover { background:var(--bg3); }
.stg-row .k { flex:1; min-width:0; overflow:hidden; text-overflow:ellipsis; white-space:nowrap; }
.stg-row .s { color:var(--text3); font-size:11px; width:var(--stg-size,80px); flex:none; text-align:right; }
.stg-row .d { color:var(--text3); font-size:11px; width:var(--stg-date,150px); flex:none; }
.stg-row button { padding:2px 7px; font-size:11px; }
.stg-empty { padding:30px 14px; text-align:center; color:var(--text3); font-size:12px; }
.stg-editor { position:absolute; inset:0; background:var(--bg2); display:flex; flex-direction:column; z-index:5; }
.stg-editor-head { padding:10px 14px; border-bottom:1px solid var(--border2); display:flex; gap:8px; align-items:center; flex-wrap:wrap; }
.stg-editor textarea { flex:1; width:100%; border:0; border-radius:0; font-family:var(--font-mono); font-size:12px; resize:none; padding:12px 14px; background:var(--bg1); color:var(--text); }
.stg-editor-foot { padding:8px 14px; border-top:1px solid var(--border2); display:flex; gap:8px; align-items:center; font-size:11px; color:var(--text3); }
.stg-player { position:absolute; inset:0; background:#000; display:flex; align-items:center; justify-content:center; z-index:5; }
.stg-player video { max-width:100%; max-height:100%; }
.stg-player .close { position:absolute; top:8px; right:10px; }
.stg-modal { position:relative; }
.stg-badge { font-size:10px; padding:1px 6px; border-radius:10px; background:var(--bg3); color:var(--text2); margin-left:4px; }
.stg-form { width:min(620px,calc(94vw / var(--uiz, 1))); max-height:calc(86vh / var(--uiz, 1)); overflow:auto; }
.stg-form .row2 { display:flex; gap:10px; }
.stg-form .row2 .field { flex:1; }
.stg-hintx { font-size:10.5px; color:var(--text3); margin-top:3px; }
.stg-act { width:var(--stg-act,300px); min-width:200px; flex:none; border-left:1px solid var(--border2); display:flex; flex-direction:column; font-size:11px; }
.stg-act.off, .stg-act.off + .stg-split, .stg-split-act:has(+ .stg-act.off) { display:none; }
.stg-split { flex:none; width:5px; margin:0 -2px; cursor:col-resize; position:relative; z-index:3; touch-action:none; }
.stg-split:hover, .stg-split.drag { background:var(--accent); opacity:.5; }
.stg-hdr { position:sticky; top:-6px; z-index:2; background:var(--bg2); color:var(--text3); font-size:11px; font-weight:600; border-bottom:1px solid var(--border2); border-radius:0; padding-top:5px; padding-bottom:5px; }
.stg-hdr:hover { background:var(--bg2); }
.stg-row.stg-hdr > div { position:relative; cursor:pointer; user-select:none; overflow:visible; }
.stg-row .acts { display:flex; gap:10px; flex:none; justify-content:flex-end; }
.stg-hdr > div:hover { color:var(--text); }
.stg-hdr > div.on { color:var(--accent); }
.stg-row .cb { width:13px; flex:none; cursor:default; }
.stg-hdr .acts { cursor:default; }
.stg-rz { position:absolute; top:-5px; bottom:-5px; right:-7px; width:9px; cursor:col-resize; touch-action:none; z-index:1; }
.stg-rz::after { content:''; position:absolute; top:3px; bottom:3px; left:4px; border-left:1px solid var(--border2); }
.stg-rz:hover::after, .stg-rz.drag::after { border-left:2px solid var(--accent); }
.stg-wrap.named .stg-row { width:max-content; min-width:100%; }
.stg-wrap.named .stg-row .k { flex:none; width:var(--stg-name); }
.stg-act-head { padding:10px 12px; border-bottom:1px solid var(--border2); display:flex; align-items:center; gap:6px; }
.stg-act-head b { flex:1; font-size:12.5px; }
.stg-act-sum { padding:8px 12px; border-bottom:1px solid var(--border2); line-height:1.45; color:var(--text2); max-height:48%; overflow:auto; }
.stg-act-sum table { width:100%; border-collapse:collapse; margin:6px 0; }
.stg-act-sum td { padding:2px 3px; border-bottom:1px solid var(--border2); }
.stg-act-sum td.n { text-align:right; font-variant-numeric:tabular-nums; }
.stg-act-sum .free { color:#3fb950; } .stg-act-sum .paid { color:#d29922; }
.stg-act-sum a { color:var(--accent); word-break:break-all; }
.stg-act-list { flex:1; overflow:auto; padding:4px 0; font-family:var(--font-mono); font-size:10.5px; }
.stg-act-row { padding:3px 12px; border-bottom:1px solid var(--border2); }
.stg-act-row .op { font-weight:600; color:var(--text); }
.stg-act-row .k { color:var(--text3); word-break:break-all; }
.stg-act-row.bad .op { color:#f85149; }
.stg-act-row.fresh { background:var(--bg3); }
.stg-price { border:1px solid var(--border2); border-radius:8px; padding:8px 10px; font-size:11px; line-height:1.45; margin:6px 0 10px; background:var(--bg3); }
.stg-price b { display:block; margin-bottom:3px; }
.stg-price a { color:var(--accent); word-break:break-all; }
@media (max-width:900px) { .stg-act { width:240px; min-width:200px; } }
@media (max-width:640px) {
  .stg-wrap { flex-direction:column; height:calc(92vh / var(--uiz, 1)); }
  .stg-side { width:auto; min-width:0; max-height:calc(32vh / var(--uiz, 1)); border-right:0; border-bottom:1px solid var(--border2); }
  .stg-act { width:auto; max-height:calc(30vh / var(--uiz, 1)); border-left:0; border-top:1px solid var(--border2); }
  .stg-row { flex-wrap:wrap; gap:6px; }
  .stg-row .k { flex:1 1 100%; }
  .stg-row .d { display:none; }
  .stg-split, .stg-hdr { display:none; }
  .stg-side, .stg-act { width:auto; }
}
`;
    document.head.appendChild(s);
  }

  function api(method, path, body, raw) {
    const opts = { method, headers: { 'X-WRM-Request': '1' }, credentials: 'same-origin' };
    if (body !== undefined && body !== null) {
      if (raw) { opts.body = body; opts.headers['Content-Type'] = raw; }
      else { opts.body = JSON.stringify(body); opts.headers['Content-Type'] = 'application/json'; }
    }
    return fetch(path, opts).then(async (res) => {
      const text = await res.text();
      let data = null;
      try { data = text ? JSON.parse(text) : null; } catch (_) { data = null; }
      if (!res.ok) {
        const msg = (data && data.error) || t('stg_failed');
        const err = new Error(msg); err.status = res.status; throw err;
      }
      return data;
    });
  }

  function overlay() { return document.getElementById('stg-overlay'); }

  let providerList = null;
  function providers() {
    if (providerList) return Promise.resolve(providerList);
    return api('GET', '/api/storages/providers').then((r) => { providerList = (r && r.providers) || []; return providerList; });
  }

  // Column and panel widths (drag the header borders and the panel edges), kept in this browser.
  const COLS_KEY = 'wrm_stg_cols';
  let cols = {};
  try { cols = JSON.parse(localStorage.getItem(COLS_KEY) || '{}') || {}; } catch (e) { cols = {}; }
  const COL_MIN = { name: 120, size: 50, date: 80, side: 160, act: 200 };
  function applyCols() {
    const w = document.querySelector('.stg-wrap');
    if (!w) return;
    for (const c of ['name', 'size', 'date', 'side', 'act']) {
      if (cols[c]) w.style.setProperty('--stg-' + c, cols[c] + 'px'); else w.style.removeProperty('--stg-' + c);
    }
    w.classList.toggle('named', !!cols.name);
  }
  function saveCols() { try { localStorage.setItem(COLS_KEY, JSON.stringify(cols)); } catch (e) { /* storage unavailable */ } }
  // drag: pointer on handle h changes column c from its current width; sign -1 for a panel on the right
  function dragWidth(h, c, current, sign) {
    h.onpointerdown = (e) => {
      e.preventDefault(); e.stopPropagation();
      const x0 = e.clientX, w0 = current();
      h.setPointerCapture(e.pointerId);
      h.classList.add('drag');
      h.onpointermove = (ev) => {
        cols[c] = Math.round(Math.max(COL_MIN[c], Math.min(c === 'name' ? 3000 : 900, w0 + sign * (ev.clientX - x0))));
        applyCols();
      };
      h.onpointerup = () => { h.onpointermove = h.onpointerup = null; h.classList.remove('drag'); saveCols(); };
    };
  }
  // double-click on the name border: as wide as the longest name shown
  function fitName() {
    let max = 0;
    document.querySelectorAll('#stg-rows .stg-row:not(.stg-hdr) .k').forEach((k) => {
      const prev = k.style.width; k.style.width = 'max-content'; max = Math.max(max, k.offsetWidth); k.style.width = prev;
    });
    if (max) { cols.name = Math.max(COL_MIN.name, Math.min(3000, max + 10)); applyCols(); saveCols(); }
  }
  function headerRow() {
    const row = el('div', 'stg-row stg-hdr');
    if (can('delete')) row.appendChild(el('div', 'cb', ''));
    const sortBy = (key) => {
      if (state.sort === key) state.dir = -state.dir; else { state.sort = key; state.dir = 1; }
      const sel = $('#stg-sort'); if (sel) sel.value = state.sort;
      const dirBtn = $('#stg-dir'); if (dirBtn) { dirBtn.textContent = state.dir > 0 ? '↑' : '↓'; dirBtn.title = state.dir > 0 ? t('stg_sort_asc') : t('stg_sort_desc'); }
      renderBrowser();
    };
    const arrow = (key) => (state.sort === key ? (state.dir > 0 ? ' ▲' : ' ▼') : '');
    const cell = (cls, key, label, col) => {
      const d = el('div', cls + (state.sort === key ? ' on' : ''), label + arrow(key));
      d.title = t('stg_col_sort');
      d.onclick = () => sortBy(key);
      const h = el('span', 'stg-rz');
      h.title = col === 'name' ? t('stg_col_drag_fit') : t('stg_col_drag');
      h.onclick = (e) => e.stopPropagation();
      dragWidth(h, col, () => d.getBoundingClientRect().width, 1);
      if (col === 'name') h.ondblclick = (e) => { e.stopPropagation(); fitName(); };
      d.appendChild(h);
      row.appendChild(d);
    };
    cell('k', 'name', t('stg_sort_name'), 'name');
    cell('s', 'size', t('stg_sort_size'), 'size');
    cell('d', 'date', t('stg_sort_date'), 'date');
    row.appendChild(el('div', 'acts', ''));
    return row;
  }

  function shell() {
    let ov = overlay();
    if (ov) return ov;
    ov = el('div', 'modal-overlay');
    ov.id = 'stg-overlay';
    ov.innerHTML = `<div class="modal stg-wrap stg-modal">
      <div class="stg-side"><div class="stg-side-head"><h3>${esc(t('stg_title'))}</h3>
        <button class="btn-sec btn-sm" id="stg-add">＋ ${esc(t('stg_add'))}</button></div>
        <div class="stg-list" id="stg-list"></div></div>
      <div class="stg-split" data-col="side" title="${esc(t('stg_col_drag'))}"></div>
      <div class="stg-main"><div class="stg-head">
          <div class="stg-crumbs" id="stg-crumbs"></div>
          <button class="btn-sec btn-sm" id="stg-upload" style="display:none;">⬆ ${esc(t('stg_upload'))}</button>
          <button class="btn-sec btn-sm" id="stg-newdir" style="display:none;">＋ ${esc(t('stg_new_folder'))}</button>
          <button class="btn-sec btn-sm" id="stg-edit" style="display:none;">✎ ${esc(t('stg_edit'))}</button>
          <button class="btn-sec btn-sm" id="stg-act-toggle" title="${esc(t('stg_act_toggle'))}" aria-label="${esc(t('stg_act_toggle'))}">📡</button>
          <button class="btn-sec btn-sm" id="stg-refresh">↻</button>
          <button class="btn-sec btn-sm" id="stg-close">✕</button>
        </div>
        <div class="stg-tools">
          <input id="stg-search" type="search" placeholder="${esc(t('stg_search_ph'))}" autocomplete="off">
          <select id="stg-sort" title="${esc(t('stg_sort'))}">
            <option value="name">${esc(t('stg_sort_name'))}</option>
            <option value="size">${esc(t('stg_sort_size'))}</option>
            <option value="date">${esc(t('stg_sort_date'))}</option>
          </select>
          <button class="btn-sec btn-sm" id="stg-dir" title="${esc(t('stg_sort_asc'))}">↑</button>
          <label class="stg-all"><input type="checkbox" id="stg-all"> ${esc(t('stg_select_all'))}</label>
          <button class="btn-sec btn-sm danger" id="stg-bulk-del" style="display:none;"></button>
          <span class="stg-count" id="stg-count"></span>
        </div>
        <div class="stg-rows" id="stg-rows"></div>
        <div class="stg-more" id="stg-more" style="display:none;"><button class="btn-sec btn-sm" id="stg-more-btn">${esc(t('stg_load_more'))}</button></div>
        <div class="stg-empty" id="stg-hint" style="display:none;"></div>
      </div>
      <div class="stg-split stg-split-act" data-col="act" title="${esc(t('stg_col_drag'))}"></div>
      <div class="stg-act" id="stg-act"><div class="stg-act-head"><b>📡 ${esc(t('stg_act_title'))}</b>
        <button class="btn-sec btn-sm" id="stg-act-hide" title="${esc(t('stg_act_hide'))}" aria-label="${esc(t('stg_act_hide'))}">✕</button></div>
        <div class="stg-act-sum" id="stg-act-sum"></div><div class="stg-act-list" id="stg-act-list"></div></div></div>`;
    document.body.appendChild(ov);
    applyCols();
    ov.querySelectorAll('.stg-split').forEach((h) => {
      const c = h.dataset.col, panel = ov.querySelector(c === 'side' ? '.stg-side' : '.stg-act');
      dragWidth(h, c, () => panel.getBoundingClientRect().width, c === 'side' ? 1 : -1);
    });
    ov.addEventListener('mousedown', (e) => { if (e.target === ov) wrmDrafts.leave(ov, close); });
    ov.querySelector('#stg-close').onclick = close;
    ov.querySelector('#stg-add').onclick = () => editStorage(null);
    ov.querySelector('#stg-act-toggle').onclick = () => setActivityShown(!activityShown());
    ov.querySelector('#stg-act-hide').onclick = () => setActivityShown(false);
    applyActivityShown();
    ov.querySelector('#stg-edit').onclick = () => state.current && editStorage(state.current);
    ov.querySelector('#stg-refresh').onclick = () => loadPrefix(state.prefix);
    ov.querySelector('#stg-upload').onclick = uploadFile;
    ov.querySelector('#stg-newdir').onclick = newFolder;
    ov.querySelector('#stg-search').oninput = (e) => { state.filter = e.target.value; renderBrowser(); };
    ov.querySelector('#stg-sort').onchange = (e) => { state.sort = e.target.value; renderBrowser(); };
    const dirBtn = ov.querySelector('#stg-dir');
    dirBtn.onclick = () => { state.dir = -state.dir; dirBtn.textContent = state.dir > 0 ? '↑' : '↓'; dirBtn.title = state.dir > 0 ? t('stg_sort_asc') : t('stg_sort_desc'); renderBrowser(); };
    ov.querySelector('#stg-all').onchange = (e) => {
      const { files } = visibleLists();
      files.forEach((o) => { if (e.target.checked) state.selected.add(o.key); else state.selected.delete(o.key); });
      renderBrowser();
    };
    ov.querySelector('#stg-bulk-del').onclick = deleteSelected;
    ov.querySelector('#stg-more-btn').onclick = loadMore;
    return ov;
  }

  function open() {
    css();
    shell().classList.add('open');
    loadList();
  }

  function close() {
    const ov = overlay();
    if (ov) ov.classList.remove('open');
  }

  function loadList() {
    api('GET', '/api/storages').then((list) => {
      state.list = list || [];
      // After an edit the open storage gets its new settings (permissions, prefix) from the list.
      if (state.current) {
        const fresh = state.list.find((x) => x.id === state.current.id);
        if (!fresh) state.current = null;
        else if (fresh.updated_at !== state.current.updated_at) { selectStorage(fresh.id); return; }
        else state.current = fresh;
      }
      renderList();
      if (state.list.length && !state.current) selectStorage(state.list[0].id);
      else if (!state.list.length) { state.current = null; renderBrowser(); }
    }).catch((e) => showToast(e.message, 'error'));
  }

  function renderList() {
    const box = $('#stg-list');
    if (!box) return;
    box.textContent = '';
    if (!state.list.length) {
      box.appendChild(el('div', 'stg-empty', t('stg_none')));
      return;
    }
    state.list.forEach((s) => {
      const item = el('div', 'stg-item' + (state.current && state.current.id === s.id ? ' sel' : ''));
      const n = el('div', 'n');
      const dot = el('span', 'stg-dot' + (s.status_ok === true ? ' ok' : s.status_ok === false ? ' bad' : ''));
      dot.title = s.status_ok === false ? (s.status_err || t('stg_failed')) : (s.status_at || '');
      n.appendChild(dot); n.appendChild(document.createTextNode(s.name));
      // WRM_FILE_STORAGE_ID and WRM_BACKUP_STORAGE_ID name an administrator's storage by its number.
      const no = currentUser && currentUser.is_admin ? `#${s.id} · ` : '';
      const m = el('div', 'm', `${no}${s.bucket}${s.prefix ? '/' + s.prefix : ''}`);
      if (no) m.title = t('stg_number_t').replace('{n}', s.id);
      item.appendChild(n); item.appendChild(m);
      item.onclick = () => selectStorage(s.id);
      const ed = el('button', 'stg-edit', '✎');
      ed.title = t('stg_edit');
      ed.setAttribute('aria-label', t('stg_edit') + ' ' + s.name);
      ed.onclick = (e) => { e.stopPropagation(); editStorage(s); };
      item.appendChild(ed);
      const rm = el('button', 'stg-edit stg-del', '🗑');
      rm.title = t('stg_delete_storage');
      rm.setAttribute('aria-label', t('stg_delete_storage') + ' ' + s.name);
      rm.onclick = (e) => { e.stopPropagation(); deleteStorage(s); };
      item.appendChild(rm);
      box.appendChild(item);
    });
  }

  function selectStorage(id) {
    state.current = state.list.find((x) => x.id === id) || null;
    state.prefix = '';
    state.act = null;
    renderList();
    loadActivity();
    loadPrefix('');
  }

  // ─── S3 activity: every request WRM sends to the open storage, live ──────────────────────
  // Shown by default; the 📡 button hides it, and the choice is remembered in this browser.
  function activityShown() { try { return localStorage.getItem('wrm.storages.activity') !== '0'; } catch (_) { return true; } }
  function setActivityShown(on) {
    try { localStorage.setItem('wrm.storages.activity', on ? '1' : '0'); } catch (_) { /* private mode */ }
    applyActivityShown();
  }
  function applyActivityShown() {
    const box = $('#stg-act'), btn = $('#stg-act-toggle');
    const on = activityShown();
    if (box) box.classList.toggle('off', !on);
    if (btn) { btn.className = (on ? 'btn-pri' : 'btn-sec') + ' btn-sm'; btn.setAttribute('aria-pressed', on ? 'true' : 'false'); }
  }

  function loadActivity() {
    const s = state.current;
    renderActivity();
    if (!s) return;
    api('GET', `/api/storages/${s.id}/activity`).then((v) => {
      if (!state.current || state.current.id !== s.id) return;
      const early = state.act && state.act.ops ? state.act.ops : [];
      state.act = v;
      // requests that arrived live before the snapshot are already in it; keep only newer ones
      const seen = new Set((v.ops || []).map((o) => o.at + o.op));
      state.act.counts = state.act.counts || {};
      early.forEach((o) => {
        if (seen.has(o.at + o.op)) return;
        state.act.ops.push(o);
        // the snapshot was taken before this request, so its counters do not include it yet
        bumpCount(state.act.counts, o.op);
      });
      renderActivity();
    }).catch(() => {});
  }

  // A live request from the server (WebSocket): added to the list and the counts.
  // Operation names WRM records (storage_activity.go s3OpName); anything else is not counted.
  const S3_OPS = ['HeadBucket', 'ListObjects', 'ListObjectsV2', 'GetObject', 'HeadObject', 'PutObject', 'CopyObject', 'DeleteObject', 'GetObjectLockConfiguration'];
  function bumpCount(counts, op) {
    const k = S3_OPS.find((x) => x === op);
    if (!k) return;
    const c = Object.prototype.hasOwnProperty.call(counts, k) ? counts[k] : { total: 0, today: 0 };
    c.total++; c.today++;
    counts[k] = c;
  }

  function liveOp(m) {
    const s = state.current;
    if (!s || !m || m.storage_id !== s.id || !m.op) return;
    if (!state.act) state.act = { ops: [], counts: {}, pending: true };
    const a = state.act;
    a.ops = (a.ops || []).concat([m.op]).slice(-300);
    if (!a.pending) {
      a.counts = a.counts || {};
      bumpCount(a.counts, m.op.op);
    }
    a.fresh = m.op.at;
    if (!state.actRaf) state.actRaf = requestAnimationFrame(() => { state.actRaf = 0; renderActivity(); });
  }

  function srcLabel(src) {
    const retry = / \(retry\)$/.test(src || '');
    const base = (src || 'user').replace(/ \(retry\)$/, '');
    const k = 'stg_act_src_' + base;
    return (LANGS.en[k] ? t(k) : base) + (retry ? ' ↻' : '');
  }

  function money(v) { return !v ? '0' : (v < 0.01 ? v.toFixed(6) : v.toFixed(4)); }
  function uiLang() { return (typeof currentLang !== 'undefined' && currentLang === 'hr') ? 'hr' : 'en'; }

  function renderActivity() {
    const sum = $('#stg-act-sum'), list = $('#stg-act-list');
    if (!sum || !list) return;
    sum.textContent = ''; list.textContent = '';
    const a = state.act;
    if (!state.current || !a || a.pending) return;
    const p = a.pricing || {};
    const lang = uiLang();
    sum.appendChild(el('b', '', p.name || ''));
    sum.appendChild(el('div', '', (p.summary && (p.summary[lang] || p.summary.en)) || ''));
    const tbl = el('table');
    const head = el('tr');
    ['', t('stg_act_today'), t('stg_act_total'), ''].forEach((h, i) => head.appendChild(el('td', i ? 'n' : '', h)));
    tbl.appendChild(head);
    const counts = a.counts || {};
    const rows = (a.estimate && a.estimate.rows) || [];
    let costT = 0, costD = 0;
    rows.forEach((r) => {
      const c = counts[r.op] || { total: 0, today: 0 };
      const tr = el('tr');
      tr.appendChild(el('td', '', r.op));
      tr.appendChild(el('td', 'n', String(c.today || 0)));
      tr.appendChild(el('td', 'n', String(c.total || 0)));
      let txt, cls;
      if (r.billed === true) { txt = t('stg_act_billed'); cls = 'paid'; }
      else if (r.billed === false) { txt = r.note === 'not_listed' ? t('stg_act_not_listed') : t('stg_act_free'); cls = 'free'; }
      else { txt = t('stg_act_unknown'); cls = ''; }
      if (r.price_per_request) { costT += r.price_per_request * (c.total || 0); costD += r.price_per_request * (c.today || 0); }
      tr.appendChild(el('td', cls, txt));
      tbl.appendChild(tr);
    });
    sum.appendChild(tbl);
    if (p.billed === 'yes') sum.appendChild(el('div', '', fmt(t('stg_act_cost'), { c: money(costT), d: money(costD), cur: p.currency || '' })));
    if (a.since) sum.appendChild(el('div', '', fmt(t('stg_act_since'), { t: new Date(a.since).toLocaleString() })));
    (p.sources || []).forEach((u) => {
      const d = el('div'); d.appendChild(document.createTextNode(t('stg_act_sources') + ': '));
      const link = el('a', '', u); link.href = u; link.target = '_blank'; link.rel = 'noopener noreferrer';
      d.appendChild(link); sum.appendChild(d);
    });
    if (p.checked) sum.appendChild(el('div', '', fmt(t('stg_act_checked'), { d: p.checked })));
    const ops = (a.ops || []).slice().reverse();
    if (!ops.length) { list.appendChild(el('div', 'stg-act-row', t('stg_act_none'))); return; }
    ops.forEach((o) => {
      const bad = !!o.error || o.status >= 400;
      const row = el('div', 'stg-act-row' + (bad ? ' bad' : '') + (o.at === a.fresh ? ' fresh' : ''));
      row.appendChild(el('span', '', new Date(o.at).toLocaleTimeString() + ' '));
      row.appendChild(el('span', 'op', o.op));
      row.appendChild(el('span', '', ` ${o.error ? o.error : o.status} · ${o.ms} ms · ${srcLabel(o.source)}`));
      if (o.key) row.appendChild(el('div', 'k', o.key));
      list.appendChild(row);
    });
  }

  function can(cap) {
    const s = state.current;
    if (!s) return false;
    if (cap === 'read') return true;
    if (cap === 'write') return !!s.allow_write;
    if (cap === 'upload') return !!s.allow_upload;
    if (cap === 'delete') return !!s.allow_delete;
    return false;
  }

  // A folder is loaded completely: the client follows every continuation token, shows the
  // running count, and only then says how many objects and folders the folder holds. A hard cap
  // (100 pages) protects a huge bucket; beyond it "Load more" continues from the last cursor.
  function loadPrefix(prefix) {
    if (!state.current) { renderBrowser(); return; }
    const id = state.current.id;
    const token = ++state.loadToken;
    state.prefix = prefix || '';
    state.entries = [];
    state.prefixes = [];
    state.next = '';
    state.more = false;
    state.complete = false;
    state.loading = true;
    state.pages = 0;
    state.totalBytes = 0;
    state.selected = new Set();
    state.filter = '';
    const search = $('#stg-search'); if (search) search.value = '';
    renderBrowser();
    fetchPage(token, id, '', true);
  }

  function fetchPage(token, id, cursor, first) {
    const url = `/api/storages/${id}/objects?prefix=${encodeURIComponent(state.prefix)}${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`;
    api('GET', url).then((res) => {
      if (token !== state.loadToken || !state.current || state.current.id !== id) return;
      if (first) state.prefix = res.prefix || state.prefix;
      const seenP = new Set(state.prefixes);
      (res.prefixes || []).forEach((p) => { if (!seenP.has(p)) { seenP.add(p); state.prefixes.push(p); } });
      const seenO = new Set(state.entries.map((o) => o.key));
      (res.objects || []).forEach((o) => {
        if (seenO.has(o.key)) return;
        seenO.add(o.key);
        state.entries.push(o);
        state.totalBytes += o.size || 0;
      });
      state.next = res.next || '';
      state.pages++;
      const more = !!res.truncated && !!state.next;
      if (more && state.pages < 100) {
        state.loading = true;
        renderStatus();
        fetchPage(token, id, state.next, false);
        return;
      }
      state.loading = false;
      state.complete = !more;
      state.more = more;
      renderBrowser();
    }).catch((e) => {
      if (token !== state.loadToken) return;
      state.loading = false;
      state.complete = false;
      showToast(e.message, 'error');
      renderBrowser();
    });
  }

  function loadMore() {
    if (!state.current || !state.next || state.loading) return;
    state.loading = true;
    state.pages = 0;
    state.more = false;
    renderStatus();
    fetchPage(state.loadToken, state.current.id, state.next, false);
  }

  function visibleLists() {
    const q = state.filter.trim().toLowerCase();
    const folders = (state.prefixes || []).filter((p) => !q || p.toLowerCase().includes(q)).slice().sort((a, b) => a.localeCompare(b));
    const files = (state.entries || []).filter((o) => !q || o.key.toLowerCase().includes(q));
    files.sort((a, b) => {
      let x, y;
      if (state.sort === 'size') { x = a.size || 0; y = b.size || 0; }
      else if (state.sort === 'date') { x = a.last_modified || ''; y = b.last_modified || ''; }
      else { x = a.key.toLowerCase(); y = b.key.toLowerCase(); }
      return (x < y ? -1 : x > y ? 1 : 0) * state.dir;
    });
    return { folders, files };
  }

  function renderStatus() {
    const count = $('#stg-count'), moreBox = $('#stg-more'), bulk = $('#stg-bulk-del');
    if (!count) return;
    const { files } = visibleLists();
    let text;
    if (state.loading) {
      text = fmt(t('stg_loading_n'), { n: state.entries.length });
    } else if (state.more) {
      text = fmt(t('stg_partial'), { n: state.entries.length });
    } else {
      text = fmt(t('stg_total'), { n: state.entries.length, m: state.prefixes.length, size: fmtSize(state.totalBytes) }) + ' · ' + t('stg_all_shown');
    }
    if (state.filter.trim()) text = fmt(t('stg_filtered'), { x: files.length, y: state.entries.length }) + ' · ' + text;
    count.textContent = text;
    if (moreBox) moreBox.style.display = state.more ? 'block' : 'none';
    if (bulk) {
      bulk.style.display = state.selected.size ? '' : 'none';
      bulk.textContent = fmt(t('stg_delete_selected'), { n: state.selected.size });
    }
    const all = $('#stg-all');
    if (all) {
      const visible = files.length;
      all.checked = visible > 0 && files.every((o) => state.selected.has(o.key));
      all.indeterminate = !all.checked && files.some((o) => state.selected.has(o.key));
    }
  }

  function renderBrowser() {
    const rows = $('#stg-rows');
    const crumbs = $('#stg-crumbs');
    const hint = $('#stg-hint');
    const up = $('#stg-upload'), nd = $('#stg-newdir');
    if (!rows) return;
    rows.textContent = '';
    crumbs.textContent = '';
    hint.style.display = 'none';
    if (!state.current) {
      hint.textContent = t('stg_none');
      hint.style.display = 'block';
      up.style.display = 'none'; nd.style.display = 'none';
      const tools = $('.stg-tools'); if (tools) tools.style.display = 'none';
      const editBtn = $('#stg-edit'); if (editBtn) editBtn.style.display = 'none';
      return;
    }
    const tools = $('.stg-tools'); if (tools) tools.style.display = '';
    const editBtn = $('#stg-edit'); if (editBtn) editBtn.style.display = '';
    const allWrap = document.querySelector('.stg-all'); if (allWrap) allWrap.style.display = can('delete') ? '' : 'none';
    up.style.display = can('upload') ? '' : 'none';
    nd.style.display = can('write') ? '' : 'none';

    const root = el('a', null, state.current.name);
    root.onclick = () => loadPrefix('');
    crumbs.appendChild(root);
    let acc = '';
    state.prefix.split('/').filter(Boolean).forEach((part) => {
      acc += part + '/';
      crumbs.appendChild(el('span', null, ' / '));
      const a = el('a', null, part);
      a.onclick = () => loadPrefix(acc);
      crumbs.appendChild(a);
    });

    renderStatus();
    if (state.loading && !state.entries.length && !state.prefixes.length) {
      rows.appendChild(el('div', 'stg-empty', t('stg_loading')));
      return;
    }

    const { folders, files } = visibleLists();
    if (folders.length || files.length) rows.appendChild(headerRow());
    folders.forEach((p) => {
      const name = p.slice(state.prefix.length).replace(/\/$/, '');
      const row = el('div', 'stg-row');
      if (can('delete')) row.appendChild(el('div', 'cb', ''));
      const k = el('div', 'k', '📁 ' + name);
      k.title = p;
      k.onclick = () => loadPrefix(p);
      k.style.cursor = 'pointer';
      row.appendChild(k);
      row.appendChild(el('div', 's', ''));
      row.appendChild(el('div', 'd', ''));
      if (can('delete')) {
        const acts = el('div', 'acts');
        const del = el('button', 'btn-sec btn-sm danger', '🗑');
        del.title = t('stg_delete_dir');
        del.setAttribute('aria-label', t('stg_delete_dir') + ' ' + name);
        del.onclick = () => deleteObject(p);
        acts.appendChild(del);
        row.appendChild(acts);
      }
      rows.appendChild(row);
    });

    files.forEach((o) => {
      const name = o.key.slice(state.prefix.length);
      const row = el('div', 'stg-row');
      if (can('delete')) {
        const cb = el('input');
        cb.type = 'checkbox';
        cb.checked = state.selected.has(o.key);
        cb.onchange = () => { if (cb.checked) state.selected.add(o.key); else state.selected.delete(o.key); renderStatus(); };
        row.appendChild(cb);
      }
      const k = el('div', 'k', '📄 ' + name);
      k.title = o.key;
      k.style.cursor = 'pointer';
      k.onclick = () => openObject(o.key);
      row.appendChild(k);
      row.appendChild(el('div', 's', fmtSize(o.size)));
      row.appendChild(el('div', 'd', (o.last_modified || '').replace('T', ' ').slice(0, 16)));

      const acts = el('div', 'acts');
      row.appendChild(acts);
      const dl = el('button', 'btn-sec btn-sm', '⬇');
      dl.title = t('stg_download');
      dl.onclick = () => downloadObject(o.key);
      acts.appendChild(dl);

      const cp = el('button', 'btn-sec btn-sm', '⧉');
      cp.title = t('stg_copy_path');
      cp.onclick = () => { copyText(o.key); showToast(t('stg_copied'), 'success'); };
      acts.appendChild(cp);

      if (can('write')) {
        const ed = el('button', 'btn-sec btn-sm', '✏');
        ed.title = t('stg_edit_file');
        ed.onclick = () => openEditor(o.key);
        acts.appendChild(ed);
        const rn = el('button', 'btn-sec btn-sm', '⇄');
        rn.title = t('stg_rename');
        rn.onclick = () => renameObject(o.key, false);
        acts.appendChild(rn);
      }
      if (can('delete')) {
        const del = el('button', 'btn-sec btn-sm danger', '🗑');
        del.title = t('stg_delete_file');
        del.onclick = () => deleteObject(o.key);
        acts.appendChild(del);
      }
      rows.appendChild(row);
    });
    // the header's last cell is as wide as a row's buttons, so the columns line up
    const hAct = rows.querySelector('.stg-hdr .acts'), all = rows.querySelectorAll('.stg-row:not(.stg-hdr) .acts');
    const fAct = all[all.length - 1]; // files come after the folders and have the most buttons
    all.forEach((a) => { if (a !== fAct) a.style.width = fAct.offsetWidth + 'px'; });
    if (hAct) hAct.style.width = fAct ? fAct.offsetWidth + 'px' : '0';

    if (!folders.length && !files.length) {
      hint.textContent = state.filter.trim() ? t('stg_no_match') : t('stg_empty_bucket');
      hint.style.display = 'block';
    }
  }

  function deleteSelected() {
    const keys = Array.from(state.selected);
    if (!keys.length || !state.current) return;
    if (!confirm(fmt(t('stg_delete_selected_q'), { n: keys.length }))) return;
    const id = state.current.id;
    const prefix = state.prefix;
    let done = 0;
    const next = (i) => {
      if (i >= keys.length) {
        showToast(fmt(t('stg_deleted_some'), { n: done }), done ? 'success' : 'error');
        state.selected = new Set();
        loadPrefix(prefix);
        return;
      }
      fetch(`/api/storages/${id}/object?key=${encodeURIComponent(keys[i])}`, {
        method: 'DELETE', credentials: 'same-origin',
        headers: { 'X-WRM-Request': '1', 'X-WRM-Confirm': 'delete' },
      }).then((res) => { if (res.ok) done++; }).catch(() => {}).finally(() => next(i + 1));
    };
    next(0);
  }

  function fmtSize(n) {
    if (!n) return '0 B';
    if (n < 1024) return n + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / (1024 * 1024)).toFixed(1) + ' MB';
  }

  function objectURL(key, inline) {
    return `/api/storages/${state.current.id}/object?key=${encodeURIComponent(key)}${inline ? '&inline=1' : ''}`;
  }

  function openObject(key) {
    const e = ext(key);
    if (VIDEO_EXT.includes(e)) return openPlayer(key);
    if (IMAGE_EXT.includes(e)) return openImage(key);
    if (TEXT_EXT.includes(e)) return openEditor(key);
    downloadObject(key);
  }

  function downloadObject(key) {
    const a = document.createElement('a');
    a.href = objectURL(key, false);
    a.download = key.split('/').pop();
    document.body.appendChild(a);
    a.click();
    a.remove();
  }

  function openImage(key) {
    const ov = overlay();
    const pane = el('div', 'stg-player');
    const img = el('img');
    img.src = objectURL(key, true);
    img.alt = key;
    img.style.maxWidth = '100%'; img.style.maxHeight = '100%';
    const close = el('button', 'btn-sec close', '✕');
    close.onclick = () => pane.remove();
    pane.appendChild(img); pane.appendChild(close);
    ov.querySelector('.stg-main').appendChild(pane);
  }

  // ─── player and subtitles ───────────────────────────────────────────────────────────────

  function vttTime(v) { // SRT uses , for milliseconds; VTT uses .
    return v.replace(',', '.');
  }

  function srtToVtt(text) {
    const lines = text.replace(/\r\n/g, '\n').split('\n');
    const out = ['WEBVTT', ''];
    for (const line of lines) {
      if (/^\s*\d+\s*$/.test(line)) continue; // the SRT index is not used by VTT
      out.push(line.replace(/^\d\d:\d\d:\d\d,\d\d\d\s*-->\s*\d\d:\d\d:\d\d,\d\d\d/, (m) => vttTime(m)));
    }
    return out.join('\n');
  }

  function assToVtt(text) {
    const out = ['WEBVTT', ''];
    const time = (t) => {
      const m = t.trim().match(/^(\d+):(\d\d):(\d\d)\.(\d\d)$/);
      return m ? `${m[1]}:${m[2]}:${m[3]}.${m[4]}0` : '00:00:00.000';
    };
    for (const line of text.split(/\r?\n/)) {
      if (!/^Dialogue:/.test(line)) continue;
      const parts = line.split(',');
      if (parts.length < 10) continue;
      const from = time(parts[1]), to = time(parts[2]);
      const body = parts.slice(9).join(',').replace(/\{[^}]*\}/g, '').replace(/\\N/gi, '\n');
      out.push(`${from} --> ${to}`, body, '');
    }
    return out.join('\n');
  }

  function openPlayer(key) {
    const ov = overlay();
    const pane = el('div', 'stg-player');
    const video = document.createElement('video');
    video.controls = true;
    video.autoplay = true;
    video.src = objectURL(key, true);
    const note = el('div', 'stg-empty', '');
    note.style.color = '#ddd';
    note.style.display = 'none';
    video.onerror = () => {
      note.textContent = t('stg_play_unsupported');
      note.style.display = 'block';
    };
    const close = el('button', 'btn-sec close', '✕');
    close.onclick = () => pane.remove();
    pane.appendChild(video); pane.appendChild(note); pane.appendChild(close);
    ov.querySelector('.stg-main').appendChild(pane);
    attachSubtitle(video, key, pane);
  }

  // attachSubtitle looks for a sibling .vtt/.srt/.ass of the video and adds it as a track.
  // SRT and ASS are converted to VTT in the browser; the file in the bucket is never touched.
  function attachSubtitle(video, key, pane) {
    const base = key.replace(/\.[^./]+$/, '');
    const found = (state.entries || []).find((o) => {
      const k = o.key;
      return k === base + '.vtt' || k === base + '.srt' || k === base + '.ass';
    });
    if (!found) return;
    const subExt = ext(found.key);
    const done = (src) => {
      const track = document.createElement('track');
      track.kind = 'subtitles';
      track.label = found.key.split('/').pop();
      track.srclang = 'und';
      track.src = src;
      track.default = true;
      video.appendChild(track);
    };
    if (subExt === '.vtt') { done(objectURL(found.key, true) + '&vtt=1'); return; }
    api('GET', `/api/storages/${state.current.id}/text?key=${encodeURIComponent(found.key)}`).then((res) => {
      if (!res || res.binary) return;
      const vtt = subExt === '.ass' || subExt === '.ssa' ? assToVtt(res.content) : srtToVtt(res.content);
      done(URL.createObjectURL(new Blob([vtt], { type: 'text/vtt' })));
    }).catch(() => { /* a missing subtitle must not break playback */ });
  }

  // ─── editor ─────────────────────────────────────────────────────────────────────────────

  function openEditor(key) {
    const id = state.current.id;
    api('GET', `/api/storages/${id}/text?key=${encodeURIComponent(key)}`).then((res) => {
      if (res.binary) { showToast(t('stg_binary'), 'error'); return; }
      state.editor = { key, etag: res.etag, bom: res.bom, crlf: res.crlf, original: res.content, content: res.content };
      renderEditor();
    }).catch((e) => {
      if (e.status === 413) showToast(t('stg_too_big'), 'error');
      else showToast(e.message, 'error');
    });
  }

  function renderEditor() {
    const ov = overlay();
    const ed = state.editor;
    const pane = el('div', 'stg-editor');
    const head = el('div', 'stg-editor-head');
    const title = el('div', 'stg-crumbs', '📄 ' + ed.key);
    title.style.flex = '1';
    head.appendChild(title);

    const e = ext(ed.key);
    const isJSON = e === '.json';
    const isSubs = ['.srt', '.vtt', '.ass', '.ssa'].includes(e);

    if (isJSON) {
      const fmt = el('button', 'btn-sec btn-sm', t('stg_json_format'));
      fmt.onclick = () => { try { const v = JSON.parse(ta.value); ta.value = JSON.stringify(v, null, 2); } catch (err) { showToast(t('stg_json_bad').replace('{e}', err.message), 'error'); } };
      const chk = el('button', 'btn-sec btn-sm', t('stg_json_check'));
      chk.onclick = () => { try { JSON.parse(ta.value); showToast(t('stg_json_ok'), 'success'); } catch (err) { showToast(t('stg_json_bad').replace('{e}', err.message), 'error'); } };
      head.appendChild(fmt); head.appendChild(chk);
    }
    if (isSubs) head.appendChild(subtitleTools(() => ta.value, (v) => { ta.value = v; }));

    const save = el('button', 'btn-pri btn-sm', t('stg_save'));
    save.onclick = () => saveEditor(ta.value, false);
    const closeBtn = el('button', 'btn-sec btn-sm', '✕');
    closeBtn.onclick = closeEditor;
    if (can('write')) head.appendChild(save);
    head.appendChild(closeBtn);

    const ta = document.createElement('textarea');
    ta.spellcheck = false;
    ta.value = ed.content;
    const foot = el('div', 'stg-editor-foot', '');
    const st = () => { foot.textContent = `${ta.value.length} B · ${ed.bom ? 'BOM' : 'UTF-8'} · ${ed.crlf ? 'CRLF' : 'LF'}${can('write') ? '' : ' · ' + t('stg_readonly')}`; };
    ta.addEventListener('input', st);
    st();

    pane.appendChild(head); pane.appendChild(ta); pane.appendChild(foot);
    ov.querySelector('.stg-main').appendChild(pane);
    ta.focus();
    ed.content = ta.value; // as the browser holds it
    state.editor.el = pane;
    state.editor.ta = ta;
  }

  // closeEditor asks first when the text differs from the stored one.
  async function closeEditor() {
    const ed = state.editor;
    if (!ed || !ed.el) return;
    if (ed.ta.value !== ed.content && !await uiConfirm(t('draft_leave_q'), {okText: t('draft_leave_ok'), cancelText: t('draft_leave_no'), danger: true})) return;
    ed.el.remove();
  }

  function subtitleTools(get, set) {
    const wrap = el('span');
    const check = el('button', 'btn-sec btn-sm', t('stg_subs_check'));
    check.onclick = () => {
      const problems = subtitleProblems(get());
      if (problems) showToast(t('stg_subs_bad').replace('{n}', problems), 'error');
      else showToast(t('stg_subs_ok'), 'success');
    };
    const renumber = el('button', 'btn-sec btn-sm', t('stg_subs_renumber'));
    renumber.onclick = () => { set(renumberSrt(get())); };
    const shift = el('button', 'btn-sec btn-sm', t('stg_subs_shift') + ' 100 ' + t('stg_subs_ms'));
    shift.onclick = () => { set(shiftTimings(get(), 100)); showToast(t('stg_subs_shifted').replace('{n}', 100), 'success'); };
    wrap.appendChild(check); wrap.appendChild(shift); wrap.appendChild(renumber);
    return wrap;
  }

  const TS_RE = /(\d\d):(\d\d):(\d\d)[,.](\d\d\d)/g;
  function tsToMs(h, m, s, ms) { return ((+h) * 3600 + (+m) * 60 + (+s)) * 1000 + (+ms); }
  function msToTs(ms, comma) {
    const h = Math.floor(ms / 3600000), m = Math.floor(ms % 3600000 / 60000), s = Math.floor(ms % 60000 / 1000), r = ms % 1000;
    const p = (n, w) => String(n).padStart(w, '0');
    return `${p(h, 2)}:${p(m, 2)}:${p(s, 2)}${comma ? ',' : '.'}${p(r, 3)}`;
  }

  function subtitleProblems(text) {
    let n = 0;
    let last = 0;
    const re = /(\d\d):(\d\d):(\d\d)[,.](\d\d\d)\s*-->\s*(\d\d):(\d\d):(\d\d)[,.](\d\d\d)/g;
    let m;
    while ((m = re.exec(text))) {
      const from = tsToMs(m[1], m[2], m[3], m[4]);
      const to = tsToMs(m[5], m[6], m[7], m[8]);
      if (from < last) n++;           // out of order
      if (to <= from) n++;            // empty or inverted cue
      last = to;
    }
    return n;
  }

  function shiftTimings(text, delta) {
    const comma = /\d,\d\d\d/.test(text);
    return text.replace(TS_RE, (all, h, m, s, ms) => {
      const v = Math.max(0, tsToMs(h, m, s, ms) + delta);
      return msToTs(v, all.includes(','));
    });
  }

  function renumberSrt(text) {
    let i = 1;
    return text.replace(/^\s*\d+\s*$/gm, () => String(i++));
  }

  function saveEditor(content, force) {
    const ed = state.editor;
    if (!ed) return;
    const body = { content, etag: force ? '' : ed.etag, bom: ed.bom, crlf: ed.crlf };
    api('PUT', `/api/storages/${state.current.id}/text?key=${encodeURIComponent(ed.key)}`, body).then(() => {
      showToast(t('stg_saved'), 'success');
      ed.el.remove();
      loadPrefix(state.prefix);
    }).catch((e) => {
      if (e.status === 409) {
        if (confirm(t('stg_conflict'))) saveEditor(content, true);
        else openEditor(ed.key);
        return;
      }
      showToast(e.message, 'error');
    });
  }

  // ─── file actions ──────────────────────────────────────────────────────────────────────

  function uploadFile() {
    const input = document.createElement('input');
    input.type = 'file';
    input.onchange = () => {
      const f = input.files && input.files[0];
      if (!f) return;
      const key = state.prefix + f.name;
      const limit = (state.current.max_object_mb || 16) * 1024 * 1024;
      if (f.size > limit) { showToast(t('stg_too_big'), 'error'); return; }
      api('PUT', `/api/storages/${state.current.id}/object?key=${encodeURIComponent(key)}`, f, f.type || 'application/octet-stream')
        .then(() => { showToast(t('stg_upload_done'), 'success'); loadPrefix(state.prefix); })
        .catch((e) => showToast(e.message, 'error'));
    };
    input.click();
  }

  function newFolder() {
    const name = prompt(t('stg_folder_name'));
    if (!name) return;
    const prefix = state.prefix + name.replace(/^\/+|\/+$/g, '');
    api('POST', `/api/storages/${state.current.id}/dir?prefix=${encodeURIComponent(prefix)}`)
      .then(() => loadPrefix(state.prefix))
      .catch((e) => showToast(e.message, 'error'));
  }

  function renameObject(key, isFolder) {
    const base = key.slice(state.prefix.length).replace(/\/$/, '');
    const name = prompt(t('stg_new_name'), base);
    if (!name || name === base) return;
    const to = state.prefix + name.replace(/^\/+|\/+$/g, '') + (isFolder ? '/' : '');
    api('POST', `/api/storages/${state.current.id}/move`, { from: key, to, overwrite: false })
      .then(() => { showToast(t('stg_moved'), 'success'); loadPrefix(state.prefix); })
      .catch((e) => showToast(e.message, 'error'));
  }

  function deleteObject(key) {
    if (!confirm(t('stg_delete_file_q').replace('{key}', key))) return;
    fetch(`/api/storages/${state.current.id}/object?key=${encodeURIComponent(key)}`, {
      method: 'DELETE', credentials: 'same-origin',
      headers: { 'X-WRM-Request': '1', 'X-WRM-Confirm': 'delete' },
    }).then(async (res) => {
      if (!res.ok) { const d = await res.json().catch(() => ({})); throw new Error(d.error || t('stg_failed')); }
      showToast(t('stg_deleted'), 'success');
      loadPrefix(state.prefix);
    }).catch((e) => showToast(e.message, 'error'));
  }

  // ─── add / edit a storage ──────────────────────────────────────────────────────────────

  // deleteStorage removes the entry only; objects in the bucket are not touched.
  function deleteStorage(s) {
    if (!s || !confirm(t('stg_delete_storage_q').replace('{name}', s.name))) return;
    api('DELETE', `/api/storages/${s.id}`).then(() => {
      if (state.current && state.current.id === s.id) state.current = null;
      showToast(t('stg_storage_removed'), 'success');
      loadList();
    }).catch((e) => showToast(e.message, 'error'));
  }

  function editStorage(s) {
    css();
    const isNew = !s;
    const src = s || { name: '', endpoint: '', region: '', bucket: '', prefix: '', path_style: true, access_key: '', allow_write: true, allow_upload: false, allow_delete: false, max_object_mb: 16, sse: '' };
    const ov = el('div', 'modal-overlay open');
    ov.innerHTML = `<div class="modal stg-form">
      <h3>${isNew ? esc(t('stg_add')) : esc(t('stg_edit'))}</h3>
      <div class="field"><label for="stg-f-provider">${esc(t('stg_provider'))}</label><select id="stg-f-provider"></select></div>
      <div class="stg-price" id="stg-f-price" style="display:none;"></div>
      <div class="field"><label for="stg-f-name">${esc(t('stg_name'))}</label><input id="stg-f-name" type="text" value="${esc(src.name)}"></div>
      <div class="row2">
        <div class="field"><label for="stg-f-endpoint">${esc(t('stg_endpoint'))}</label><input id="stg-f-endpoint" type="url" placeholder="https://fsn1.your-objectstorage.com" value="${esc(src.endpoint)}"></div>
        <div class="field"><label for="stg-f-region">${esc(t('stg_region'))}</label><input id="stg-f-region" type="text" placeholder="fsn1" value="${esc(src.region)}"></div>
      </div>
      <div class="row2">
        <div class="field"><label for="stg-f-bucket">${esc(t('stg_bucket'))}</label><input id="stg-f-bucket" type="text" value="${esc(src.bucket)}"></div>
        <div class="field"><label for="stg-f-prefix">${esc(t('stg_prefix'))}</label><input id="stg-f-prefix" type="text" placeholder="team-a/backups" value="${esc(src.prefix)}"></div>
      </div>
      <div class="row2">
        <div class="field"><label for="stg-f-access">${esc(t('stg_access'))}</label><input id="stg-f-access" type="text" value="${esc(src.access_key)}" autocomplete="off"></div>
        <div class="field"><label for="stg-f-secret">${esc(t('stg_secret'))}</label><input id="stg-f-secret" type="password" autocomplete="new-password" placeholder="${isNew ? '' : esc(t('stg_secret_keep'))}"></div>
      </div>
      <div class="field"><label for="stg-f-ca">${esc(t('stg_ca'))}</label><input id="stg-f-ca" type="text" value="${esc(src.ca_fingerprint || '')}" placeholder="sha256:..."></div>
      <div class="field field-check"><input id="stg-f-path" type="checkbox" ${src.path_style ? 'checked' : ''}><label for="stg-f-path" style="margin:0;text-transform:none;letter-spacing:0;font-size:11.5px;">${esc(t('stg_pathstyle'))}</label></div>
      <div class="field field-check"><input id="stg-f-write" type="checkbox" ${src.allow_write ? 'checked' : ''}><label for="stg-f-write" style="margin:0;text-transform:none;letter-spacing:0;font-size:11.5px;">${esc(t('stg_write'))}</label></div>
      <div class="field field-check"><input id="stg-f-upload" type="checkbox" ${src.allow_upload ? 'checked' : ''}><label for="stg-f-upload" style="margin:0;text-transform:none;letter-spacing:0;font-size:11.5px;">${esc(t('stg_allow_upload'))}</label></div>
      <div class="field field-check"><input id="stg-f-delete" type="checkbox" ${src.allow_delete ? 'checked' : ''}><label for="stg-f-delete" style="margin:0;text-transform:none;letter-spacing:0;font-size:11.5px;">${esc(t('stg_delete'))}</label></div>
      <div class="stg-hintx">${esc(t('stg_delete_hint'))}</div>
      <div class="modal-footer">
        ${isNew ? '' : `<button class="btn-sec danger" id="stg-f-remove">${esc(t('stg_delete_storage'))}</button>`}
        <span style="flex:1"></span>
        <button class="btn-sec" id="stg-f-cancel">${esc(t('stg_cancel'))}</button>
        <button class="btn-sec" id="stg-f-test">${esc(t('stg_test'))}</button>
        <button class="btn-pri" id="stg-f-save">${esc(t('stg_save'))}</button>
      </div></div>`;
    document.body.appendChild(ov);
    const val = (id) => document.getElementById(id).value.trim();
    const body = () => ({
      name: val('stg-f-name'), endpoint: val('stg-f-endpoint'), region: val('stg-f-region'),
      bucket: val('stg-f-bucket'), prefix: val('stg-f-prefix'), access_key: val('stg-f-access'),
      secret: document.getElementById('stg-f-secret').value,
      ca_fingerprint: val('stg-f-ca'),
      path_style: document.getElementById('stg-f-path').checked,
      allow_write: document.getElementById('stg-f-write').checked,
      allow_upload: document.getElementById('stg-f-upload').checked,
      allow_delete: document.getElementById('stg-f-delete').checked,
      max_object_mb: src.max_object_mb || 16, sse: src.sse || '',
      provider: (document.getElementById('stg-f-provider') || {}).value || '',
    });
    // Provider: fills the usual endpoint and path style and says what the provider bills for
    // the requests WRM sends, with the price page it comes from.
    const provSel = document.getElementById('stg-f-provider');
    const priceBox = document.getElementById('stg-f-price');
    const showPrice = (p) => {
      priceBox.textContent = '';
      if (!p) { priceBox.style.display = 'none'; return; }
      priceBox.style.display = '';
      priceBox.appendChild(el('b', '', t('stg_pricing_title')));
      priceBox.appendChild(el('div', '', (p.summary && (p.summary[uiLang()] || p.summary.en)) || ''));
      if (p.quote) priceBox.appendChild(el('div', 'stg-hintx', p.quote));
      (p.sources || []).forEach((u) => { const d = el('div'); const a = el('a', '', u); a.href = u; a.target = '_blank'; a.rel = 'noopener noreferrer'; d.appendChild(a); priceBox.appendChild(d); });
      if (p.checked) priceBox.appendChild(el('div', 'stg-hintx', fmt(t('stg_act_checked'), { d: p.checked })));
    };
    providers().then((list) => {
      provSel.textContent = '';
      list.forEach((p) => { const o = el('option', '', p.name); o.value = p.id; provSel.appendChild(o); });
      provSel.value = src.provider || (isNew ? 'hetzner' : 'other');
      const pick = (fill) => {
        const p = list.find((x) => x.id === provSel.value);
        showPrice(p);
        if (!p || !fill) return;
        const ep = document.getElementById('stg-f-endpoint'), rg = document.getElementById('stg-f-region');
        if (p.endpoint_hint) ep.placeholder = p.endpoint_hint;
        if (p.region_hint) rg.placeholder = p.region_hint;
        document.getElementById('stg-f-path').checked = !!p.path_style;
      };
      provSel.onchange = () => pick(true);
      pick(isNew);
    }).catch(() => { provSel.style.display = 'none'; });
    document.getElementById('stg-f-cancel').onclick = () => ov.remove();
    document.getElementById('stg-f-test').onclick = (ev) => {
      const btn = ev.currentTarget;
      btn.disabled = true; btn.textContent = t('stg_testing');
      const req = isNew ? api('POST', '/api/storages/test', body()) : api('POST', `/api/storages/${src.id}/test`);
      req.then((r) => showToast(t(r && r.write_only ? 'stg_test_writeonly' : 'stg_test_ok'), 'success'))
        .catch((e) => showToast(e.message, 'error'))
        .finally(() => { btn.disabled = false; btn.textContent = t('stg_test'); });
    };
    document.getElementById('stg-f-save').onclick = () => {
      const b = body();
      if (isNew && !b.secret) { showToast(t('stg_secret'), 'error'); return; }
      const p = isNew ? api('POST', '/api/storages', b) : api('PUT', `/api/storages/${src.id}`, b);
      p.then(() => { ov.remove(); loadList(); }).catch((e) => showToast(e.message, 'error'));
    };
    const rm = document.getElementById('stg-f-remove');
    if (rm) rm.onclick = () => { ov.remove(); deleteStorage(src); };
  }

  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Escape' || wrmDrafts.top() !== overlay()) return; // the storages are not in front
    const player = document.querySelector('.stg-player');
    if (!player && !document.querySelector('.stg-editor')) return; // Escape closes the dialog
    e.preventDefault(); e.stopPropagation();
    if (player) player.remove(); else closeEditor();
  }, true);

  window.wrmStorages = {
    open,
    close,
    op: liveOp,
    _state: state,
    reload: () => loadPrefix(state.prefix),
  };
})();
