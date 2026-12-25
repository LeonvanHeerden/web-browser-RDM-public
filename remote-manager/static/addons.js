// Addons of WRM PRO (v13.0): Settings → Addons. An addon is a folder under
// <DB>.addons with addon.json that adds a panel and/or a colour theme. A panel
// runs in a sandboxed iframe (sandbox="allow-scripts", no same-origin), so it
// cannot read the page, cookies or other panels; it only gets the small context
// sent through postMessage. Themes are a stylesheet the administrator enabled.
// The server decides everything (manifest, capabilities, who may install): this
// file only shows it.
'use strict';

// Validate the one-time v2 handshake before the panel can use WRM capabilities.
// Kept separate from event lookup so the host boundary can be regression-tested.
function wrmAddonAcceptBridgeMessage(st, d, ports, onMessage, diag) {
  if (!st || st.revoked || st.secureBridge) return false;
  ports = ports || [];
  if (d.type === 'wrm:ready' && (typeof d.bridge_token === 'string' || ports.length > 0)) {
    if (!st.bridgeToken || d.bridge_token !== st.bridgeToken || !ports[0]) return false;
    st.bridgeToken = '';
    st.secureBridge = true;
    st.bridgePort = ports[0];
    st.bridgePort.onmessage = msg => {
      if (!st.revoked && msg.data && msg.data.v === 2) onMessage(st, msg.data);
    };
    if (st.bridgePort.start) st.bridgePort.start();
    st.bridgePort.postMessage({v: 2, type: 'wrm:bridge:ready'});
    onMessage(st, {v: 2, type: 'wrm:ready'});
    return true;
  }
  if (d.v !== 2) {
    st.dropped++;
    diag(st, {kind: 'E_BRIDGE', message: 'message without v: 2 dropped: ' + d.type.slice(0, 40)});
    return false;
  }
  onMessage(st, d);
  return true;
}

// A second load on the same iframe means the addon navigated. Close its private
// port and discard the browsing context before it can issue any more requests.
function wrmAddonFrameLoaded(st, frame, loads, addDiag, banner) {
  loads++;
  if (loads <= 1 || st.frame !== frame) return loads;
  st.revoked = true;
  st.ready = false;
  if (st.bridgePort) { try { st.bridgePort.close(); } catch (_) {} }
  st.bridgePort = null;
  frame.remove();
  st.frame = null;
  addDiag(st, {kind: 'E_BRIDGE_NAVIGATION', message: 'Addon panel navigated; bridge access was revoked. Reload the panel to continue.'});
  banner(st, 'moved');
  return loads;
}

Object.assign(LANGS.en, {
  tab_addons: 'Addons',
  stin_addons: 'Addons extend WRM from inside itself: an extra panel or a colour theme, installed as a ZIP. A panel runs sandboxed and cannot touch the rest of the interface. An administrator installs addons for everybody; each user may also install personal addons that only they see (policy addon_personal).',
  add_intro: 'An addon is a ZIP with addon.json. It can add a panel (a small sandboxed window) and a colour theme. Administrators install for everybody; personal addons are visible only to the user who installed them.',
  add_disclaimer: 'Addons are contributed by the community and are used at your own risk. WRM PRO is a hobby project without a warranty: check what an addon does before you enable it, and prefer addons you trust.',
  add_none: 'No addons are installed.',
  add_install: 'Install an addon (.zip)',
  add_install_d: 'The archive is checked before anything is written: a manifest, a safe layout and declared capabilities. Server code runs only as WebAssembly inside a sandbox.',
  add_pick: 'Choose the .zip file',
  add_go: 'Install',
  add_need_file: 'Choose the .zip file first',
  add_too_big: 'The archive is larger than 20 MB',
  add_installed: 'Addon {name} is installed',
  add_open: 'Open panel',
  add_enable: 'Enable',
  add_disable: 'Disable',
  add_remove: 'Remove',
  add_remove_q: 'Remove the addon {name}? Its files are deleted.',
  add_enabled_toast: 'Addon {name} is enabled',
  add_disabled_toast: 'Addon {name} is disabled',
  add_removed: 'Addon {name} is removed',
  add_by: 'by {author}',
  add_caps: 'Capabilities',
  add_run: 'Run',
  add_run_d: 'Server code runs in a WebAssembly sandbox: it has no files, no network and no environment, and a call is stopped after five seconds. Its output is shown below.',
  add_run_in: 'Input (JSON)',
  add_run_out: 'Result',
  add_run_running: 'Running…',
  add_run_empty: '(no output)',
  add_ai: 'AI addon',
  add_ai_d: 'Describe the addon you want to an AI client: WRM builds the prompt with the manifest, the capabilities this build accepts and the sandbox rules.',
  add_ai_q: 'Create an addon with AI',
  add_ai_help: 'Copy this prompt into the AI client you use (Claude, Codex, OpenCode…) or open the WRM assistant. With the addon tools the assistant can write a draft directly into WRM; otherwise zip the files it returns and install the ZIP above. A draft is never served or executed and never enables itself: you review the diff and install it here. Only what the manifest declares is executed, and server code only as WebAssembly in the sandbox.',
  add_ai_copy: 'Copy prompt',
  add_ai_copied: 'The prompt is copied',
  add_ai_copy_fail: 'The clipboard is not available; the text is selected, copy it with Ctrl+C.',
  add_ai_open: 'Open assistant',
  add_ai_close: 'Close',
  add_community: 'Community library',
  add_community_d: 'Addons published in the public repository "WRM Pro - community public addons". The badge is the trust level recorded in the index; every download must match its SHA-256 before anything is installed.',
  add_community_none: 'The community index is empty or cannot be reached.',
  add_community_install: 'Install from community',
  add_trust_official: 'Official',
  add_trust_reviewed: 'Reviewed',
  add_trust_community: 'Community',
  add_trust_unverified: 'Unverified',
  add_drafts: 'AI drafts',
  add_drafts_d: 'Addons the assistant wrote, kept apart from the installed ones. Review the diff, then install; a new draft is installed disabled and you enable it yourself.',
  add_drafts_none: 'No drafts.',
  add_draft_files: '{n} files',
  add_draft_installed: 'installed {version}',
  add_draft_not_installed: 'not installed',
  add_draft_diff: 'Diff',
  add_draft_install: 'Install draft',
  add_draft_discard: 'Discard',
  add_draft_install_q: 'Install the draft {name}? It goes through the same checks as a ZIP; a new addon stays disabled until you enable it.',
  add_draft_installed_toast: 'Draft {name} is installed; enable it when you are ready',
  add_draft_discarded: 'Draft {name} is discarded',
  add_draft_diff_title: 'Draft {name} compared with the installed addon',
  add_draft_invalid: 'This draft is not valid: {error}',
  add_draft_node_up: 'The newest version of this draft is on the node {node}, which could not send it. Open this page again in a moment.',
  add_draft_node_down: 'The newest version of this draft is on the node {node}, which does not run now. You can use the draft again when that node runs, or discard it.',
  add_draft_empty: '(no changes)',
});

Object.assign(LANGS.hr, {
  tab_addons: 'Dodaci',
  stin_addons: 'Dodaci proširuju WRM iz njega samoga: dodatni panel ili tema boja, instalirani kao ZIP. Panel radi u sandboxu i ne može dirati ostatak sučelja. Administrator instalira dodatke za sve; svaki korisnik može instalirati i osobne dodatke koje vidi samo on (pravilo addon_personal).',
  add_intro: 'Dodatak je ZIP s addon.json. Može dodati panel (mali sandbox prozor) i temu boja. Administratori instaliraju za sve; osobni dodatak vidi samo korisnik koji ga je instalirao.',
  add_disclaimer: 'Dodatke piše zajednica i koristite ih na vlastitu odgovornost. WRM PRO je hobi projekt bez jamstva: provjerite što dodatak radi prije uključivanja i koristite dodatke kojima vjerujete.',
  add_none: 'Nema instaliranih dodataka.',
  add_install: 'Instaliraj dodatak (.zip)',
  add_install_d: 'Arhiva se provjerava prije nego se išta zapiše: manifest, siguran raspored i deklarirane mogućnosti. Kôd na serveru izvodi se samo kao WebAssembly u sandboxu.',
  add_pick: 'Odaberite .zip datoteku',
  add_go: 'Instaliraj',
  add_need_file: 'Prvo odaberite .zip datoteku',
  add_too_big: 'Arhiva je veća od 20 MB',
  add_installed: 'Dodatak {name} je instaliran',
  add_open: 'Otvori panel',
  add_enable: 'Uključi',
  add_disable: 'Isključi',
  add_remove: 'Ukloni',
  add_remove_q: 'Ukloniti dodatak {name}? Njegove datoteke se brišu.',
  add_enabled_toast: 'Dodatak {name} je uključen',
  add_disabled_toast: 'Dodatak {name} je isključen',
  add_removed: 'Dodatak {name} je uklonjen',
  add_by: 'autor {author}',
  add_caps: 'Mogućnosti',
  add_run: 'Pokreni',
  add_run_d: 'Kôd na serveru radi u WebAssembly sandboxu: nema datoteka, mreže ni okoline, a poziv se prekida nakon pet sekundi. Rezultat se prikazuje ispod.',
  add_run_in: 'Ulaz (JSON)',
  add_run_out: 'Rezultat',
  add_run_running: 'Radi…',
  add_run_empty: '(nema izlaza)',
  add_ai: 'AI dodatak',
  add_ai_d: 'Opišite željeni dodatak AI klijentu: WRM sastavlja upit s manifestom, mogućnostima koje ova verzija prihvaća i pravilima sandboxa.',
  add_ai_q: 'Napravi dodatak uz AI',
  add_ai_help: 'Kopirajte ovaj upit u AI klijent koji koristite (Claude, Codex, OpenCode…) ili otvorite WRM asistenta. S addon alatima asistent može izravno napisati skicu u WRM; inače zapakirajte datoteke koje AI vrati u ZIP i instalirajte ga gore. Skica se nikad ne poslužuje ni izvršava i nikad se sama ne uključuje: pregledate razlike i instalirate je ovdje. Izvršava se samo ono što manifest deklarira, a kôd na serveru samo kao WebAssembly u sandboxu.',
  add_ai_copy: 'Kopiraj upit',
  add_ai_copied: 'Upit je kopiran',
  add_ai_copy_fail: 'Međuspremnik nije dostupan; tekst je označen, kopirajte ga s Ctrl+C.',
  add_ai_open: 'Otvori asistenta',
  add_ai_close: 'Zatvori',
  add_community: 'Zajednica',
  add_community_d: 'Dodaci objavljeni u javnom repozitoriju "WRM Pro - community public addons". Značka je razina povjerenja iz indeksa; svako preuzimanje mora odgovarati svom SHA-256 prije nego se išta instalira.',
  add_community_none: 'Indeks zajednice je prazan ili nedostupan.',
  add_community_install: 'Instaliraj iz zajednice',
  add_trust_official: 'Službeno',
  add_trust_reviewed: 'Pregledano',
  add_trust_community: 'Zajednica',
  add_trust_unverified: 'Neprovjereno',
  add_drafts: 'AI skice',
  add_drafts_d: 'Dodaci koje je napisao asistent, odvojeni od instaliranih. Pregledajte razlike i instalirajte; nova skica instalira se isključena i sami je uključujete.',
  add_drafts_none: 'Nema skica.',
  add_draft_files: '{n} datoteka',
  add_draft_installed: 'instalirano {version}',
  add_draft_not_installed: 'nije instalirano',
  add_draft_diff: 'Razlike',
  add_draft_install: 'Instaliraj skicu',
  add_draft_discard: 'Odbaci',
  add_draft_install_q: 'Instalirati skicu {name}? Prolazi iste provjere kao ZIP; novi dodatak ostaje isključen dok ga sami ne uključite.',
  add_draft_installed_toast: 'Skica {name} je instalirana; uključite je kad ste spremni',
  add_draft_discarded: 'Skica {name} je odbačena',
  add_draft_diff_title: 'Skica {name} u odnosu na instalirani dodatak',
  add_draft_invalid: 'Skica nije valjana: {error}',
  add_draft_node_up: 'Najnovija verzija ove skice nalazi se na čvoru {node}, koji je nije uspio poslati. Otvorite ovu stranicu ponovno za koji trenutak.',
  add_draft_node_down: 'Najnovija verzija ove skice nalazi se na čvoru {node}, koji sada ne radi. Skicu možete opet koristiti kad taj čvor proradi ili je odbaciti.',
  add_draft_empty: '(nema promjena)',
});

// v13.9: addon platform v2: personal addons, instances, the server-side store,
// remembered windows, the v2 bridge with a watchdog, and the permission sheet.
Object.assign(LANGS.en, {
  add_scope: 'Install for',
  add_scope_org: 'Everybody (organisation)',
  add_scope_me: 'Only me (personal addon)',
  add_install_me: 'Install a personal addon (.zip)',
  add_install_me_d: 'A personal addon is visible only to you. It runs in the same sandbox as any addon and cannot carry server code.',
  add_personal: 'Personal',
  add_personal_of: 'personal · {user}',
  add_personal_others: 'Personal addons of other users',
  add_personal_others_d: 'Each is visible only to its owner. You can turn one off or remove it. The owner cannot enable an addon that you turned off until you allow it again.',
  add_allow: 'Allow again', add_allow_toast: 'The owner can enable {name} again', add_blocked: 'Turned off by an administrator',
  p_addon_personal_max: 'Personal addons per user', p_addon_personal_max_d: 'How many personal addons one user may have. Installed ones stay when you lower the number.',
  p_addon_personal_mb: 'Space for personal addons (MB)', p_addon_personal_mb_d: 'How much space the unpacked personal addons of one user may take on the WRM server.',
  add_personal_none: 'No user has a personal addon.',
  add_downgrade_q: '{error}\n\nInstall the older version anyway?',
  add_needs_approval: 'This update asks for more than was approved, so it stays off until you approve it again: {list}',
  add_installed_wait: 'Addon {name} is updated and waits for approval',
  add_approve_t: 'Approve addon {name}',
  add_approve_d: 'Enabling the addon allows exactly this. The list is generated by WRM from addon.json, not written by the author.',
  add_approve_new: 'new in this version',
  add_approve_go: 'Approve and enable',
  add_perm_panel: 'Show a window inside WRM. It runs sandboxed: no access to WRM, its cookies or other windows.',
  add_perm_panel_v2: 'Show a window inside WRM. It runs sandboxed with no network of its own: no access to WRM, its cookies, other windows or any other site.',
  add_perm_themes: 'Offer {n} colour theme(s) in Settings → Appearance; a theme is used only by people who pick it.',
  add_perm_store: 'Keep up to {kb} KB of settings per instance on the WRM server.',
  add_perm_store_shared: 'Keep up to {kb} KB of settings per instance on the WRM server, one set shared by everybody and written by administrators.',
  add_perm_notify: 'Show short notifications (at most 5 a minute, repeats are dropped).',
  add_perm_chains: 'Read the state of the chains of whoever opens the window (checked values, scenario, timeline) and check them now. No commands, connections or secrets.',
  add_perm_server: 'Run WebAssembly server code ({exports}) in the sandbox when an administrator calls it.',
  add_perm_other: 'Permission: {p}',
  add_inst: 'Instances',
  add_inst_d: 'Each instance is its own configuration and window (for example two dashboards). Shared instances are set up by an administrator for everybody; yours are visible only to you.',
  add_inst_new: 'New instance',
  add_inst_name_q: 'Name of the new instance',
  add_inst_shared: 'shared',
  add_inst_mine: 'mine',
  add_inst_shared_q: 'Share it with everybody who can use this addon?',
  add_inst_default: 'Default',
  add_inst_rename: 'Rename',
  add_inst_rename_q: 'New name',
  add_inst_delete_q: 'Remove the instance {name}? Its stored settings and window are deleted.',
  add_inst_export: 'Export',
  add_inst_import: 'Import',
  add_inst_imported: 'The configuration is imported ({n} values)',
  add_inst_none: 'No instances yet; opening the panel creates one.',
  add_wd_moved: '{name} tried to open another page in its window. WRM closed it: a panel may only show its own page. Reload it to go on.',
  add_wd_start: '{name} did not start: the panel sent no ready message within 5 seconds.',
  add_wd_hang: '{name} is not responding (no heartbeat for 45 seconds).',
  add_wd_reload: 'Reload',
  add_wd_diag: 'Diagnostics',
  add_wd_disable: 'Disable addon',
  add_wd_close: 'Close',
  add_diag_t: 'Diagnostics of {name}',
  add_diag_none: 'No errors reported.',
  add_reload_t: 'Reload the panel',
  add_diag_btn_t: 'Errors reported by the panel',
  pg_addons: 'Addons',
  po_addon_personal_off: 'Nobody', po_addon_personal_admins: 'Administrators', po_addon_personal_all: 'Everyone',
  p_addon_personal: 'Personal addons',
  p_addon_personal_d: 'Who may install personal addons, visible only to themselves (Settings → Addons). They run in the same sandbox as organisation addons and cannot carry server code. Off: only administrators install addons, for everybody.',
});

Object.assign(LANGS.hr, {
  add_scope: 'Instaliraj za',
  add_scope_org: 'Sve (organizacija)',
  add_scope_me: 'Samo mene (osobni dodatak)',
  add_install_me: 'Instaliraj osobni dodatak (.zip)',
  add_install_me_d: 'Osobni dodatak vidite samo vi. Radi u istom sandboxu kao svaki dodatak i ne može imati kôd na serveru.',
  add_personal: 'Osobni',
  add_personal_of: 'osobni · {user}',
  add_personal_others: 'Osobni dodaci drugih korisnika',
  add_personal_others_d: 'Svaki vidi samo njegov vlasnik. Možeš ga isključiti ili ukloniti. Vlasnik ne može uključiti dodatak koji isključi administrator dok ga administrator ponovno ne dopusti.',
  add_allow: 'Ponovno dopusti', add_allow_toast: 'Vlasnik opet može uključiti {name}', add_blocked: 'Isključio administrator',
  p_addon_personal_max: 'Osobni dodaci po korisniku', p_addon_personal_max_d: 'Koliko osobnih dodataka smije imati jedan korisnik. Već instalirani ostaju i kad se broj smanji.',
  p_addon_personal_mb: 'Prostor za osobne dodatke (MB)', p_addon_personal_mb_d: 'Koliko prostora na WRM serveru smiju zauzeti raspakirani osobni dodaci jednog korisnika.',
  add_personal_none: 'Nijedan korisnik nema osobni dodatak.',
  add_downgrade_q: '{error}\n\nIpak instalirati stariju verziju?',
  add_needs_approval: 'Ovo ažuriranje traži više nego što je odobreno pa ostaje isključeno dok ga ponovno ne odobrite: {list}',
  add_installed_wait: 'Dodatak {name} je ažuriran i čeka odobrenje',
  add_approve_t: 'Odobri dodatak {name}',
  add_approve_d: 'Uključivanjem dodatka dopuštate točno ovo. Popis sastavlja WRM iz addon.json, a ne autor dodatka.',
  add_approve_new: 'novo u ovoj verziji',
  add_approve_go: 'Odobri i uključi',
  add_perm_panel: 'Prikazati prozor unutar WRM-a. Radi u sandboxu: nema pristup WRM-u, njegovim kolačićima ni drugim prozorima.',
  add_perm_panel_v2: 'Prikazati prozor unutar WRM-a. Radi u sandboxu bez vlastite mreže: nema pristup WRM-u, njegovim kolačićima, drugim prozorima ni ijednoj drugoj stranici.',
  add_perm_themes: 'Ponuditi {n} tema boja u Postavke → Izgled; temu koristi samo onaj tko je odabere.',
  add_perm_store: 'Čuvati do {kb} KB postavki po instanci na WRM serveru.',
  add_perm_store_shared: 'Čuvati do {kb} KB postavki po instanci na WRM serveru, jedan zajednički skup za sve koji pišu administratori.',
  add_perm_notify: 'Prikazivati kratke obavijesti (najviše 5 u minuti, ponavljanja se odbacuju).',
  add_perm_chains: 'Čitati stanje lanaca (Chains) osobe koja otvori prozor (provjerene vrijednosti, scenarij, vremensku crtu) i pokrenuti provjeru odmah. Bez naredbi, konekcija i tajni.',
  add_perm_server: 'Izvršavati WebAssembly kôd na serveru ({exports}) u sandboxu kad ga administrator pozove.',
  add_perm_other: 'Dozvola: {p}',
  add_inst: 'Instance',
  add_inst_d: 'Svaka instanca ima svoju konfiguraciju i prozor (npr. dvije nadzorne ploče). Zajedničke instance administrator postavlja za sve; vaše vidite samo vi.',
  add_inst_new: 'Nova instanca',
  add_inst_name_q: 'Naziv nove instance',
  add_inst_shared: 'zajednička',
  add_inst_mine: 'moja',
  add_inst_shared_q: 'Podijeliti je sa svima koji mogu koristiti ovaj dodatak?',
  add_inst_default: 'Zadana',
  add_inst_rename: 'Preimenuj',
  add_inst_rename_q: 'Novi naziv',
  add_inst_delete_q: 'Ukloniti instancu {name}? Njezine spremljene postavke i prozor se brišu.',
  add_inst_export: 'Izvezi',
  add_inst_import: 'Uvezi',
  add_inst_imported: 'Konfiguracija je uvezena ({n} vrijednosti)',
  add_inst_none: 'Još nema instanci; otvaranje panela stvara jednu.',
  add_wd_moved: '{name} je u svom prozoru pokušao otvoriti drugu stranicu. WRM ga je zatvorio: panel smije prikazati samo svoju stranicu. Za nastavak ga učitaj ponovno.',
  add_wd_start: '{name} se nije pokrenuo: panel nije poslao poruku spremnosti unutar 5 sekundi.',
  add_wd_hang: '{name} ne odgovara (nema otkucaja 45 sekundi).',
  add_wd_reload: 'Ponovno učitaj',
  add_wd_diag: 'Dijagnostika',
  add_wd_disable: 'Isključi dodatak',
  add_wd_close: 'Zatvori',
  add_diag_t: 'Dijagnostika: {name}',
  add_diag_none: 'Nema prijavljenih grešaka.',
  add_reload_t: 'Ponovno učitaj panel',
  add_diag_btn_t: 'Greške koje je panel prijavio',
  pg_addons: 'Dodaci',
  po_addon_personal_off: 'Nitko', po_addon_personal_admins: 'Administratori', po_addon_personal_all: 'Svi',
  p_addon_personal: 'Osobni dodaci',
  p_addon_personal_d: 'Tko smije instalirati osobne dodatke koje vidi samo on (Postavke → Dodaci). Rade u istom sandboxu kao dodaci organizacije i ne mogu imati kôd na serveru. Isključeno: dodatke instaliraju samo administratori, za sve.',
});

// v13.11: addon platform v2, step 2: web sites through WRM (http capability),
// the administrator's approval per site, and secrets per instance.
Object.assign(LANGS.en, {
  add_perm_http: 'Reach {origin} through WRM. The panel never connects by itself.',
  add_perm_http_methods: 'Use the request methods {list}.',
  add_perm_http_paths: 'Only these paths on those sites: {list}.',
  add_perm_secret: 'Send the secret "{name}" to those sites. WRM adds it to the request; the panel never sees it.',
  add_net_private: 'Allow the private network for {origin} (local, LAN and plain http addresses)',
  add_net_private_d: 'Leave it off for sites on the internet. Turn it on only for a site inside your network, such as a Grafana on the LAN.',
  add_net_wait_owner: 'Its web sites still need an administrator\'s approval; until then its requests are refused.',
  add_net: 'Network',
  add_net_ok: 'approved by {by}',
  add_net_private_on: 'private network',
  add_net_waiting: 'Waiting for an administrator to approve the sites this addon reaches: {list}',
  add_net_approve: 'Approve sites',
  add_net_change: 'Change approval',
  add_net_revoke: 'Withdraw approval',
  add_net_revoke_q: 'Withdraw the approval of the sites of {name}? Its requests are refused until the sites are approved again.',
  add_net_t: 'Web sites of {name}',
  add_net_d: 'The addon reaches only these sites, through WRM. Every request is logged; the private network (local, LAN and metadata addresses) stays closed unless you allow it per site.',
  add_net_approved: 'The sites of {name} are approved',
  add_net_revoked: 'The approval of {name} is withdrawn',
  add_sec: 'Secrets',
  add_sec_t: 'Secrets of {name} · {instance}',
  add_sec_d: 'WRM adds a secret to the addon\'s requests; the panel can name it but never read it. Values are encrypted on the server and never shown again.',
  add_sec_kind_bearer: 'sent as Authorization: Bearer …',
  add_sec_kind_basic: 'sent as Authorization: Basic (enter user:password)',
  add_sec_kind_header: 'sent in the header {header}',
  add_sec_inst_set: 'set for this instance by {by}',
  add_sec_inst_unset: 'not set for this instance',
  add_sec_own_set: 'your own value is set and used for your requests',
  add_sec_value: 'New value',
  add_sec_save: 'Save for the instance',
  add_sec_save_own: 'Save as my own value',
  add_sec_clear: 'Clear instance value',
  add_sec_clear_own: 'Clear my own value',
  add_sec_saved: 'The secret is saved',
  add_sec_cleared: 'The secret is cleared',
  add_sec_none: 'Type a value first.',
  add_diag_http: 'Recent web requests',
  add_diag_http_none: 'No web requests yet.',
  po_addon_http_off: 'Nobody', po_addon_http_admins: 'Administrators', po_addon_http_all: 'Everyone',
  p_addon_http: 'Addons reaching web sites',
  p_addon_http_d: 'Who may use addons that reach web sites through WRM (http capability). The sites of each addon are approved by an administrator; secrets stay on the server. Off: such requests are refused for everybody.',
});

Object.assign(LANGS.hr, {
  add_perm_http: 'Pristupati stranici {origin} preko WRM-a. Panel se nikad ne spaja sam.',
  add_perm_http_methods: 'Koristiti metode zahtjeva {list}.',
  add_perm_http_paths: 'Samo ove putanje na tim stranicama: {list}.',
  add_perm_secret: 'Slati tajnu "{name}" tim stranicama. WRM je dodaje u zahtjev; panel je nikad ne vidi.',
  add_net_private: 'Dopusti privatnu mrežu za {origin} (lokalne, LAN i obične http adrese)',
  add_net_private_d: 'Za stranice na internetu ostavite isključeno. Uključite samo za stranicu unutar vaše mreže, npr. Grafanu na LAN-u.',
  add_net_wait_owner: 'Njegove stranice još mora odobriti administrator; dotad se njegovi zahtjevi odbijaju.',
  add_net: 'Mreža',
  add_net_ok: 'odobrio {by}',
  add_net_private_on: 'privatna mreža',
  add_net_waiting: 'Čeka se da administrator odobri stranice kojima ovaj dodatak pristupa: {list}',
  add_net_approve: 'Odobri stranice',
  add_net_change: 'Promijeni odobrenje',
  add_net_revoke: 'Povuci odobrenje',
  add_net_revoke_q: 'Povući odobrenje stranica dodatka {name}? Njegovi se zahtjevi odbijaju dok se stranice ponovno ne odobre.',
  add_net_t: 'Stranice dodatka {name}',
  add_net_d: 'Dodatak pristupa samo ovim stranicama, preko WRM-a. Svaki se zahtjev bilježi; privatna mreža (lokalne, LAN i metadata adrese) ostaje zatvorena osim ako je ne dopustite za pojedinu stranicu.',
  add_net_approved: 'Stranice dodatka {name} su odobrene',
  add_net_revoked: 'Odobrenje dodatka {name} je povučeno',
  add_sec: 'Tajne',
  add_sec_t: 'Tajne: {name} · {instance}',
  add_sec_d: 'WRM dodaje tajnu u zahtjeve dodatka; panel je može imenovati, ali je nikad ne može pročitati. Vrijednosti su šifrirane na serveru i više se ne prikazuju.',
  add_sec_kind_bearer: 'šalje se kao Authorization: Bearer …',
  add_sec_kind_basic: 'šalje se kao Authorization: Basic (upišite korisnik:lozinka)',
  add_sec_kind_header: 'šalje se u zaglavlju {header}',
  add_sec_inst_set: 'postavio za ovu instancu: {by}',
  add_sec_inst_unset: 'nije postavljena za ovu instancu',
  add_sec_own_set: 'vaša vlastita vrijednost je postavljena i koristi se za vaše zahtjeve',
  add_sec_value: 'Nova vrijednost',
  add_sec_save: 'Spremi za instancu',
  add_sec_save_own: 'Spremi kao moju vrijednost',
  add_sec_clear: 'Obriši vrijednost instance',
  add_sec_clear_own: 'Obriši moju vrijednost',
  add_sec_saved: 'Tajna je spremljena',
  add_sec_cleared: 'Tajna je obrisana',
  add_sec_none: 'Najprije upišite vrijednost.',
  add_diag_http: 'Nedavni web zahtjevi',
  add_diag_http_none: 'Još nema web zahtjeva.',
  po_addon_http_off: 'Nitko', po_addon_http_admins: 'Administratori', po_addon_http_all: 'Svi',
  p_addon_http: 'Dodaci koji pristupaju stranicama',
  p_addon_http_d: 'Tko smije koristiti dodatke koji preko WRM-a pristupaju web stranicama (sposobnost http). Stranice svakog dodatka odobrava administrator; tajne ostaju na serveru. Isključeno: takvi se zahtjevi odbijaju za sve.',
});

// v13.12: tools for addons written by people and AI: templates, lint, schema.
Object.assign(LANGS.en, {
  add_dev: 'Developer tools',
  add_dev_d: 'Start from a template, check a ZIP before installing it (the same checks as the install, plus what the sandbox will refuse), and give an AI the manifest schema and llms.txt.',
  add_dev_check: 'Check ZIP',
  add_dev_templates: 'Templates',
  add_lint_t: 'Check of {name}',
  add_lint_ok: 'No errors · {warnings} warning(s)',
  add_lint_fail: '{errors} error(s) · {warnings} warning(s)',
  add_lint_none: 'Nothing to report.',
  add_lint_perm: 'Permission sheet',
  add_lint_copy: 'Copy report',
  add_lint_copied: 'The report is copied; paste it to the AI that wrote the addon',
  add_lint_install_failed: 'The install was refused; the check shows why',
  add_tpl_t: 'Addon templates',
  add_tpl_d: 'Download a template, change the id and the site in addon.json, then zip the folder and install it. With the WRM binary you can also create, check and try an addon locally:',
  add_tpl_dl: 'Download ZIP',
  add_tpl_server: 'server code, administrators only',
  add_tpl_ai: 'For an AI writing an addon:',
  add_tpl_schema: 'manifest schema (JSON)',
  add_tpl_llms: 'llms.txt guide',
  add_perm_app: 'Show an internal web app that listens at 127.0.0.1:{port} on the server an administrator picks per instance. WRM reaches it over that SSH connection and shows it on its own origin.',
  add_perm_app_identity: 'The app learns who opens it: WRM user name, role in the app (viewer, operator, admin) and the instance.',
  app_srv: 'Server',
  anr_btn: 'Notifications',
  anr_t: 'Notifications of {name}',
  anr_d: 'Send this addon\'s messages and the state changes of its checks to notification channels. Messages are marked "addon: <name>", at most 30 a minute per addon, and the same message within 5 minutes is sent once.',
  anr_none: 'No notification channels are set up yet (Administration → Notifications).',
  anr_level: 'Send from level',
  anr_l_info: 'Information',
  anr_l_warn: 'Warning',
  anr_l_error: 'Error',
  anr_jobs: 'Send state changes of checks',
  anr_saved: 'Notification routes saved',
  app_cfg_t: 'App: {name} · {instance}',
  app_cfg_d: 'WRM reaches 127.0.0.1:{port} of this server over SSH and shows the app on its own origin. Only users who can open this instance get in, with their WRM sign-in.',
  app_cfg_conn: 'SSH connection the app runs on',
  app_cfg_admins: 'App administrators',
  app_cfg_ops: 'App operators (start, stop, change)',
  app_cfg_roles_d: 'One per line: role:admin, role:operator, team:<name> or user:<name>. Everybody else who can open the instance is a viewer (read only).',
  app_cfg_stepup: 'Confirm again (password and 2FA) for changes, valid for hours (0 = off)',
  app_cfg_rate: 'Requests per minute',
  app_cfg_conc: 'Parallel requests',
  app_cfg_save: 'Save',
  app_cfg_rotate: 'Rotate instance key',
  app_cfg_rotate_q: 'Rotate the key WRM sends to this app? The app must accept the new key.',
  app_cfg_rotated: 'The instance key was rotated',
  app_cfg_saved: 'Saved',
  app_cfg_https_warn: 'This app opens on its own port over plain HTTP. Anyone on the network path can read its cookies and data: enable HTTPS (HTTPS_SELF_SIGNED=1 or a certificate), or use App domain behind an HTTPS reverse proxy.',
  app_no_conf: 'An administrator has not picked the server of this app yet (Settings → Addons → Instances → Server).',
  app_no_inst: 'There is no instance of this app yet. An administrator adds one in Settings → Addons.',
  app_stepup: 'This change needs a fresh confirmation in WRM.',
  app_stepup_btn: 'Confirm',
  app_offline: 'The app does not answer its health check on the server.',
  app_role: 'Your role: {role}',
  add_perm_servers: 'List the connections of whoever opens it that are tagged {tags}: name, tags, folder and the addon fields it names. No hosts, passwords or keys.',
  add_perm_servers_secrets: 'WRM sends the connection secrets {names} of those connections to the app, server to server; the window never sees them.',
  add_perm_mcp: 'AI tool {name} ({method} on its app) for AI connections with the addon_tools scope.',
  add_perm_mcp_ask: 'AI tool {name} ({method} on its app) for AI connections with the addon_tools scope; WRM asks you before every call.',
  add_perm_jobs: 'WRM checks its app in the background ({jobs}), also with no window open, and keeps 24 hours of history.',
  app_jobs: 'Background checks',
  app_job_line: '{id}: every {n} s · {state}',
  app_job_ok: 'last check OK',
  app_job_fail: '{n} failure(s): {err}',
  app_job_paused: 'paused after repeated failures',
  app_job_resume: 'Resume',
  cf_menu: 'Addon fields…',
  cf_t: 'Addon fields: {name}',
  cf_d: 'Values addons read from this connection when it carries one of their tags. Fields are not secret; addon secrets are stored encrypted, never shown again and only sent by WRM to an addon app that declares them.',
  cf_fields: 'Fields (one per line: name=value)',
  cf_secrets: 'Addon secrets',
  cf_secret_set: 'set by {by}',
  cf_secret_new: 'New value (leave empty to keep)',
  cf_secret_clear: 'Clear',
  cf_secret_name: 'Name of a new secret',
  cf_wanted: 'Used by enabled addons: {list}',
  cf_saved: 'Addon fields saved',
  app_push: 'Server list sent to the app: {status}, {n} server(s), {at}',
  app_push_more: 'An app gets at most {n} servers; there may be more. Use tags to choose them.',
  p_addon_servers: 'Addons listing servers',
  p_addon_servers_d: 'Who may use addons that list their tagged connections and addon fields (servers.read). Off: refused for everybody, and no server list is sent to apps.',
  p_addon_app_ports: 'App ports',
  p_addon_app_ports_d: 'Each internal web app (app.proxy) gets one port on WRM\'s host, from this range or the single port you enter (1-65535, e.g. 84 or 18780-18879), so its cookies and storage never reach WRM or another app. A range with WRM\'s own listener port is refused. On Linux below 1024 the service needs AmbientCapabilities=CAP_NET_BIND_SERVICE; if a port cannot be opened the instance says which and why. Browsers block some low ports (e.g. 87, 95). Open the port in the firewall. Empty: off, unless App domain is set.',
  p_addon_app_domain: 'App domain',
  p_addon_app_domain_d: 'Instead of ports: each app opens at app-<instance>.<this domain> (needs wildcard DNS and a wildcard certificate, also behind a reverse proxy). Example: apps.wrm.example.com.',
  p_addon_app_idle_minutes: 'App tunnel idle limit (minutes)',
  p_addon_app_idle_minutes_d: 'The SSH tunnel of an app closes after this long without requests. An open live view (WebSocket) keeps it open.'
});
Object.assign(LANGS.hr, {
  add_dev: 'Alati za razvoj',
  add_dev_d: 'Krenite od predloška, provjerite ZIP prije instalacije (iste provjere kao instalacija, uz ono što će sandbox odbiti) i dajte AI-ju shemu manifesta i llms.txt.',
  add_dev_check: 'Provjeri ZIP',
  add_dev_templates: 'Predlošci',
  add_lint_t: 'Provjera: {name}',
  add_lint_ok: 'Bez grešaka · upozorenja: {warnings}',
  add_lint_fail: 'Grešaka: {errors} · upozorenja: {warnings}',
  add_lint_none: 'Nema nalaza.',
  add_lint_perm: 'Popis dozvola',
  add_lint_copy: 'Kopiraj izvještaj',
  add_lint_copied: 'Izvještaj je kopiran; zalijepite ga AI-ju koji je napisao dodatak',
  add_lint_install_failed: 'Instalacija je odbijena; provjera pokazuje zašto',
  add_tpl_t: 'Predlošci dodataka',
  add_tpl_d: 'Preuzmite predložak, promijenite id i stranicu u addon.json, zapakirajte mapu i instalirajte je. S WRM programom dodatak možete napraviti, provjeriti i isprobati i lokalno:',
  add_tpl_dl: 'Preuzmi ZIP',
  add_tpl_server: 'kôd na serveru, samo administratori',
  add_tpl_ai: 'Za AI koji piše dodatak:',
  add_tpl_schema: 'shema manifesta (JSON)',
  add_tpl_llms: 'vodič llms.txt',
  add_perm_app: 'Prikazati internu web aplikaciju koja sluša na 127.0.0.1:{port} servera koji administrator odabere za svaku instancu. WRM joj pristupa preko te SSH veze i prikazuje je na zasebnom originu.',
  add_perm_app_identity: 'Aplikacija saznaje tko je otvara: WRM korisničko ime, ulogu u aplikaciji (viewer, operator, admin) i instancu.',
  app_srv: 'Server',
  anr_btn: 'Obavijesti',
  anr_t: 'Obavijesti dodatka {name}',
  anr_d: 'Šalje poruke ovog dodatka i promjene stanja njegovih provjera u kanale obavijesti. Poruke su označene s „addon: <ime>”, najviše 30 u minuti po dodatku, a ista poruka unutar 5 minuta šalje se jednom.',
  anr_none: 'Još nema kanala obavijesti (Administracija → Obavijesti).',
  anr_level: 'Šalji od razine',
  anr_l_info: 'Informacija',
  anr_l_warn: 'Upozorenje',
  anr_l_error: 'Greška',
  anr_jobs: 'Šalji promjene stanja provjera',
  anr_saved: 'Usmjeravanje obavijesti spremljeno',
  app_cfg_t: 'Aplikacija: {name} · {instance}',
  app_cfg_d: 'WRM preko SSH-a pristupa adresi 127.0.0.1:{port} ovog servera i prikazuje aplikaciju na zasebnom originu. Ulaze samo korisnici koji smiju otvoriti ovu instancu, svojom WRM prijavom.',
  app_cfg_conn: 'SSH veza na kojoj aplikacija radi',
  app_cfg_admins: 'Administratori aplikacije',
  app_cfg_ops: 'Operateri aplikacije (pokretanje, zaustavljanje, promjene)',
  app_cfg_roles_d: 'Jedan po retku: role:admin, role:operator, team:<ime> ili user:<ime>. Svi ostali koji smiju otvoriti instancu su promatrači (samo čitanje).',
  app_cfg_stepup: 'Ponovna potvrda (lozinka i 2FA) za promjene, vrijedi sati (0 = isključeno)',
  app_cfg_rate: 'Zahtjeva u minuti',
  app_cfg_conc: 'Istodobnih zahtjeva',
  app_cfg_save: 'Spremi',
  app_cfg_rotate: 'Zamijeni ključ instance',
  app_cfg_rotate_q: 'Zamijeniti ključ koji WRM šalje ovoj aplikaciji? Aplikacija mora prihvatiti novi ključ.',
  app_cfg_rotated: 'Ključ instance je zamijenjen',
  app_cfg_saved: 'Spremljeno',
  app_cfg_https_warn: 'Ova aplikacija otvara se na vlastitom portu preko obi\u010dnog HTTP-a. Svatko na putu mre\u017ee mo\u017ee \u010ditati njezine kola\u010di\u0107e i podatke: uklju\u010di HTTPS (HTTPS_SELF_SIGNED=1 ili certifikat) ili koristi Domena aplikacija iza HTTPS reverse proxyja.',
  app_no_conf: 'Administrator još nije odabrao server ove aplikacije (Postavke → Dodaci → Instance → Server).',
  app_no_inst: 'Ova aplikacija još nema instancu. Administrator je dodaje u Postavke → Dodaci.',
  app_stepup: 'Ova promjena traži novu potvrdu u WRM-u.',
  app_stepup_btn: 'Potvrdi',
  app_offline: 'Aplikacija ne odgovara na provjeru zdravlja na serveru.',
  app_role: 'Vaša uloga: {role}',
  add_perm_servers: 'Popisati veze osobe koja ga otvori označene s {tags}: naziv, oznake, mapu i polja dodatka koja navodi. Bez adresa, lozinki i ključeva.',
  add_perm_servers_secrets: 'WRM šalje tajne veze {names} tih veza aplikaciji, od servera do servera; prozor ih nikad ne vidi.',
  add_perm_mcp: 'AI alat {name} ({method} na njegovoj aplikaciji) za AI veze s opsegom addon_tools.',
  add_perm_mcp_ask: 'AI alat {name} ({method} na njegovoj aplikaciji) za AI veze s opsegom addon_tools; WRM te pita prije svakog poziva.',
  add_perm_jobs: 'WRM provjerava njegovu aplikaciju u pozadini ({jobs}), i bez otvorenog prozora, i čuva 24 sata povijesti.',
  app_jobs: 'Provjere u pozadini',
  app_job_line: '{id}: svakih {n} s · {state}',
  app_job_ok: 'zadnja provjera u redu',
  app_job_fail: 'neuspjeha: {n}: {err}',
  app_job_paused: 'pauzirano nakon ponovljenih neuspjeha',
  app_job_resume: 'Nastavi',
  cf_menu: 'Polja za dodatke…',
  cf_t: 'Polja za dodatke: {name}',
  cf_d: 'Vrijednosti koje dodaci čitaju s ove veze kad nosi neku od njihovih oznaka. Polja nisu tajna; tajne za dodatke spremaju se šifrirano, više se ne prikazuju i WRM ih šalje samo aplikaciji dodatka koja ih navodi.',
  cf_fields: 'Polja (jedno po retku: naziv=vrijednost)',
  cf_secrets: 'Tajne za dodatke',
  cf_secret_set: 'postavio {by}',
  cf_secret_new: 'Nova vrijednost (prazno = ne mijenjaj)',
  cf_secret_clear: 'Obriši',
  cf_secret_name: 'Naziv nove tajne',
  cf_wanted: 'Koriste uključeni dodaci: {list}',
  cf_saved: 'Polja za dodatke spremljena',
  app_push: 'Popis servera poslan aplikaciji: {status}, servera: {n}, {at}',
  app_push_more: 'Aplikacija dobiva najviše {n} servera; možda ih ima više. Odaberi ih oznakama.',
  p_addon_servers: 'Dodaci koji popisuju servere',
  p_addon_servers_d: 'Tko smije koristiti dodatke koji popisuju njegove označene veze i polja za dodatke (servers.read). Isključeno: odbija se svima i aplikacijama se ne šalje popis servera.',
  p_addon_app_ports: 'Portovi aplikacija',
  p_addon_app_ports_d: 'Svaka interna web aplikacija (app.proxy) dobiva jedan port na WRM računalu, iz ovog raspona ili jedini port koji upišete (1-65535, npr. 84 ili 18780-18879), pa njezini kolačići i spremište nikad ne dolaze do WRM-a ni do druge aplikacije. Raspon koji sadrži port na kojem radi sam WRM odbija se. Na Linuxu ispod 1024 servis treba AmbientCapabilities=CAP_NET_BIND_SERVICE; ako se port ne može otvoriti, instanca napiše koji je port i zašto. Preglednici blokiraju neke niske portove (npr. 87, 95). Otvorite port u vatrozidu. Prazno: isključeno, osim ako je postavljena domena aplikacija.',
  p_addon_app_domain: 'Domena aplikacija',
  p_addon_app_domain_d: 'Umjesto portova: svaka se aplikacija otvara na app-<instanca>.<ova domena> (treba wildcard DNS i wildcard certifikat, radi i iza reverse proxyja). Primjer: apps.wrm.example.com.',
  p_addon_app_idle_minutes: 'Gašenje tunela aplikacije (minuta)',
  p_addon_app_idle_minutes_d: 'SSH tunel aplikacije zatvara se nakon ovoliko vremena bez zahtjeva. Otvoren prikaz uživo (WebSocket) drži ga otvorenim.'
});
Object.assign(LANGS.en, {
  offer_h: 'Installed on this computer',
  offer_d: 'Programs installed on the WRM computer offer their own addon. Adding one installs it for the organisation, enables it with the permissions below and creates the shared instance "This computer", with no SSH connection.',
  offer_new: '{name} {version} is installed on this computer.',
  offer_update: '{name} {version} is installed on this computer (WRM has {installed}).',
  offer_installed: '{name} {version} is added to WRM.',
  offer_removed: '{name} is no longer installed on this computer.',
  offer_refused: '{name} {version} cannot be added: {reason}',
  offer_add: 'Add to WRM',
  offer_update_go: 'Update in WRM',
  offer_remove: 'Remove addon',
  offer_open: 'Open',
  offer_refresh: 'Check again',
  offer_none: 'No program on this computer offers an addon.',
  offer_off: 'Local addon offers are turned off (Admin panel → Security policies: addon_local_offers).',
  offer_unsupported: 'Local addon offers work when WRM runs on Windows or Linux.',
  offer_no_origin: 'Addons with an app need their own origin: set App ports or App domain first (Policies → Addon apps).',
  offer_changed: 'The offer changed since the sheet was shown. Review the new sheet.',
  offer_added: '{name} was added to WRM.',
  offer_inst_name: 'This computer',
  offer_r_local_off: 'the local target is turned off (addon_app_local)',
  offer_r_writable: 'its files are writable by others than administrators',
  offer_r_outside: 'its folder or program is outside Program Files (Linux: /opt or /usr)',
  offer_r_version: 'its version does not match addon.json',
  offer_r_link: 'a link or junction is on its path',
  app_cfg_local: 'This computer (WRM, 127.0.0.1)',
  app_cfg_conn_any: 'Where the app runs: this computer or an SSH connection',
  app_cfg_d_local: 'WRM opens 127.0.0.1:{port} of this computer, without SSH, and sends nothing until it has checked that the port is held by the offered program of the recorded user. The app is shown on its own origin; only users who may open this instance get in, with their WRM sign-in.',
  app_cfg_owner: 'Program of user {name}',
  app_cfg_owner_none: 'The user of the program is recorded at the first connection.',
  app_cfg_owner_reset: 'Reset the recorded user',
  p_addon_app_local: 'Apps on this computer',
  p_addon_app_local_d: 'Administrators may point a shared instance of an addon installed from a local offer at this computer (127.0.0.1 of the WRM host), without SSH. WRM checks on every connection that the port is held by the offered program of the recorded user. Off: never.',
  po_addon_app_local_off: 'Off', po_addon_app_local_admins: 'Administrators',
  p_addon_local_offers: 'Addon offers from installed programs',
  p_addon_local_offers_d: 'Programs installed by an administrator of this computer may offer their addon (Windows: HKLM\\SOFTWARE\\WRM PRO\\AddonOffers; Linux: /etc/wrm/addon-offers.d). Ask: administrators add it with one click. Automatic: added without a click (Home level only). Off: offers are ignored.',
  po_addon_local_offers_off: 'Off', po_addon_local_offers_ask: 'Ask an administrator', po_addon_local_offers_auto: 'Automatic',
});
Object.assign(LANGS.hr, {
  offer_h: 'Instalirano na ovom računalu',
  offer_d: 'Programi instalirani na računalu s WRM-om nude svoj dodatak. Dodavanje ga instalira za organizaciju, uključuje s dozvolama ispod i stvara zajedničku instancu „Ovo računalo”, bez SSH veze.',
  offer_new: '{name} {version} je instaliran na ovom računalu.',
  offer_update: '{name} {version} je instaliran na ovom računalu (WRM ima {installed}).',
  offer_installed: '{name} {version} je dodan u WRM.',
  offer_removed: '{name} više nije instaliran na ovom računalu.',
  offer_refused: '{name} {version} se ne može dodati: {reason}',
  offer_add: 'Dodaj u WRM',
  offer_update_go: 'Ažuriraj u WRM-u',
  offer_remove: 'Ukloni dodatak',
  offer_open: 'Otvori',
  offer_refresh: 'Provjeri ponovno',
  offer_none: 'Nijedan program na ovom računalu ne nudi dodatak.',
  offer_off: 'Lokalne ponude dodataka su isključene (Administracija → Sigurnosna pravila: addon_local_offers).',
  offer_unsupported: 'Lokalne ponude dodataka rade kad WRM radi na Windowsima ili Linuxu.',
  offer_no_origin: 'Dodaci s aplikacijom trebaju zasebno ishodište: prvo postavite App ports ili App domain (Pravila → Addon aplikacije).',
  offer_changed: 'Ponuda se promijenila otkad je prikazan popis dozvola. Pregledajte novi popis.',
  offer_added: '{name} je dodan u WRM.',
  offer_inst_name: 'Ovo računalo',
  offer_r_local_off: 'lokalni cilj je isključen (addon_app_local)',
  offer_r_writable: 'njegove datoteke mogu mijenjati i drugi osim administratora',
  offer_r_outside: 'mapa ili program nisu u Program Files (Linux: /opt ili /usr)',
  offer_r_version: 'verzija se ne slaže s addon.json',
  offer_r_link: 'na putu je poveznica ili junction',
  app_cfg_local: 'Ovo računalo (WRM, 127.0.0.1)',
  app_cfg_conn_any: 'Gdje aplikacija radi: ovo računalo ili SSH veza',
  app_cfg_d_local: 'WRM otvara 127.0.0.1:{port} ovog računala, bez SSH-a, i ne šalje ništa dok ne provjeri da port drži ponuđeni program zapisanog korisnika. Aplikacija se prikazuje na zasebnom originu; ulaze samo korisnici koji smiju otvoriti ovu instancu, svojom WRM prijavom.',
  app_cfg_owner: 'Program korisnika {name}',
  app_cfg_owner_none: 'Korisnik programa zapisuje se pri prvom spajanju.',
  app_cfg_owner_reset: 'Poništi zapisanog korisnika',
  p_addon_app_local: 'Aplikacije na ovom računalu',
  p_addon_app_local_d: 'Administratori smiju zajedničku instancu dodatka instaliranog iz lokalne ponude usmjeriti na ovo računalo (127.0.0.1 WRM računala), bez SSH-a. WRM pri svakom spajanju provjerava da port drži ponuđeni program zapisanog korisnika. Isključeno: nikad.',
  po_addon_app_local_off: 'Isključeno', po_addon_app_local_admins: 'Administratori',
  p_addon_local_offers: 'Ponude dodataka iz instaliranih programa',
  p_addon_local_offers_d: 'Programi koje je instalirao administrator ovog računala mogu ponuditi svoj dodatak (Windows: HKLM\\SOFTWARE\\WRM PRO\\AddonOffers; Linux: /etc/wrm/addon-offers.d). Pitaj: administrator ga dodaje jednim klikom. Automatski: dodaje se bez klika (samo razina Kućna). Isključeno: ponude se zanemaruju.',
  po_addon_local_offers_off: 'Isključeno', po_addon_local_offers_ask: 'Pitaj administratora', po_addon_local_offers_auto: 'Automatski',
});

(function () {
  const $ = id => document.getElementById(id);
  const tf = (k, vars) => { let s = t(k); for (const [a, b] of Object.entries(vars || {})) s = s.split('{' + a + '}').join(String(b)); return s; };
  let list = [], caps = {}, loaded = false, loading = null;
  let community = [], trust = {}, communityError = '';
  let drafts = [], draftsError = '';
  const reviewedDrafts = {}; // id → hash of the draft whose differences were shown
  let personalAllowed = false, others = [];
  const openWins = {};

  async function api(method, url, body) {
    const opts = {method, headers: {}};
    if (body !== undefined) { opts.headers['Content-Type'] = 'application/json'; opts.body = JSON.stringify(body); }
    const res = await fetch(url, opts);
    if (!res.ok) throw new Error(await apiError(res));
    return res.json().catch(() => ({}));
  }

  async function refresh() {
    if (loading) return loading;
    loading = api('GET', '/api/addons' + (isAdmin() ? '?personal=all' : '')).then(d => {
      list = d.addons || [];
      caps = d.capabilities || {};
      personalAllowed = !!d.personal_allowed;
      others = d.personal_others || [];
      loaded = true;
    }).finally(() => { loading = null; });
    return loading;
  }

  // ── community library ────────────────────────────────
  async function loadCommunity() {
    try {
      const d = await api('GET', '/api/addons/community');
      community = d.addons || [];
      trust = d.trust || {};
      communityError = '';
    } catch (e) {
      community = [];
      communityError = e.message;
    }
  }

  // ── AI drafts ────────────────────────────────────────
  // The assistant writes files into <DB>.addons/.drafts/<id>/. They are not
  // installed, served or executed until the administrator installs one here.
  async function loadDrafts() {
    const admin = !!(typeof currentUser !== 'undefined' && currentUser && currentUser.is_admin);
    if (!admin) { drafts = []; draftsError = ''; return; }
    try {
      const d = await api('GET', '/api/addons/drafts');
      drafts = d.drafts || [];
      draftsError = '';
    } catch (e) {
      drafts = [];
      draftsError = e.message;
    }
  }

  function draftsHTML() {
    const admin = !!(typeof currentUser !== 'undefined' && currentUser && currentUser.is_admin);
    if (!admin) return '';
    const rows = drafts.map(d => {
      const installed = d.installed ? tf('add_draft_installed', {version: d.installed_version || ''}) + (d.installed_enabled ? '' : ' · ' + t('add_disable')) : t('add_draft_not_installed');
      const why = d.node ? tf(d.node_runs ? 'add_draft_node_up' : 'add_draft_node_down', {node: d.node}) : tf('add_draft_invalid', {error: d.error || ''});
      const invalid = d.valid ? '' : `<div class="hint-box warn" style="margin-top:6px;">${esc(why)}</div>`;
      return `<div style="border:1px solid var(--border);border-radius:8px;padding:10px;margin:8px 0;${d.valid ? '' : 'opacity:.75;'}">
        <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
          <b>${esc(d.name || d.id)}</b> ${d.version ? pill(d.version) : ''}
          ${(d.capabilities || []).map(c => pill(c)).join(' ')}
          <span style="flex:1;"></span>
          <button class="btn-sec btn-sm" ${d.node ? 'disabled' : ''} onclick="wrmAddons.draftDiff(${jsq(d.id)})">${esc(t('add_draft_diff'))}</button>
          <button class="btn-sec btn-sm" ${d.valid ? '' : 'disabled'} onclick="wrmAddons.draftInstall(${jsq(d.id)})">${esc(t('add_draft_install'))}</button>
          <button class="btn-danger btn-sm" onclick="wrmAddons.draftDiscard(${jsq(d.id)})">${esc(t('add_draft_discard'))}</button>
        </div>
        ${d.description ? `<div class="sub" style="font-size:11.5px;color:var(--text2);margin-top:4px;">${esc(d.description)}</div>` : ''}
        <div class="sub" style="font-size:10.5px;color:var(--text3);margin-top:2px;">${esc(d.id)}${d.node ? '' : ' · ' + esc(tf('add_draft_files', {n: (d.files || []).length}))} · ${esc(installed)}${d.updated_at ? ' · ' + esc(fmtTime(d.updated_at)) : ''}</div>
        ${invalid}
      </div>`;
    }).join('');
    return `<div class="adm-h">${esc(t('add_drafts'))}</div>
      <div class="hint-box">${esc(t('add_drafts_d'))}</div>
      ${rows || `<div class="sub" style="color:var(--text3);font-size:11.5px;">${esc(draftsError || t('add_drafts_none'))}</div>`}`;
  }

  async function draftInstall(id) {
    const d = drafts.find(x => x.id === id);
    if (!d || !d.valid) return;
    if (!(await uiConfirm(tf('add_draft_install_q', {name: d.name || d.id}), {okText: t('add_draft_install')}))) return;
    try {
      await api('POST', '/api/addons/drafts/' + encodeURIComponent(id) + '/install', {hash: reviewedDrafts[id] || d.hash || ''});
      delete reviewedDrafts[id];
      await after(tf('add_draft_installed_toast', {name: d.name || id}));
    } catch (e) {
      showToast(e.message, 'error', 8000);
    }
  }

  async function draftDiff(id) {
    let d;
    try {
      d = await api('GET', '/api/addons/drafts/' + encodeURIComponent(id) + '/diff');
    } catch (e) {
      showToast(e.message, 'error', 8000);
      return;
    }
    reviewedDrafts[id] = d.hash;
    const draft = drafts.find(x => x.id === id);
    let m = $('addon-draft-diff');
    if (!m) {
      m = document.createElement('div');
      m.id = 'addon-draft-diff';
      m.className = 'modal-overlay';
      m.style.zIndex = 9660;
      document.body.appendChild(m);
    }
    m.innerHTML = `<div class="modal" style="width:900px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>${esc(tf('add_draft_diff_title', {name: (draft && (draft.name || draft.id)) || id}))}</h3>
      <pre style="margin:0;padding:8px;background:var(--bg2);border:1px solid var(--border);border-radius:6px;font:11.5px var(--font-mono);white-space:pre-wrap;max-height:calc(60vh / var(--uiz, 1));overflow:auto;color:var(--text2);">${esc(d.diff || t('add_draft_empty'))}</pre>
      <div style="display:flex;justify-content:flex-end;margin-top:10px;"><button onclick="wrmAddons.closeDraftDiff()">${esc(t('add_ai_close'))}</button></div>
    </div>`;
    m.classList.add('open');
  }

  function closeDraftDiff() {
    const m = $('addon-draft-diff');
    if (m) m.classList.remove('open');
  }

  async function draftDiscard(id) {
    const d = drafts.find(x => x.id === id);
    if (!(await uiConfirm(tf('add_draft_discard', {name: (d && (d.name || d.id)) || id}), {okText: t('add_draft_discard'), danger: true}))) return;
    try {
      await api('DELETE', '/api/addons/drafts/' + encodeURIComponent(id));
      delete reviewedDrafts[id];
      await after(tf('add_draft_discarded', {name: (d && (d.name || d.id)) || id}));
    } catch (e) {
      showToast(e.message, 'error', 8000);
    }
  }

  function communityHTML() {
    const admin = !!(typeof currentUser !== 'undefined' && currentUser && currentUser.is_admin);
    return `<div class="adm-h">${esc(t('add_community'))}</div>
      <div class="hint-box warn">${esc(t('add_community_d'))}</div>
      ${community.length ? community.map(a => `<div style="border:1px solid var(--border);border-radius:8px;padding:10px;margin:8px 0;">
        <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
          <b>${esc(a.name)}</b> ${pill(a.version)}
          <span class="pill ${a.trust === 'official' ? 'ok' : a.trust === 'unverified' ? 'warn' : ''}">${esc(t('add_trust_' + a.trust))}</span>
          ${(a.capabilities || []).map(c => pill(c)).join(' ')}
          <span style="flex:1;"></span>
          ${admin ? `<button class="btn-sec btn-sm" onclick="wrmAddons.communityInstall(${jsq(a.id)})">${esc(t('add_community_install'))}</button>` : ''}
        </div>
        ${a.description ? `<div class="sub" style="font-size:11.5px;color:var(--text2);margin-top:4px;">${esc(a.description)}</div>` : ''}
        <div class="sub" style="font-size:10.5px;color:var(--text3);margin-top:2px;">${esc(a.id)} · ${esc(a.license || '')} · ${esc(trust[a.trust] || '')}</div>
      </div>`).join('') : `<div class="sub" style="color:var(--text3);font-size:11.5px;">${esc(communityError || t('add_community_none'))}</div>`}`;
  }

  async function communityInstall(id) {
    const a = community.find(x => x.id === id);
    try {
      await api('POST', '/api/addons/community/install', {id});
      await loadCommunity();
      await after(tf('add_installed', {name: a ? a.name : id}));
    } catch (e) {
      showToast(e.message, 'error', 8000);
    }
  }

  // ── themes ───────────────────────────────────────────
  // v13.7: an addon theme is no longer applied to everyone. Enabled addons offer their themes
  // (ui.themes, or the older single ui.theme stylesheet) in Settings → Appearance, and each
  // user picks one there (static/appearance.js applies it).
  function applyThemes() {
    const out = [];
    list.filter(a => a.enabled && a.ui).forEach(a => {
      // A personal addon (only its owner sees it) may share its id with an organisation addon:
      // its key ("~<id>") keeps the theme ids apart.
      const key = a.key || a.id, personal = !!a.personal;
      (Array.isArray(a.ui.themes) ? a.ui.themes : []).forEach(th => {
        if (!th || !th.id) return;
        out.push({id: 'addon:' + key + ':' + th.id, addon: key, personal, name: th.name || a.name, name_hr: th.name_hr, mode: th.mode,
          tokens: th.tokens || {}, css: th.css ? assetURL(a, th.css) : ''});
      });
      if (a.ui.theme) out.push({id: 'addon:' + key + ':theme', addon: key, personal, name: a.name || a.id, mode: 'dark', tokens: {}, css: assetURL(a, a.ui.theme)});
    });
    if (window.wrmAppearance) wrmAppearance.setAddonThemes(out);
  }

  // a.asset_base is /api/addons/<key>/asset/: the key is the id of an
  // organisation addon or "~id" for one of your personal addons.
  function assetURL(a, file) {
    const base = a.asset_base || ('/api/addons/' + encodeURIComponent(a.id) + '/asset/');
    return base + String(file).split('/').map(encodeURIComponent).join('/');
  }
  const keyOf = a => a.key || a.id;
  const byKey = k => list.find(x => keyOf(x) === k);
  const isAdmin = () => !!(typeof currentUser !== 'undefined' && currentUser && currentUser.is_admin);
  const canManage = a => a && (a.personal ? true : isAdmin());
  const apiBase = a => '/api/addons/' + encodeURIComponent(keyOf(a));

  // ── the panel window ─────────────────────────────────
  function themeTokens() {
    const cs = getComputedStyle(document.documentElement), out = {};
    ['--bg', '--bg2', '--bg3', '--bg4', '--bg5', '--border', '--border2', '--text', '--text2', '--text3',
      '--accent', '--accent-h', '--green', '--red', '--yellow', '--purple', '--font-ui', '--font-mono', '--radius'].forEach(k => { const v = cs.getPropertyValue(k).trim(); if (v) out[k] = v; });
    return out;
  }

  function sendContext(frame, a) {
    // Legacy v1 panels never receive the connection inventory: the v2 bridge offers
    // servers only through the servers.read capability and its tags.
    const conn = [];
    // The panel gets the display name only: the sign-in name stays inside WRM.
    const me = (typeof currentUser !== 'undefined' && currentUser) ? currentUser : {};
    const ctx = {type: 'wrm:context', addon: a.id, user: me.display_name || '', lang: typeof currentLang !== 'undefined' ? currentLang : 'en', theme: themeTokens(), connections: conn};
    try { frame.contentWindow.postMessage(ctx, '*'); } catch (_) {}
  }

  function newFrame(src) {
    const frame = document.createElement('iframe');
    frame.className = 'addon-frame';
    frame.setAttribute('sandbox', 'allow-scripts');
    frame.setAttribute('referrerpolicy', 'no-referrer');
    frame.style.cssText = 'width:100%;height:100%;border:0;display:block;background:#fff';
    frame.src = src;
    return frame;
  }

  function openPanel(key, instanceId) {
    const a = byKey(key);
    if (!a || !a.enabled) return;
    if (hasCap(a, 'app.proxy')) return openV2(a, instanceId);
    if (!a.ui || !a.ui.panel) return;
    if ((a.apiVersion || 1) >= 2) return openV2(a, instanceId);
    const have = openWins[key];
    if (have && typeof winObjects !== 'undefined' && winObjects.some(w => w.id === have.id && w.el)) {
      if (have.el.style.display === 'none') have.el.style.display = 'flex';
      focusWindow(have.id);
      return;
    }
    if (typeof addWindow !== 'function') return;
    const wo = addWindow({mode: 'addon-panel'});
    wo.addonPanel = key;
    wo.addonTitle = a.ui.title || a.name;
    openWins[key] = wo;
    const tt = $('wt-' + wo.id);
    if (tt) tt.textContent = '▣ ' + wo.addonTitle;
    const wc = $('wc-' + wo.id);
    wc.innerHTML = '';
    wc.style.padding = '0';
    wc.style.overflow = 'hidden';
    const frame = newFrame(assetURL(a, a.ui.panel));
    // Send context once to the panel document WRM loaded. A later document must
    // not be able to request the connection inventory through the legacy bridge.
    frame.addEventListener('load', () => { if (frame.dataset.ctxSent) return; frame.dataset.ctxSent = '1'; sendContext(frame, a); });
    wc.appendChild(frame);
    if (typeof renderTabs === 'function') renderTabs();
  }

  // ── apiVersion 2 panels ──────────────────────────────
  // One window per instance. The panel talks only to this page, only with the
  // message types below; the page does the work (store, notifications) with the
  // user's session, which the panel never sees. A watchdog shows a banner when
  // the panel does not start or stops answering, and the window can always be
  // reloaded or closed.
  const v2 = new Map(); // window id -> panel state
  const instCache = {}; // addon key -> instances
  const notifyLog = {}; // instance id -> [{text, at}]

  async function loadInstances(a) {
    const d = await api('GET', apiBase(a) + '/instances');
    instCache[keyOf(a)] = d.instances || [];
    return instCache[keyOf(a)];
  }

  async function openV2(a, instanceId, opts) {
    opts = opts || {};
    let insts;
    try { insts = await loadInstances(a); } catch (e) { showToast(e.message, 'error', 8000); return; }
    let inst = instanceId ? insts.find(i => i.id === instanceId) : (insts.find(i => i.mine) || insts.find(i => i.shared));
    if (!inst) {
      if (instanceId) return;
      if (hasCap(a, 'app.proxy')) { showToast(t('app_no_inst'), 'warning', 8000); return; }
      try {
        const d = await api('POST', apiBase(a) + '/instances', {name: t('add_inst_default')});
        insts = await loadInstances(a);
        inst = insts.find(i => i.id === d.id);
      } catch (e) { showToast(e.message, 'error', 8000); return; }
      if (!inst) return;
    }
    for (const st of v2.values()) {
      if (st.inst.id === inst.id && st.wo.el) {
        if (st.wo.el.style.display === 'none') st.wo.el.style.display = 'flex';
        focusWindow(st.wo.id);
        return;
      }
    }
    if (typeof addWindow !== 'function') return;
    const wo = addWindow({mode: 'addon-panel'});
    wo.addonPanel = keyOf(a);
    wo.addonTitle = ((a.ui && a.ui.title) || a.name) + (insts.length > 1 ? ' · ' + inst.name : '');
    const st = {a, inst, wo, app: hasCap(a, 'app.proxy'), frame: null, ready: false, revoked: false, secureBridge: false, bridgeToken: '', bridgePort: null, frameGeneration: 0, started: 0, beat: 0, diag: [], dropped: 0, visible: true, saveT: 0, restoring: !!opts.restore};
    v2.set(wo.id, st);
    const tt = $('wt-' + wo.id);
    if (tt) tt.textContent = '▣ ' + wo.addonTitle;
    addTitleButtons(st);
    placeWindow(st, inst.window);
    const wc = $('wc-' + wo.id);
    wc.innerHTML = '';
    wc.style.padding = '0';
    wc.style.overflow = 'hidden';
    wc.style.position = 'relative';
    loadFrame(st);
    st.restoring = false;
    saveWindow(st, true);
    if (typeof renderTabs === 'function') renderTabs();
  }

  function addTitleButtons(st) {
    const hdr = $('wh-' + st.wo.id);
    const btns = hdr && hdr.querySelector('.win-btns');
    if (!btns) return;
    const min = btns.querySelector('.win-btn.minimize');
    const diag = document.createElement('button');
    diag.className = 'win-btn';
    diag.id = 'wb-adiag-' + st.wo.id;
    diag.title = t('add_diag_btn_t');
    diag.style.display = 'none';
    diag.onclick = e => { e.stopPropagation(); showDiag(st); };
    const rl = document.createElement('button');
    rl.className = 'win-btn';
    rl.title = t('add_reload_t');
    rl.textContent = '↻';
    rl.onclick = e => { e.stopPropagation(); loadFrame(st); };
    btns.insertBefore(diag, min);
    btns.insertBefore(rl, min);
  }

  // Saved geometry is a fraction of the canvas, so it fits another screen.
  function placeWindow(st, saved) {
    const el = st.wo.el, cont = $('win-container');
    if (!el || !cont || (typeof isCompact === 'function' && isCompact())) return;
    const cw = cont.offsetWidth, ch = cont.offsetHeight;
    const ui = st.a.ui || {};
    if (saved && typeof saved.w === 'number' && typeof saved.h === 'number') {
      el.style.left = Math.round(saved.l * cw) + 'px';
      el.style.top = Math.round(saved.t * ch) + 'px';
      el.style.width = Math.round(saved.w * cw) + 'px';
      el.style.height = Math.round(saved.h * ch) + 'px';
    } else if (ui.defaultSize) {
      el.style.width = Math.min(cw, ui.defaultSize.w) + 'px';
      el.style.height = Math.min(ch, ui.defaultSize.h + 34) + 'px';
    }
    if (ui.minSize) {
      el.style.minWidth = Math.min(cw, ui.minSize.w) + 'px';
      el.style.minHeight = Math.min(ch, ui.minSize.h + 34) + 'px';
    }
    if (typeof clampWinToBounds === 'function') clampWinToBounds(el);
    if (saved && saved.snap && typeof snapWindow === 'function') snapWindow(st.wo.id, saved.snap);
    if (saved && saved.min) el.style.display = 'none';
  }

  function saveWindow(st, open) {
    if (st.restoring) return;
    clearTimeout(st.saveT);
    st.saveT = setTimeout(() => {
      const el = st.wo.el, cont = $('win-container');
      const state = {open: !!open};
      if (el && cont && cont.offsetWidth && cont.offsetHeight) {
        const cw = cont.offsetWidth, ch = cont.offsetHeight;
        const r = (v, d) => Math.round(v / d * 10000) / 10000;
        Object.assign(state, {l: r(el.offsetLeft, cw), t: r(el.offsetTop, ch), w: r(el.offsetWidth, cw), h: r(el.offsetHeight, ch),
          min: el.style.display === 'none', snap: st.wo.snap || null});
        if (st.wo.snap && st.wo.savedPos) {
          const p = st.wo.savedPos, n = v => parseFloat(v) || 0;
          Object.assign(state, {l: r(n(p.left), cw), t: r(n(p.top), ch), w: r(n(p.width), cw), h: r(n(p.height), ch)});
        }
      }
      st.inst.window = state;
      fetch(apiBase(st.a) + '/instances/' + st.inst.id + '/window', {method: 'PUT', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(state)}).catch(() => {});
    }, open ? 500 : 0);
  }

  // ── app.proxy windows ──────────────────────────────
  // The app runs on its own origin (a port or a host name per instance), so the frame may
  // run with its own origin: it is never WRM's origin. WRM opens it with a one-time ticket
  // and then only watches it: health, and a step-up the proxy asked for.
  async function loadApp(st) {
    const wc = $('wc-' + st.wo.id);
    if (!wc) return;
    if (st.frame) st.frame.remove();
    st.frame = null;
    banner(st, null);
    st.ready = true;
    st.beat = Date.now();
    const base = apiBase(st.a) + '/instances/' + st.inst.id + '/app';
    let d;
    try { d = await api('POST', base + '/open', {}); } catch (e) {
      const msg = /not picked/.test(e.message) ? t('app_no_conf') : e.message;
      wc.innerHTML = `<div class="hint-box" style="margin:14px;">${esc(msg)}</div>`;
      return;
    }
    wc.innerHTML = '';
    const f = document.createElement('iframe');
    f.className = 'addon-app-frame';
    f.setAttribute('sandbox', 'allow-scripts allow-same-origin allow-forms allow-downloads');
    f.setAttribute('referrerpolicy', 'no-referrer');
    f.setAttribute('allow', 'fullscreen');
    f.style.cssText = 'width:100%;height:100%;border:0;display:block;background:#fff';
    f.src = d.url;
    st.frame = f;
    st.appRole = d.role;
    wc.appendChild(f);
    clearInterval(st.appPoll);
    st.appPoll = setInterval(() => appStatus(st), 10000);
  }

  async function appStatus(st) {
    if (!st.wo.el) { clearInterval(st.appPoll); return; }
    st.beat = Date.now();
    let d;
    try { d = await api('GET', apiBase(st.a) + '/instances/' + st.inst.id + '/app/status'); } catch (_) { return; }
    const wc = $('wc-' + st.wo.id);
    let b = $('app-note-' + st.wo.id);
    const note = d.step_up_wanted ? 'stepup' : d.online === false ? 'offline' : '';
    if (!note) { if (b) b.remove(); return; }
    if (!b && wc) {
      b = document.createElement('div');
      b.id = 'app-note-' + st.wo.id;
      b.style.cssText = 'position:absolute;left:8px;right:8px;top:8px;z-index:5;display:flex;gap:8px;align-items:center;background:var(--bg2);border:1px solid var(--yellow);border-radius:8px;padding:6px 10px;font-size:12px;';
      wc.appendChild(b);
    }
    if (!b) return;
    b.innerHTML = note === 'stepup'
      ? `<span style="flex:1;">${esc(t('app_stepup'))}</span><button class="btn-sec btn-sm" id="app-su-${st.wo.id}">${esc(t('app_stepup_btn'))}</button>`
      : `<span style="flex:1;">${esc(t('app_offline'))}</span>`;
    const btn = $('app-su-' + st.wo.id);
    if (btn) btn.onclick = async () => {
      if (typeof window.wrmStepUp === 'function' && await window.wrmStepUp({action: 'addon app'})) b.remove();
    };
  }

  function loadFrame(st) {
    if (st.app) return loadApp(st);
    const wc = $('wc-' + st.wo.id);
    if (!wc) return;
    if (st.bridgePort) { try { st.bridgePort.close(); } catch (_) {} }
    st.bridgePort = null;
    st.secureBridge = false;
    st.bridgeToken = '';
    if (st.frame) st.frame.remove();
    banner(st, null);
    st.ready = false;
    st.revoked = false;
    st.beat = 0;
    st.started = Date.now();
    st.frameGeneration++;
    try {
      const bytes = crypto.getRandomValues(new Uint8Array(32));
      st.bridgeToken = Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('');
    } catch (_) {}
    const bridgeFragment = st.bridgeToken ? '#wrm-bridge=' + st.bridgeToken : '';
    st.frame = newFrame(assetURL(st.a, st.a.ui.panel) + '?instance=' + st.inst.id + bridgeFragment);
    const panelFrame = st.frame;
    let loads = 0;
    st.frame.addEventListener('load', () => {
      loads = wrmAddonFrameLoaded(st, panelFrame, loads, addDiag, banner);
    });
    wc.appendChild(st.frame);
  }

  function post(st, msg, generation) {
    if (st.revoked || (generation !== undefined && generation !== st.frameGeneration)) return;
    if (st.secureBridge && st.bridgePort) {
      try { st.bridgePort.postMessage(Object.assign({v: 2}, msg)); } catch (_) {}
      return;
    }
    if (!st.frame || !st.frame.contentWindow) return;
    try { st.frame.contentWindow.postMessage(Object.assign({v: 2}, msg), '*'); } catch (_) {}
  }

  const hasCap = (a, c) => (a.capabilities || []).includes(c);

  async function contextV2(st) {
    const generation = st.frameGeneration;
    const a = st.a, me = (typeof currentUser !== 'undefined' && currentUser) ? currentUser : {};
    let config = {};
    if (hasCap(a, 'store')) {
      try { config = (await api('GET', apiBase(a) + '/instances/' + st.inst.id + '/store')).values || {}; } catch (_) {}
    }
    let http = null;
    if (hasCap(a, 'http') && a.http) {
      // Only whether each named value is set; the values never leave the server.
      const ready = {};
      if ((a.secrets || []).length) {
        try {
          const states = (await api('GET', apiBase(a) + '/instances/' + st.inst.id + '/secrets')).secrets || [];
          for (const x of states) ready[x.name] = !!(x.instance_set || x.own_set);
        } catch (_) {}
      }
      http = {origins: a.http.origins || [], approved: !a.http_waiting, ready};
    }
    if (st.revoked || generation !== st.frameGeneration) return;
    const wc = $('wc-' + st.wo.id);
    post(st, {type: 'wrm:context', user: {id: me.id || 0, name: me.display_name || ''},
      lang: typeof currentLang !== 'undefined' ? currentLang : 'en', theme: themeTokens(),
      addon: {id: a.id, key: keyOf(a), version: a.version, instance: st.inst.id, instanceName: st.inst.name},
      config, features: {store: hasCap(a, 'store'), notify: hasCap(a, 'notify'), http: !!http, chains: hasCap(a, 'chains.read'), jobs: hasCap(a, 'jobs'), history: hasCap(a, 'jobs'), servers: hasCap(a, 'servers.read'), apps: hasCap(a, 'app.proxy'), visibility: true}, http,
      size: {w: wc ? wc.clientWidth : 0, h: wc ? wc.clientHeight : 0}, visible: st.visible});
  }

  function banner(st, kind) {
    const wc = $('wc-' + st.wo.id);
    if (!wc) return;
    let b = wc.querySelector('.addon-banner');
    if (!kind) { if (b) b.remove(); st.banner = null; return; }
    if (st.banner === kind && b) return;
    st.banner = kind;
    if (!b) {
      b = document.createElement('div');
      b.className = 'addon-banner';
      b.style.cssText = 'position:absolute;left:0;right:0;top:0;z-index:2;background:var(--bg2);border-bottom:1px solid var(--red);color:var(--text);padding:8px 10px;font-size:12px;display:flex;gap:8px;align-items:center;flex-wrap:wrap;';
      wc.appendChild(b);
    }
    const name = st.a.ui.title || st.a.name;
    b.innerHTML = `<span style="flex:1;min-width:160px;">⚠ ${esc(tf({start: 'add_wd_start', moved: 'add_wd_moved'}[kind] || 'add_wd_hang', {name}))}</span>
      <button class="btn-sec btn-sm" data-act="reload">${esc(t('add_wd_reload'))}</button>
      <button class="btn-sec btn-sm" data-act="diag">${esc(t('add_wd_diag'))}</button>
      ${canManage(st.a) ? `<button class="btn-danger btn-sm" data-act="disable">${esc(t('add_wd_disable'))}</button>` : ''}
      <button class="btn-sec btn-sm" data-act="close">${esc(t('add_wd_close'))}</button>`;
    b.querySelectorAll('button').forEach(btn => btn.onclick = () => {
      const act = btn.dataset.act;
      if (act === 'reload') loadFrame(st);
      else if (act === 'diag') showDiag(st);
      else if (act === 'disable') toggle(keyOf(st.a), false);
      else if (act === 'close' && typeof closeWindow === 'function') closeWindow(st.wo.id);
    });
  }

  function addDiag(st, entry) {
    st.diag.push(Object.assign({at: new Date().toISOString()}, entry));
    if (st.diag.length > 20) st.diag.shift();
    const b = $('wb-adiag-' + st.wo.id);
    if (b) { b.style.display = ''; b.textContent = '⚠ ' + st.diag.length; }
  }

  function showDiag(st) {
    let m = $('addon-diag-modal');
    if (!m) {
      m = document.createElement('div');
      m.id = 'addon-diag-modal';
      m.className = 'modal-overlay';
      m.style.zIndex = 9660;
      document.body.appendChild(m);
    }
    const rows = st.diag.map(d => `${d.at.slice(11, 19)}  ${d.kind || 'error'}  ${d.message || ''}${d.source ? '  (' + d.source + (d.line ? ':' + d.line : '') + ')' : ''}`).join('\n');
    const pre = 'margin:0;padding:8px;background:var(--bg2);border:1px solid var(--border);border-radius:6px;font:11.5px \'JetBrains Mono\',monospace;white-space:pre-wrap;max-height:calc(40vh / var(--uiz, 1));overflow:auto;color:var(--text2);';
    const httpBox = hasCap(st.a, 'http') ? `<div class="adm-h" style="margin-top:10px;">${esc(t('add_diag_http'))}</div><pre id="addon-diag-http" style="${pre}">…</pre>` : '';
    m.innerHTML = `<div class="modal" style="width:760px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>${esc(tf('add_diag_t', {name: st.a.ui.title || st.a.name}))}</h3>
      <pre style="${pre}">${esc(rows || t('add_diag_none'))}</pre>
      ${httpBox}
      <div style="display:flex;justify-content:flex-end;margin-top:10px;"><button onclick="document.getElementById('addon-diag-modal').classList.remove('open')">${esc(t('add_ai_close'))}</button></div>
    </div>`;
    m.classList.add('open');
    if (httpBox) {
      api('GET', apiBase(st.a) + '/instances/' + st.inst.id + '/http/log').then(d => {
        const el = $('addon-diag-http');
        if (!el) return;
        const lines = (d.requests || []).map(x => `${(x.at || '').slice(11, 19)}  ${x.method || '-'} ${x.origin || ''}${x.path || ''}  ${x.status || ''} ${x.code || ''}  ${x.bytes || 0} B  ${x.ms || 0} ms${x.user ? '  ' + x.user : ''}`);
        el.textContent = lines.join('\n') || t('add_diag_http_none');
      }).catch(e => { const el = $('addon-diag-http'); if (el) el.textContent = e.message; });
    }
  }

  // The watchdog: no wrm:ready within 5 s, or three missed heartbeats (15 s each).
  setInterval(() => {
    const now = Date.now();
    for (const st of v2.values()) {
      if (!st.wo.el || st.app || st.banner === 'moved') continue;
      if (!st.ready) { if (now - st.started > 5000) banner(st, 'start'); }
      else if (now - st.beat > 45000) banner(st, 'hang');
      else if (st.banner === 'hang') banner(st, null);
    }
  }, 2500);

  const shortStr = (v, n) => typeof v === 'string' && v.length <= n;
  const reqID = v => (typeof v === 'string' && v.length <= 64) || (typeof v === 'number' && isFinite(v));

  async function handleV2(st, d) {
    if (st.revoked) return;
    const generation = st.frameGeneration;
    const send = msg => post(st, msg, generation);
    const a = st.a;
    const fail = (type, id, e, extra) => send(Object.assign({type, id, error: e.message || String(e), code: e.code || ''}, extra || {}));
    switch (d.type) {
      case 'wrm:ready':
        st.ready = true; st.beat = Date.now(); banner(st, null);
        return contextV2(st);
      case 'wrm:heartbeat':
        st.beat = Date.now();
        return;
      case 'wrm:context':
        return contextV2(st);
      case 'wrm:notify': {
        if (!hasCap(a, 'notify')) return addDiag(st, {kind: 'E_CAPABILITY', message: 'wrm:notify needs the notify capability'});
        if (typeof d.text !== 'string' || !d.text.trim()) return addDiag(st, {kind: 'E_BRIDGE', message: 'wrm:notify needs text'});
        const text = d.text.trim().slice(0, 200), now = Date.now();
        const log = (notifyLog[st.inst.id] = (notifyLog[st.inst.id] || []).filter(x => now - x.at < 300000));
        if (log.some(x => x.text === text) || log.filter(x => now - x.at < 60000).length >= 5) return addDiag(st, {kind: 'E_LIMIT_RATE', message: 'notification dropped: ' + text});
        log.push({text, at: now});
        const level = {error: 'error', warn: 'warning', warning: 'warning', success: 'success'}[d.level || d.kind] || 'info';
        showToast((a.ui.title || a.name) + ': ' + text, level, 6000);
        api('POST', apiBase(a) + '/instances/' + st.inst.id + '/notify', {level: d.level || d.kind || 'info', text}).catch(() => {});
        return;
      }
      case 'wrm:store.get':
      case 'wrm:store.set': {
        if (!reqID(d.id) || !shortStr(d.key, 64)) return addDiag(st, {kind: 'E_BRIDGE', message: d.type + ' needs id and key'});
        const url = apiBase(a) + '/instances/' + st.inst.id + '/store/' + encodeURIComponent(d.key);
        try {
          if (d.type === 'wrm:store.get') {
            const r = await api('GET', url);
            send({type: 'wrm:store', id: d.id, key: d.key, value: r.value === undefined ? null : r.value});
          } else {
            const body = JSON.stringify(d.value === undefined ? null : d.value);
            if (body.length > 32768) throw Object.assign(new Error('A value is larger than 32 KB'), {code: 'E_LIMIT_SIZE'});
            const res = await fetch(url, {method: 'PUT', headers: {'Content-Type': 'application/json'}, body});
            const j = await res.json().catch(() => ({}));
            if (!res.ok) throw Object.assign(new Error(j.error || ('HTTP ' + res.status)), {code: j.code || ''});
            send({type: 'wrm:store', id: d.id, key: d.key, value: d.value, used: j.used});
          }
        } catch (e) {
          addDiag(st, {kind: e.code || 'E_STORE', message: e.message});
          fail('wrm:store', d.id, e, {key: d.key});
        }
        return;
      }
      case 'wrm:http': {
        if (!reqID(d.id)) return addDiag(st, {kind: 'E_BRIDGE', message: 'wrm:http needs an id'});
        if (!hasCap(a, 'http')) {
          addDiag(st, {kind: 'E_CAPABILITY', message: 'wrm:http needs the http capability'});
          return fail('wrm:http', d.id, {message: 'The addon does not declare the http capability', code: 'E_CAPABILITY'}, {ok: false});
        }
        if (!shortStr(d.url, 4096)) return fail('wrm:http', d.id, {message: 'wrm:http needs a url', code: 'E_HTTP_REQUEST'}, {ok: false});
        const req = {method: shortStr(d.method, 10) ? d.method : 'GET', url: d.url,
          headers: d.headers && typeof d.headers === 'object' ? d.headers : undefined,
          body: typeof d.body === 'string' ? d.body : (d.body === undefined || d.body === null ? undefined : JSON.stringify(d.body)),
          encoding: d.encoding === 'base64' ? 'base64' : undefined, secret: shortStr(d.secret, 32) ? d.secret : undefined};
        try {
          const res = await fetch(apiBase(a) + '/instances/' + st.inst.id + '/http', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify(req)});
          const j = await res.json().catch(() => ({}));
          if (!res.ok) throw Object.assign(new Error(j.error || ('HTTP ' + res.status)), {code: j.code || '', hint: j.hint || ''});
          if (j.code) addDiag(st, {kind: j.code, message: (j.error || '') + ' ' + req.url});
          send(Object.assign({type: 'wrm:http', id: d.id}, j));
        } catch (e) {
          addDiag(st, {kind: e.code || 'E_HTTP', message: e.message + (e.hint ? ' — ' + e.hint : '')});
          fail('wrm:http', d.id, e, {ok: false, status: 0});
        }
        return;
      }
      case 'wrm:history':
      case 'wrm:instances':
      case 'wrm:app.http': {
        if (!reqID(d.id)) return addDiag(st, {kind: 'E_BRIDGE', message: d.type + ' needs an id'});
        const need = d.type === 'wrm:history' ? 'jobs' : 'app.proxy';
        if (!hasCap(a, need)) {
          addDiag(st, {kind: 'E_CAPABILITY', message: d.type + ' needs the ' + need + ' capability'});
          return fail(d.type, d.id, {message: 'The addon does not declare the ' + need + ' capability', code: 'E_CAPABILITY'});
        }
        const iid = d.instance === undefined ? st.inst.id : Number(d.instance);
        if (!Number.isInteger(iid) || iid <= 0) return fail(d.type, d.id, {message: d.type + ' needs an instance id', code: 'E_BRIDGE'});
        try {
          let j;
          if (d.type === 'wrm:instances') j = await api('GET', apiBase(a) + '/app-instances');
          else if (d.type === 'wrm:history') {
            const q = new URLSearchParams();
            if (typeof d.job === 'string' && d.job.length <= 32) q.set('job', d.job);
            if (typeof d.since === 'string' && d.since.length <= 40) q.set('since', d.since);
            j = await api('GET', apiBase(a) + '/instances/' + iid + '/history?' + q.toString());
            const ev = await api('GET', apiBase(a) + '/instances/' + iid + '/jobs');
            j.jobs = ev.jobs || [];
          } else {
            if (typeof d.path !== 'string' || d.path.length > 400) return fail(d.type, d.id, {message: 'wrm:app.http needs a path', code: 'E_BRIDGE'});
            j = await api('POST', apiBase(a) + '/instances/' + iid + '/app/http', {method: 'GET', path: d.path});
          }
          send(Object.assign({}, j, {type: d.type, id: d.id, instance: iid}));
        } catch (e) {
          addDiag(st, {kind: e.code || 'E_APP', message: e.message});
          fail(d.type, d.id, e);
        }
        return;
      }
      case 'wrm:servers': {
        if (!reqID(d.id)) return addDiag(st, {kind: 'E_BRIDGE', message: d.type + ' needs an id'});
        if (!hasCap(a, 'servers.read')) {
          addDiag(st, {kind: 'E_CAPABILITY', message: d.type + ' needs the servers.read capability'});
          return fail('wrm:servers', d.id, {message: 'The addon does not declare the servers.read capability', code: 'E_CAPABILITY'});
        }
        const tag = typeof d.tag === 'string' && d.tag.length <= 40 ? d.tag : '';
        try {
          const j = await api('GET', apiBase(a) + '/instances/' + st.inst.id + '/servers' + (tag ? '?tag=' + encodeURIComponent(tag) : ''));
          send({type: 'wrm:servers', id: d.id, servers: j.servers || []});
        } catch (e) {
          addDiag(st, {kind: e.code || 'E_SERVERS', message: e.message});
          fail('wrm:servers', d.id, e);
        }
        return;
      }
      case 'wrm:chains.list':
      case 'wrm:chains.get':
      case 'wrm:chains.check': {
        if (!reqID(d.id)) return addDiag(st, {kind: 'E_BRIDGE', message: d.type + ' needs an id'});
        const answer = d.type === 'wrm:chains.list' ? 'wrm:chains' : 'wrm:chain';
        if (!hasCap(a, 'chains.read')) {
          addDiag(st, {kind: 'E_CAPABILITY', message: d.type + ' needs the chains.read capability'});
          return fail(answer, d.id, {message: 'The addon does not declare the chains.read capability', code: 'E_CAPABILITY'});
        }
        const cid = Number(d.chain);
        if (d.type !== 'wrm:chains.list' && !(Number.isInteger(cid) && cid > 0)) return fail(answer, d.id, {message: d.type + ' needs a chain id', code: 'E_BRIDGE'});
        const base = apiBase(a) + '/instances/' + st.inst.id + '/chains';
        try {
          const url = d.type === 'wrm:chains.list' ? base : base + '/' + cid + (d.type === 'wrm:chains.check' ? '/check' : '');
          const res = await fetch(url, {method: d.type === 'wrm:chains.check' ? 'POST' : 'GET', headers: {'Content-Type': 'application/json'}});
          const j = await res.json().catch(() => ({}));
          if (!res.ok) throw Object.assign(new Error(j.error || ('HTTP ' + res.status)), {code: j.code || ''});
          send(Object.assign({type: answer, id: d.id}, j));
        } catch (e) {
          addDiag(st, {kind: e.code || 'E_CHAINS', message: e.message});
          fail(answer, d.id, e);
        }
        return;
      }
      case 'wrm:resize': {
        const w = Number(d.w), h = Number(d.h), el = st.wo.el, wc = $('wc-' + st.wo.id), cont = $('win-container');
        if (!isFinite(w) || !isFinite(h) || !el || !wc || !cont || st.wo.snap) return;
        if (typeof winMoveBlocked === 'function' && winMoveBlocked(st.wo)) return;
        const min = a.ui.minSize || {w: 160, h: 120};
        const chrome = el.offsetHeight - wc.clientHeight;
        el.style.width = Math.max(min.w, Math.min(cont.offsetWidth, Math.round(w))) + 'px';
        el.style.height = Math.max(min.h + chrome, Math.min(cont.offsetHeight, Math.round(h) + chrome)) + 'px';
        if (typeof clampWinToBounds === 'function') clampWinToBounds(el);
        saveWindow(st, true);
        return;
      }
      case 'wrm:error':
        return addDiag(st, {kind: 'panel', message: String(d.message || '').slice(0, 500), source: String(d.source || '').slice(0, 200), line: Number(d.line) || 0});
      default:
        st.dropped++;
        addDiag(st, {kind: 'E_BRIDGE', message: 'unknown message type dropped: ' + String(d.type).slice(0, 40)});
    }
  }

  // Minimize, restore, move and resize come here from the window code
  // (winLayoutChanged); a hidden panel is told so it can pause its polling.
  function windowChanged(wo) {
    const st = v2.get(wo.id);
    if (!st) return;
    syncVisibility(st);
    saveWindow(st, true);
  }

  function syncVisibility(st) {
    const el = st.wo.el;
    const vis = !!el && el.style.display !== 'none' && !el.classList.contains('folder-hidden') && document.visibilityState !== 'hidden';
    if (vis !== st.visible) {
      st.visible = vis;
      if (st.ready) post(st, {type: 'wrm:visibility', visible: vis});
    }
  }

  function windowGone(wo) {
    const st = v2.get(wo.id);
    if (!st) return;
    if (st.app) {
      clearInterval(st.appPoll);
      fetch(apiBase(st.a) + '/instances/' + st.inst.id + '/app/close', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: '{}'}).catch(() => {});
    } else post(st, {type: 'wrm:visibility', visible: false});
    saveWindow(st, false);
    v2.delete(wo.id);
  }

  function closeAddonWindows(key, code) {
    for (const st of Array.from(v2.values())) {
      if (keyOf(st.a) !== key) continue;
      post(st, {type: 'wrm:fatal', code, message: code === 'E_DISABLED' ? 'The addon was disabled' : 'The addon was removed'});
      v2.delete(st.wo.id);
      try { if (st.wo.el) closeWindow(st.wo.id); } catch (_) {}
    }
    const wo = openWins[key];
    if (wo) { delete openWins[key]; try { if (wo.el) closeWindow(wo.id); } catch (_) {} }
  }

  document.addEventListener('visibilitychange', () => { for (const st of v2.values()) syncVisibility(st); });

  // A theme switch (Settings → Appearance, an addon theme) reaches open panels.
  let themeT = 0, lastTheme = '';
  function themeMaybeChanged() {
    clearTimeout(themeT);
    themeT = setTimeout(() => {
      const tok = themeTokens(), sig = JSON.stringify(tok);
      if (sig === lastTheme) return;
      lastTheme = sig;
      for (const st of v2.values()) if (st.ready) post(st, {type: 'wrm:theme', theme: tok});
    }, 150);
  }
  try {
    new MutationObserver(themeMaybeChanged).observe(document.documentElement, {attributes: true, attributeFilter: ['style', 'class', 'data-theme']});
    new MutationObserver(themeMaybeChanged).observe(document.head, {childList: true});
  } catch (_) {}
  window.addEventListener('wrm-theme-changed', themeMaybeChanged);

  // Windows that were open come back after a reload or on another device.
  async function restoreWindows() {
    for (const a of list) {
      if (!a.enabled || (a.apiVersion || 1) < 2 || ((!a.ui || !a.ui.panel) && !hasCap(a, 'app.proxy'))) continue;
      let insts;
      try { insts = await loadInstances(a); } catch (_) { continue; }
      for (const inst of insts) if (inst.window && inst.window.open) await openV2(a, inst.id, {restore: true});
    }
  }

  // The only words a panel gets back into WRM. v1 panels: a toast. v2 panels:
  // the protocol above. Anything
  // else is ignored (v2: dropped and counted in the diagnostics).
  const v1NotifyLog = new WeakMap();
  window.addEventListener('message', ev => {
    const d = ev.data;
    if (!d || typeof d !== 'object' || typeof d.type !== 'string') return;
    // Addon pages are served with the sandbox CSP, so their origin is opaque
    // ("null"); a page from any real origin in the frame is not an addon page.
    if (ev.origin !== 'null') return;
    const frame = Array.from(document.querySelectorAll('iframe.addon-frame')).find(f => f.contentWindow === ev.source);
    if (!frame) return;
    const st = Array.from(v2.values()).find(x => x.frame === frame);
    if (st) {
      wrmAddonAcceptBridgeMessage(st, d, ev.ports, handleV2, addDiag);
      return;
    }
    const a = list.find(x => { const wo = openWins[keyOf(x)]; return wo && wo.el && wo.el.contains(frame); });
    if (d.type === 'wrm:notify' && typeof d.text === 'string') {
      // Legacy v1 toast: same capability and limits as the v2 bridge.
      if (!a || !hasCap(a, 'notify')) return;
      const text = String(d.text).trim().slice(0, 200), now = Date.now();
      if (!text) return;
      const log = (v1NotifyLog.get(frame) || []).filter(x => now - x.at < 300000);
      if (log.some(x => x.text === text) || log.filter(x => now - x.at < 60000).length >= 5) { v1NotifyLog.set(frame, log); return; }
      log.push({text, at: now});
      v1NotifyLog.set(frame, log);
      showToast(text, d.kind === 'error' ? 'error' : 'success', 6000);
    }
  });

  // ── permission sheet ─────────────────────────────────
  function permText(p, a) {
    p = String(p);
    if (p.startsWith('http:')) return tf('add_perm_http', {origin: p.slice(5)});
    if (p.startsWith('http.methods:')) return tf('add_perm_http_methods', {list: p.slice(13).split(',').join(', ')});
    if (p.startsWith('http.paths:')) return tf('add_perm_http_paths', {list: p.slice(11).split(',').join(', ')});
    if (p.startsWith('secret:')) return tf('add_perm_secret', {name: p.slice(7)});
    const [kind, val, extra] = p.split(':');
    if (kind === 'panel') return t((a.apiVersion || 1) >= 2 ? 'add_perm_panel_v2' : 'add_perm_panel');
    if (kind === 'themes') return tf('add_perm_themes', {n: val});
    if (kind === 'store') return tf(extra === 'shared' ? 'add_perm_store_shared' : 'add_perm_store', {kb: val});
    if (kind === 'notify') return t('add_perm_notify');
    if (kind === 'chains') return t('add_perm_chains');
    if (kind === 'mcp') return tf(p.endsWith(':approval') ? 'add_perm_mcp_ask' : 'add_perm_mcp', {name: extra || '', method: val || ''});
    if (kind === 'jobs') return tf('add_perm_jobs', {jobs: (val || '').split(',').join(', ')});
    if (kind === 'servers') return tf('add_perm_servers', {tags: (val || '').split(',').join(', ')});
    if (kind === 'servers.secrets') return tf('add_perm_servers_secrets', {names: (val || '').split(',').join(', ')});
    if (kind === 'app') return tf('add_perm_app', {port: val}) + (extra === 'identity' ? ' ' + t('add_perm_app_identity') : '');
    if (kind === 'server') return tf('add_perm_server', {exports: (val || '').split(',').join(', ')});
    return tf('add_perm_other', {p});
  }

  function approveSheet(a) {
    return new Promise(resolve => {
      let m = $('addon-approve-modal');
      if (!m) {
        m = document.createElement('div');
        m.id = 'addon-approve-modal';
        m.className = 'modal-overlay';
        m.style.zIndex = 9665;
        document.body.appendChild(m);
      }
      const added = new Set(a.permissions_added || []);
      const origins = (a.http && a.http.origins) || [];
      const granted = {};
      for (const g of a.http_grants || []) granted[g.origin] = g.private;
      // An administrator approves the sites in the same step; the owner of a
      // personal addon waits for one.
      const net = !origins.length ? '' : isAdmin() ? `<div class="adm-h" style="margin-top:10px;">${esc(t('add_net'))}</div>
        <div class="setting-desc">${esc(t('add_net_private_d'))}</div>
        ${origins.map(o => `<label class="mcp-check" style="display:flex;gap:6px;align-items:center;margin:4px 0;font-size:12px;"><input type="checkbox" data-private="${esc(o)}" ${granted[o] || o.startsWith('http://') ? 'checked' : ''}><span>${esc(tf('add_net_private', {origin: o}))}</span></label>`).join('')}`
        : `<div class="hint-box warn" style="margin-top:8px;">${esc(t('add_net_wait_owner'))}</div>`;
      const items = (a.permissions || []).map(p => `<li style="margin:4px 0;">${esc(permText(p, a))}${added.has(p) ? ` <span class="pill warn">${esc(t('add_approve_new'))}</span>` : ''}</li>`).join('');
      m.innerHTML = `<div class="modal" style="width:560px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);">
        <h3>${esc(tf('add_approve_t', {name: a.name}))} ${a.personal ? `<span class="pill">${esc(t('add_personal'))}</span>` : ''}</h3>
        <div class="hint-box">${esc(t('add_approve_d'))}</div>
        <ul style="margin:8px 0 0 18px;padding:0;font-size:12.5px;">${items}</ul>
        ${net}
        <div style="display:flex;gap:8px;justify-content:flex-end;margin-top:12px;">
          <button class="btn-sec" data-act="no">${esc(t('cancel'))}</button>
          <button data-act="yes">${esc(t('add_approve_go'))}</button>
        </div></div>`;
      const done = v => { m.classList.remove('open'); resolve(v); };
      m.querySelector('[data-act="no"]').onclick = () => done(false);
      m.querySelector('[data-act="yes"]').onclick = () => done({private: [...m.querySelectorAll('[data-private]')].filter(x => x.checked).map(x => x.dataset.private)});
      m.classList.add('open');
    });
  }

  // ── settings pane ────────────────────────────────────
  function pill(text) { return `<span class="pill">${esc(text)}</span>`; }

  function instancesHTML(a) {
    const app = hasCap(a, 'app.proxy');
    if (!a.enabled || (a.apiVersion || 1) < 2 || ((!a.ui || !a.ui.panel) && !app)) return '';
    const k = jsq(keyOf(a)), insts = instCache[keyOf(a)] || [];
    const rows = insts.map(i => `<div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap;margin:4px 0;">
        <b style="font-size:12px;">${esc(i.name)}</b> ${pill(i.shared ? t('add_inst_shared') : i.mine ? t('add_inst_mine') : (i.owner || ''))}
        <span style="flex:1;"></span>
        <button class="btn-sec btn-sm" onclick="wrmAddons.openPanel(${k}, ${i.id})">${esc(t('add_open'))}</button>
        ${i.mine || (i.shared && isAdmin()) ? `<button class="btn-sec btn-sm" onclick="wrmAddons.instRename(${k}, ${i.id})">${esc(t('add_inst_rename'))}</button>` : ''}
        ${app && (i.mine || (i.shared && isAdmin())) ? `<button class="btn-sec btn-sm" onclick="wrmAddons.appConfig(${k}, ${i.id})">⚙ ${esc(t('app_srv'))}</button>` : ''}
        ${isAdmin() && (hasCap(a, 'notify') || hasCap(a, 'jobs')) ? `<button class="btn-sec btn-sm" onclick="wrmAddons.notifyRoutes(${k}, ${i.id})">🔔 ${esc(t('anr_btn'))}</button>` : ''}
        ${(a.secrets || []).length ? `<button class="btn-sec btn-sm" onclick="wrmAddons.secrets(${k}, ${i.id})">🔑 ${esc(t('add_sec'))}</button>` : ''}
        ${hasCap(a, 'store') ? `<button class="btn-sec btn-sm" onclick="wrmAddons.instExport(${k}, ${i.id})">${esc(t('add_inst_export'))}</button>
        <button class="btn-sec btn-sm" onclick="wrmAddons.instImport(${k}, ${i.id})">${esc(t('add_inst_import'))}</button>` : ''}
        ${i.mine || isAdmin() ? `<button class="btn-danger btn-sm" onclick="wrmAddons.instDelete(${k}, ${i.id})">${esc(t('add_remove'))}</button>` : ''}
      </div>`).join('');
    return `<details style="margin-top:6px;" ${insts.length > 1 ? 'open' : ''}>
      <summary style="cursor:pointer;font-size:11.5px;color:var(--text2);">${esc(t('add_inst'))} (${insts.length})</summary>
      <div class="setting-desc" style="margin:4px 0;">${esc(t('add_inst_d'))}</div>
      ${rows || `<div class="sub" style="color:var(--text3);font-size:11.5px;">${esc(t('add_inst_none'))}</div>`}
      <button class="btn-sec btn-sm" style="margin-top:4px;" onclick="wrmAddons.instNew(${k})">＋ ${esc(t('add_inst_new'))}</button>
    </details>`;
  }

  function rowHTML(a) {
    const admin = isAdmin(), rawKey = keyOf(a), k = esc(rawKey), ah = window.wrmAddonHealth;
    const h = addonHealth[rawKey] || null;
    const hst = ah ? ah.addonStatus(a, h) : '';
    const hcls = hst === 'ok' ? 'ok' : hst === 'error' ? 'bad' : hst ? 'warn' : '';
    const jh = ah ? ah.jobSummary(h) : null;
    const panel = (a.ui && a.ui.panel) || hasCap(a, 'app.proxy');
    const btns = [];
    if (panel && a.enabled) btns.push(`<button class="btn-sec btn-sm" onclick="wrmAddons.openPanel(${jsq(rawKey)})">${esc(t('add_open'))}</button>`);
    if (canManage(a)) {
      if (a.blocked && !admin) btns.push(`<span class="pill warn">${esc(t('add_blocked'))}</span>`);
      else btns.push(`<label class="mcp-check" style="margin:0;display:flex;align-items:center;gap:6px;"><input type="checkbox" ${a.enabled ? 'checked' : ''} onchange="wrmAddons.toggle(${jsq(rawKey)}, this.checked)"><span>${esc(a.enabled ? t('add_disable') : t('add_enable'))}</span></label>`);
      btns.push(`<button class="btn-danger btn-sm" onclick="wrmAddons.remove(${jsq(rawKey)})">${esc(t('add_remove'))}</button>`);
    }
    const meta = [a.author ? tf('add_by', {author: a.author}) : '', a.license || '', a.homepage || ''].filter(Boolean).map(esc).join(' · ');
    const exports = (a.server && a.server.exports) || [];
    const runner = admin && !a.personal && a.enabled && exports.length ? `<details style="margin-top:6px;">
        <summary style="cursor:pointer;font-size:11.5px;color:var(--text2);">${esc(t('add_run'))} · ${esc(a.server.module)}</summary>
        <div class="setting-desc" style="margin:4px 0;">${esc(t('add_run_d'))}</div>
        <div style="display:flex;gap:6px;align-items:flex-start;flex-wrap:wrap;">
          <select id="addon-export-${esc(a.id)}" style="background:var(--bg3);color:var(--text);border:1px solid var(--border);border-radius:6px;font-size:11.5px;padding:4px 6px;">${exports.map(x => `<option value="${esc(x)}">${esc(x)}</option>`).join('')}</select>
          <textarea id="addon-in-${esc(a.id)}" placeholder="${esc(t('add_run_in'))}" style="flex:1;min-width:180px;min-height:44px;background:var(--bg3);color:var(--text);border:1px solid var(--border);border-radius:6px;font:11.5px var(--font-mono);padding:5px 7px;"></textarea>
          <button class="btn-sec btn-sm" onclick="wrmAddons.run(${jsq(a.id)})">${esc(t('add_run'))}</button>
        </div>
        <pre id="addon-out-${esc(a.id)}" style="margin:6px 0 0;padding:6px 8px;background:var(--bg2);border:1px solid var(--border);border-radius:6px;font:11.5px var(--font-mono);white-space:pre-wrap;max-height:180px;overflow:auto;color:var(--text2);">${esc(t('add_run_out'))}</pre>
      </details>` : '';
    const wait = a.needs_approval ? `<div class="hint-box warn" style="margin-top:6px;">${esc(tf('add_needs_approval', {list: (a.permissions_added || []).map(p => permText(p, a)).join(' · ')}))}</div>` : '';
    return `<div style="border:1px solid var(--border);border-radius:8px;padding:10px;margin:8px 0;${a.enabled ? '' : 'opacity:.75;'}">
      <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        <b>${esc(a.name)}</b> ${pill(a.version)} ${a.personal ? `<span class="pill ok">${esc(t('add_personal'))}</span>` : ''} ${(a.apiVersion || 1) >= 2 ? pill('v2') : ''}
        ${ah ? `<span class="pill" title="${esc(t('ah_source'))}">${esc(ah.sourceLabel(a))}</span>` : ''}${hst ? ` <span class="pill ${hcls}">${esc(t('ah_status_' + hst))}</span>` : ''}
        ${(a.capabilities || []).map(c => `<span title="${esc(ah ? ah.capText(c) : '')}">${pill(c)}</span>`).join(' ')}
        <span style="flex:1;"></span>${btns.join(' ')}
      </div>
      ${a.description ? `<div class="sub" style="font-size:11.5px;color:var(--text2);margin-top:4px;">${esc(a.description)}</div>` : ''}
      ${meta ? `<div class="sub" style="font-size:11px;color:var(--text3);margin-top:2px;">${meta}</div>` : ''}
      ${ah ? `<details style="margin-top:5px;"><summary style="cursor:pointer;font-size:11.5px;color:var(--text2);">${esc(t('ah_permissions'))} (${(a.permissions || []).length})</summary><div style="font-size:11.5px;color:var(--text2);margin:4px 0 0;line-height:1.55;">${(a.permissions || []).map(p => esc(permText(p, a))).join('<br>') || '—'}</div></details>` : ''}
      ${jh && jh.jobs ? `<div class="sub" style="font-size:11px;color:var(--text3);margin-top:3px;">${esc(tf('ah_jobs_ok', {ok: jh.ok, n: jh.jobs}))}${jh.lastAt ? ' · ' + esc(tf('ah_jobs_last', {t: fmtTime(new Date(jh.lastAt).toISOString())})) : ''}${(h && h.error) || jh.lastError ? ' · ' + esc(tf('ah_issue_last_error', {e: (h && h.error) || jh.lastError})) : ''}</div>` : ''}
      <div class="sub" style="font-size:10.5px;color:var(--text3);margin-top:2px;">${esc(a.id)} · ${esc(a.checksum || '')}${a.installed_at ? ' · ' + esc(fmtTime(a.installed_at)) : ''}</div>
      ${wait}
      ${netHTML(a)}
      ${instancesHTML(a)}
      ${runner}
    </div>`;
  }

  // What the addon may reach and who approved it.
  function netHTML(a, uid) {
    if (!a.http || !(a.http.origins || []).length) return '';
    const grants = a.http_grants || [];
    const ref = uid ? `${uid}, '${esc(a.id)}'` : `0, '${esc(keyOf(a))}'`;
    const btns = isAdmin() ? `<button class="btn-sec btn-sm" onclick="wrmAddons.netApprove(${ref})">${esc(t(grants.length ? 'add_net_change' : 'add_net_approve'))}</button>
      ${grants.length ? `<button class="btn-danger btn-sm" onclick="wrmAddons.netRevoke(${ref})">${esc(t('add_net_revoke'))}</button>` : ''}` : '';
    const sites = grants.map(g => `${esc(g.origin)}${g.private ? ' ' + pill(t('add_net_private_on')) : ''} <span style="color:var(--text3);">${esc(tf('add_net_ok', {by: g.approved_by || '?'}))}</span>`).join(' · ');
    const waiting = a.http_waiting ? `<div class="hint-box warn" style="margin-top:4px;">${esc(tf('add_net_waiting', {list: a.http.origins.filter(o => !grants.some(g => g.origin === o)).join(', ')}))}</div>` : '';
    return `<div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap;margin-top:6px;font-size:11.5px;">
        <b>🌐 ${esc(t('add_net'))}</b> <span style="flex:1;min-width:160px;">${sites}</span>${btns}</div>${waiting}`;
  }

  function othersHTML() {
    if (!isAdmin()) return '';
    const rows = others.map(a => `<div style="border:1px solid var(--border);border-radius:8px;padding:8px 10px;margin:6px 0;${a.enabled ? '' : 'opacity:.75;'}">
      <div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        <b>${esc(a.name)}</b> ${pill(a.version)} <span class="pill">${esc(tf('add_personal_of', {user: a.owner || ('#' + a.owner_id)}))}</span>
        ${(a.capabilities || []).map(c => pill(c)).join(' ')}
        <span style="flex:1;"></span>
        ${a.enabled ? `<button class="btn-sec btn-sm" onclick="wrmAddons.otherDisable(${a.owner_id}, ${jsq(a.id)})">${esc(t('add_disable'))}</button>` : ''}
        ${a.blocked ? `<button class="btn-sec btn-sm" onclick="wrmAddons.otherAllow(${a.owner_id}, ${jsq(a.id)})">${esc(t('add_allow'))}</button>` : ''}
        <button class="btn-danger btn-sm" onclick="wrmAddons.otherRemove(${a.owner_id}, ${jsq(a.id)})">${esc(t('add_remove'))}</button>
      </div>${netHTML(a, a.owner_id)}</div>`).join('');
    return `<div class="adm-h">${esc(t('add_personal_others'))}</div>
      <div class="setting-desc">${esc(t('add_personal_others_d'))}</div>
      ${rows || `<div class="sub" style="color:var(--text3);font-size:11.5px;">${esc(t('add_personal_none'))}</div>`}`;
  }

  function render() {
    const el = $('addons-pane');
    if (!el) return;
    const admin = isAdmin();
    const scope = admin && personalAllowed ? `<select id="addon-scope" style="max-width:180px;background:var(--bg3);color:var(--text);border:1px solid var(--border);border-radius:6px;font-size:11.5px;padding:4px 6px;" title="${esc(t('add_scope'))}">
        <option value="org">${esc(t('add_scope_org'))}</option><option value="personal">${esc(t('add_scope_me'))}</option></select>` : '';
    const install = admin || personalAllowed ? `<div class="setting-row">
      <div><div class="setting-label">${esc(t(admin ? 'add_install' : 'add_install_me'))}</div><div class="setting-desc">${esc(t('add_install_d'))}${admin ? '' : ' ' + esc(t('add_install_me_d'))}</div></div>
      <div class="setting-control" style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;">
        ${scope}
        <input type="file" id="addon-file" accept=".zip,application/zip" style="max-width:240px;">
        <button class="btn-sec btn-sm" id="addon-install-btn" onclick="wrmAddons.install()">${esc(t('add_go'))}</button>
      </div></div>` : '';
    const aiBox = admin ? `<div class="setting-row">
      <div><div class="setting-label">✨ ${esc(t('add_ai_q'))}</div><div class="setting-desc">${esc(t('add_ai_d'))}</div></div>
      <div class="setting-control"><button class="btn-sec btn-sm" onclick="wrmAddons.aiPrompt()">${esc(t('add_ai'))}</button></div></div>` : '';
    const devBox = admin || personalAllowed ? `<div class="setting-row">
      <div><div class="setting-label">🛠 ${esc(t('add_dev'))}</div><div class="setting-desc">${esc(t('add_dev_d'))}</div></div>
      <div class="setting-control" style="display:flex;gap:8px;flex-wrap:wrap;">
        <button class="btn-sec btn-sm" onclick="wrmAddons.lintCheck()">${esc(t('add_dev_check'))}</button>
        <button class="btn-sec btn-sm" onclick="wrmAddons.templates()">${esc(t('add_dev_templates'))}</button>
      </div></div>` : '';
    el.innerHTML = `<div class="hint-box">${esc(t('add_intro'))}</div>
      <div class="hint-box warn">${esc(t('add_disclaimer'))}</div>
      <div id="addon-offers-box">${offersHTML()}</div>
      <div id="addon-health-box">${isAdmin() && window.wrmAddonHealth ? wrmAddonHealth.renderSummary(list, addonHealth) : ''}</div>
      ${install}
      ${devBox}
      ${aiBox}
      ${draftsHTML()}
      <div class="adm-h">${esc(t('tab_addons'))}</div>
      ${list.length ? list.map(rowHTML).join('') : `<div class="sub" style="color:var(--text3);font-size:11.5px;">${esc(t('add_none'))}</div>`}
      ${othersHTML()}
      ${communityHTML()}`;
  }

  let addonHealth = {};

  async function loadAddonHealth() {
    addonHealth = {};
    if (!isAdmin() || !list.length) return;
    await Promise.all(list.filter(a => a.enabled && hasCap(a, 'jobs') && hasCap(a, 'app.proxy') && a.app).map(async a => {
      const key = keyOf(a);
      try {
        const insts = await loadInstances(a);
        const jobs = [];
        for (const inst of (insts || []).slice(0, 12)) {
          try {
            const d = await api('GET', apiBase(a) + '/instances/' + inst.id + '/jobs');
            jobs.push(...(d.jobs || []));
          } catch (_) {}
        }
        addonHealth[key] = {jobs};
      } catch (e) {
        addonHealth[key] = {jobs: [], error: (e && e.message) || String(e)};
      }
    }));
  }

  async function pane() {
    const el = $('addons-pane');
    if (!el) return;
    el.innerHTML = `<div class="sub" style="color:var(--text3);">…</div>`;
    try { await refresh(); } catch (e) { el.innerHTML = `<div class="fm-error">${esc(e.message)}</div>`; return; }
    await Promise.all(list.filter(a => a.enabled && (a.apiVersion || 1) >= 2 && a.ui && a.ui.panel).map(a => loadInstances(a).catch(() => {})));
    await loadCommunity();
    await loadDrafts();
    await loadOffers(true);
    await loadAddonHealth();
    render();
  }

  async function after(msg) {
    if (msg) showToast(msg, 'success');
    try { await refresh(); } catch (_) {}
    await Promise.all(list.filter(a => a.enabled && (a.apiVersion || 1) >= 2 && a.ui && a.ui.panel).map(a => loadInstances(a).catch(() => {})));
    await loadDrafts();
    await loadAddonHealth();
    applyThemes();
    if ($('addons-pane') && $('st-addons') && $('st-addons').classList.contains('active')) render();
  }

  async function install(allowDowngrade) {
    const inp = $('addon-file'), btn = $('addon-install-btn'), sc = $('addon-scope');
    const file = inp && inp.files && inp.files[0];
    if (!file) { showToast(t('add_need_file'), 'error'); return; }
    if (file.size > 20 * 1024 * 1024) { showToast(t('add_too_big'), 'error'); return; }
    if (btn) btn.disabled = true;
    try {
      const q = [];
      if (sc && sc.value === 'personal') q.push('scope=personal');
      if (allowDowngrade === true) q.push('allow_downgrade=1');
      const res = await fetch('/api/addons/install' + (q.length ? '?' + q.join('&') : ''), {method: 'POST', headers: {'Content-Type': 'application/zip'}, body: file});
      const d = await res.json().catch(() => ({}));
      if (res.status === 409 && d.code === 'E_DOWNGRADE' && allowDowngrade !== true) {
        if (btn) btn.disabled = false;
        if (await uiConfirm(tf('add_downgrade_q', {error: d.error}), {okText: t('add_go')})) return install(true);
        return;
      }
      if (!res.ok) throw new Error((d.error || ('HTTP ' + res.status)) + (d.hint ? ' — ' + d.hint : ''));
      await after(tf(d.needs_approval ? 'add_installed_wait' : 'add_installed', {name: d.name || d.id || file.name}));
    } catch (e) {
      showToast(e.message, 'error', 8000);
      try {
        const rep = await lintFile(file);
        if ((rep.diagnostics || []).length) lintReport(rep, file.name, t('add_lint_install_failed'));
      } catch (_) {}
    } finally {
      if (btn) btn.disabled = false;
    }
  }

  // ── developer tools: lint report and templates ──
  async function lintFile(file) {
    const res = await fetch('/api/addons/dev/lint', {method: 'POST', headers: {'Content-Type': 'application/zip'}, body: file});
    const d = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error((d.error || ('HTTP ' + res.status)) + (d.hint ? ' — ' + d.hint : ''));
    return d;
  }

  async function lintCheck() {
    const inp = $('addon-file');
    const file = inp && inp.files && inp.files[0];
    if (!file) { showToast(t('add_need_file'), 'error'); return; }
    if (file.size > 20 * 1024 * 1024) { showToast(t('add_too_big'), 'error'); return; }
    try { lintReport(await lintFile(file), file.name); } catch (e) { showToast(e.message, 'error', 8000); }
  }

  let lastReport = null;
  function devModal(id) {
    let m = $(id);
    if (!m) {
      m = document.createElement('div');
      m.id = id;
      m.className = 'modal-overlay';
      m.style.zIndex = 9665;
      document.body.appendChild(m);
    }
    return m;
  }

  function lintReport(rep, fileName, note) {
    lastReport = rep;
    const m = devModal('addon-lint-modal');
    const icon = {error: '⛔', warning: '⚠', info: 'ℹ'};
    const color = {error: 'var(--red)', warning: 'var(--yellow)', info: 'var(--text3)'};
    const rows = (rep.diagnostics || []).map(d => `<div style="border-bottom:1px solid var(--border);padding:6px 0;font-size:12px;">
        <div style="color:${color[d.level] || 'var(--text)'};">${icon[d.level] || ''} ${d.file ? `<code>${esc(d.file + (d.line ? ':' + d.line : ''))}</code> ` : ''}${esc(d.message)} <span style="color:var(--text3);font-family:var(--font-mono);font-size:11px;">${esc(d.code)}</span></div>
        ${d.hint && d.level !== 'info' ? `<div style="color:var(--text2);font-size:11.5px;margin-top:2px;">→ ${esc(d.hint)}</div>` : ''}</div>`).join('');
    const perms = (rep.summary || []).map(s => `<li>${esc(s)}</li>`).join('');
    const head = rep.ok ? tf('add_lint_ok', {warnings: rep.warnings || 0}) : tf('add_lint_fail', {errors: rep.errors || 0, warnings: rep.warnings || 0});
    m.innerHTML = `<div class="modal" style="width:680px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>🛠 ${esc(tf('add_lint_t', {name: rep.name ? rep.name + ' ' + (rep.version || '') : fileName || ''}))}</h3>
      ${note ? `<div class="hint-box warn">${esc(note)}</div>` : ''}
      <div style="font-weight:600;color:${rep.ok ? 'var(--green)' : 'var(--red)'};margin:4px 0 8px;">${esc(head)}</div>
      ${rows || `<div class="sub" style="color:var(--text3);font-size:12px;">${esc(t('add_lint_none'))}</div>`}
      ${perms ? `<div class="adm-h" style="margin-top:10px;">${esc(t('add_lint_perm'))}</div><ul style="margin:4px 0 0 18px;padding:0;font-size:12px;">${perms}</ul>` : ''}
      <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:12px;flex-wrap:wrap;">
        <button class="btn-sec" onclick="wrmAddons.lintCopy()">${esc(t('add_lint_copy'))}</button>
        <button onclick="document.getElementById('addon-lint-modal').classList.remove('open')">${esc(t('add_ai_close'))}</button></div>
    </div>`;
    m.classList.add('open');
  }

  async function lintCopy() {
    if (!lastReport) return;
    const text = JSON.stringify({ok: lastReport.ok, id: lastReport.id, version: lastReport.version, diagnostics: lastReport.diagnostics}, null, 2);
    try { await navigator.clipboard.writeText(text); showToast(t('add_lint_copied'), 'success'); } catch (_) { showToast(t('add_ai_copy_fail'), 'error'); }
  }

  async function templates() {
    let d;
    try { d = await api('GET', '/api/addons/dev/templates'); } catch (e) { showToast(e.message, 'error', 8000); return; }
    const m = devModal('addon-tpl-modal');
    const rows = (d.templates || []).filter(x => !x.server || isAdmin()).map(x => `<div style="border:1px solid var(--border);border-radius:8px;padding:8px 10px;margin:6px 0;display:flex;gap:10px;align-items:center;flex-wrap:wrap;">
        <div style="flex:1;min-width:200px;"><b>${esc(x.title)}</b> <code style="font-size:11px;color:var(--text3);">${esc(x.name)}</code>${x.server ? ` <span style="font-size:11px;color:var(--yellow);">${esc(t('add_tpl_server'))}</span>` : ''}
          <div style="font-size:11.5px;color:var(--text2);">${esc(x.description)}</div></div>
        <a class="btn-sec btn-sm" href="/api/addons/dev/templates/${encodeURIComponent(x.name)}.zip" download>${esc(t('add_tpl_dl'))}</a></div>`).join('');
    m.innerHTML = `<div class="modal" style="width:640px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>🛠 ${esc(t('add_tpl_t'))}</h3>
      ${rows}
      <div class="hint-box" style="margin-top:10px;">${esc(t('add_tpl_d'))}
        <pre style="margin:6px 0 0;white-space:pre-wrap;font-size:11.5px;">wrm -addon-new grafana-panel -addon-id me.grafana ./my-addon
wrm -addon-lint ./my-addon
wrm -addon-dev ./my-addon</pre></div>
      <div style="font-size:12px;margin-top:8px;">${esc(t('add_tpl_ai'))}
        <a href="/api/addons/dev/schema.json" target="_blank" rel="noopener">${esc(t('add_tpl_schema'))}</a> ·
        <a href="/api/addons/dev/llms.txt" target="_blank" rel="noopener">${esc(t('add_tpl_llms'))}</a></div>
      <div style="display:flex;justify-content:flex-end;margin-top:12px;"><button onclick="document.getElementById('addon-tpl-modal').classList.remove('open')">${esc(t('add_ai_close'))}</button></div>
    </div>`;
    m.classList.add('open');
  }

  async function toggle(key, on) {
    const a = byKey(key);
    try {
      let body;
      if (on && a) {
        const ok = await approveSheet(a);
        if (!ok) { render(); return; }
        body = {checksum: a.checksum};
        if (isAdmin() && a.http) body.private = ok.private || [];
      }
      await api('POST', '/api/addons/' + encodeURIComponent(key) + '/' + (on ? 'enable' : 'disable'), body);
      if (!on) closeAddonWindows(key, 'E_DISABLED');
      await after(tf(on ? 'add_enabled_toast' : 'add_disabled_toast', {name: a ? a.name : key}));
    } catch (e) {
      showToast(e.message, 'error', 8000);
      render();
    }
  }

  async function remove(key) {
    const a = byKey(key);
    if (!(await uiConfirm(tf('add_remove_q', {name: a ? a.name : key}), {okText: t('add_remove'), danger: true}))) return;
    try {
      await api('DELETE', '/api/addons/' + encodeURIComponent(key));
      closeAddonWindows(key, 'E_REMOVED');
      await after(tf('add_removed', {name: a ? a.name : key}));
    } catch (e) {
      showToast(e.message, 'error', 8000);
    }
  }

  async function otherDisable(uid, id) {
    try { await api('POST', '/api/addons/users/' + uid + '/' + encodeURIComponent(id) + '/disable'); await after(tf('add_disabled_toast', {name: id})); }
    catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function otherAllow(uid, id) {
    try { await api('POST', '/api/addons/users/' + uid + '/' + encodeURIComponent(id) + '/allow'); await after(tf('add_allow_toast', {name: id})); }
    catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function otherRemove(uid, id) {
    const a = others.find(x => x.owner_id === uid && x.id === id);
    if (!(await uiConfirm(tf('add_remove_q', {name: a ? a.name : id}), {okText: t('add_remove'), danger: true}))) return;
    try { await api('DELETE', '/api/addons/users/' + uid + '/' + encodeURIComponent(id)); await after(tf('add_removed', {name: a ? a.name : id})); }
    catch (e) { showToast(e.message, 'error', 8000); }
  }

  // ── network approval ─────────────────────────────────
  // uid 0: an organisation addon or your own personal one, named by key; a
  // user id: that user's personal addon.
  const netAddon = (uid, id) => uid ? others.find(x => x.owner_id === uid && x.id === id) : byKey(id);
  const netURL = (uid, id) => uid ? '/api/addons/users/' + uid + '/' + encodeURIComponent(id) + '/http' : '/api/addons/' + encodeURIComponent(id) + '/http';

  function netSheet(a) {
    return new Promise(resolve => {
      let m = $('addon-net-modal');
      if (!m) {
        m = document.createElement('div');
        m.id = 'addon-net-modal';
        m.className = 'modal-overlay';
        m.style.zIndex = 9665;
        document.body.appendChild(m);
      }
      const granted = {};
      for (const g of a.http_grants || []) granted[g.origin] = g.private;
      const perms = (a.permissions || []).filter(p => p.startsWith('http') || p.startsWith('secret:'));
      m.innerHTML = `<div class="modal" style="width:560px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);">
        <h3>${esc(tf('add_net_t', {name: a.name}))} ${a.personal ? `<span class="pill">${esc(tf('add_personal_of', {user: a.owner || ''}))}</span>` : ''}</h3>
        <div class="hint-box">${esc(t('add_net_d'))}</div>
        <ul style="margin:8px 0 0 18px;padding:0;font-size:12.5px;">${perms.map(p => `<li style="margin:4px 0;">${esc(permText(p, a))}</li>`).join('')}</ul>
        <div class="setting-desc" style="margin-top:8px;">${esc(t('add_net_private_d'))}</div>
        ${a.http.origins.map(o => `<label class="mcp-check" style="display:flex;gap:6px;align-items:center;margin:4px 0;font-size:12px;"><input type="checkbox" data-private="${esc(o)}" ${granted[o] || o.startsWith('http://') ? 'checked' : ''}><span>${esc(tf('add_net_private', {origin: o}))}</span></label>`).join('')}
        <div style="display:flex;gap:8px;justify-content:flex-end;margin-top:12px;">
          <button class="btn-sec" data-act="no">${esc(t('cancel'))}</button>
          <button data-act="yes">${esc(t('add_net_approve'))}</button>
        </div></div>`;
      const done = v => { m.classList.remove('open'); resolve(v); };
      m.querySelector('[data-act="no"]').onclick = () => done(null);
      m.querySelector('[data-act="yes"]').onclick = () => done([...m.querySelectorAll('[data-private]')].filter(x => x.checked).map(x => x.dataset.private));
      m.classList.add('open');
    });
  }

  async function netApprove(uid, id) {
    const a = netAddon(uid, id);
    if (!a) return;
    const priv = await netSheet(a);
    if (!priv) return;
    try { await api('POST', netURL(uid, id), {private: priv, checksum: a.checksum}); await after(tf('add_net_approved', {name: a.name})); }
    catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function netRevoke(uid, id) {
    const a = netAddon(uid, id);
    if (!a || !(await uiConfirm(tf('add_net_revoke_q', {name: a.name}), {okText: t('add_net_revoke'), danger: true}))) return;
    try { await api('DELETE', netURL(uid, id)); await after(tf('add_net_revoked', {name: a.name})); }
    catch (e) { showToast(e.message, 'error', 8000); }
  }

  // ── secrets ──────────────────────────────────────────
  async function appConfig(key, iid) {
    const a = byKey(key), inst = (instCache[key] || []).find(x => x.id === iid);
    if (!a) return;
    const base = apiBase(a) + '/instances/' + iid + '/app';
    let d;
    try { d = await api('GET', base); } catch (e) { showToast(e.message, 'error', 8000); return; }
    let m = $('addon-app-modal');
    if (!m) {
      m = document.createElement('div');
      m.id = 'addon-app-modal';
      m.className = 'modal-overlay';
      m.style.zIndex = 9665;
      document.body.appendChild(m);
    }
    const ssh = (typeof conns !== 'undefined' ? conns : []).filter(c => String(c.protocol || '').toUpperCase() === 'SSH');
    const localOpt = d.local_allowed || d.local ? `<option value="local" ${d.local ? 'selected' : ''}>${esc(t('app_cfg_local'))}</option>` : '';
    const ownerBox = d.local ? `<div class="setting-desc" style="margin-top:4px;">${esc(d.owner_name ? tf('app_cfg_owner', {name: d.owner_name}) : t('app_cfg_owner_none'))}
      ${d.owner_name ? `<label class="mcp-check" style="display:inline-flex;gap:6px;align-items:center;margin-left:8px;"><input type="checkbox" id="app-cfg-owner-reset"><span>${esc(t('app_cfg_owner_reset'))}</span></label>` : ''}</div>` : '';
    const opts = `<option value="0">—</option>` + localOpt + ssh.map(c => `<option value="${c.id}" ${c.id === d.conn_id ? 'selected' : ''}>${esc(c.name)} (${esc(c.host || '')})</option>`).join('');
    const fld = 'width:100%;background:var(--bg3);color:var(--text);border:1px solid var(--border);border-radius:6px;font-size:12px;padding:5px 7px;box-sizing:border-box;';
    const lab = s => `<label style="display:block;font-size:11.5px;color:var(--text2);margin:8px 0 3px;">${esc(s)}</label>`;
    m.innerHTML = `<div class="modal" style="width:560px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>⚙ ${esc(tf('app_cfg_t', {name: a.name, instance: inst ? inst.name : '#' + iid}))}</h3>
      <div class="hint-box">${esc(tf(d.local ? 'app_cfg_d_local' : 'app_cfg_d', {port: d.port}))}</div>
      ${d.port_plain_http ? `<div class="hint-box warn" style="margin-top:6px;">${esc(t('app_cfg_https_warn'))}</div>` : ''}
      <div id="app-cfg-jobs"></div>
      ${d.push ? `<div class="setting-desc" style="margin-top:6px;">${esc(tf('app_push', {status: d.push.status, n: d.push.servers, at: fmtTime(d.push.at)}))}${d.push.more ? ' ' + esc(tf('app_push_more', {n: d.push.servers})) : ''}</div>` : ''}
      ${lab(t(localOpt ? 'app_cfg_conn_any' : 'app_cfg_conn'))}<select id="app-cfg-conn" style="${fld}">${opts}</select>${ownerBox}
      ${lab(t('app_cfg_admins'))}<textarea id="app-cfg-admins" rows="2" style="${fld}">${esc((d.admins || []).join('\n'))}</textarea>
      ${lab(t('app_cfg_ops'))}<textarea id="app-cfg-ops" rows="2" style="${fld}">${esc((d.operators || []).join('\n'))}</textarea>
      <div class="setting-desc">${esc(t('app_cfg_roles_d'))}</div>
      ${lab(t('app_cfg_stepup'))}<input id="app-cfg-su" type="number" min="0" max="24" value="${d.step_up_hours || 0}" style="${fld}">
      <div style="display:flex;gap:8px;"><div style="flex:1;">${lab(t('app_cfg_rate'))}<input id="app-cfg-rate" type="number" min="10" value="${d.rate_per_min || 3000}" style="${fld}"></div>
      <div style="flex:1;">${lab(t('app_cfg_conc'))}<input id="app-cfg-conc" type="number" min="1" value="${d.concurrent || 64}" style="${fld}"></div></div>
      <div style="display:flex;gap:6px;justify-content:flex-end;flex-wrap:wrap;margin-top:12px;">
        ${d.key_set ? `<button class="btn-sec" onclick="wrmAddons.appRotate(${jsq(key)}, ${iid})">${esc(t('app_cfg_rotate'))}</button>` : ''}
        <button class="btn-sec" onclick="document.getElementById('addon-app-modal').classList.remove('open')">${esc(t('add_ai_close'))}</button>
        <button onclick="wrmAddons.appSave(${jsq(key)}, ${iid})">${esc(t('app_cfg_save'))}</button>
      </div></div>`;
    m.classList.add('open');
    if (hasCap(a, 'jobs')) {
      try {
        const jj = await api('GET', apiBase(a) + '/instances/' + iid + '/jobs');
        const box = $('app-cfg-jobs');
        if (box && (jj.jobs || []).length) box.innerHTML = `<div class="setting-desc" style="margin-top:6px;"><b>${esc(t('app_jobs'))}</b><br>` + jj.jobs.map(j => {
          const state = j.paused ? t('app_job_paused') : j.failures ? tf('app_job_fail', {n: j.failures, err: j.last_error || ''}) : j.last_ok ? t('app_job_ok') : '—';
          return esc(tf('app_job_line', {id: j.id, n: j.interval_sec, state})) + (j.paused && d.manage ? ` <button class="btn-sec btn-sm" onclick="wrmAddons.jobResume(${jsq(key)}, ${iid}, ${jsq(j.id)})">${esc(t('app_job_resume'))}</button>` : '');
        }).join('<br>') + '</div>';
      } catch (_) {}
    }
  }

  async function jobResume(key, iid, job) {
    const a = byKey(key);
    if (!a) return;
    try { await api('POST', apiBase(a) + '/instances/' + iid + '/jobs/' + encodeURIComponent(job) + '/resume', {}); appConfig(key, iid); } catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function connFields(connId) {
    let d;
    try { d = await api('GET', '/api/connections/' + connId + '/addon-fields'); } catch (e) { showToast(e.message, 'error', 8000); return; }
    const c = (typeof conns !== 'undefined' ? conns : []).find(x => x.id === connId) || {name: '#' + connId};
    let m = $('addon-cf-modal');
    if (!m) {
      m = document.createElement('div');
      m.id = 'addon-cf-modal';
      m.className = 'modal-overlay';
      m.style.zIndex = 9665;
      document.body.appendChild(m);
    }
    const fld = 'width:100%;background:var(--bg3);color:var(--text);border:1px solid var(--border);border-radius:6px;font-size:12px;padding:5px 7px;box-sizing:border-box;';
    const fields = Object.entries(d.fields || {}).map(([k, v]) => k + '=' + v).join('\n');
    const names = Array.from(new Set([...(d.secrets || []).map(s => s.name), ...((d.wanted || {}).secrets || [])]));
    const info = Object.fromEntries((d.secrets || []).map(s => [s.name, s]));
    const rows = names.map((n, i) => `<div style="display:flex;gap:6px;align-items:center;margin:4px 0;flex-wrap:wrap;">
        <b style="font-family:var(--font-mono);font-size:12px;min-width:120px;">${esc(n)}</b>
        <span style="font-size:11px;color:var(--text3);min-width:90px;">${info[n] ? '✓ ' + esc(tf('cf_secret_set', {by: info[n].updated_by || '?'})) : '○'}</span>
        <input type="password" data-cf-secret="${esc(n)}" autocomplete="new-password" placeholder="${esc(t('cf_secret_new'))}" style="${fld}flex:1;min-width:150px;">
        ${info[n] ? `<label style="font-size:11px;white-space:nowrap;"><input type="checkbox" data-cf-clear="${esc(n)}"> ${esc(t('cf_secret_clear'))}</label>` : ''}
      </div>`).join('');
    const wanted = [...((d.wanted || {}).fields || []), ...((d.wanted || {}).secrets || [])];
    m.innerHTML = `<div class="modal" style="width:600px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>🏷 ${esc(tf('cf_t', {name: c.name}))}</h3>
      <div class="hint-box">${esc(t('cf_d'))}</div>
      ${wanted.length ? `<div class="setting-desc" style="margin-top:6px;">${esc(tf('cf_wanted', {list: wanted.join(', ')}))}</div>` : ''}
      <label style="display:block;font-size:11.5px;color:var(--text2);margin:8px 0 3px;">${esc(t('cf_fields'))}</label>
      <textarea id="cf-fields" rows="5" style="${fld}font-family:var(--font-mono);">${esc(fields)}</textarea>
      <label style="display:block;font-size:11.5px;color:var(--text2);margin:10px 0 3px;">${esc(t('cf_secrets'))}</label>
      ${rows}
      <div style="display:flex;gap:6px;margin-top:6px;"><input id="cf-new-name" placeholder="${esc(t('cf_secret_name'))}" style="${fld}flex:1;"><input id="cf-new-val" type="password" autocomplete="new-password" placeholder="${esc(t('cf_secret_new'))}" style="${fld}flex:1;"></div>
      <div style="display:flex;gap:6px;justify-content:flex-end;margin-top:12px;">
        <button class="btn-sec" onclick="document.getElementById('addon-cf-modal').classList.remove('open')">${esc(t('add_ai_close'))}</button>
        <button onclick="wrmAddons.connFieldsSave(${Number(connId)})">${esc(t('app_cfg_save'))}</button>
      </div></div>`;
    m.classList.add('open');
  }

  async function notifyRoutes(key, iid) {
    const a = byKey(key);
    if (!a) return;
    let d, ch;
    try {
      d = await api('GET', apiBase(a) + '/instances/' + iid + '/notify/routes');
      ch = await api('GET', '/api/notify');
    } catch (e) { showToast(e.message, 'error', 8000); return; }
    let m = $('addon-nr-modal');
    if (!m) {
      m = document.createElement('div');
      m.id = 'addon-nr-modal';
      m.className = 'modal-overlay';
      m.style.zIndex = 9665;
      document.body.appendChild(m);
    }
    const fld = 'background:var(--bg3);color:var(--text);border:1px solid var(--border);border-radius:6px;font-size:12px;padding:5px 7px;box-sizing:border-box;';
    const cur = Object.fromEntries((d.routes || []).map(r => [r.channel, r.address || '']));
    const list = (ch.channels || []);
    const rows = list.length ? list.map(c => `<div style="display:flex;gap:8px;align-items:center;margin:4px 0;flex-wrap:wrap;">
        <label style="font-size:12px;min-width:180px;"><input type="checkbox" data-nr-ch="${Number(c.id)}" ${c.id in cur ? 'checked' : ''}> ${esc(c.name)} <span style="color:var(--text3);">(${esc(c.kind)})</span></label>
        ${c.user_address ? `<input data-nr-addr="${Number(c.id)}" value="${esc(cur[c.id] || '')}" placeholder="${esc(c.address_field || '')}" style="${fld}flex:1;min-width:160px;">` : ''}
      </div>`).join('') : `<div class="setting-desc">${esc(t('anr_none'))}</div>`;
    const lv = d.min_level || 'warn';
    m.innerHTML = `<div class="modal" style="width:560px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>🔔 ${esc(tf('anr_t', {name: (a.ui && a.ui.title) || a.name}))}</h3>
      <div class="hint-box">${esc(t('anr_d'))}</div>
      <div style="margin-top:8px;">${rows}</div>
      <div style="display:flex;gap:12px;align-items:center;margin-top:10px;flex-wrap:wrap;font-size:12px;">
        <label>${esc(t('anr_level'))} <select id="anr-level" style="${fld}">${['info', 'warn', 'error'].map(x => `<option value="${x}" ${x === lv ? 'selected' : ''}>${esc(t('anr_l_' + x))}</option>`).join('')}</select></label>
        ${hasCap(a, 'jobs') ? `<label><input type="checkbox" id="anr-jobs" ${d.jobs ? 'checked' : ''}> ${esc(t('anr_jobs'))}</label>` : ''}
      </div>
      <div style="display:flex;gap:6px;justify-content:flex-end;margin-top:12px;">
        <button class="btn-sec" onclick="document.getElementById('addon-nr-modal').classList.remove('open')">${esc(t('add_ai_close'))}</button>
        <button onclick="wrmAddons.notifyRoutesSave(${jsq(key)}, ${Number(iid)})">${esc(t('app_cfg_save'))}</button>
      </div></div>`;
    m.classList.add('open');
  }

  async function notifyRoutesSave(key, iid) {
    const a = byKey(key);
    if (!a) return;
    const routes = [];
    document.querySelectorAll('#addon-nr-modal [data-nr-ch]').forEach(el => {
      if (!el.checked) return;
      const id = Number(el.dataset.nrCh), ad = document.querySelector('#addon-nr-modal [data-nr-addr="' + id + '"]');
      routes.push({channel: id, address: ad ? ad.value.trim() : ''});
    });
    const jobs = $('anr-jobs');
    try {
      await api('PUT', apiBase(a) + '/instances/' + iid + '/notify/routes', {routes, min_level: $('anr-level').value, jobs: !!(jobs && jobs.checked)});
      $('addon-nr-modal').classList.remove('open');
      showToast(t('anr_saved'), 'success', 3000);
    } catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function connFieldsSave(connId) {
    const fields = {};
    for (const line of ($('cf-fields').value || '').split(/\n/)) {
      const i = line.indexOf('=');
      if (i > 0) fields[line.slice(0, i).trim()] = line.slice(i + 1).trim();
    }
    const secrets = {};
    document.querySelectorAll('#addon-cf-modal [data-cf-secret]').forEach(el => { if (el.value) secrets[el.dataset.cfSecret] = el.value; });
    document.querySelectorAll('#addon-cf-modal [data-cf-clear]').forEach(el => { if (el.checked) secrets[el.dataset.cfClear] = null; });
    const nn = ($('cf-new-name').value || '').trim(), nv = $('cf-new-val').value || '';
    if (nn && nv) secrets[nn] = nv;
    try {
      await api('PUT', '/api/connections/' + connId + '/addon-fields', {fields, secrets});
      $('addon-cf-modal').classList.remove('open');
      showToast(t('cf_saved'), 'success', 3000);
    } catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function appSave(key, iid) {
    const a = byKey(key);
    if (!a) return;
    const lines = id => ($(id).value || '').split(/\n/).map(s => s.trim()).filter(Boolean);
    const local = $('app-cfg-conn').value === 'local';
    const body = {conn_id: local ? 0 : parseInt($('app-cfg-conn').value, 10) || 0, local, reset_owner: !!($('app-cfg-owner-reset') && $('app-cfg-owner-reset').checked), admins: lines('app-cfg-admins'), operators: lines('app-cfg-ops'),
      step_up_hours: parseInt($('app-cfg-su').value, 10) || 0, rate_per_min: parseInt($('app-cfg-rate').value, 10) || 0, concurrent: parseInt($('app-cfg-conc').value, 10) || 0};
    try {
      await api('PUT', apiBase(a) + '/instances/' + iid + '/app', body);
      $('addon-app-modal').classList.remove('open');
      showToast(t('app_cfg_saved'), 'success', 3000);
    } catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function appRotate(key, iid) {
    const a = byKey(key);
    if (!a || !(await uiConfirm(t('app_cfg_rotate_q')))) return;
    try {
      await api('POST', apiBase(a) + '/instances/' + iid + '/app/rotate', {});
      showToast(t('app_cfg_rotated'), 'success', 3000);
    } catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function secrets(key, iid) {
    const a = byKey(key), inst = (instCache[key] || []).find(x => x.id === iid);
    if (!a) return;
    let d;
    try { d = await api('GET', apiBase(a) + '/instances/' + iid + '/secrets'); } catch (e) { showToast(e.message, 'error', 8000); return; }
    let m = $('addon-sec-modal');
    if (!m) {
      m = document.createElement('div');
      m.id = 'addon-sec-modal';
      m.className = 'modal-overlay';
      m.style.zIndex = 9665;
      document.body.appendChild(m);
    }
    const k = jsq(key);
    const kind = x => x.kind === 'basic' ? t('add_sec_kind_basic') : x.kind === 'header' ? tf('add_sec_kind_header', {header: x.header}) : t('add_sec_kind_bearer');
    const rows = (d.secrets || []).map(x => `<div style="border:1px solid var(--border);border-radius:8px;padding:8px 10px;margin:6px 0;">
        <div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap;"><b style="font-family:var(--font-mono);font-size:12px;">${esc(x.name)}</b>
          <span class="sub" style="font-size:11px;color:var(--text3);">${esc(kind(x))}</span></div>
        <div style="font-size:11.5px;margin:4px 0;color:var(--text2);">${x.instance_set ? '✓ ' + esc(tf('add_sec_inst_set', {by: (x.instance_set_by || '?') + (x.updated_at ? ', ' + fmtTime(x.updated_at) : '')})) : '○ ' + esc(t('add_sec_inst_unset'))}
          ${x.own_set ? '<br>✓ ' + esc(t('add_sec_own_set')) : ''}</div>
        <div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap;">
          <input type="password" id="addon-sec-${esc(x.name)}" autocomplete="new-password" placeholder="${esc(t('add_sec_value'))}" style="flex:1;min-width:160px;background:var(--bg3);color:var(--text);border:1px solid var(--border);border-radius:6px;font-size:12px;padding:5px 7px;">
          ${x.can_set_instance ? `<button class="btn-sec btn-sm" onclick="wrmAddons.secretSave(${k}, ${iid}, ${jsq(x.name)}, 'instance')">${esc(t('add_sec_save'))}</button>` : ''}
          ${x.can_set_own ? `<button class="btn-sec btn-sm" onclick="wrmAddons.secretSave(${k}, ${iid}, ${jsq(x.name)}, 'own')">${esc(t('add_sec_save_own'))}</button>` : ''}
        </div>
        <div style="display:flex;gap:6px;justify-content:flex-end;flex-wrap:wrap;margin-top:4px;">
          ${x.can_set_instance && x.instance_set ? `<button class="btn-danger btn-sm" onclick="wrmAddons.secretClear(${k}, ${iid}, ${jsq(x.name)}, 'instance')">${esc(t('add_sec_clear'))}</button>` : ''}
          ${x.own_set ? `<button class="btn-danger btn-sm" onclick="wrmAddons.secretClear(${k}, ${iid}, ${jsq(x.name)}, 'own')">${esc(t('add_sec_clear_own'))}</button>` : ''}
        </div></div>`).join('');
    m.innerHTML = `<div class="modal" style="width:600px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>🔑 ${esc(tf('add_sec_t', {name: a.name, instance: inst ? inst.name : '#' + iid}))}</h3>
      <div class="hint-box">${esc(t('add_sec_d'))}</div>
      ${rows}
      <div style="display:flex;justify-content:flex-end;margin-top:10px;"><button onclick="document.getElementById('addon-sec-modal').classList.remove('open')">${esc(t('add_ai_close'))}</button></div>
    </div>`;
    m.classList.add('open');
  }

  async function secretSave(key, iid, name, scope) {
    const a = byKey(key), inp = $('addon-sec-' + name);
    const value = inp ? inp.value : '';
    if (!value) { showToast(t('add_sec_none'), 'error'); return; }
    try {
      await api('PUT', apiBase(a) + '/instances/' + iid + '/secrets/' + encodeURIComponent(name), {value, scope});
      if (inp) inp.value = '';
      showToast(t('add_sec_saved'), 'success');
      secrets(key, iid);
    } catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function secretClear(key, iid, name, scope) {
    const a = byKey(key);
    const own = scope === 'own';
    if (!(await uiConfirm(t(own ? 'ux_sec_clear_own_q' : 'ux_sec_clear_q').replace('{name}', name),
      {title: t(own ? 'add_sec_clear_own' : 'add_sec_clear'), okText: t('delete'), danger: true}))) return;
    try {
      await api('DELETE', apiBase(a) + '/instances/' + iid + '/secrets/' + encodeURIComponent(name) + '?scope=' + scope);
      showToast(t('add_sec_cleared'), 'success');
      secrets(key, iid);
    } catch (e) { showToast(e.message, 'error', 8000); }
  }

  // ── instances ────────────────────────────────────────
  async function instNew(key) {
    const a = byKey(key);
    if (!a) return;
    const name = await uiPrompt(t('add_inst_name_q'), '');
    if (!name || !name.trim()) return;
    let shared = false;
    if (isAdmin() && !a.personal) shared = !!(await uiConfirm(t('add_inst_shared_q'), {okText: t('add_inst_shared'), cancelText: t('add_inst_mine')}));
    try {
      const d = await api('POST', apiBase(a) + '/instances', {name: name.trim(), shared});
      await after('');
      openPanel(key, d.id);
    } catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function instRename(key, iid) {
    const a = byKey(key), i = (instCache[key] || []).find(x => x.id === iid);
    if (!a || !i) return;
    const name = await uiPrompt(t('add_inst_rename_q'), i.name);
    if (!name || !name.trim()) return;
    try { await api('PATCH', apiBase(a) + '/instances/' + iid, {name: name.trim()}); await after(''); }
    catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function instDelete(key, iid) {
    const a = byKey(key), i = (instCache[key] || []).find(x => x.id === iid);
    if (!a || !i) return;
    if (!(await uiConfirm(tf('add_inst_delete_q', {name: i.name}), {okText: t('add_remove'), danger: true}))) return;
    for (const st of Array.from(v2.values())) if (st.inst.id === iid) { v2.delete(st.wo.id); try { closeWindow(st.wo.id); } catch (_) {} }
    try { await api('DELETE', apiBase(a) + '/instances/' + iid); await after(''); }
    catch (e) { showToast(e.message, 'error', 8000); }
  }

  async function instExport(key, iid) {
    const a = byKey(key);
    if (!a) return;
    try {
      const d = await api('GET', apiBase(a) + '/instances/' + iid + '/export');
      const blob = new Blob([JSON.stringify(d, null, 2)], {type: 'application/json'});
      const link = document.createElement('a');
      link.href = URL.createObjectURL(blob);
      link.download = a.id + '-' + iid + '.json';
      document.body.appendChild(link);
      link.click();
      setTimeout(() => { URL.revokeObjectURL(link.href); link.remove(); }, 1000);
    } catch (e) { showToast(e.message, 'error', 8000); }
  }

  function instImport(key, iid) {
    const a = byKey(key);
    if (!a) return;
    const inp = document.createElement('input');
    inp.type = 'file';
    inp.accept = '.json,application/json';
    inp.onchange = async () => {
      const f = inp.files && inp.files[0];
      if (!f) return;
      try {
        const body = JSON.parse(await f.text());
        const d = await api('POST', apiBase(a) + '/instances/' + iid + '/import', body);
        for (const st of v2.values()) if (st.inst.id === iid && st.ready) contextV2(st);
        showToast(tf('add_inst_imported', {n: d.keys || 0}), 'success');
      } catch (e) { showToast(e.message, 'error', 8000); }
    };
    inp.click();
  }

  // ── server code ──────────────────────────────────────
  // The input box is JSON text sent as-is; the result is shown in the card.
  async function run(id) {
    const a = list.find(x => x.id === id);
    if (!a || !a.server) return;
    const sel = $('addon-export-' + id), inp = $('addon-in-' + id), out = $('addon-out-' + id);
    const ex = (sel && sel.value) || (a.server.exports || [])[0];
    const body = (inp && inp.value.trim()) || '{}';
    if (out) out.textContent = t('add_run_running');
    try {
      const res = await fetch('/api/addons/' + encodeURIComponent(id) + '/call/' + encodeURIComponent(ex), {
        method: 'POST', headers: {'Content-Type': 'application/json'}, body
      });
      const d = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(d.error || ('HTTP ' + res.status));
      if (out) out.textContent = d.output ? d.output : t('add_run_empty');
    } catch (e) {
      if (out) out.textContent = e.message;
      showToast(e.message, 'error', 8000);
    }
  }

  // ── AI addon ─────────────────────────────────────────
  // The prompt is generated from the capabilities the server reports, so it
  // cannot describe a hook this build would refuse. WRM does not launch other
  // apps: the text goes to the user's AI client, or to the built-in assistant.
  function aiPromptText() {
    const capLines = Object.entries(caps || {}).map(([k, v]) => '- ' + k + ': ' + v).join('\n');
    return [
      'You are writing an addon for WRM PRO, a self-hosted server manager.',
      'Deliver it as ONE zip with addon.json at the root plus the files it declares. Prefer apiVersion 2.',
      '',
      'addon.json (apiVersion 2; unknown fields are rejected, so spell every field exactly):',
      '{',
      '  "apiVersion": 2,',
      '  "id": "lowercase.dotted-id",',
      '  "name": "Short name",',
      '  "version": "1.0.0",',
      '  "description": "One sentence",',
      '  "author": "Your name",',
      '  "license": "MIT",',
      '  "homepage": "https://example.com/addon",',
      '  "capabilities": ["ui.panel", "store", "notify", "http"],',
      '  "ui": {"panel": "panel.html", "title": "Window title", "defaultSize": {"w": 760, "h": 500}, "minSize": {"w": 320, "h": 220},',
      '         "themes": [{"id": "ocean", "name": "Ocean", "name_hr": "Ocean", "mode": "dark", "tokens": {"--bg": "#0b1220", "--accent": "#38bdf8"}, "css": "ocean.css"}]},',
      '  "store": {"quotaKb": 64, "shared": false},',
      '  "http": {"origins": ["https://grafana.example.com"], "paths": ["/api/*"], "methods": ["GET", "POST"], "secrets": ["grafana_token"]}',
      '}',
      '',
      'Capabilities this WRM build accepts:',
      capLines,
      '',
      'Panel (ui.panel) rules:',
      '- The panel is HTML in an iframe with sandbox="allow-scripts", an opaque origin and this CSP: default-src \'none\'; script-src \'self\' plus the hash of each inline <script>; style-src \'self\' \'unsafe-inline\'; img-src \'self\' data: blob:; connect-src \'none\'. So: no fetch/XHR/WebSocket, no inline event handlers (onclick="…"), no eval, no remote scripts or fonts; put JS in <script> blocks or files of the zip and use addEventListener.',
      '- Talk to WRM only with window.parent.postMessage(msg, "*"); every message carries v: 2. Listen with window.addEventListener("message", e => …) and check e.data.type.',
      '- On load send {v:2, type:"wrm:ready"} (within 5 s) and then {v:2, type:"wrm:heartbeat"} every 15 s, or WRM shows a "not responding" banner.',
      '- Prefer the bundled wrm-bridge.js helper: it uses a one-time per-frame token and a private MessagePort for the session. Legacy window-message panels are temporarily supported; reloading the panel revokes the old bridge.',
      '- WRM answers wrm:ready with {type:"wrm:context", v:2, user:{id,name}, lang, theme:{"--bg":…}, addon:{id, key, version, instance, instanceName}, config:{…stored values…}, features:{store, notify, http, visibility:true}, http:{origins, approved, ready:{secret name: true if a value is set}}, size:{w,h}, visible}. The context is delivered to the loaded addon document; reloading the panel obtains a fresh context.',
      '- WRM also sends {type:"wrm:theme", theme} when the user switches theme, {type:"wrm:visibility", visible} when the window is minimized or restored (stop polling and timers while hidden), and {type:"wrm:fatal", code, message} before it closes the panel.',
      '- store capability: {v:2, type:"wrm:store.get", id, key} and {v:2, type:"wrm:store.set", id, key, value} (any JSON, 32 KB per value, quotaKb per instance). The answer is {type:"wrm:store", id, key, value} or with error and code (E_LIMIT_QUOTA, E_LIMIT_SIZE, E_STORE_KEY, E_STORE_READONLY). Keys: 1-64 letters, digits, dot, dash, underscore, not starting with wrm.',
      '- notify capability: {v:2, type:"wrm:notify", text, level:"info"|"success"|"warn"|"error"}; plain text, 200 characters, at most 5 a minute, repeats within 5 minutes are dropped.',
      '- chains.read capability: {v:2, type:"wrm:chains.list", id} answers {type:"wrm:chains", id, chains:[{id, name, enabled, scenario, scenario_label, nodes_up, nodes_total, checks_ok, checks_total, last_at}]}; {v:2, type:"wrm:chains.get", id, chain} and {v:2, type:"wrm:chains.check", id, chain} (check now, 20 a minute) answer {type:"wrm:chain", id, chain:{id, name, nodes:[{id, kind, label, role}], checks:[{id, node, type, label, target, format, key}], links, scenarios, state:{at, nodes, checks:{id:{value, ok, detail, error}}, scenario}, confirmed:{…same…}, scenario, scenario_label, last_at}, timeline:[{at, kind, subject, old, new, ok}]}. Only the chains of whoever opens the window; WRM checks chains in the background, the panel only reads them. Codes: E_CAPABILITY, E_CHAINS_OFF, E_NOT_FOUND, E_LIMIT_RATE, E_CHAIN_BUSY.',
      '- {v:2, type:"wrm:resize", w, h} asks for a content size (WRM decides); {v:2, type:"wrm:error", message, source, line} reports an error into the window diagnostics. Use a ResizeObserver to redraw.',
      '- Each instance (the user may open several, e.g. two dashboards) has its own stored values and window. Data is fetched only while the window is open; WRM runs no background jobs for addons.',
      '- http capability: the panel never fetches by itself. Send {v:2, type:"wrm:http", id, method, url, headers:{Accept, Content-Type, Range}, body (string; encoding:"base64" for bytes), secret:"grafana_token"} and WRM performs the request. The answer is {type:"wrm:http", id, ok, status, headers, body, encoding:"text"|"base64", truncated} or {id, ok:false, error, code}. Only origins listed in http.origins (exact scheme://host[:port]; plain http:// only for an origin the administrator approved as private network) and paths in http.paths (prefix with * at the end) are allowed; an administrator approves the origins; local and private addresses are refused unless the administrator allowed the private network for that origin; redirects are checked again; 120 requests a minute, 20 at a time, 10 s timeout, 256 KB request and 8 MB response. Codes: E_HTTP_ORIGIN, E_HTTP_PATH, E_HTTP_METHOD, E_HTTP_UNAPPROVED, E_HTTP_BLOCKED, E_HTTP_SCHEME, E_HTTP_SECRET, E_SECRET_MISSING, E_HTTP_TIMEOUT, E_HTTP_UPSTREAM, E_LIMIT_RATE, E_LIMIT_SIZE.',
      '- http.secrets: "name" (sent as Authorization: Bearer), "basic:name" (value user:password) or "header:X-Api-Key:name". Values are entered in WRM per instance (an administrator for shared instances, each user may add their own); the panel references a secret by name and never sees it. Never put tokens, passwords or internal host names in the zip.',
      '',
      'Themes (ui.theme capability): ui.themes lists themes users pick in Settings → Appearance (never applied to everybody). tokens are CSS variables of WRM (--bg --bg2 --bg3 --bg4 --bg5 --border --border2 --text --text2 --text3 --accent --green --red --yellow --purple --font-ui --font-mono --radius), values without ; { } < > url( or @import; css is an optional stylesheet in the zip. A v1 "theme": "theme.css" still works.',
      '',
      'server.wasm (organisation addons only, administrators): WebAssembly run by wazero with no WASI: no files, no network, no environment, no clock. The only import is wrm.log(ptr, len). Export memory, wrm_alloc(size) -> ptr, and each declared export as (ptr, len) -> ptr returning a NUL-terminated UTF-8 string. 64 KiB input, 1 MB output, 5 seconds per call, 64 MiB memory. "server": {"module": "plugin.wasm", "exports": ["status"]}.',
      '',
      'Nothing runs at install time. Every file is pinned by SHA-256. Enabling the addon shows the user a permission sheet generated from addon.json; an update that asks for more stays off until it is approved again. Errors come back with a code (E_MANIFEST, E_MANIFEST_FIELD, E_MISSING_FILE, E_LIMIT_SIZE, …) and a hint: fix exactly what they name.',
      '',
      'Tools: the manifest schema is at ' + location.origin + '/api/addons/dev/schema.json and a guide at ' + location.origin + '/api/addons/dev/llms.txt. Templates (blank, fetch-and-render, grafana-panel, wasm-hook) ship wrm-bridge.js, which wraps the bridge (wrm.ready, wrm.storeGet, wrm.storeSet, wrm.notify, wrm.http). Before handing the addon over, check it: wrm -addon-lint <folder> (or POST the ZIP to /api/addons/dev/lint) answers {level, code, message, file, line, hint} for every problem, including what the sandbox will refuse (E_LINT_REMOTE, E_LINT_NETWORK, E_LINT_STORAGE, E_LINT_SECRET, E_LINT_ORIGIN, …); fix every error. wrm -addon-dev <folder> runs it locally with the real CSP.',
      '',
      'Write the smallest addon that does the job, state its license, and tell me how to zip it for install.',
      'If you are the WRM assistant and have the addon tools, call addon_create with addon.json and the files it declares instead of returning a ZIP; the draft waits for my review in Settings → Addons.'
    ].join('\n');
  }

  function aiPrompt() {
    let m = $('addon-ai-modal');
    if (!m) {
      m = document.createElement('div');
      m.id = 'addon-ai-modal';
      m.className = 'modal-overlay';
      m.style.zIndex = 9660;
      document.body.appendChild(m);
    }
    m.innerHTML = `<div class="modal" style="width:760px;max-width:calc(calc(100vw / var(--uiz, 1)) - 32px);max-height:calc(calc(100vh / var(--uiz, 1)) - 32px);overflow:auto;">
      <h3>✨ ${esc(t('add_ai_q'))}</h3>
      <div class="hint-box">${esc(t('add_ai_help'))}</div>
      <textarea id="addon-ai-text" spellcheck="false" style="width:100%;min-height:320px;background:var(--bg3);color:var(--text);border:1px solid var(--border);border-radius:6px;font:11.5px var(--font-mono);padding:8px;">${esc(aiPromptText())}</textarea>
      <div style="display:flex;gap:8px;justify-content:flex-end;margin-top:10px;flex-wrap:wrap;">
        <button class="btn-sec" onclick="wrmAddons.copyPrompt()">${esc(t('add_ai_copy'))}</button>
        <button class="btn-sec" onclick="wrmAddons.openAssistant()">${esc(t('add_ai_open'))}</button>
        <button onclick="wrmAddons.closeAIPrompt()">${esc(t('add_ai_close'))}</button>
      </div>
    </div>`;
    m.classList.add('open');
  }

  function closeAIPrompt() {
    const m = $('addon-ai-modal');
    if (m) m.classList.remove('open');
  }

  async function copyPrompt() {
    const ta = $('addon-ai-text');
    if (!ta) return;
    try {
      await navigator.clipboard.writeText(ta.value);
      showToast(t('add_ai_copied'), 'success');
    } catch (_) {
      ta.focus();
      ta.select();
      showToast(t('add_ai_copy_fail'), 'warning', 7000);
    }
  }

  function openAssistant() {
    closeAIPrompt();
    if (typeof openAIHome === 'function') openAIHome();
    else showToast(t('add_ai_copy_fail'), 'warning', 7000);
  }

  // Themes are applied once the app is signed in: initApp is wrapped here
  // because this script loads after the main one.
  // ── local addon offers (programs installed on the WRM computer) ──────
  let offers = null, offerTimer = null;

  async function loadOffers(fresh) {
    if (!isAdmin()) { offers = null; return null; }
    try { offers = await api('GET', '/api/addons/offers' + (fresh ? '?refresh=1' : '')); } catch (_) { offers = null; }
    offerBanner();
    return offers;
  }

  function offerReason(o) {
    const k = 'offer_r_' + (o.code || '');
    return LANGS.en[k] ? t(k) + (o.error ? ' (' + o.error + ')' : '') : (o.error || '');
  }

  function offerText(o) {
    const v = {name: o.name, version: o.version, installed: o.installed_version || '', reason: offerReason(o)};
    return tf({new: 'offer_new', update: 'offer_update', installed: 'offer_installed', removed: 'offer_removed', refused: 'offer_refused'}[o.state] || 'offer_new', v);
  }

  function offerButtons(o, small) {
    const cls = small ? 'btn-sm' : '';
    const id = jsq(o.id);
    if (o.state === 'new') return `<button class="${cls}" onclick="wrmAddons.offerAccept(${id})">${esc(t('offer_add'))}</button>`;
    if (o.state === 'update') return `<button class="${cls}" onclick="wrmAddons.offerAccept(${id})">${esc(t('offer_update_go'))}</button>`;
    if (o.state === 'removed') return `<button class="btn-sec ${cls}" onclick="wrmAddons.remove(${id})">${esc(t('offer_remove'))}</button>`;
    if (o.state === 'installed' && o.instance) return `<button class="btn-sec ${cls}" onclick="wrmAddons.openPanel(${id}, ${o.instance})">${esc(t('offer_open'))}</button>`;
    return '';
  }

  function offersHTML() {
    if (!offers || !isAdmin()) return '';
    const items = offers.offers || [];
    let note = '';
    if (!offers.supported) note = t('offer_unsupported');
    else if (offers.mode === 'off') note = t('offer_off');
    else if (!items.length) note = t('offer_none');
    const origin = items.some(o => o.state === 'new') && !offers.origin ? `<div class="hint-box warn">${esc(t('offer_no_origin'))}</div>` : '';
    return `<div class="adm-h">🖥 ${esc(t('offer_h'))}</div>
      <div class="setting-desc">${esc(t('offer_d'))}</div>${wrmNodes.here(offers.node, 'nd_here_pc')}${origin}
      ${items.map(o => `<div class="setting-row"><div><div class="setting-label">${esc(o.name)} <span class="pill">${esc(o.version || '')}</span></div>
        <div class="setting-desc">${esc(offerText(o))}</div></div>
        <div class="setting-control" style="display:flex;gap:6px;flex-wrap:wrap;">${offerButtons(o, true)}</div></div>`).join('')}
      ${note ? `<div class="sub" style="color:var(--text3);font-size:11.5px;">${esc(note)}</div>` : ''}
      ${offers.supported && offers.mode !== 'off' ? `<button class="btn-sec btn-sm" style="margin-top:4px;" onclick="wrmAddons.offersRefresh()">${esc(t('offer_refresh'))}</button>` : ''}`;
  }

  async function offersRefresh() {
    await loadOffers(true);
    const box = $('addon-offers-box');
    if (box) box.innerHTML = offersHTML();
  }

  // The banner under the top bar: one line per offer that waits for an administrator.
  function offerBanner() {
    let b = $('addon-offer-banner');
    const wait = (offers && offers.offers || []).filter(o => o.needs_click && o.state !== 'refused');
    const hidden = sessionStorage.getItem('wrm_offer_banner_hide') || '';
    const sig = wait.map(o => o.id + '@' + o.version + ':' + o.state).join(',');
    if (!wait.length || hidden === sig) { if (b) b.remove(); return; }
    if (!b) {
      b = document.createElement('div');
      b.id = 'addon-offer-banner';
      b.setAttribute('role', 'status');
      b.style.cssText = 'position:fixed;top:calc(52px / var(--uiz, 1));left:50%;transform:translateX(-50%);z-index:9500;max-width:calc(calc(100vw / var(--uiz, 1)) - 24px);background:var(--bg2);color:var(--text);border:1px solid var(--accent);border-radius:8px;padding:8px 10px;box-shadow:0 4px 18px rgba(0,0,0,.35);font-size:12.5px;display:flex;gap:8px;align-items:flex-start;';
      document.body.appendChild(b);
    }
    b.innerHTML = `<div style="display:flex;flex-direction:column;gap:6px;">` + wait.map(o => `<div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap;"><span>🖥 ${esc(offerText(o))}</span>${offerButtons(o, true)}</div>`).join('') + '</div>' +
      `<button class="btn-sec btn-sm" aria-label="${esc(t('add_ai_close'))}" onclick="sessionStorage.setItem('wrm_offer_banner_hide', ${jsq(sig)});this.parentNode.remove()">×</button>`;
  }

  async function offerAccept(id, retried) {
    const o = (offers && offers.offers || []).find(x => x.id === id);
    if (!o) return;
    if (!offers.origin) { showToast(t('offer_no_origin'), 'error', 9000); return; }
    const ok = await approveSheet({name: o.name, permissions: o.permissions || [], permissions_added: o.permissions_added || []});
    if (!ok) return;
    const res = await fetch('/api/addons/offers/' + encodeURIComponent(id) + '/accept', {method: 'POST', headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({version: o.version, hash: o.hash, instance_name: t('offer_inst_name')})});
    const d = await res.json().catch(() => ({}));
    if (res.status === 409 && d.code === 'E_OFFER_CHANGED') {
      showToast(t('offer_changed'), 'info', 6000);
      await loadOffers(true);
      if (!retried) return offerAccept(id, true);
      return;
    }
    if (!res.ok) { showToast(d.error || ('HTTP ' + res.status), 'error', 9000); await loadOffers(false); return; }
    await after(tf('offer_added', {name: o.name}));
    await loadOffers(false);
    const box = $('addon-offers-box');
    if (box) box.innerHTML = offersHTML();
    if (d.instance) openPanel(id, d.instance);
  }

  // #addons opens Settings → Addons with the offers on top (local installers link here).
  function offersRoute() {
    if (location.hash !== '#addons' || !isAdmin() || typeof openSettings !== 'function') return;
    history.replaceState(null, '', location.pathname + location.search);
    openSettings('st-addons');
  }

  async function boot() {
    try { await refresh(); applyThemes(); } catch (_) {}
    try { await restoreWindows(); } catch (_) {}
    if (isAdmin()) {
      loadOffers(false);
      if (!offerTimer) offerTimer = setInterval(() => { if (!document.hidden) loadOffers(false); }, 60000);
      offersRoute();
    }
    if ($('addons-pane') && $('st-addons') && $('st-addons').classList.contains('active')) render();
  }

  window.wrmAddons = {notifyRoutes, notifyRoutesSave, jobResume, connFields, connFieldsSave, appConfig, appSave, appRotate, boot, pane, install, toggle, remove, openPanel, run, aiPrompt, closeAIPrompt, copyPrompt, openAssistant, communityInstall, applyThemes, reload: after,
    draftInstall, draftDiff, draftDiscard, closeDraftDiff, windowChanged, windowGone, list: () => list.slice(),
    instNew, instRename, instDelete, instExport, instImport, otherDisable, otherAllow, otherRemove, netApprove, netRevoke, secrets, secretSave, secretClear,
    lintCheck, lintCopy, templates, offerAccept, offersRefresh};

  if (typeof window.initApp === 'function' && !window.initApp.__addons) {
    const orig = window.initApp;
    window.initApp = function () {
      const r = orig.apply(this, arguments);
      boot();
      return r;
    };
    window.initApp.__addons = true;
  } else if (typeof currentUser !== 'undefined' && currentUser) {
    boot();
  }
})();
