// WRM PRO command palette (v14.25.0): Ctrl/Cmd+K opens connections, actions and help
// articles without hunting through menus. It reuses the same actions and permissions as
// the normal UI and never performs changes directly.
(function () {
  'use strict';
  if (typeof LANGS !== 'undefined') {
    Object.assign(LANGS.en, {
      pal_t: 'Search and commands (Ctrl+K)',
      pal_lbl: 'Search',
      pal_ph: 'Search connections, actions and help…',
      pal_conn: 'Connections',
      pal_act: 'Actions',
      pal_help: 'Help articles',
      pal_recent: 'Recent',
      pal_none: 'No matches',
      pal_hint: '↑ ↓ select · Enter open · Esc close',
      pal_lock: 'Lock now',
      pal_win: 'Open windows',
      pal_panel: 'Panels',
      pal_win_ssh: 'SSH',
      pal_win_sftp: 'Files',
      pal_win_desk: 'Desktop',
      pal_win_web: 'Web',
      pal_win_addon: 'Addon',
      pal_win_connected: 'connected',
      pal_win_connecting: 'connecting',
      pal_win_reconnecting: 'reconnecting',
      pal_win_disconnected: 'disconnected',
      pal_win_error: 'error',
      pal_win_focused: 'focused',
      pal_win_blank: 'Empty window',
    });
    Object.assign(LANGS.hr, {
      pal_t: 'Pretraga i naredbe (Ctrl+K)',
      pal_lbl: 'Pretraga',
      pal_ph: 'Traži veze, radnje i pomoć…',
      pal_conn: 'Veze',
      pal_act: 'Radnje',
      pal_help: 'Članci pomoći',
      pal_recent: 'Nedavno',
      pal_none: 'Nema rezultata',
      pal_hint: '↑ ↓ odaberi · Enter otvori · Esc zatvori',
      pal_lock: 'Zaključaj sada',
      pal_win: 'Otvoreni prozori',
      pal_panel: 'Paneli',
      pal_win_ssh: 'SSH',
      pal_win_sftp: 'Datoteke',
      pal_win_desk: 'Radna površina',
      pal_win_web: 'Web',
      pal_win_addon: 'Addon',
      pal_win_connected: 'povezan',
      pal_win_connecting: 'povezivanje',
      pal_win_reconnecting: 'ponovno povezivanje',
      pal_win_disconnected: 'odspojen',
      pal_win_error: 'greška',
      pal_win_focused: 'aktivan',
      pal_win_blank: 'Prazan prozor',
    });
  }

  const CSS = `
  #wrm-palette { position:fixed; inset:0; z-index:14000; display:none; align-items:flex-start; justify-content:center; background:rgba(0,0,0,.52); padding:12vh 12px 24px; box-sizing:border-box; }
  #wrm-palette.open { display:flex; }
  #wrm-palette .wp-box { width:620px; max-width:100%; max-height:72vh; display:flex; flex-direction:column; background:var(--bg2,#171b22); color:var(--text,#e7edf5); border:1px solid var(--border2,#354052); border-radius:12px; box-shadow:0 18px 60px rgba(0,0,0,.55); overflow:hidden; }
  #wrm-palette .wp-in { width:100%; box-sizing:border-box; border:0; border-bottom:1px solid var(--border,#2a3342); background:transparent; color:inherit; font-size:15px; padding:14px 16px; outline:none; }
  #wrm-palette .wp-list { overflow-y:auto; padding:6px; min-height:60px; }
  #wrm-palette .wp-group { font-size:10.5px; text-transform:uppercase; letter-spacing:.08em; color:var(--text3,#8b96a6); padding:8px 10px 4px; }
  #wrm-palette .wp-item { display:flex; align-items:center; gap:10px; padding:8px 10px; border-radius:7px; cursor:pointer; min-width:0; }
  #wrm-palette .wp-item.active, #wrm-palette .wp-item:hover { background:var(--bg4,#293241); }
  #wrm-palette .wp-ico { width:22px; text-align:center; flex:none; }
  #wrm-palette .wp-txt { min-width:0; flex:1; }
  #wrm-palette .wp-title { font-size:12.5px; white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  #wrm-palette .wp-sub { font-size:11px; color:var(--text2,#a7b3c4); white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  #wrm-palette .wp-empty { padding:18px; text-align:center; color:var(--text2,#a7b3c4); font-size:12px; }
  #wrm-palette .wp-foot { border-top:1px solid var(--border,#2a3342); padding:7px 12px; font-size:10.5px; color:var(--text3,#8b96a6); white-space:nowrap; overflow:hidden; text-overflow:ellipsis; }
  @media (max-width: 520px) { #wrm-palette { padding:8vh 8px 12px; } #wrm-palette .wp-box { max-height:82vh; } }
  `;

  let articleItems = [], helpLang = '', helpLoading = false;
  let items = [], active = 0, lastFocus = null, built = false;

  function $(id) { return document.getElementById(id); }
  function userKey() { return 'wrm_palette_recent_' + ((typeof currentUser !== 'undefined' && currentUser && currentUser.id) || 0); }
  function recent() { try { const v = JSON.parse(localStorage.getItem(userKey()) || '[]'); return Array.isArray(v) ? v : []; } catch (_) { return []; } }
  function remember(id) {
    if (!id) return;
    try {
      const list = recent().filter(x => x !== id);
      list.unshift(id);
      localStorage.setItem(userKey(), JSON.stringify(list.slice(0, 12)));
    } catch (_) {}
  }
  function iconFor(c) {
    const p = String((c && c.protocol) || '').toUpperCase();
    if (p === 'RDP' || p === 'VNC' || p === 'TELNET') return '🖥';
    if (p === 'SFTP' || p === 'FTP' || p === 'FTPS') return '📁';
    if (p === 'HTTP' || p === 'HTTPS') return '🌐';
    return '⌨';
  }

  function openConn(c) {
    if (!c) return;
    if (typeof markConnRecent === 'function') markConnRecent(c.id);
    try { if (typeof closeDrawers === 'function') closeDrawers(); } catch (_) {}
    if (typeof isWebConn === 'function' && isWebConn(c)) { openWebConn(c); return; }
    if (typeof isDeskConn === 'function' && isDeskConn(c) && typeof deskBlocked === 'function' && deskBlocked(c)) {
      showToast(t('ux_desk_off'), 'warning', 6000);
      return;
    }
    const wo = addWindow();
    wo.connId = c.id;
    setWinMode(wo.id, defaultWinMode(c));
  }

  function connectionItems() {
    const list = (typeof conns !== 'undefined' && Array.isArray(conns)) ? conns : [];
    return list.filter(c => typeof visible !== 'function' || visible(c)).slice(0, 300).map(c => ({
      id: 'conn:' + c.id, group: 'pal_conn', icon: iconFor(c),
      title: typeof connLabel === 'function' ? connLabel(c) : (c.name || c.host || ('#' + c.id)),
      sub: [c.protocol, c.username, c.host].filter(Boolean).join(' · '),
      keywords: [c.name, c.host, c.username, c.protocol, (c.tags || []).join(' ')].join(' '),
      run: () => openConn(c),
    }));
  }

  function actionItems() {
    const a = [];
    const add = (id, icon, title, sub, run) => a.push({ id: 'act:' + id, group: 'pal_act', icon, title, sub, keywords: id + ' ' + title + ' ' + (sub || ''), run });
    if (typeof openConnModal === 'function') add('new-connection', '＋', t('new_connection'), t('pal_act'), () => openConnModal(null));
    if (typeof addWindow === 'function') add('new-window', '▢', t('new_window_lbl'), t('pal_act'), () => addWindow());
    if (typeof openQuickModal === 'function') add('quick-connect', '⚡', t('quick_title'), t('pal_act'), () => openQuickModal());
    if (typeof openTunnelsPanel === 'function') add('tunnels', '⇄', t('tunnels_lbl'), t('pal_act'), () => openTunnelsPanel());
    if (typeof openMonitoring === 'function') add('monitoring', '📈', t('mon_title'), t('pal_act'), () => openMonitoring());
    if (typeof openGit === 'function') add('git', '⑂', t('git_lbl'), t('pal_act'), () => openGit());
    if (typeof openStorages === 'function') add('storages', '☁', t('stg_title'), t('pal_act'), () => openStorages());
    if (typeof openChains === 'function') add('chains', '⛓', t('chn_title'), t('pal_act'), () => openChains());
    if (typeof openManageShares === 'function') add('shares', '👥', t('shares_lbl'), t('pal_act'), () => openManageShares());
    if (typeof openVault === 'function') add('vault', '🔑', t('vault_lbl'), t('pal_act'), () => openVault());
    if (typeof openSettings === 'function') {
      add('settings', '⚙', t('settings_lbl'), t('pal_act'), () => openSettings());
      add('settings-security', '🛡', t('tab_security'), t('settings_lbl'), () => openSettings('st-security'));
      add('settings-terminal', '⌨', t('tab_terminal'), t('settings_lbl'), () => openSettings('st-terminal'));
      add('settings-ai', '✦', t('adm_ai'), t('settings_lbl'), () => openSettings('st-ai'));
    }
    if (typeof openHelp === 'function') add('help', '?', t('help_t'), t('pal_act'), () => openHelp());
    if (window.wrmAIRail) {
      add('ai-activity', '📡', t('rail_tab'), t('pal_act'), () => wrmAIRail.openRail());
      add('ai-approvals', '⚠', t('rail_inbox_title'), t('pal_act'), () => wrmAIRail.openInbox());
    }
    if (window.wrmActivityCenter) add('activity', '🗂', t('act_title'), t('pal_act'), () => wrmActivityCenter.open());
    if (window.wrmSimpleMode && !wrmSimpleMode.locked()) add('ui-mode', '⇄', t(wrmSimpleMode.isSimple() ? 'ui_mode_switch_adv' : 'ui_mode_switch_simple'), t('pal_act'), () => wrmSimpleMode.toggle());
    if (window.wrmLock && wrmLock.lock) add('lock', '🔒', t('pal_lock'), t('pal_act'), () => wrmLock.lock());
    return a;
  }

  async function loadHelp() {
    const l = (typeof currentLang !== 'undefined' && currentLang) || 'en';
    if (helpLang === l || helpLoading) return;
    helpLoading = true;
    try {
      const r = await fetch('/api/help?lang=' + encodeURIComponent(l));
      if (!r.ok) return;
      const d = await r.json();
      articleItems = (d.articles || []).map(x => ({
        id: 'help:' + x.id, group: 'pal_help', icon: '📖', title: x.title || x.id,
        sub: x.summary || x.section || '', keywords: [x.section, (x.keywords || []).join(' ')].join(' '),
        run: () => { if (typeof openHelp === 'function') openHelp(x.id); },
      }));
      helpLang = l;
      if ($('wrm-palette') && $('wrm-palette').classList.contains('open')) render();
    } catch (_) {} finally { helpLoading = false; }
  }

  function winModeLabel(wo) {
    if (wo.mode === 'ssh') return wo.console ? 'BMC/SOL' : t('pal_win_ssh');
    if (wo.mode === 'sftp') return t('pal_win_sftp');
    if (wo.mode === 'desk') return t('pal_win_desk');
    if (wo.mode === 'web') return t('pal_win_web');
    if (wo.mode === 'addon') return t('pal_win_addon');
    return String(wo.mode || '');
  }
  function winStateLabel(wo) {
    let cls = String(wo.connState || '');
    try {
      if (!cls && wo.el && wo.el.classList) for (const c of wo.el.classList) if (String(c).startsWith('state-')) cls = String(c).slice(6);
    } catch (_) {}
    const key = {connected: 'pal_win_connected', connecting: 'pal_win_connecting', reconnecting: 'pal_win_reconnecting',
      disconnected: 'pal_win_disconnected', error: 'pal_win_error'}[cls];
    return key ? t(key) : '';
  }
  // Open windows (shortcut: Ctrl+K then the server or window name): jump to any terminal, file
  // manager, desktop or addon window, with its connection state.
  function windowItems() {
    const list = (typeof winObjects !== 'undefined' && Array.isArray(winObjects)) ? winObjects : [];
    return list.filter(wo => wo && wo.el).map(wo => {
      const c = typeof winConn === 'function' ? winConn(wo) : null;
      const titleEl = document.getElementById('wt-' + wo.id);
      const title = c ? (typeof connLabel === 'function' ? connLabel(c) : c.name) : ((titleEl && titleEl.textContent.trim()) || t('pal_win_blank'));
      const mode = winModeLabel(wo), st = winStateLabel(wo);
      let focused = false;
      try { focused = !!(wo.el.classList && wo.el.classList.contains('focused')); } catch (_) {}
      return {
        id: 'win:' + wo.id, group: 'pal_win', icon: '🪟', title,
        sub: [mode, st, focused ? t('pal_win_focused') : ''].filter(Boolean).join(' · '),
        keywords: [title, mode, 'window', 'prozor', '#' + wo.id].join(' '),
        run: () => {
          if (typeof closeDrawers === 'function') closeDrawers();
          if (typeof winObjects === 'undefined' || !winObjects.some(x => x.id === wo.id)) return;
          if (typeof focusWindow === 'function') focusWindow(wo.id);
        },
      };
    });
  }
  // Panels of the page layout: jump to a panel or show it when it is hidden.
  function panelItemsPalette() {
    if (!window.wrmLayout || typeof wrmLayout.catalogPanels !== 'function' || !wrmLayout.ready || !wrmLayout.ready()) return [];
    return (wrmLayout.catalogPanels() || []).map(p => ({
      id: 'panel:' + p.id, group: 'pal_panel', icon: p.ico || '▦', title: p.name,
      sub: t('dk_where_' + p.where),
      keywords: ['panel', p.id, p.name].join(' '),
      run: () => {
        if (!window.wrmLayout) return;
        if (wrmLayout.isHidden && wrmLayout.isHidden(p.id)) wrmLayout.show(p.id);
        else wrmLayout.activate(p.id, {reveal: true});
      },
    }));
  }

  function allItems() { return actionItems().concat(windowItems(), connectionItems(), panelItemsPalette(), articleItems()); }

  function matchScore(it, terms) {
    const hay = (it.title + ' ' + (it.sub || '') + ' ' + (it.keywords || '')).toLowerCase();
    for (const term of terms) if (!hay.includes(term)) return -1;
    const title = String(it.title || '').toLowerCase();
    const q = terms.join(' ');
    return title === q ? 0 : title.startsWith(q) ? 1 : title.includes(q) ? 2 : 3;
  }

  function filtered() {
    const input = $('wrm-pal-input');
    const q = input ? input.value.trim().toLowerCase() : '';
    const terms = q.split(/\s+/).filter(Boolean);
    const all = allItems();
    if (!terms.length) {
      const byId = new Map(all.map(x => [x.id, x]));
      const rec = recent().map(id => byId.get(id)).filter(Boolean);
      const seen = new Set(rec.map(x => x.id));
      const pools = actionItems().concat(windowItems(), connectionItems(), panelItemsPalette(), articleItems()).filter(x => !seen.has(x.id));
      return rec.concat(pools).slice(0, 40);
    }
    return all.map(it => ({ it, s: matchScore(it, terms) })).filter(x => x.s >= 0)
      .sort((a, b) => a.s - b.s || String(a.it.title).localeCompare(String(b.it.title)))
      .slice(0, 60).map(x => x.it);
  }

  function ensure() {
    if (built) return;
    built = true;
    const st = document.createElement('style'); st.id = 'wrm-palette-style'; st.textContent = CSS; document.head.appendChild(st);
    const ov = document.createElement('div');
    ov.id = 'wrm-palette';
    ov.setAttribute('role', 'dialog'); ov.setAttribute('aria-modal', 'true'); ov.setAttribute('aria-label', 'Command palette');
    ov.innerHTML = `<div class="wp-box"><input class="wp-in" id="wrm-pal-input" type="search" autocomplete="off" spellcheck="false" aria-controls="wrm-pal-list" aria-autocomplete="list" role="combobox" aria-expanded="true"><div class="wp-list" id="wrm-pal-list" role="listbox"></div><div class="wp-foot"></div></div>`;
    document.body.appendChild(ov);
    ov.addEventListener('mousedown', e => { if (e.target === ov) close(); });
    const inp = $('wrm-pal-input');
    inp.addEventListener('input', () => { active = 0; render(); });
    inp.addEventListener('keydown', e => {
      if (e.key === 'ArrowDown') { e.preventDefault(); active = Math.min(items.length - 1, active + 1); paintActive(); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); active = Math.max(0, active - 1); paintActive(); }
      else if (e.key === 'Enter') { e.preventDefault(); choose(active); }
      else if (e.key === 'Escape') { e.preventDefault(); close(); }
      else if (e.key === 'Tab') { e.preventDefault(); }
    });
  }

  function paintActive() {
    const list = $('wrm-pal-list');
    if (!list) return;
    list.querySelectorAll('.wp-item').forEach((el, i) => {
      el.classList.toggle('active', i === active);
      el.setAttribute('aria-selected', i === active ? 'true' : 'false');
      if (i === active && el.scrollIntoView) el.scrollIntoView({block: 'nearest'});
    });
  }

  function render() {
    ensure();
    items = filtered();
    const list = $('wrm-pal-list');
    const foot = document.querySelector('#wrm-palette .wp-foot');
    if (!list) return;
    if (foot) foot.textContent = t('pal_hint');
    if (!items.length) {
      list.innerHTML = `<div class="wp-empty">${esc(t('pal_none'))}</div>`;
      return;
    }
    if (active >= items.length) active = items.length - 1;
    let html = '', lastGroup = '';
    items.forEach((it, i) => {
      if (it.group !== lastGroup) {
        lastGroup = it.group;
        html += `<div class="wp-group">${esc(t(it.group))}</div>`;
      }
      html += `<div class="wp-item${i === active ? ' active' : ''}" role="option" aria-selected="${i === active ? 'true' : 'false'}" data-i="${i}">
        <span class="wp-ico">${esc(it.icon || '•')}</span>
        <span class="wp-txt"><div class="wp-title">${esc(it.title)}</div>${it.sub ? `<div class="wp-sub">${esc(it.sub)}</div>` : ''}</span></div>`;
    });
    list.innerHTML = html;
    list.querySelectorAll('.wp-item').forEach(el => {
      el.addEventListener('mouseenter', () => { active = Number(el.dataset.i) || 0; paintActive(); });
      el.addEventListener('click', () => choose(Number(el.dataset.i) || 0));
    });
  }

  function choose(i) {
    const it = items[i];
    if (!it) return;
    remember(it.id);
    close(false);
    try { it.run(); } catch (e) { if (typeof showToast === 'function') showToast(e.message || String(e), 'error'); }
  }

  function open() {
    ensure();
    lastFocus = document.activeElement;
    const ov = $('wrm-palette');
    if (!ov) return;
    ov.classList.add('open');
    const inp = $('wrm-pal-input');
    if (inp) { inp.value = ''; inp.placeholder = t('pal_ph'); inp.setAttribute('aria-label', t('pal_t')); setTimeout(() => { try { inp.focus(); } catch (_) {} }, 0); }
    active = 0;
    render();
    loadHelp();
  }

  function close(restoreFocus) {
    const ov = $('wrm-palette');
    if (!ov || !ov.classList.contains('open')) return;
    ov.classList.remove('open');
    if (restoreFocus !== false && lastFocus && lastFocus.focus) { try { lastFocus.focus({preventScroll: true}); } catch (_) {} }
  }

  document.addEventListener('keydown', e => {
    if ((e.ctrlKey || e.metaKey) && !e.altKey && String(e.key || '').toLowerCase() === 'k') {
      const ov = $('wrm-palette');
      if (ov && ov.classList.contains('open')) { e.preventDefault(); close(); }
      else { e.preventDefault(); open(); }
      return;
    }
    if (e.key === 'Escape') {
      const ov = $('wrm-palette');
      if (ov && ov.classList.contains('open')) { e.preventDefault(); close(); }
    }
  });

  function initButton() {
    const b = $('btn-palette');
    if (!b) return;
    b.title = t('pal_t');
    b.setAttribute('aria-label', t('pal_t'));
  }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', initButton); else initButton();

  window.wrmPalette = { open, close, _windowItems: windowItems, _panelItems: panelItemsPalette };
})();
