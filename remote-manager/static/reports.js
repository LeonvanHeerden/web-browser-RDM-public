/* Copyright 2026 vedranius and WRM contributors
   SPDX-License-Identifier: Apache-2.0 */

// Admin → Reports (v14.62.0, #287): inventory, activity of a user and incident on chosen
// servers, for administrators and security auditors. The server sends tables with typed
// columns (reports.go); this file only draws, prints and downloads them.
(function () {
  'use strict';
  Object.assign(LANGS.en, {
    adm_reports: 'Reports',
    adin_reports: 'Reports for an audit: who can reach what, what a user did, and what happened on chosen servers. They never contain passwords or keys.',
    rep_inventory: 'Inventory', rep_inventory_d: 'All accounts, where they are signed in now, and which servers, keys and credentials they can use.',
    rep_activity: 'User activity', rep_activity_d: 'Servers a user opened and for how long, files, edits and everything else in the audit log.',
    rep_incident: 'Incident', rep_incident_d: 'What WRM recorded about chosen servers: who can open them, sessions and recordings, changes and files.',
    rep_make: 'Make the report', rep_print: 'Print or save as PDF', rep_from: 'From', rep_to: 'To', rep_utc: 'Dates are whole days in UTC',
    rep_user_pick: 'Choose a user…', rep_need_user: 'Choose a user first', rep_need_conn: 'Choose at least one server',
    rep_filter: 'Filter servers…', rep_chosen: 'Chosen: {n}', rep_deleted: 'deleted', rep_none: 'Nothing in this period.', rep_none_now: 'Nothing.',
    rep_cut: 'Only the first {n} rows are shown. The CSV file has more.', rep_by: 'Made {at} by {user}', rep_period: 'Period', rep_all_time: 'everything that is kept',
    rep_note: 'WRM keeps this data for {d} days, AI sessions for {a}. Older events are not in the report.',
    rep_note_off: 'Recording of normal events in the audit log is turned off, so events can be missing.',
    rep_note_now: 'Who can open the servers is shown as it is now, not as it was in the period. Changes of shares and folders are in Admin → Audit log.',
    rep_note_access: 'Disabled or stopped accounts and auditors cannot open servers, so they are listed only under accounts.',
    rep_note_lock: 'WRM is in lockdown: until it ends, only break-glass administrators can open anything of what is listed here.',
    rep_s_users: 'Accounts', rep_s_signins: 'Signed in now', rep_s_access: 'Who can open which server', rep_s_secrets: 'Keys, credentials and proxies',
    rep_s_servers: 'Time per server', rep_s_sessions: 'Terminal and desktop sessions', rep_s_files: 'Uploads and downloads', rep_s_edits: 'Edited files', rep_s_ai: 'AI sessions', rep_s_events: 'Audit log',
    rep_c_user: 'User', rep_c_name: 'Name', rep_c_role: 'Role', rep_c_status: 'Status', rep_c_sign_in: 'Signs in with', rep_c_teams: 'Teams', rep_c_created: 'Created', rep_c_last_login: 'Last sign-in', rep_c_last_ip: 'From', rep_c_open_sessions: 'Signed in now',
    rep_c_ip: 'IP address', rep_c_device: 'Browser', rep_c_signed_in: 'Signed in', rep_c_last_active: 'Last active', rep_c_server: 'Server', rep_c_address: 'Address', rep_c_protocol: 'Protocol', rep_c_folder: 'Folder', rep_c_through: 'Through', rep_c_approval: 'Approval',
    rep_c_kind: 'Type', rep_c_details: 'Details', rep_c_last_used: 'Last used', rep_c_sessions: 'Sessions', rep_c_total: 'Total time', rep_c_first: 'First', rep_c_last: 'Last', rep_c_started: 'Started', rep_c_ended: 'Ended', rep_c_duration: 'Duration', rep_c_login: 'Login on the server', rep_c_share: 'Share', rep_c_recording: 'Recording',
    rep_c_time: 'Time', rep_c_direction: 'Direction', rep_c_from_server: 'From server', rep_c_from_path: 'From path', rep_c_to_server: 'To server', rep_c_to_path: 'To path', rep_c_size: 'Size', rep_c_sha256: 'SHA-256', rep_c_path: 'File', rep_c_added: 'Lines added', rep_c_removed: 'Lines removed', rep_c_source: 'Changed by', rep_c_model: 'Model', rep_c_mode: 'Mode', rep_c_tool_calls: 'Tool calls', rep_c_denials: 'Refused', rep_c_event: 'Event', rep_c_target: 'Target',
  });
  Object.assign(LANGS.hr, {
    adm_reports: 'Izvještaji',
    adin_reports: 'Izvještaji za audit: tko čemu može pristupiti, što je korisnik radio i što se događalo na odabranim poslužiteljima. Nikad ne sadrže lozinke ni ključeve.',
    rep_inventory: 'Popis pristupa', rep_inventory_d: 'Svi računi, odakle su sada prijavljeni te koje poslužitelje, ključeve i vjerodajnice mogu koristiti.',
    rep_activity: 'Aktivnost korisnika', rep_activity_d: 'Koje je poslužitelje korisnik otvarao i koliko dugo, datoteke, izmjene i sve ostalo iz revizijskog zapisa.',
    rep_incident: 'Incident', rep_incident_d: 'Što je WRM zabilježio o odabranim poslužiteljima: tko ih može otvoriti, sesije i snimke, promjene i datoteke.',
    rep_make: 'Napravi izvještaj', rep_print: 'Ispiši ili spremi kao PDF', rep_from: 'Od', rep_to: 'Do', rep_utc: 'Datumi su cijeli dani po UTC-u',
    rep_user_pick: 'Odaberite korisnika…', rep_need_user: 'Najprije odaberite korisnika', rep_need_conn: 'Odaberite barem jedan poslužitelj',
    rep_filter: 'Filtriraj poslužitelje…', rep_chosen: 'Odabrano: {n}', rep_deleted: 'obrisano', rep_none: 'Nema ničega u tom razdoblju.', rep_none_now: 'Nema ničega.',
    rep_cut: 'Prikazano je samo prvih {n} redaka. CSV datoteka ih ima više.', rep_by: 'Napravljeno {at}, korisnik {user}', rep_period: 'Razdoblje', rep_all_time: 'sve što je sačuvano',
    rep_note: 'WRM čuva ove podatke {d} dana, a AI sesije {a}. Starijih događaja nema u izvještaju.',
    rep_note_off: 'Bilježenje običnih događaja u revizijski zapis je isključeno, pa neki događaji mogu nedostajati.',
    rep_note_now: 'Tko može otvoriti poslužitelje prikazano je prema sadašnjem stanju, a ne prema stanju u razdoblju. Promjene dijeljenja i mapa nalaze se u Admin → Revizijski zapis.',
    rep_note_access: 'Onemogućeni i zaustavljeni računi te auditori ne mogu otvarati poslužitelje, pa su navedeni samo među računima.',
    rep_note_lock: 'WRM je u lockdownu: dok traje, samo break-glass administratori mogu otvoriti nešto od ovoga.',
    rep_s_users: 'Računi', rep_s_signins: 'Sada prijavljeni', rep_s_access: 'Tko može otvoriti koji poslužitelj', rep_s_secrets: 'Ključevi, vjerodajnice i proxyji',
    rep_s_servers: 'Vrijeme po poslužitelju', rep_s_sessions: 'Sesije terminala i radne površine', rep_s_files: 'Prijenosi datoteka', rep_s_edits: 'Uređene datoteke', rep_s_ai: 'AI sesije', rep_s_events: 'Revizijski zapis',
    rep_c_user: 'Korisnik', rep_c_name: 'Naziv', rep_c_role: 'Uloga', rep_c_status: 'Stanje', rep_c_sign_in: 'Način prijave', rep_c_teams: 'Timovi', rep_c_created: 'Napravljen', rep_c_last_login: 'Zadnja prijava', rep_c_last_ip: 'Odakle', rep_c_open_sessions: 'Sada prijavljen',
    rep_c_ip: 'IP adresa', rep_c_device: 'Preglednik', rep_c_signed_in: 'Prijavljen', rep_c_last_active: 'Zadnja aktivnost', rep_c_server: 'Poslužitelj', rep_c_address: 'Adresa', rep_c_protocol: 'Protokol', rep_c_folder: 'Mapa', rep_c_through: 'Preko', rep_c_approval: 'Odobrenje',
    rep_c_kind: 'Vrsta', rep_c_details: 'Detalji', rep_c_last_used: 'Zadnje korištenje', rep_c_sessions: 'Sesije', rep_c_total: 'Ukupno vrijeme', rep_c_first: 'Prva', rep_c_last: 'Zadnja', rep_c_started: 'Početak', rep_c_ended: 'Kraj', rep_c_duration: 'Trajanje', rep_c_login: 'Prijava na poslužitelju', rep_c_share: 'Dijeljenje', rep_c_recording: 'Snimka',
    rep_c_time: 'Vrijeme', rep_c_direction: 'Smjer', rep_c_from_server: 'S poslužitelja', rep_c_from_path: 'S putanje', rep_c_to_server: 'Na poslužitelj', rep_c_to_path: 'Na putanju', rep_c_size: 'Veličina', rep_c_sha256: 'SHA-256', rep_c_path: 'Datoteka', rep_c_added: 'Dodano redaka', rep_c_removed: 'Obrisano redaka', rep_c_source: 'Izmijenio', rep_c_model: 'Model', rep_c_mode: 'Način', rep_c_tool_calls: 'Pozivi alata', rep_c_denials: 'Odbijeno', rep_c_event: 'Događaj', rep_c_target: 'Cilj',
  });

  const CSS = `
.rep-kinds { display:grid; grid-template-columns:repeat(auto-fit,minmax(210px,1fr)); gap:8px; margin-bottom:12px; }
.rep-kind { text-align:left; background:var(--bg3); border:1px solid var(--border2); border-radius:10px; padding:10px 12px; color:var(--text); cursor:pointer; font-weight:400; }
.rep-kind.on { border-color:var(--accent); box-shadow:0 0 0 1px var(--accent); }
.rep-kind b { display:block; margin-bottom:3px; } .rep-kind span { font-size:11.5px; color:var(--text2); line-height:1.45; }
.rep-form { display:flex; flex-wrap:wrap; gap:8px; align-items:flex-end; margin-bottom:12px; }
.rep-form label { font-size:11px; color:var(--text2); display:flex; flex-direction:column; gap:3px; } .rep-form select, .rep-form input[type=date], .rep-form input[type=text] { width:auto; min-width:140px; background:var(--bg); color:var(--text); border:1px solid var(--border2); border-radius:6px; padding:5px 8px; font:inherit; font-size:12.5px; }
.rep-conns { width:100%; } .rep-list { max-height:190px; overflow:auto; border:1px solid var(--border2); border-radius:8px; padding:6px; margin-top:6px; }
.rep-list label { flex-direction:row; align-items:center; gap:6px; font-size:12.5px; color:var(--text); padding:2px 0; } .rep-list input { width:auto; }
.rep-sec { margin:16px 0; } .rep-sec h4 { margin:0 0 6px; display:flex; align-items:center; gap:8px; } .rep-sec h4 .sp { flex:1; }
.rep-scroll { overflow:auto; max-height:420px; } .rep-sec td { word-break:break-word; max-width:320px; font-size:12px; }
`;
  let kind = 'inventory', options = null, chosen = new Set(), report = null, query = '', seq = 0;
  const $ = id => document.getElementById(id);
  const get = async path => { const r = await fetch('/api/admin/reports/' + path); if (!r.ok) throw new Error(await apiError(r)); return r.json(); };

  // 3723 → "1 h 2 min"
  function duration(s) {
    s = Number(s) || 0;
    if (s < 60) return s + ' s';
    const h = Math.floor(s / 3600), m = Math.floor(s % 3600 / 60);
    return (h ? h + ' h ' : '') + m + ' min';
  }
  function cell(col, v, forPrint) {
    switch (col.type) {
      case 'time': return `<td style="white-space:nowrap;">${v ? esc(fmtTime(v)) : '—'}</td>`;
      case 'duration': return `<td style="white-space:nowrap;">${esc(duration(v))}</td>`;
      case 'bytes': return `<td style="white-space:nowrap;">${esc(fmtBytes(v))}</td>`;
      case 'session': return `<td>${!Number(v) ? '—' : forPrint ? '#' + Number(v) : `<a href="#" data-replay="${Number(v)}">▶ #${Number(v)}</a>`}</td>`;
      default: return `<td>${esc(v === '' || v == null ? '—' : String(v))}</td>`;
    }
  }
  function table(s, forPrint) {
    if (!s.rows.length) return `<p class="muted-text">${esc(t(report.kind === 'inventory' || s.key === 'access' ? 'rep_none_now' : 'rep_none'))}</p>`;
    return `<div class="rep-scroll"><table class="admin-table"><thead><tr>${s.columns.map(c => `<th>${esc(t('rep_c_' + c.key))}</th>`).join('')}</tr></thead>
      <tbody>${s.rows.map(r => `<tr>${s.columns.map((c, i) => cell(c, r[i], forPrint)).join('')}</tr>`).join('')}</tbody></table></div>`;
  }
  function head() {
    const period = report.from || report.to ? (report.from ? fmtTime(report.from) : '…') + ' – ' + (report.to ? fmtTime(report.to) : '…') : t('rep_all_time');
    const notes = [];
    if (report.lockdown && report.kind !== 'activity') notes.push(t('rep_note_lock'));
    if (report.kind === 'inventory') notes.push(t('rep_note_access'));
    else notes.push(t('rep_note').replace('{d}', report.retention_days).replace('{a}', report.ai_retention_days));
    if (report.kind === 'incident') notes.push(t('rep_note_now'));
    if (report.kind !== 'inventory' && !report.audit_enabled) notes.push(t('rep_note_off'));
    return `<h3 style="margin:0 0 4px;">${esc(t('rep_' + report.kind))}${report.subject ? ' · ' + esc(report.subject) : ''}</h3>
      <div class="muted-text">${report.kind === 'inventory' ? '' : esc(t('rep_period') + ': ' + period) + ' · '}${esc(t('rep_by').replace('{at}', () => fmtTime(report.generated_at)).replace('{user}', () => report.generated_by))}</div>
      <div class="muted-text">${notes.map(esc).join(' ')}</div>`;
  }
  const count = s => s.rows.length + (s.truncated ? '+' : '');

  function draw() {
    const box = $('rep-out');
    if (!box) return;
    if (!report) { box.innerHTML = ''; return; }
    box.innerHTML = `<div style="display:flex;gap:10px;align-items:flex-start;flex-wrap:wrap;"><div style="flex:1;min-width:240px;">${head()}</div><button class="btn-sec btn-sm" id="rep-print">🖨 ${esc(t('rep_print'))}</button></div>` +
      report.sections.map(s => `<div class="rep-sec" data-sec="${esc(s.key)}"><h4>${esc(t('rep_s_' + s.key))} <span class="pill">${count(s)}</span><span class="sp"></span>${s.rows.length ? `<button class="btn-sec btn-sm" data-csv="${esc(s.key)}">⬇ CSV</button>` : ''}</h4>
        ${s.truncated ? `<div class="hint-box warn">${esc(t('rep_cut').replace('{n}', s.rows.length))}</div>` : ''}${table(s)}</div>`).join('');
    $('rep-print').onclick = print;
    box.querySelectorAll('[data-csv]').forEach(b => { b.onclick = () => {
      const a = document.createElement('a');
      a.href = '/api/admin/reports/' + query + '&format=csv&section=' + encodeURIComponent(b.dataset.csv);
      a.download = ''; document.body.appendChild(a); a.click(); a.remove();
    }; });
    box.querySelectorAll('[data-replay]').forEach(a => { a.onclick = e => { e.preventDefault(); openReplay(Number(a.dataset.replay)); }; });
  }

  // The report alone, black on white, in a frame of its own: the page around it stays out.
  function print() {
    $('rep-frame')?.remove();
    const f = document.createElement('iframe');
    f.id = 'rep-frame'; f.setAttribute('aria-hidden', 'true');
    f.style.cssText = 'position:fixed;left:-10000px;width:1100px;height:800px;border:0;';
    document.body.appendChild(f);
    const d = f.contentDocument;
    d.title = 'WRM ' + t('rep_' + report.kind) + (report.subject ? ' ' + report.subject : '');
    const st = d.createElement('style');
    st.textContent = '@page{size:A4 landscape;margin:12mm}body{font:11px sans-serif;color:#000;background:#fff}h4{margin:14px 0 4px}table{border-collapse:collapse;width:100%}th,td{border:1px solid #999;padding:3px 5px;text-align:left;vertical-align:top;overflow-wrap:anywhere;white-space:normal!important}th{background:#eee}thead{display:table-header-group}tr{break-inside:avoid}';
    d.head.appendChild(st);
    d.body.innerHTML = head() + report.sections.map(s => `<h4>${esc(t('rep_s_' + s.key))} (${count(s)})</h4>${table(s, true)}`).join('');
    f.contentWindow.focus();
    f.contentWindow.print();
  }

  function connList() {
    const box = $('rep-list');
    if (!box) return;
    const q = $('rep-filter').value.trim().toLowerCase();
    const list = options.connections.filter(c => !q || [c.name, c.host, c.owner, c.folder].join(' ').toLowerCase().includes(q));
    // Chosen ones first, so that a filter never hides what the report will contain.
    const shown = [...options.connections.filter(c => chosen.has(c.id)), ...list.filter(c => !chosen.has(c.id)).slice(0, 300)];
    box.innerHTML = shown.map(c => `<label><input type="checkbox" value="${Number(c.id)}"${chosen.has(c.id) ? ' checked' : ''}> <span>${esc((c.folder ? c.folder + ' / ' : '') + c.name)} <span class="muted-text">${esc(c.host)} · ${esc(c.deleted ? t('rep_deleted') : c.owner)}</span></span></label>`).join('') || `<span class="muted-text">${esc(t('rep_none_now'))}</span>`;
    $('rep-chosen').textContent = t('rep_chosen').replace('{n}', chosen.size);
    box.onchange = e => {
      const id = Number(e.target.value);
      if (e.target.checked) chosen.add(id); else chosen.delete(id);
      $('rep-chosen').textContent = t('rep_chosen').replace('{n}', chosen.size);
    };
  }

  function form() {
    document.querySelectorAll('.rep-kind').forEach(b => { b.classList.toggle('on', b.dataset.kind === kind); b.setAttribute('aria-pressed', String(b.dataset.kind === kind)); });
    const dates = `<label>${esc(t('rep_from'))}<input type="date" id="rep-from" title="${esc(t('rep_utc'))}"></label><label>${esc(t('rep_to'))}<input type="date" id="rep-to" title="${esc(t('rep_utc'))}"></label>`;
    $('rep-form').innerHTML = (kind === 'activity' ? `<label>${esc(t('user'))}<select id="rep-user"><option value="">${esc(t('rep_user_pick'))}</option>${options.users.map(u =>
      `<option value="${Number(u.id)}">${esc(u.username + (u.name ? ' (' + u.name + ')' : '') + (u.deleted ? ' · ' + t('rep_deleted') : ''))}</option>`).join('')}</select></label>` : '')
      + (kind === 'incident' ? `<div class="rep-conns"><input type="text" id="rep-filter" placeholder="🔍 ${esc(t('rep_filter'))}" aria-label="${esc(t('rep_filter'))}"> <span class="pill" id="rep-chosen"></span><div class="rep-list" id="rep-list"></div></div>` : '')
      + (kind === 'inventory' ? '' : dates) + `<button id="rep-go">${esc(t('rep_make'))}</button>`;
    if (kind === 'incident') { $('rep-filter').oninput = connList; connList(); }
    $('rep-go').onclick = make;
  }

  async function make() {
    const qs = new URLSearchParams();
    if (kind === 'activity') {
      if (!$('rep-user').value) { showToast(t('rep_need_user'), 'warning'); return; }
      qs.set('user', $('rep-user').value);
    }
    if (kind === 'incident') {
      if (!chosen.size) { showToast(t('rep_need_conn'), 'warning'); return; }
      qs.set('conn', [...chosen].join(','));
    }
    if (kind !== 'inventory') { qs.set('from', $('rep-from').value); qs.set('to', $('rep-to').value); }
    const mine = ++seq, q = kind + '?' + qs;
    const done = busyButton($('rep-go'), t('loading'));
    if (!done) return;
    try {
      const data = await get(q);
      if (mine === seq) { report = data; query = q; draw(); }
    } catch (e) { showToast(e.message, 'error', 8000); } finally { done(); }
  }

  window.adminReports = async function () {
    if (!$('rep-css')) { const st = document.createElement('style'); st.id = 'rep-css'; st.textContent = CSS; document.head.appendChild(st); }
    const body = $('admin-body');
    const mine = ++seq;
    report = null;
    try { options = await get('options'); } catch (e) { if (mine === seq && adminTab === 'reports') body.innerHTML = `<div class="fm-error">${esc(e.message)}</div>`; return; }
    if (mine !== seq || adminTab !== 'reports') return;
    chosen = new Set([...chosen].filter(id => options.connections.some(c => c.id === id)));
    body.innerHTML = `<div class="rep-kinds">${['inventory', 'activity', 'incident'].map(k => `<button type="button" class="rep-kind" data-kind="${k}"><b>${esc(t('rep_' + k))}</b><span>${esc(t('rep_' + k + '_d'))}</span></button>`).join('')}</div>
      <div class="rep-form" id="rep-form"></div><div id="rep-out"></div>`;
    body.querySelectorAll('.rep-kind').forEach(b => { b.onclick = () => { if (kind === b.dataset.kind) return; kind = b.dataset.kind; seq++; report = null; form(); draw(); }; });
    form();
  };
})();
