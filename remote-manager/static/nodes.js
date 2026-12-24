/* Copyright 2026 vedranius and WRM contributors
   SPDX-License-Identifier: Apache-2.0 */

// Admin → Nodes: the WRM servers that share one PostgreSQL database, what runs on each of them, and
// what is wrong. With one server the page says so.
(function () {
  'use strict';
  Object.assign(LANGS.en, {
    adm_nodes: 'Nodes',
    adin_nodes: 'The WRM servers that work together on one database: which of them run, and what runs on each.',
    nd_help: 'How this works', nd_node: 'Node', nd_nodes: 'Nodes', nd_open: 'Show the nodes', nd_running_n: 'running: {n}',
    nd_off: 'WRM runs as one server here. With a PostgreSQL database several servers can share the work, and people can go on when one of them fails or is being maintained.',
    nd_off_sqlite: 'This installation uses a SQLite file and would have to move to PostgreSQL first.',
    nd_leader: 'leader', nd_leader_d: 'Serves sign-ins and does the work that belongs to no user, such as backups, mail and the SIEM export.', nd_this: 'serves you', nd_this_d: 'Your own terminals, transfers and jobs run on this node.',
    nd_st_running: 'running', nd_st_silent: 'does not answer', nd_st_stopped: 'stopped', nd_st_gone: 'gone', nd_st_foreign: 'not trusted',
    nd_no_leader: 'No node leads now. Another one takes over in less than a minute; until then nobody can sign in, and backups, mail and the SIEM export wait.',
    nd_alone: 'Only one node runs. When it stops, nobody can use WRM until a node starts again.',
    nd_silent_d: 'It has reported to the database, but node {n} cannot reach it at {a}. If this lasts longer than a minute, check the firewall between the nodes and WRM_NODE_ADDRESS there. Until it answers, its users can work only when they reach that node directly.',
    nd_gone_d: 'It has not reported since {t}: it was killed, the server is down, or it cannot reach the database. Its users continue at another node. If it still runs without the database, it ends what is open there by itself, about two minutes after it lost it.',
    nd_foreign_d: 'This entry was not made with the encryption key of this installation, so WRM ignores it. After a change of that key an old entry looks like this. If you cannot explain it, find out who can write to the database.',
    nd_differs_d: 'Not set as on the leader: {v}. All nodes need the same environment, otherwise WRM behaves differently depending on the node.',
    nd_version_d: 'Runs {v}, the leader runs {l}. Install the same version on all nodes.',
    nd_server: 'Server', nd_address: 'Address for the other nodes', nd_key: 'Encryption key', nd_started: 'Started', nd_beat: 'Last heartbeat', nd_ago: '{n} s ago',
    nd_n_users: 'Users', nd_n_users_d: 'People whose terminals, files and jobs run on this node', nd_n_terminals: 'Terminals', nd_n_desktops: 'Desktops', nd_n_ai_sessions: 'AI sessions', nd_n_tunnels: 'Tunnels',
    nd_remove: 'Remove', nd_remove_q: 'Remove node {n} from this list? If WRM starts there again, the node comes back by itself.', nd_removed: 'Removed',
    nd_not_reached: 'A WRM node did not answer. It gets this order as soon as it does.',
    nd_lists_silent: 'These nodes did not answer, so what runs there is missing below: {n}.',
    nd_here: 'This is about the node {n}, which serves you now. Every node has its own installation.', nd_here_pc: 'This computer is the node {n}, which serves you now. Programs on the computers of the other nodes are offered there.', nd_here_how: 'On another node?',
    nd_over_d: 'Uptime, HTTPS, voice relay, system, ipmitool and remote desktop are those of this node.',
  });
  Object.assign(LANGS.hr, {
    adm_nodes: 'Čvorovi',
    adin_nodes: 'WRM poslužitelji koji zajedno rade na jednoj bazi: koji od njih rade i što se na kojem izvodi.',
    nd_help: 'Kako ovo radi', nd_node: 'Čvor', nd_nodes: 'Čvorovi', nd_open: 'Prikaži čvorove', nd_running_n: 'radi: {n}',
    nd_off: 'WRM ovdje radi kao jedan poslužitelj. Uz bazu PostgreSQL posao može dijeliti više poslužitelja, pa ljudi mogu nastaviti raditi i kad jedan od njih stane ili je na održavanju.',
    nd_off_sqlite: 'Ova instalacija koristi SQLite datoteku, pa bi prvo trebala prijeći na PostgreSQL.',
    nd_leader: 'voditelj', nd_leader_d: 'Obrađuje prijave i radi ono što ne pripada nijednom korisniku, na primjer backupove, poštu i slanje u SIEM.', nd_this: 'poslužuje te', nd_this_d: 'Na ovom se čvoru izvode tvoji terminali, prijenosi i poslovi.',
    nd_st_running: 'radi', nd_st_silent: 'ne odgovara', nd_st_stopped: 'zaustavljen', nd_st_gone: 'nestao', nd_st_foreign: 'nepouzdan',
    nd_no_leader: 'Trenutačno nema voditelja. Drugi čvor preuzima za manje od minute; dotad se nitko ne može prijaviti, a backupovi, pošta i slanje u SIEM čekaju.',
    nd_alone: 'Radi samo jedan čvor. Kad on stane, WRM nitko ne može koristiti dok se neki čvor ponovno ne pokrene.',
    nd_silent_d: 'Javio se bazi, ali čvor {n} ne može doći do njega na {a}. Ako to traje dulje od minute, provjeri vatrozid između čvorova i WRM_NODE_ADDRESS na njemu. Dok ne odgovori, njegovi korisnici mogu raditi samo kad dođu izravno na taj čvor.',
    nd_gone_d: 'Ne javlja se od {t}: ubijen je, poslužitelj ne radi ili ne može doći do baze. Njegovi korisnici nastavljaju na drugom čvoru. Ako i dalje radi bez baze, sam završava ono što je na njemu otvoreno, oko dvije minute nakon što ju je izgubio.',
    nd_foreign_d: 'Ovaj zapis nije napravljen ključem za šifriranje ove instalacije, pa ga WRM zanemaruje. Tako izgleda stari zapis nakon promjene tog ključa. Ako ga ne možeš objasniti, saznaj tko može pisati u bazu.',
    nd_differs_d: 'Nije postavljeno kao na voditelju: {v}. Svi čvorovi trebaju isto okruženje, inače se WRM ponaša različito ovisno o čvoru.',
    nd_version_d: 'Na njemu je {v}, a na voditelju {l}. Instaliraj istu verziju na sve čvorove.',
    nd_server: 'Poslužitelj', nd_address: 'Adresa za druge čvorove', nd_key: 'Ključ za šifriranje', nd_started: 'Pokrenut', nd_beat: 'Zadnje javljanje', nd_ago: 'prije {n} s',
    nd_n_users: 'Korisnici', nd_n_users_d: 'Ljudi čiji se terminali, datoteke i poslovi izvode na ovom čvoru', nd_n_terminals: 'Terminali', nd_n_desktops: 'Radne površine', nd_n_ai_sessions: 'AI sesije', nd_n_tunnels: 'Tuneli',
    nd_remove: 'Ukloni', nd_remove_q: 'Ukloniti čvor {n} s ovog popisa? Ako se WRM ondje opet pokrene, čvor se sam vraća.', nd_removed: 'Uklonjeno',
    nd_not_reached: 'Jedan WRM čvor nije odgovorio. Dobit će ovaj nalog čim odgovori.',
    nd_lists_silent: 'Ovi čvorovi nisu odgovorili, pa niže nedostaje ono što se na njima izvodi: {n}.',
    nd_here: 'Odnosi se na čvor {n}, koji te sada poslužuje. Svaki čvor ima svoju instalaciju.', nd_here_pc: 'Ovo računalo je čvor {n}, koji te sada poslužuje. Programi na računalima drugih čvorova nude se ondje.', nd_here_how: 'Na drugom čvoru?',
    nd_over_d: 'Vrijeme rada, HTTPS, glasovni relej, sustav, ipmitool i udaljena radna površina odnose se na ovaj čvor.',
  });

  let poll = null;

  const fill = (key, v) => t(key).replace(/\{(\w)\}/g, (m, k) => k in v ? v[k] : m);
  const shown = () => adminTab === 'nodes' && document.getElementById('modal-admin').classList.contains('open');
  const hint = (text, cls) => `<div class="hint-box ${cls || 'warn'}">${esc(text)}</div>`;
  const pill = (text, cls, title) => `<span class="pill ${cls}"${title ? ` title="${esc(title)}"` : ''}>${esc(text)}</span>`;
  const STATE = {running: 'ok', silent: 'bad', stopped: '', gone: 'warn', foreign: 'bad'};
  const COUNTS = ['terminals', 'desktops', 'ai_sessions', 'tunnels'];

  function nodeHTML(n, view) {
    const up = n.state === 'running' || n.state === 'silent';
    const lead = view.nodes.find(x => x.leader);
    const facts = [['nd_server', [n.host, n.os].filter(Boolean).join(' · ')], ['version', n.version], ['nd_address', n.address], ['nd_key', n.key], ['nd_started', n.started_at ? fmtTime(n.started_at) : ''],
      ['nd_beat', up ? fill('nd_ago', {n: n.age_s}) : fmtTime(Date.now() / 1000 - n.age_s)]].filter(f => f[1]);
    const counts = up ? `<div class="nd-counts"><span title="${esc(t('nd_n_users_d'))}">${esc(t('nd_n_users'))} <b>${n.users}</b></span>`
      + (n.live ? COUNTS.map(k => `<span>${esc(t('nd_n_' + k))} <b>${n.live[k]}</b></span>`).join('') : '') + '</div>' : '';
    const notes = [];
    if (n.state === 'silent') notes.push(hint(fill('nd_silent_d', {n: view.node, a: n.address}), 'bad'));
    if (n.state === 'gone') notes.push(hint(fill('nd_gone_d', {t: fmtTime(Date.now() / 1000 - n.age_s)})));
    if (n.state === 'foreign') notes.push(hint(t('nd_foreign_d'), 'bad'));
    if (up && lead && lead.version !== n.version) notes.push(hint(fill('nd_version_d', {v: n.version, l: lead.version})));
    if ((n.differs || []).length) notes.push(hint(fill('nd_differs_d', {v: n.differs.join(', ')})));
    return `<div class="share-card" data-node="${esc(n.name)}"><div class="sc-top"><span class="sc-name">${esc(n.name)}</span>${n.name === view.node ? pill(t('nd_this'), 'info', t('nd_this_d')) : ''}${n.leader ? pill(t('nd_leader'), 'info', t('nd_leader_d')) : ''}${pill(t('nd_st_' + n.state), STATE[n.state] || '')}</div>
      ${counts}<div class="nd-facts">${facts.map(([k, v]) => `<span>${esc(t(k))}: <b>${esc(v)}</b></span>`).join('')}</div>${notes.join('')}
      ${!up && currentUser.is_admin ? `<div class="sc-actions"><button type="button" class="btn-sec btn-sm" data-remove="${esc(n.name)}">${esc(t('nd_remove'))}</button></div>` : ''}</div>`;
  }

  function pageHTML(view) {
    const help = `<div class="bk-actions"><button type="button" class="btn-sec btn-sm" data-help>${esc(t('nd_help'))}</button></div>`;
    if (!view.enabled) return hint(t('nd_off') + (view.postgres ? '' : ' ' + t('nd_off_sqlite')), 'info') + help;
    const top = [];
    if (!view.leader) top.push(hint(t('nd_no_leader'), 'bad'));
    if (view.nodes.filter(n => n.state === 'running' || n.state === 'silent').length < 2) top.push(hint(t('nd_alone')));
    return top.join('') + view.nodes.map(n => nodeHTML(n, view)).join('') + help;
  }

  function render(view) {
    const body = document.getElementById('admin-body');
    body.innerHTML = `<div id="nd-page">${pageHTML(view)}</div>`;
    body.firstElementChild.addEventListener('click', onClick);
    clearTimeout(poll);
    if (view.enabled) poll = setTimeout(refresh, 10000);
  }

  async function refresh() {
    if (!shown()) return;
    const res = await fetch('/api/admin/nodes').catch(() => null);
    if (!shown()) return;
    const view = res && res.ok ? await res.json().catch(() => null) : null;
    if (!shown()) return;
    if (view) render(view);
    else poll = setTimeout(refresh, 10000); // the node that served the page may be the one that is gone
  }

  async function onClick(ev) {
    if (ev.target.closest('[data-help]')) { openHelp('nodes'); return; }
    const b = ev.target.closest('[data-remove]');
    if (!b || !(await uiConfirm(fill('nd_remove_q', {n: b.dataset.remove}), {okText: t('nd_remove'), danger: true}))) return;
    const res = await fetch('/api/admin/nodes/' + encodeURIComponent(b.dataset.remove), {method: 'DELETE'});
    if (!res.ok) { showToast(await apiError(res), 'error', 6000); if (shown()) refresh(); return; }
    showToast(t('nd_removed'), 'success');
    const view = await res.json();
    if (shown()) render(view);
  }

  async function adminNodes() {
    const res = await fetch('/api/admin/nodes');
    const view = res.ok ? await res.json() : null, why = res.ok ? '' : await apiError(res);
    if (!shown()) return;
    if (view) render(view);
    else document.getElementById('admin-body').innerHTML = `<div class="fm-error">${esc(why)}</div>`;
  }

  // ── what the overview shows of the nodes ──

  // tag names the node of an entry in a list of all nodes.
  const tag = x => x.node ? `<div class="sub">${esc(t('nd_node'))}: ${esc(x.node)}</div>` : '';
  const link = () => window.wrmSimpleMode && !wrmSimpleMode.allowsAdminTab('nodes') ? '' : ` <a href="#" style="white-space:nowrap;" onclick="showAdminTab('nodes');return false;">${esc(t('nd_open'))}</a>`;
  const NOTE = 'font-family:var(--font-ui);font-size:11.5px;font-weight:400;line-height:1.5;color:var(--text2);margin:4px 0;word-break:normal;overflow-wrap:anywhere;';
  const overview = st => st.node ? `<div class="kv"><div class="k">${esc(t('nd_node'))}</div><div class="v small" style="word-break:normal;overflow-wrap:anywhere;">${esc(st.node)} · ${esc(fill('nd_running_n', {n: st.nodes_running}))}${link()}<div style="${NOTE}">${esc(t('nd_over_d'))}</div></div></div>` : '';
  const silent = st => (st.nodes_silent || []).length ? hint(fill('nd_lists_silent', {n: st.nodes_silent.join(', ')})) : '';

  // here stands next to a button for something that is installed on one machine. node is empty with one server.
  const here = (node, text) => node ? `<div class="nd-here" style="${NOTE}">${esc(fill(text || 'nd_here', {n: node}))}`
    + (currentUser && currentUser.is_admin ? ` <a href="#" style="white-space:nowrap;" onclick="openHelp('nodes');return false;">${esc(t('nd_here_how'))}</a>` : '') + '</div>' : '';

  // notReached tells that nodes did not take an order yet.
  const notReached = r => { if (r && r.nodes_not_reached) showToast(t('nd_not_reached'), 'warning', 8000); };

  window.adminNodes = adminNodes;
  window.wrmNodes = {pageHTML, tag, overview, silent, here, notReached};
})();
