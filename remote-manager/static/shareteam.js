// Team-managed shares (#192): members with "operator" or higher may add and edit the
// shared connections and folders, start/stop their tunnels and add/edit those tunnels
// when the owner allows it (three separate switches).
'use strict';

Object.assign(LANGS.en, {
  share_team_title: 'Team management',
  share_allow_edit: 'Operators may add and edit connections and folders',
  share_allow_tunnels: 'Operators may enable and disable (start and stop) tunnels',
  share_allow_tunnel_edit: 'Operators may add, edit and remove tunnels',
  st_edit_tunnels: 'Edit tunnels…',
  st_edit_tunnels_of: 'Tunnels of',
  st_tun_hint: 'Tunnels stay in the owner’s account. Listening on other addresses than 127.0.0.1 and remote forwarding follow the tunnel policies of both the owner and you.',
  st_tun_none: 'No tunnels yet.',
  st_tun_all: 'All tunnels of the share',
  share_team_hint: 'Applies to signed-in people with the operator role or higher, never to guests. New connections and folders stay in your account. Members never see or choose your saved secrets; when a member changes a host, its saved password is removed.',
  st_edit: 'Edit connection…',
  st_new_conn: 'New connection here…',
  st_new_folder: 'New folder…',
  st_rename_folder: 'Rename folder…',
  st_tunnels: 'Tunnels…',
  st_tunnels_of: 'Tunnels of the share',
  st_no_tunnels: 'The shared connections have no tunnels yet. The owner configures them.',
  st_tunnels_denied: 'Tunnels are not allowed for your account or the owner’s account.',
  st_host_hint: 'If you change the host, protocol or jump host without entering a login, the saved login is removed, so it is never sent to a different server. Another jump host keeps it only when WRM already knows this server’s host key.',
  st_dialog_note: 'A shared connection: what you save changes it for its owner and everyone in the share. Saved logins of the owner are never shown; you can enter a password or key instead.',
  tun_load_failed: 'The tunnels could not be loaded, so they cannot be changed now',
  st_keep: 'Saved login of the owner',
  st_keep_d: 'The connection logs in with a key or credential that its owner saved. You cannot see it. Choose Password or Private key to replace it for everyone in the share.',
  st_jump_keep: '— as the owner set it —',
  st_jump_folder: 'as the folder, or direct',
  st_folder_keep: '— stays where it is —',
  st_not_allowed: 'This share does not allow you to edit this.',
  st_login_removed: 'The saved login was removed because the connection now leads elsewhere. Enter a password or key, or ask the owner.',
  st_saved: 'Saved',
  st_start: 'Start',
  st_stop: 'Stop',
  st_running: 'running',
  st_stopped: 'stopped',
});
Object.assign(LANGS.hr, {
  share_team_title: 'Timsko upravljanje',
  share_allow_edit: 'Operateri smiju dodavati i uređivati veze i mape',
  share_allow_tunnels: 'Operateri smiju uključivati i isključivati (pokretati i zaustavljati) tunele',
  share_allow_tunnel_edit: 'Operateri smiju dodavati, uređivati i brisati tunele',
  st_edit_tunnels: 'Uredi tunele…',
  st_edit_tunnels_of: 'Tuneli veze',
  st_tun_hint: 'Tuneli ostaju na računu vlasnika. Slušanje na adresama osim 127.0.0.1 i udaljeno prosljeđivanje slijede pravila tunela i vlasnika i vas.',
  st_tun_none: 'Još nema tunela.',
  st_tun_all: 'Svi tuneli dijeljenja',
  share_team_hint: 'Vrijedi za prijavljene osobe s ulogom operatera ili višom, nikad za goste. Nove veze i mape ostaju na vašem računu. Članovi nikad ne vide niti biraju vaše spremljene tajne; kad član promijeni host, spremljena lozinka se briše.',
  st_edit: 'Uredi vezu…',
  st_new_conn: 'Nova veza ovdje…',
  st_new_folder: 'Nova mapa…',
  st_rename_folder: 'Preimenuj mapu…',
  st_tunnels: 'Tuneli…',
  st_tunnels_of: 'Tuneli dijeljenja',
  st_no_tunnels: 'Dijeljene veze još nemaju tunele. Postavlja ih vlasnik.',
  st_tunnels_denied: 'Tuneli nisu dopušteni vašem računu ili računu vlasnika.',
  st_host_hint: 'Ako promijenite host, protokol ili jump host, a ne upišete prijavu, spremljena prijava se briše, da se nikad ne pošalje drugom poslužitelju. Uz drugi jump host ostaje samo ako WRM već poznaje ključ (host key) ovog poslužitelja.',
  st_dialog_note: 'Dijeljena veza: što spremite, mijenja se i vlasniku i svima u dijeljenju. Spremljene prijave vlasnika nikad se ne prikazuju; umjesto njih možete upisati lozinku ili ključ.',
  tun_load_failed: 'Tuneli se nisu učitali pa se sada ne mogu mijenjati',
  st_keep: 'Spremljena prijava vlasnika',
  st_keep_d: 'Veza se prijavljuje ključem ili vjerodajnicom koju je spremio vlasnik. Vi je ne vidite. Odaberite lozinku ili privatni ključ da je zamijenite za sve u dijeljenju.',
  st_jump_keep: '— kako je postavio vlasnik —',
  st_jump_folder: 'kao mapa ili izravno',
  st_folder_keep: '— ostaje gdje jest —',
  st_not_allowed: 'Ovo vam dijeljenje ne dopušta uređivanje.',
  st_login_removed: 'Spremljena prijava je obrisana jer veza sada vodi drugamo. Upišite lozinku ili ključ ili se javite vlasniku.',
  st_saved: 'Spremljeno',
  st_start: 'Pokreni',
  st_stop: 'Zaustavi',
  st_running: 'radi',
  st_stopped: 'zaustavljen',
});

function stGroup(token) {
  if (typeof isCollabMode !== 'undefined' && isCollabMode && token === collab.token) return {folders: collabFolders || [], connections: collabConns || [], share: {...collab.share, perms: collab.perms || {}}};
  return (sharedGroups || []).find(g => g.share && g.share.token === token) || {folders: [], share: {}};
}

// Reloads the tree after a change: the main tree, or the share room's tree.
async function stReload() {
  if (typeof isCollabMode !== 'undefined' && isCollabMode) {
    try {
      const r = await fetch('/api/share/' + encodeURIComponent(collab.id));
      if (r.ok) { const d = await r.json(); collabConns = d.connections || []; collabFolders = d.folders || []; renderCollabTree(); }
    } catch (e) { /* the next reload shows it */ }
    return;
  }
  loadData();
}

async function stFetch(token, path, method, body) {
  const r = await fetch('/api/share-team/' + encodeURIComponent(token) + path, {
    method: method || 'GET',
    headers: {'Content-Type': 'application/json', 'X-WRM-Request': '1'},
    body: body ? JSON.stringify(body) : undefined,
  });
  if (!r.ok) throw new Error(await apiError(r));
  return r.json();
}

// Buttons on the share's label in the tree.
function shareTeamGroupButtons(sh) {
  const p = sh.perms || {};
  const tok = esc(JSON.stringify(sh.token));
  let h = '';
  if (p.manage_tunnels) h += `<button class="icon-btn" style="padding:2px 5px;font-size:11px;" title="${esc(t('st_tunnels'))}" onclick="shareTeamTunnels(${tok})">⇄</button>`;
  return h;
}

// Items for the context menu of a shared connection.
function shareTeamCtxItems(conn, token, perms) {
  const tok = esc(JSON.stringify(token));
  let h = '';
  if (perms.manage_connections) h += `<div class="ctx-item" onclick="shareTeamEditConn(${tok}, ${Number(conn.id)})">✏️ ${esc(t('st_edit'))}</div>`;
  const ssh = conn.protocol === 'SSH' || conn.protocol === 'SFTP';
  if (perms.manage_tunnels && ssh) h += `<div class="ctx-item" onclick="shareTeamTunnels(${tok}, ${Number(conn.id)})">⇄ ${esc(t('st_tunnels'))}</div>`;
  if (perms.edit_tunnels && ssh) h += `<div class="ctx-item" onclick="shareTeamEditTunnels(${tok}, ${Number(conn.id)})">🛠 ${esc(t('st_edit_tunnels'))}</div>`;
  return h ? '<div class="ctx-hr"></div>' + h : '';
}

// Context menu of a shared folder.
function shareTeamFolderCtx(e, f, sh) {
  const p = sh.perms || {};
  if (!p.manage_connections) return;
  e.preventDefault(); e.stopPropagation();
  const tok = esc(JSON.stringify(sh.token));
  const menu = document.getElementById('dyn-ctx-menu');
  menu.innerHTML = `<div class="ctx-section">${esc(f.name)}</div>
    <div class="ctx-item" onclick="shareTeamEditConn(${tok}, 0, ${Number(f.id)})">＋ ${esc(t('st_new_conn'))}</div>
    <div class="ctx-item" onclick="shareTeamNewFolder(${tok}, ${Number(f.id)})">📁 ${esc(t('st_new_folder'))}</div>
    <div class="ctx-item" onclick="shareTeamRenameFolder(${tok}, ${Number(f.id)})">✏️ ${esc(t('st_rename_folder'))}</div>`;
  showCtx('dyn-ctx-menu', e.clientX, e.clientY);
}

function stModal(id, inner) {
  document.getElementById(id)?.remove();
  const m = document.createElement('div');
  m.id = id; m.className = 'modal-overlay open'; m.style.zIndex = 9700;
  m.innerHTML = `<div class="modal" style="width:min(520px,calc(calc(100vw / var(--uiz, 1)) - 24px))">${inner}</div>`;
  m.addEventListener('click', ev => { if (ev.target === m) m.remove(); });
  document.body.appendChild(m);
  return m;
}

// ── The connection dialog for a shared connection (#209) ──
// The same dialog as for your own connections. What belongs to the owner only is hidden
// (class own-only): stored keys and credentials, proxy, monitoring, out-of-band management,
// remote desktop options. The server checks every field again (share_team.go).
function stFolderPath(list, f) {
  const parts = [], seen = new Set();
  for (let cur = f; cur && !seen.has(cur.id); cur = list.find(x => x.id === cur.parent_id)) { seen.add(cur.id); parts.unshift(cur.name); }
  return parts.join(' / ');
}

function shareConnDialogEnd() {
  connShare = null;
  document.getElementById('modal-conn').classList.remove('share-conn', 'share-tun-only');
  document.getElementById('m-tun-box').classList.remove('own-only');
  const serial = document.getElementById('opt-serial'), on = !!(currentUser && currentUser.policy && currentUser.policy.serial);
  serial.hidden = serial.disabled = !on;
  updateFolderSelects();
}

// Members log in with their own password or pasted key; the owner's saved login of another kind
// can only be kept, and only while the protocol stays.
function shareConnAuthAllowed(method, protocol) {
  if (method !== 'SHARE_KEEP') return method === 'PASSWORD' || method === 'KEY';
  const c = connShare.conn;
  return !!c.id && !['PASSWORD', 'KEY'].includes(c.auth_method) && c.protocol === protocol;
}

function shareConnJumpOptions(c, list, conns) {
  const cur = c.jump_hidden ? '__keep' : c.jump_choice == null ? '' : String(c.jump_choice);
  const opts = conns.filter(x => x.id !== c.id && (x.protocol === 'SSH' || x.protocol === 'SFTP'))
    .map(x => ({id: x.id, text: [stFolderPath(list, list.find(f => f.id === x.folder_id)), x.name].filter(Boolean).join(' / ')}))
    .sort((a, b) => byText(a.text, b.text));
  const sel = document.getElementById('m-jump');
  sel.innerHTML = (c.jump_hidden ? `<option value="__keep">${esc(t('st_jump_keep'))}</option>` : '')
    + `<option value="">— ${esc(t('st_jump_folder'))} —</option><option value="-1">— ${esc(t('jump_direct'))} —</option>`
    + opts.map(o => `<option value="${Number(o.id)}">${esc(o.text)}</option>`).join('');
  sel.onchange = null;
  sel.value = cur;
  return sel.value;
}

// what: 'tunnels' opens the tunnel section; with only the right to edit tunnels it shows nothing else.
async function shareTeamEditConn(token, id, folderId, what) {
  const seq = ++connDialogSeq;
  const g = stGroup(token), perms = (g.share || {}).perms || {};
  if (!perms.manage_connections && !(id && perms.edit_tunnels)) { showToast(t('st_not_allowed'), 'warning'); return; }
  const list = g.folders || [], shared = g.connections || [];
  let c = {name: '', protocol: 'SSH', host: '', username: '', auth_method: 'PASSWORD', folder_id: folderId || null, tags: [], notes: '', has_password: false};
  if (id && perms.manage_connections) {
    try { c = await stFetch(token, '/connections/' + id); } catch (e) { showToast(e.message, 'error'); return; }
  } else if (id) c = {...c, ...(shared.find(x => x.id === id) || {id})};
  if (seq !== connDialogSeq) return; // another connection was opened meanwhile
  const el = x => document.getElementById(x), modal = el('modal-conn');
  connShare = {token, conn: c, tunnelsOnly: !perms.manage_connections, editTunnels: !!perms.edit_tunnels, base: '/api/share-team/' + encodeURIComponent(token)};
  modal.classList.add('share-conn');
  modal.classList.toggle('share-tun-only', connShare.tunnelsOnly);
  el('conn-modal-title').textContent = (connShare.tunnelsOnly ? t('st_edit_tunnels_of') + ' ' + (c.name || '') : id ? t('edit_connection_title') : t('new_connection_title'))
    + ' · 🤝 ' + ((g.share || {}).name || '');
  el('m-share-note').textContent = connShare.tunnelsOnly ? t('st_tun_hint') : t('st_dialog_note') + (id ? ' ' + t('st_host_hint') : '');
  el('m-id').value = id || ''; el('m-id').dataset.save = '';
  el('m-name').value = c.name || ''; el('m-host').value = c.host || ''; el('m-user').value = c.username || '';
  el('m-name-host').checked = false; onNameFromHost();
  visualPicker('m', c.label);
  el('m-webpath').value = c.web_path || '';
  el('m-tags').value = (c.tags || []).join(', '); renderTagSuggestions();
  el('m-notes').value = c.notes || ''; el('m-notes-box').open = !!c.notes;
  const folderSel = el('m-folder');
  // A connection that is shared by itself can sit outside the shared folders: it stays there.
  folderSel.innerHTML = (c.folder_id && list.some(f => f.id === c.folder_id) ? '' : `<option value="">${esc(id ? t('st_folder_keep') : t('no_folder'))}</option>`)
    + list.map(f => ({id: f.id, text: stFolderPath(list, f)})).sort((a, b) => byText(a.text, b.text))
      .map(f => `<option value="${Number(f.id)}">${esc(f.text)}</option>`).join('');
  folderSel.value = c.folder_id && list.some(f => f.id === c.folder_id) ? c.folder_id : '';
  const serial = el('opt-serial');
  serial.hidden = serial.disabled = c.protocol !== 'SERIAL';
  el('m-proto').value = c.protocol;
  connShare.jump = shareConnJumpOptions(c, list, shared);
  el('m-pass').value = ''; el('m-key').value = ''; el('m-keypath').value = '';
  el('m-pass').type = 'password'; el('m-pass-clear').checked = el('m-key-clear').checked = false;
  el('m-pass').placeholder = c.has_password ? '••••••••' : '';
  el('m-key').placeholder = c.has_private_key ? '•••••••• (' + t('secret_stored') + ')' : t('paste_private_key');
  el('m-pass-note').style.display = c.has_password ? 'block' : 'none';
  el('m-key-note').style.display = c.has_private_key ? 'block' : 'none';
  el('m-reveal').dataset.conn = ''; el('m-reveal').dataset.auth = '';
  onProtoChange();
  el('m-auth').value = ['PASSWORD', 'KEY'].includes(c.auth_method) ? c.auth_method : 'SHARE_KEEP';
  onAuthMethodChange();
  el('m-tun-box').classList.toggle('own-only', !connShare.editTunnels);
  loadConnTunnels(connShare.editTunnels && id ? id : 0, what === 'tunnels', id ? connShare.base + '/connections/' + id + '/tunnels' : '');
  const tr = el('conn-test-result'); tr.className = 'conn-test-result'; tr.textContent = '';
  modal.classList.add('open');
  if (!connShare.tunnelsOnly) setTimeout(() => { if (!modal.contains(document.activeElement)) el('m-name').focus(); }, 50);
}

async function shareConnSave() {
  const s = connShare, dialog = connDialogSeq, el = x => document.getElementById(x);
  let id = Number(el('m-id').value) || 0;
  const isNew = !id, protocol = el('m-proto').value, auth = el('m-auth').value;
  const tunnels = s.editTunnels && tunnelEditor.dirty && (protocol === 'SSH' || protocol === 'SFTP') ? readTunnelRows() : null;
  const body = {name: el('m-name').value.trim(), protocol, host: el('m-host').value.trim(), username: el('m-user').value.trim(),
    web_path: el('m-webpath').value.trim(), tags: splitTagInput(el('m-tags').value), notes: el('m-notes').value, label: visualValue('m')};
  if (el('m-folder').value) body.folder_id = Number(el('m-folder').value);
  // Only what was changed: the rest stays exactly as the owner has it, also when the owner
  // changed it while this dialog was open.
  if (!isNew) {
    const c = s.conn, was = {name: c.name, protocol: c.protocol, host: c.host, username: c.username, web_path: c.web_path,
      tags: c.tags, notes: c.notes, label: {color: (c.label || {}).color || '', icon: (c.label || {}).icon || ''}, folder_id: c.folder_id};
    Object.keys(body).forEach(k => { if (JSON.stringify(body[k]) === JSON.stringify(was[k] == null ? '' : was[k])) delete body[k]; });
  }
  if (el('m-jump').value !== s.jump) body.jump_id = el('m-jump').value === '' ? null : Number(el('m-jump').value);
  if (auth === 'PASSWORD' || auth === 'KEY') {
    if (isNew || auth !== s.conn.auth_method) body.auth_method = auth;
    if (auth === 'PASSWORD' && el('m-pass').value) body.password = el('m-pass').value;
    if (auth === 'KEY' && el('m-key').value.trim()) body.private_key = el('m-key').value;
  }
  if (!s.tunnelsOnly && (!el('m-name').value.trim() || !el('m-host').value.trim())) { showToast(t('name_host_required'), 'warning'); return; }
  const done = busyButton(el('conn-save-btn'), t('saving'));
  if (!done) return;
  try {
    let saved = {};
    if (!s.tunnelsOnly) {
      saved = await stFetch(s.token, '/connections' + (id ? '/' + id : ''), id ? 'PUT' : 'POST', body);
      id = id || saved.id;
      if (saved.login_removed) showToast(t('st_login_removed'), 'warning', 8000);
      // If the tunnels fail now, saving again changes this connection instead of adding a second one.
      if (dialog === connDialogSeq) { el('m-id').value = id; s.conn = saved; s.jump = el('m-jump').value; }
    }
    if (tunnels) {
      try { await stFetch(s.token, '/connections/' + id + '/tunnels', 'PUT', tunnels); } catch (e) {
        showToast(t('tun_save_failed') + ': ' + e.message, 'error', 8000); stReload(); return;
      }
    }
    if (dialog === connDialogSeq) { closeModal('modal-conn'); el('m-pass').value = ''; el('m-key').value = ''; tunnelEditor.dirty = false; }
    showToast(t(s.tunnelsOnly ? 'st_saved' : isNew ? 'connection_created' : 'connection_updated'), 'success');
    stReload();
  } catch (e) { showToast(e.message, 'error', 8000); } finally { done(); }
}

async function shareTeamNewFolder(token, parentId) {
  const name = await uiPrompt(t('st_new_folder'), '');
  if (!name) return;
  try { await stFetch(token, '/folders', 'POST', {name, parent_id: parentId}); stReload(); } catch (e) { showToast(e.message, 'error'); }
}

async function shareTeamRenameFolder(token, id) {
  const f = (stGroup(token).folders || []).find(x => x.id === id) || {};
  const name = await uiPrompt(t('st_rename_folder'), f.name || '');
  if (!name) return;
  try { await stFetch(token, '/folders/' + id, 'PUT', {name}); stReload(); } catch (e) { showToast(e.message, 'error'); }
}

// connId limits the list to one connection; without it every tunnel of the share is listed.
async function shareTeamTunnels(token, connId) {
  let data;
  try { data = await stFetch(token, '/tunnels'); } catch (e) { showToast(e.message, 'error'); return; }
  const tok = esc(JSON.stringify(token));
  const only = Number(connId) || 0;
  const list = (data.tunnels || []).filter(x => !only || x.conn_id === only);
  const connName = only ? ((stGroup(token).connections || []).find(c => c.id === only) || {}).name || (list[0] || {}).connection || '' : '';
  const rows = list.map(x => {
    const on = x.state && !['stopped', 'waiting'].includes(x.state);
    const bind = x.kind === 'remote' ? '' : esc((x.bind_host || '127.0.0.1') + ':' + (x.bind_port || ''));
    return `<tr><td>${esc(x.name || x.key)}<div class="sub">${esc(only ? '' : x.connection || '')}</div></td>
      <td>${bind} → ${esc((x.target_host || '') + ':' + (x.target_port || ''))}</td>
      <td>${esc(on ? t('st_running') : t('st_stopped'))}</td>
      <td>${data.allowed ? `<button class="btn-sec" onclick="shareTeamTunnelAction(${tok}, ${esc(JSON.stringify(x.key))}, ${jsq(on ? 'stop' : 'start')}, ${only})">${esc(on ? t('st_stop') : t('st_start'))}</button>` : ''}</td></tr>`;
  }).join('');
  const m = stModal('st-tun-modal', `<h3>${esc(t(only ? 'st_edit_tunnels_of' : 'st_tunnels_of'))} · ${esc(only ? connName : (stGroup(token).share || {}).name || '')}</h3>
    ${data.allowed ? '' : `<p style="color:var(--yellow);">${esc(t('st_tunnels_denied'))}</p>`}
    ${rows ? `<div style="overflow:auto;"><table class="data-table" style="width:100%;">${rows}</table></div>` : `<p>${esc(t(only ? 'st_tun_none' : 'st_no_tunnels'))}</p>`}
    <div class="modal-footer">${only && data.tunnels.length > list.length ? `<button class="btn-sec" id="st-tun-all">${esc(t('st_tun_all'))}</button>` : ''}<button class="btn-sec" id="st-tun-close">${esc(t('close'))}</button></div>`);
  m.querySelector('#st-tun-close').onclick = () => m.remove();
  const all = m.querySelector('#st-tun-all');
  if (all) all.onclick = () => shareTeamTunnels(token);
}

async function shareTeamTunnelAction(token, key, action, connId) {
  try { await stFetch(token, '/tunnels/' + encodeURIComponent(key) + '/' + action, 'POST'); } catch (e) { showToast(e.message, 'error'); }
  shareTeamTunnels(token, connId);
}

// The tunnels of one shared SSH connection, in the connection dialog ("add and edit tunnels" switch).
function shareTeamEditTunnels(token, connId) { return shareTeamEditConn(token, connId, null, 'tunnels'); }
