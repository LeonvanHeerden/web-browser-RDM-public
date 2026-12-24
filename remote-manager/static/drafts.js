'use strict';
// What a person typed into a dialog is not thrown away by one key or a click next to it.
//
// Every field remembers what it held before the person changed it. While one of the dialog's
// fields differs from that, Escape and a click on the background ask first. The buttons of a
// dialog (Cancel, ✕) say what they do and close it without a question.
//
// data-draft="off" on a dialog or a field leaves it out: a filter, a tool without anything to
// save. In Settings and Administration most fields are stored as soon as they change; only the
// fields without a handler of their own wait for a Save button and count.
window.wrmDrafts = (() => {
  const before = new WeakMap(); // field → {gen, value, touched}
  const pressed = new WeakSet(); // dialogs whose Save was pressed after the last change
  const gens = new WeakMap(); // dialog → how often it was opened; what was typed before is gone
  const FIELDS = 'textarea, select, input';
  const FILTER = /(^|[-_])(filter|search|find|q)$/i;

  const dialog = el => el.closest('.modal-overlay, #git-modal');
  const gen = root => gens.get(root) || 0;
  const now = el => el.type === 'checkbox' || el.type === 'radio' ? el.checked : el.value;

  function counts(el) {
    if (!el.matches || !el.matches(FIELDS) || el.readOnly || ['file', 'search', 'range', 'hidden', 'button', 'submit'].includes(el.type)) return false;
    if (el.closest('[data-draft="off"]')) return false;
    if (el.closest('#git-modal') && (el.matches('select') || ['checkbox', 'radio'].includes(el.type))) return false; // choices of a plan
    if (FILTER.test(el.id || '') && el.dataset.draft !== 'on') return false;
    return !el.closest('#modal-settings, #modal-admin') || !(el.onchange || el.oninput || el.onkeydown);
  }

  function remember(ev) {
    const el = ev.target, root = el && el.closest && dialog(el);
    if (!root || !counts(el)) return;
    const b = before.get(el);
    if (!b || b.gen !== gen(root) || !b.touched) before.set(el, {gen: gen(root), value: now(el), touched: false});
  }
  function touched(ev) {
    const b = ev.isTrusted && before.get(ev.target);
    if (!b) return;
    b.touched = true;
    pressed.delete(dialog(ev.target));
  }
  // The main button of a dialog, another one that is named after saving, or Enter in a field.
  function press(ev) {
    const el = ev.target && ev.target.closest && ev.target.closest(ev.type === 'click' ? 'button' : 'input'), root = el && dialog(el);
    if (!root || (ev.type === 'keydown' && ev.key !== 'Enter')) return;
    const names = (el.getAttribute('onclick') || '').replace(/\bwrm\w*\./g, '') + ' ' + el.id; // not the add of wrmAddons
    if (ev.type === 'keydown' || !/\bbtn-(sec|danger)\b/.test(el.className) || /save|store|apply|add|create|send/i.test(names)) pressed.add(root);
  }
  for (const type of ['click', 'keydown']) document.addEventListener(type, press, true);
  for (const type of ['focusin', 'pointerdown', 'keydown', 'beforeinput']) document.addEventListener(type, remember, true);
  for (const type of ['input', 'change']) document.addEventListener(type, touched, true);

  // A dialog that opens starts from what it shows then.
  const watched = new WeakSet();
  function watch(root) {
    if (watched.has(root)) return;
    watched.add(root);
    new MutationObserver(list => {
      const was = / open( |$)/.test(' ' + (list[0].oldValue || ''));
      if (!was && root.classList.contains('open') && !root.classList.contains('wm-min')) gens.set(root, gen(root) + 1);
    }).observe(root, {attributes: true, attributeFilter: ['class'], attributeOldValue: true});
  }

  const changed = root => !!root && (root.dataset.drafted === '1' || [...root.querySelectorAll(FIELDS)].some(el => {
    const b = before.get(el);
    return !!b && b.touched && b.gen === gen(root) && b.value !== now(el) && counts(el);
  }));

  // stored: what the dialog holds is saved, or no longer wanted.
  function stored(root) {
    if (!root) return;
    pressed.delete(root);
    delete root.dataset.drafted;
    root.querySelectorAll(FIELDS).forEach(el => before.delete(el));
  }

  // succeeded is called with every message of success. It says that the dialog is stored only when
  // its Save was pressed: a finished download or a copied text says nothing about it.
  function succeeded() {
    const root = top();
    if (root && pressed.has(root)) stored(root);
  }

  // leave runs close, after a question when something would be lost.
  let asking = false;
  async function leave(root, close) {
    if (changed(root)) {
      if (asking) return false;
      asking = true;
      let ok;
      try { ok = await uiConfirm(t('draft_leave_q'), {okText: t('draft_leave_ok'), cancelText: t('draft_leave_no'), danger: true}); } finally { asking = false; }
      if (!ok) return false;
      stored(root);
    }
    close();
    return true;
  }

  // top is the dialog in front of all others.
  function top() {
    let best = null, z = -1;
    for (const m of document.querySelectorAll('.modal-overlay.open')) {
      const s = getComputedStyle(m), n = Number(s.zIndex) || 0;
      if (s.display !== 'none' && n >= z) { best = m; z = n; }
    }
    return best;
  }

  new MutationObserver(() => document.querySelectorAll('.modal-overlay').forEach(watch)).observe(document.body, {childList: true});
  document.querySelectorAll('.modal-overlay').forEach(watch);
  return {changed, leave, stored, succeeded, top, mark: root => { if (root) root.dataset.drafted = '1'; }};
})();
