// Overlays and side panels every game shares: the modal stack, the back
// button, settings, the bot picker, the menu, info popovers, feedback,
// chat and the side column with its tabs (chat, the game's manual), and
// the way to the player sheet (safety.js, loaded at the first tap). A
// game's own overlays (score sheet, summary, game over, rules) are in its
// own modules; useGame gives this module the game's tools, menu items and
// texts (its game.js).
import { sound } from './sound.js';
import { app, h, $$, icon, prefs, savePrefs, store, toast, dur, avatar, suitify, aloneWithBots, siteURL, shownName, listNames } from './util.js';

let game = {}; // the game of this site (game.js), from useGame at boot
export function useGame(g) { game = g; }
// In an app with a free tier, the game's words for what a player plays
// free each day (game.freeTexts; plan.js), '' where it has none; the
// game's locked choices (game.freeLocks); its options' defaults.
export const freeText = key => game.freeTexts?.[key] || '';
export const freeLocks = () => game.freeLocks || [];
export const gameDefaults = () => game.home?.defaults || {};

const stack = [];
const fine = matchMedia('(pointer: fine)');
const touch = matchMedia('(pointer: coarse)');
const FOCUSABLE = 'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])';

// ---------- modal stack ----------

export function openModal({ id = '', title = '', body = [], cls = '', closable = true, onClose = null, label = '' }) {
  if (id) byId(id)?.close(true);
  const back = document.activeElement;
  const m = { id, onClose };
  const head = title ? h('header', { class: 'dlg-head' },
    m.titleEl = h('h2', { text: title }),
    closable ? h('button', { class: 'icon-btn dlg-x', type: 'button', 'aria-label': 'Sluiten', title: 'Sluiten', onclick: () => m.close() }, icon('close')) : null) : null;
  m.body = h('div', { class: 'dlg-body' }, body);
  m.dlg = h('div', { class: 'dialog', role: 'dialog', 'aria-modal': 'true', 'aria-label': title || label, tabIndex: -1 }, head, m.body);
  m.root = h('div', { class: 'modal ' + cls },
    h('div', { class: 'backdrop', onclick: closable ? () => m.close() : null }), m.dlg);
  m.closable = closable;
  m.close = (quiet = false) => {
    const i = stack.indexOf(m);
    if (i < 0) return;
    stack.splice(i, 1);
    m.root.classList.remove('open');
    setTimeout(() => { m.root.remove(); m.onRemove?.(); }, dur(240) + 10);
    if (!quiet) m.onClose?.();
    if (back?.isConnected && !stack.length) back.focus?.({ preventScroll: true });
    syncHistory();
  };
  document.getElementById('modals').append(m.root);
  stack.push(m);
  requestAnimationFrame(() => {
    if (!stack.includes(m)) return; // closed again within the frame
    m.root.classList.add('open');
    if (!m.root.classList.contains('passive')) m.dlg.focus({ preventScroll: true });
  });
  syncHistory();
  return m;
}

export const byId = id => stack.find(m => m.id === id);
const passive = m => m.root.classList.contains('passive');
export const isOpen = () => stack.some(m => !passive(m)) || chatOpen;
export function closeAll() {
  for (const m of [...stack]) m.close(true);
  setChat(false);
  undock(); // a manual in the side column is the room's: the next room asks for its own
  asked = false;
  renderSide();
}

document.addEventListener('keydown', e => {
  if (e.key === 'Tab') { trapFocus(e); return; }
  if (e.key !== 'Escape') return;
  const top = [...stack].reverse().find(m => m.closable);
  if (top) { top.close(); e.preventDefault(); return; }
  if (chatOpen) { setChat(false); e.preventDefault(); }
});

// Tab and Shift+Tab stay inside the top dialog; the table behind the
// backdrop is out of reach until it closes. Passive overlays (hand summary,
// game over) leave the chat beside them usable.
function trapFocus(e) {
  const top = [...stack].reverse().find(m => !passive(m));
  if (!top) return;
  const items = [...top.dlg.querySelectorAll(FOCUSABLE)].filter(el => !el.disabled && el.getClientRects().length);
  const ae = document.activeElement;
  if (!items.length) { e.preventDefault(); top.dlg.focus(); return; }
  const first = items[0];
  const last = items[items.length - 1];
  if (!top.dlg.contains(ae)) { e.preventDefault(); (e.shiftKey ? last : first).focus(); }
  else if (e.shiftKey && (ae === first || ae === top.dlg)) { e.preventDefault(); last.focus(); }
  else if (!e.shiftKey && ae === last) { e.preventDefault(); first.focus(); }
}

// Focuses the main button of an overlay for keyboard users (not on touch
// screens: no focus ring there), unless they are busy elsewhere (typing in
// the chat beside it, another dialog).
export function focusMain(btn) {
  if (touch.matches) return;
  requestAnimationFrame(() => {
    if (btn.closest('.modal.open') && !btn.disabled && !isOpen() && focusFree()) btn.focus({ preventScroll: true });
  });
}

// Nothing has the focus, or only something on its way out (the button of
// the hand summary that is closing as the next overlay opens).
export function focusFree() {
  const ae = document.activeElement;
  return !ae || ae === document.body || !ae.isConnected || !!ae.closest('#modals .modal:not(.open)');
}

// ---------- back button ----------

// Every closable overlay (modal or chat drawer) and, while at a table, one
// sentinel entry get a history entry: the Android back gesture then closes
// the top overlay, and at the table asks before leaving, instead of leaving
// the page (or the installed app). history.state.kj is an entry's depth.
let depth = 0;      // our entries above the page's own
let expect = -1;    // depth a traversal we started will arrive at
let expectTimer = 0;
let syncTimer = 0;

const inRoom = () => document.body.classList.contains('in-room');
const overlays = () => stack.filter(m => m.closable).length + (chatOpen ? 1 : 0);
const wanted = () => (inRoom() ? 1 : 0) + overlays();

// Brings the history in line with what is open, once the current task is
// done (closing the menu and opening the score sheet is no change).
export function syncHistory() {
  clearTimeout(syncTimer);
  syncTimer = setTimeout(applyHistory, 0);
}

function applyHistory() {
  if (expect >= 0) return; // our own traversal is still under way
  const want = wanted();
  while (depth < want) history.pushState({ kj: ++depth }, '');
  if (depth > want) {
    expect = want;
    clearTimeout(expectTimer);
    expectTimer = setTimeout(() => { expect = -1; }, 1500); // the browser had nothing to go back to
    history.go(want - depth);
    depth = want;
  }
}

// The entries share the URL they were pushed with; keep it right for now.
function fixUrl() {
  const path = app.code ? '/' + app.code : '/';
  if (location.pathname !== path) history.replaceState(history.state, '', path);
}

addEventListener('popstate', e => {
  const d = Number(e.state?.kj) || 0;
  if (expect >= 0 && d === expect) {
    expect = -1;
    clearTimeout(expectTimer);
  } else {
    // The user went back (or forward): close overlays from the top until
    // what is open fits; back past the sentinel at the table asks first.
    expect = -1;
    depth = d;
    while (wanted() > d && overlays()) closeTop();
    if (inRoom() && d === 0 && !overlays()) confirmLeave();
  }
  fixUrl();
  syncHistory();
});

function closeTop() {
  const top = [...stack].reverse().find(m => m.closable);
  if (top) top.close();
  else setChat(false);
}

history.replaceState({ kj: 0 }, '');

// Small explanation popover for ⓘ buttons.
export function info(title, text) {
  sound.play('click');
  openModal({ id: 'info', title, cls: 'm-info', body: [].concat(text).map(t => h('p', { text: t })) });
}

export function infoBtn(title, text) {
  return h('button', {
    class: 'info-btn', type: 'button', title: `Uitleg: ${title}`, 'aria-label': `Uitleg: ${title}`,
    onclick: e => { e.stopPropagation(); info(title, text); },
  }, icon('info'));
}

// ---------- tool buttons (top bars) ----------

// The shell's tools; a game adds its own (game.TOOLS: the same form, with
// an optional fifth element {hidden}) and names the menu's contents in its
// tooltip (game.menuTitle).
const TOOLS = {
  chat: ['chat', 'Chat', 'Chat met de tafel', () => toggleChat()],
  settings: ['settings', 'Instellingen', 'Instellingen: geluid, kaarten, animaties en je naam', () => openSettings()],
  menu: ['menu', 'Meer', 'Meer: instellingen', () => openMenu()],
};
// The chat's name: in an app, which has only the reactions, Reacties.
const CHAT = app.typing ? 'Chat' : 'Reacties';
if (!app.typing) TOOLS.chat = ['chat', CHAT, 'Reacties aan tafel', TOOLS.chat[3]];

export function toolButtons(names) {
  // A name without a tool is left out (a game that still asks for one the
  // shell no longer has).
  return names.filter(n => game.TOOLS?.[n] || TOOLS[n]).map(n => {
    const [ic, label, tip, fn, opts] = game.TOOLS?.[n] || TOOLS[n];
    const title = n === 'menu' && game.menuTitle ? game.menuTitle : tip;
    const b = h('button', { class: 'tb tb-' + n, type: 'button', title, 'aria-label': label, onclick: () => { sound.unlock(); fn(); } }, icon(ic));
    if (n === 'chat') b.append(h('span', { class: 'chat-badge', hidden: true }));
    if (opts?.hidden) b.hidden = true; // the game shows it when it applies
    return b;
  });
}

export function setLastEnabled(on) {
  for (const b of $$('.tb-last')) b.disabled = !on;
}

function openMenu() {
  const s = app.s;
  const item = (ic, text, fn, cls = '') => h('button', { class: 'menu-item ' + cls, type: 'button', onclick: () => { m.close(true); fn(); } }, icon(ic), h('span', { text }));
  const m = openModal({
    id: 'menu', cls: 'm-menu', label: 'Menu', body: [
      ...(game.menu?.(item) || []), // the game's own: score sheet, rules…
      // At a table with another person (one who left counts: they can
      // still be reported): who sits there, each a tap from the player
      // sheet (docs/frontend.md#the-player-sheet).
      s && s.players.some((p, seat) => seat !== s.you && p && !p.bot) ? item('users', 'Spelers aan tafel', openPeople) : null,
      item('settings', 'Instellingen', openSettings),
      // Calling and hanging up are in the top bar; the microphone and the
      // camera too, but for a narrow bar: there they are switched here.
      ...(app.call?.menuItems() || []).map(([ic, text, fn]) => item(ic, text, fn, 'menu-call')),
      s ? item('leave', 'Spel verlaten', () => confirmLeave(), 'danger') : null,
    ],
  });
}

// Mid-game the seat stays empty until someone joins in it, or until the
// others agree that an AI takes it (docs/server.md#takeover-consent);
// alone with bots there is nobody to ask.
function confirmLeave() {
  const s = app.s;
  const running = s && s.phase !== 'lobby' && s.phase !== 'gameOver';
  const others = s && s.players.some((p, seat) => p && !p.bot && !p.left && seat !== s.you);
  const m = openModal({
    id: 'leave', title: 'Spel verlaten?', cls: 'm-confirm', body: [
      h('p', { text: running && others ? 'De anderen beslissen samen of een AI-speler je plaats inneemt.' : 'Je verlaat de tafel.' }),
      h('div', { class: 'btn-row' },
        h('button', { class: 'btn btn-ghost', type: 'button', onclick: () => m.close() }, 'Blijven'),
        h('button', { class: 'btn btn-danger', type: 'button', onclick: () => { m.close(true); app.leave(); } }, 'Verlaten')),
    ],
  });
}

// ---------- settings ----------

export function toggleRow(label, sub, on, fn) {
  const input = h('input', { type: 'checkbox', checked: on, onchange: e => fn(e.target.checked) });
  return h('label', { class: 'set-row' }, h('span', { class: 'set-txt' }, h('b', { text: label }), sub ? h('small', { text: sub }) : null),
    h('span', { class: 'switch' }, input, h('i')));
}

// What is drawn with the free tier's locks, each [element, draw]: drawn
// again when the plan changes (planChanged, plan.js), while the element is
// on screen.
const lockable = new Set();
export const watchLocks = (el, draw) => lockable.add([el, draw]);
export function planChanged() {
  for (const entry of lockable) {
    if (entry[0].isConnected) entry[1]();
    else lockable.delete(entry);
  }
}

// A choice for which locked(v) holds (the reason the free tier's sheet
// gives) shows a lock and opens that sheet instead of being chosen
// (app.locked, plan.js); once a subscription unlocks it, the choice tapped
// while locked is chosen.
export function segmented(choices, value, fn, name = '', locked = null) {
  const wrap = h('div', { class: 'seg', role: 'radiogroup', 'aria-label': name });
  let current = value;
  let wanted;
  let sig = null; // which choices are locked, as drawn
  const choose = v => {
    wanted = undefined;
    current = v;
    const i = choices.findIndex(c => c[0] === v);
    [...wrap.children].forEach((b, j) => b.setAttribute('aria-checked', String(j === i)));
    fn(v);
  };
  // Drawn again only when a lock changed: a game may have hooked a button
  // (bridge's Kies afspraken).
  const draw = () => {
    const now = choices.map(([v]) => (locked?.(v) ? 1 : 0)).join('');
    if (now === sig) return;
    sig = now;
    if (wanted !== undefined && !locked?.(wanted)) {
      current = wanted;
      wanted = undefined;
      fn(current);
    }
    wrap.replaceChildren(...choices.map(([v, label]) => locked?.(v)
      ? h('button', { type: 'button', class: 'seg-btn locked', role: 'radio', 'aria-checked': 'false', onclick: () => { sound.play('click'); wanted = v; app.upsell?.(locked(v)); } },
        icon('lock'), label)
      : h('button', {
        type: 'button', class: 'seg-btn', role: 'radio', 'aria-checked': String(v === current),
        onclick: () => { sound.play('click'); choose(v); },
      }, label)));
  };
  draw();
  if (locked) watchLocks(wrap, draw);
  return wrap;
}

// Toggle buttons for agreements that combine: values is an object of
// booleans by key; fn hears the whole object after every change.
export function toggles(choices, values, fn, name = '') {
  const now = { ...values };
  const wrap = h('div', { class: 'seg seg-multi', role: 'group', 'aria-label': name });
  wrap.append(...choices.map(([k, label]) => h('button', {
    type: 'button', class: 'seg-btn', 'aria-pressed': String(!!now[k]),
    onclick: e => {
      now[k] = !now[k];
      e.currentTarget.setAttribute('aria-pressed', String(now[k]));
      sound.play('click');
      fn({ ...now });
    },
  }, label)));
  return wrap;
}

export function applyPrefs() {
  document.body.classList.toggle('four-color', !!prefs.fourColor);
  document.body.classList.toggle('reduced', !!prefs.reduced);
}

function openSettings() {
  sound.play('click');
  const name = h('input', { type: 'text', class: 'field', maxLength: 20, value: store.get('name', ''), placeholder: 'Je naam', autocomplete: 'nickname', enterKeyHint: 'done' });
  name.addEventListener('change', () => {
    const v = name.value.trim().slice(0, 20);
    if (v) { store.set('name', v); toast('Naam opgeslagen', { sub: app.code ? 'Geldt vanaf je volgende spel.' : '' }); }
  });
  const vol = h('input', { type: 'range', min: 0, max: 1, step: 0.05, value: sound.getVolume?.() ?? 0.6, class: 'range', 'aria-label': 'Volume' });
  vol.addEventListener('input', () => sound.setVolume(Number(vol.value)));
  vol.addEventListener('change', () => sound.play('card'));
  // A switch the table shows draws it again (the lobby has no table to draw).
  const redraw = refreshPrefs;
  const body = [
    app.planRow?.(),
    h('section', { class: 'set-group' },
      h('h3', { text: 'Geluid' }),
      toggleRow('Geluidseffecten', game.soundSub || 'Kaarten en je beurt', !sound.isMuted(), on => { sound.setMuted(!on); if (on) sound.play('click'); }),
      h('div', { class: 'set-row' }, h('span', { class: 'set-txt' }, h('b', { text: 'Volume' })), vol)),
    h('section', { class: 'set-group' },
      h('h3', { text: 'Kaarten' }),
      toggleRow('Vierkleurenspel', 'Klaveren groen en ruiten blauw: makkelijker uit elkaar te houden', prefs.fourColor, on => { prefs.fourColor = on; savePrefs(); applyPrefs(); }),
      h('div', { class: 'set-row col' }, h('span', { class: 'set-txt' }, h('b', { text: 'Kaart spelen op een touchscreen' }),
        h('small', { text: 'Met een muis speel je altijd met één klik.' })),
      segmented([['one', 'Eén tik'], ['two', 'Twee tikken']], prefs.tap, v => { prefs.tap = v; savePrefs(); }, 'Kaart spelen')),
      h('p', { class: 'set-note', text: 'Twee tikken: de eerste tik tilt de kaart op, de tweede tik speelt hem.' })),
    game.tempo ? tempoGroup() : null,
    h('section', { class: 'set-group' },
      h('h3', { text: 'Bellen' }),
      toggleRow('Bellen voorstellen', 'Bij een spel met andere spelers vragen of je meebelt, als je niet automatisch meebelt', store.json('call', {}).ask !== false,
        on => store.setJSON('call', { ...store.json('call', {}), ask: on })),
      toggleRow('Automatisch meebellen', 'Bij een spel met andere spelers zit je meteen in het gesprek. Wie erbij komt, hoort en ziet jou na één tik.', !!store.json('call', {}).auto,
        on => store.setJSON('call', { ...store.json('call', {}), auto: on }))),
    h('section', { class: 'set-group' }, h('h3', { text: CHAT }), botChatRow()),
    h('section', { class: 'set-group' },
      h('h3', { text: 'Weergave' }),
      game.ruleTips ? toggleRow('Uitleg van de regels', game.ruleTips, prefs.ruleTips, on => { prefs.ruleTips = on; savePrefs(); redraw(); }) : null,
      // Kept per kind of table, as the chat of AI players; in an app's free
      // tier, a line that opens its sheet.
      !game.why ? null : app.locked?.('why')
        ? h('button', { class: 'set-row set-locked', type: 'button', onclick: () => app.upsell?.('why') },
          h('span', { class: 'set-txt' }, h('b', { text: 'Analyse van de AI' }), h('small', { text: 'Alleen met een abonnement.' })), icon('lock'))
        : practice()
        ? toggleRow('Analyse van de AI', 'De robot bovenin legt je eigen keuzes uit aan een oefentafel.', prefs.whyPractice,
          on => { prefs.whyPractice = on; savePrefs(); redraw(); })
        : toggleRow('Analyse van de AI', 'De robot bovenin legt je eigen keuzes uit, alleen als je zonder andere mensen speelt. Aan een oefentafel stel je dit apart in.', prefs.why,
          on => { prefs.why = on; savePrefs(); redraw(); }),
      toggleRow('Minder animaties', 'Kortere en rustigere bewegingen', prefs.reduced, on => { prefs.reduced = on; savePrefs(); applyPrefs(); })),
    h('section', { class: 'set-group' },
      h('h3', { text: 'Jij' }),
      h('label', { class: 'set-row col' }, h('span', { class: 'set-txt' }, h('b', { text: 'Naam' })), name)),
  ];
  if (app.code && app.s) {
    body.push(h('section', { class: 'set-group' },
      h('button', { class: 'btn btn-danger btn-block', type: 'button', onclick: () => { m.close(true); confirmLeave(); } }, icon('leave'), 'Spel verlaten')));
  }
  const m = openModal({ id: 'settings', title: 'Instellingen', cls: 'm-settings', body });
}

// The switch Chat van AI-spelers (docs/frontend.md#chat), of Instellingen
// and the sheet of an AI player: one switch, kept per kind of table, at a
// practice table the practice tables', anywhere else the ordinary tables'.
export function botChatRow() {
  return practice()
    ? toggleRow('Chat van AI-spelers', 'Wat AI-spelers zeggen aan een oefentafel. De uitleg van een les blijft.', prefs.botChatPractice,
      on => { prefs.botChatPractice = on; savePrefs(); chatRefresh(); })
    : toggleRow('Chat van AI-spelers', 'Wat AI-spelers zeggen aan tafel. Aan een oefentafel stel je dit apart in.', prefs.botChat,
      on => { prefs.botChat = on; savePrefs(); chatRefresh(); });
}

// The tempo (docs/frontend.md#settings): the device's for the tables it
// opens; at a table the table's, which anyone there changes for everyone.
function tempoGroup() {
  const s = app.code && app.s;
  const sub = 'Hoe vlot de AI-spelers spelen en hoe lang een slag blijft liggen.' + (s ? ' Geldt voor de hele tafel.' : '');
  return h('section', { class: 'set-group' },
    h('h3', { text: 'Spel' }),
    h('div', { class: 'set-row col' }, h('span', { class: 'set-txt' }, h('b', { text: 'Tempo' }), h('small', { text: sub })),
    segmented([['rustig', 'Rustig'], ['normaal', 'Normaal'], ['snel', 'Snel']], s?.opts?.tempo || prefs.tempo, v => {
      prefs.tempo = v;
      savePrefs();
      if (s && app.s) app.send({ t: 'opts', opts: { tempo: v } });
    }, 'Tempo')));
}

// Draws the table again for a changed setting (or the free tier's
// subscription, plan.js).
export function refreshPrefs() {
  if (document.body.dataset.screen === 'game') game.onPrefs?.();
}

// ---------- bot picker (lobby) ----------

export function openBotPicker(seat, s, { canSit = false } = {}) {
  sound.play('click');
  const pick = id => { m.close(true); sound.play('join'); app.send({ t: 'bot', seat, id }); };
  const cur = s.players[seat];
  const items = [];
  if (canSit) items.push(h('button', { class: 'bot-item sit', type: 'button', onclick: () => { m.close(true); app.send({ t: 'sit', seat }); } },
    h('span', { class: 'avatar' }, icon('enter')), h('span', { class: 'bot-txt' }, h('b', { text: 'Zelf hier gaan zitten' }), h('small', { text: 'Verhuis naar deze plaats' }))));
  items.push(h('button', { class: 'bot-item random', type: 'button', onclick: () => pick('') },
    h('span', { class: 'avatar', text: '🎲' }), h('span', { class: 'bot-txt' }, h('b', { text: 'Willekeurig' }), h('small', { text: 'Verras me maar' }))));
  for (const p of s.roster || []) {
    const taken = s.players.some(x => x?.bot && x.botId === p.id);
    items.push(h('button', { class: 'bot-item', type: 'button', disabled: taken && cur?.botId !== p.id, onclick: () => pick(p.id) },
      avatar({ bot: true, emoji: p.emoji, color: p.color }),
      h('span', { class: 'bot-txt' }, h('b', { text: `${p.name} (AI)` }), h('small', { text: taken ? 'Zit al aan tafel' : p.bio }))));
  }
  const m = openModal({ id: 'bots', title: cur?.bot ? 'Andere AI-speler kiezen' : 'AI-speler kiezen', cls: 'm-bots', body: h('div', { class: 'bot-list' }, items) });
}

export function countdownRing() {
  const NS = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(NS, 'svg');
  svg.setAttribute('viewBox', '0 0 36 36');
  svg.setAttribute('class', 'ring-cd');
  svg.setAttribute('aria-hidden', 'true');
  const C = 2 * Math.PI * 15;
  const bg = document.createElementNS(NS, 'circle');
  const fg = document.createElementNS(NS, 'circle');
  for (const c of [bg, fg]) { c.setAttribute('cx', 18); c.setAttribute('cy', 18); c.setAttribute('r', 15); }
  bg.setAttribute('class', 'ring-bg');
  fg.setAttribute('class', 'ring-fg');
  fg.setAttribute('stroke-dasharray', C.toFixed(2));
  svg.append(bg, fg);
  let at = 0;
  let a = null;
  return {
    el: svg,
    // 0 stops it, for a ring hidden or removed: unseen, its animation would
    // still keep the main thread drawing frames until it ends.
    set(nextAt) {
      if (nextAt === at) return;
      at = nextAt;
      const left = Math.max(0, Math.min(60000, nextAt - Date.now()));
      a?.cancel();
      // A time already up shows an empty ring, not a full one.
      fg.style.strokeDashoffset = nextAt && left === 0 ? String(C) : '0';
      // About 13 steps a second, at most 160 (half a pixel each on a ring
      // of 30 px): the stroke restyles and repaints on the main thread at
      // every step (docs/frontend.md#motion-and-glows).
      const steps = Math.min(160, Math.max(12, Math.round(left * 13 / 1000)));
      if (left > 0 && fg.animate) a = fg.animate([{ strokeDashoffset: 0 }, { strokeDashoffset: C }], { duration: left, fill: 'forwards', easing: `steps(${steps})` });
    },
  };
}

// The line under a feedback form: what happens to what was sent.
export const FEEDBACK_KEPT = 'Je opmerking wordt met je naam bewaard, net als de partij zelf: hooguit 12 maanden, voor statistieken en om het spel te verbeteren.';

// A free-text form that sends feedback (docs/protocol.md#client--server)
// with what extra() returns (the reasoning sheet: hand and trick of the
// player's own decision; else nothing, the game as a whole). Saved, the text
// stays, marked Bewaard., and Versturen waits for a change. onSaved(about,
// text), when given, hears of every "saved" with what extra() gave and the
// text sent, and returns false when the form shows something else by now
// (the reasoning sheet, stepped to another decision). The form's value() and
// load({text, saved}) let the sheet keep a text per decision.
let feedbackWait = null; // the form waiting for its "saved"

export function feedbackForm(extra, label, placeholder = 'Wat viel je op? Wat klopt er volgens jou niet?', onSaved = null) {
  const text = h('textarea', { class: 'field fb-text', maxLength: 2000, rows: 3, placeholder, 'aria-label': label });
  const status = h('span', { class: 'fb-status', role: 'status' });
  let saved = false;
  let sending = false; // one feedback is out at a time: a second "saved" could not be told apart
  const mark = on => {
    saved = on;
    el.classList.toggle('saved', on);
    status.replaceChildren(...(on ? [icon('check'), 'Bewaard.'] : []));
    send.disabled = on || sending;
  };
  const send = h('button', {
    class: 'btn btn-ghost btn-sm', type: 'button', onclick: () => {
      if (!text.value.trim()) { text.focus(); return; }
      sound.play('click');
      sending = true;
      mark(false);
      const about = extra();
      const sent = text.value;
      const w = feedbackWait = {
        // Text typed meanwhile is not what was saved.
        saved: () => { sending = false; mark(onSaved?.(about, sent) === false ? saved : text.value === sent); },
        failed: () => { sending = false; mark(saved); },
      };
      w.sent = app.send({ t: 'feedback', text: sent, ...about }); // false: queued until the connection is back
    },
  }, 'Versturen');
  text.addEventListener('input', () => { if (saved || status.textContent) mark(false); });
  const el = h('div', { class: 'fb' }, text, h('div', { class: 'fb-row' }, send, status));
  el.value = () => ({ text: text.value, saved });
  el.load = d => { text.value = d?.text || ''; mark(!!d?.saved); };
  return el;
}

// The server kept what was sent (feedback).
export function onSaved() {
  feedbackWait?.saved();
  feedbackWait = null;
}

// The server refused something (error m): feedback can be sent again (the
// game frees what it waits for itself, game.onError), and a refused block
// or report (the error's for), the oldest pending, is undone: the person
// shows again, and the error's toast says why instead of the toast of a
// block.
export function onError(m) {
  feedbackWait?.failed();
  feedbackWait = null;
  if (pending.length && (m?.for === 'block' || m?.for === 'report')) {
    pending.shift().release();
    chatRefresh();
  }
}

// The connection is back, the join just sent and what was queued while
// offline not yet: that goes out next, over this connection, and is
// answered. Feedback sent over the old connection may never have arrived,
// or its "saved" went there: the button works again. A block or report
// sent over it is released without a toast: the state and the join's
// chat log say whether it holds. (What the game asked over the old
// connection, it asks again itself: game.onReconnect.)
export function onReconnect() {
  if (feedbackWait?.sent) {
    feedbackWait.failed();
    feedbackWait = null;
  } else if (feedbackWait) feedbackWait.sent = true;
  const gone = pending.filter(a => a.sent);
  for (const a of pending) a.sent = true;
  if (!gone.length) return;
  pending.splice(0, pending.length, ...pending.filter(a => !gone.includes(a)));
  for (const a of gone) a.release();
  chatRefresh();
}

// Confetti burst for a few seconds: small paper strips thrown up from the
// middle, each a compositor-only transform animation (no canvas, no timers
// per frame).
export function confetti(root) {
  const k = dur(1000) / 1000;
  if (!k) return;
  const layer = h('div', { class: 'confetti', 'aria-hidden': 'true' });
  root.prepend(layer);
  const W = root.clientWidth || innerWidth;
  const H = root.clientHeight || innerHeight;
  const colors = ['#f2c14e', '#2bb3a3', '#ef6f5a', '#ffffff', '#7bd389', '#e84a5f'];
  const n = Math.round((W < 600 ? 70 : 110) * Math.min(1, k + 0.3));
  const life = 3600 * Math.max(0.5, k);
  const steps = 8;
  const jobs = [];
  for (let i = 0; i < n; i++) {
    const p = h('i', { class: 'cf' });
    p.style.background = colors[i % colors.length];
    const w = 6 + Math.random() * 6;
    p.style.width = w + 'px';
    p.style.height = w / 2 + 'px';
    layer.append(p);
    // A throw under gravity, sampled into keyframes.
    const x0 = W * (0.25 + Math.random() * 0.5);
    const y0 = H * (0.35 + Math.random() * 0.1);
    const vx = (Math.random() - 0.5) * W * 0.9;
    const vy = -(0.5 + Math.random() * 0.7) * H;
    const g = 2.2 * H;
    const spin = (Math.random() - 0.5) * 1440;
    const frames = [];
    for (let s = 0; s <= steps; s++) {
      const t = s / steps;
      const x = x0 + vx * t * 0.8;
      const y = y0 + vy * t + 0.5 * g * t * t;
      frames.push({ transform: `translate(${x.toFixed(1)}px, ${y.toFixed(1)}px) rotate(${(spin * t).toFixed(1)}deg)`, opacity: t < 0.75 ? 1 : (1 - t) * 4 });
    }
    const a = p.animate(frames, { duration: life * (0.8 + Math.random() * 0.4), easing: 'linear', fill: 'forwards' });
    jobs.push(a.finished.catch(() => {}));
  }
  Promise.all(jobs).then(() => layer.remove());
}

// Deel uitslag at game over (docs/frontend.md#game-over): the game's card
// (resultcard.js's layout reads it) with the shell's part, the game's
// name, the site's address and the seed of the match, drawn and shared by
// resultcard.js, which the first tap loads.
// The card's module, fetched when a game-over screen opens: the share sheet
// needs the tap's activation, which a slow fetch after the tap could outlast.
export const loadShare = () => import('./resultcard.js');

export function shareResult(card) {
  sound.play('click');
  loadShare().then(m => m.share({ game: game.name, link: siteURL(), seed: seedSaid(), ...card }))
    .catch(() => toast('Delen lukte niet'));
}

// The seed of the match from the table's line at game over in the chat
// (docs/server.md#the-seed), '' when the log no longer has it.
function seedSaid() {
  for (let i = log.length - 1; i >= 0; i--) {
    const m = /^De seed van dit spel was (\d+)\.$/.exec(log[i].text || '');
    if (m && (log[i].sys || log[i].seat < 0)) return m[1];
  }
  return '';
}

// ---------- chat ----------

let chatOpen = false;
let unread = 0;
let log = [];          // messages shown, to re-render once seats are known
const C = {};
const QUICK = ['👍', '😂', '😱', '😭', 'Mooi!', 'Goed gespeeld!']; // a game may have its own (game.chatQuick)
// The reactions: the chips under the chat, and in an app all one sends.
const reactions = () => game.chatQuick || QUICK;
// What a screen reader says for a reaction that is an emoji.
const SAID = { '👍': 'duim omhoog', '😂': 'lachen', '😭': 'huilen', '❤️': 'hartje', '😱': 'schrikken' };
const wideMQ = matchMedia('(min-width: 1200px)');

export function initChat() {
  C.list = h('div', { class: 'chat-list', role: 'log', 'aria-live': 'polite', 'aria-label': app.typing ? 'Chatberichten' : 'Reacties' });
  // In an app no field to type in: the reactions alone
  // (docs/app.md#chat-in-the-app). On the website, over the field, who at
  // the table plays in an app and reads no typed lines (chatState).
  C.input = app.typing ? h('input', { type: 'text', class: 'field chat-input', maxLength: 200, placeholder: 'Zeg iets…', autocomplete: 'off', enterKeyHint: 'send', 'aria-label': 'Chatbericht' }) : null;
  const form = C.input && h('form', { class: 'chat-form', onsubmit: e => { e.preventDefault(); sendChat(C.input.value); } },
    C.input, h('button', { class: 'icon-btn chat-send', type: 'submit', 'aria-label': 'Versturen', title: 'Versturen' }, icon('send')));
  C.inApp = C.input && h('p', { class: 'chat-app', hidden: true });
  // Spelers aan tafel beside the chat, where the ⋯ menu is not (a wider
  // screen): in the drawer's head and the column's tabs (chatState).
  const people = () => h('button', { class: 'icon-btn chat-people', type: 'button', hidden: true, 'aria-label': 'Spelers aan tafel', title: 'Spelers aan tafel', onclick: openPeople }, icon('users'));
  C.people = [people(), people()];
  // The column's tabs (the side column, below): the unread badge is on Chat.
  const tab = (which, label) => h('button', {
    class: 'side-tab', type: 'button', role: 'tab', id: `side-tab-${which}`, 'aria-controls': `side-${which}`,
    onclick: () => { sound.play('click'); pickSide(which); },
  }, h('span', { text: label }));
  C.manualName = game.home?.help?.tab || 'Handleiding'; // the game's word for its manual
  C.tabs = { chat: tab('chat', CHAT), manual: tab('manual', C.manualName) };
  C.tabs.chat.append(h('span', { class: 'chat-badge', hidden: true }));
  const tablist = h('div', {
    class: 'side-tablist', role: 'tablist', 'aria-label': 'Naast de tafel',
    onkeydown: e => {
      if (!['ArrowLeft', 'ArrowRight'].includes(e.key)) return;
      e.preventDefault();
      e.stopPropagation(); // not the table's arrow keys as well (a card in the hand)
      const to = manualShown() ? 'chat' : 'manual';
      pickSide(to);
      C.tabs[to].focus(); // the tab picked, also while its manual still loads
    },
  }, C.tabs.chat, C.tabs.manual);
  // Beside the tabs: the column larger or back to its width, and closed.
  C.grow = h('button', { class: 'icon-btn side-grow', type: 'button', onclick: () => { sound.play('click'); sizeSide(size === 'large' ? '' : 'large'); } });
  const tabs = h('div', { class: 'side-tabs' }, tablist, C.people[1], C.grow,
    h('button', { class: 'icon-btn side-x', type: 'button', 'aria-label': 'Sluiten', title: 'Sluiten: de tafel krijgt de hele breedte', onclick: () => { sound.play('click'); sizeSide('closed'); } }, icon('close')));
  C.chat = h('div', { class: 'side-chat', id: 'side-chat' }, C.list,
    h('div', { class: 'chat-quick' }, reactions().map(q => h('button', { class: 'quick', type: 'button', 'aria-label': SAID[q], onclick: () => sendChat(q) }, q))),
    C.inApp, form);
  C.man = h('div', { class: 'side-man', id: 'side-manual' });
  C.root = h('aside', { class: 'chat', id: 'chat', 'aria-label': CHAT },
    h('header', { class: 'chat-head' }, h('h2', { text: CHAT }), C.people[0],
      h('button', { class: 'icon-btn chat-x', type: 'button', 'aria-label': `${CHAT} sluiten`, title: 'Sluiten', onclick: () => setChat(false) }, icon('close'))),
    tabs, C.chat, C.man);
  C.scrim = h('div', { class: 'chat-scrim', onclick: () => setChat(false) });
  document.getElementById('app').append(C.scrim, C.root);
  wideMQ.addEventListener('change', syncSide);
  renderSide();
}

function sendChat(text) {
  const t = text.trim().slice(0, 200);
  if (!t) return;
  if (!app.code) { toast('Je zit nog niet aan een tafel'); return; }
  app.send({ t: 'chat', text: t });
  if (C.input) C.input.value = '';
}

const chatVisible = () => chatOpen || (sideOpen() && !manualShown());

function toggleChat() { setChat(!chatOpen); }

function setChat(open) {
  if (open && sideWide()) {
    // The chat button of a closed column brings the column back, at the
    // chat: the tab is chosen first, so the manual is not asked for.
    const back = size === 'closed';
    if (back) {
      side = 'chat';
      store.set('side', 'chat');
      sizeSide('');
    }
    if (manualShown()) pickSide('chat');
    // Not on a touch screen that just got its column back: the keyboard
    // would come up over the table.
    if (!back || fine.matches) C.input?.focus();
    return;
  }
  chatOpen = open;
  document.body.classList.toggle('chat-open', open);
  if (open) {
    clearUnread();
    C.list.scrollTop = C.list.scrollHeight;
    if (fine.matches) setTimeout(() => C.input?.focus(), 50);
  }
  syncHistory();
}

function clearUnread() {
  unread = 0;
  badge();
}

function badge() {
  for (const b of $$('.chat-badge')) {
    b.hidden = !unread;
    b.textContent = unread > 9 ? '9+' : unread;
  }
}

// A practice table: the table's training mode, or what the game calls
// practice (game.practice: a lesson table).
const practice = (s = app.s) => !!s && (!!s.training || !!game.practice?.(s));

// Whether the robot, the analysis of the AI of the player's own decisions,
// shows at the table of state s (docs/frontend.md#settings): in a game
// that has one (game.why), alone with bots, and with Analyse van de AI on
// for this kind of table (kj.prefs why, whyPractice).
export const whyOn = (s = app.s) => !!game.why && !app.locked?.('why') && aloneWithBots(s) && !!(practice(s) ? prefs.whyPractice : prefs.why);

// Whether chat line m shows: none of a person this page's player is
// blocking right now (the server leaves out the lines of a person blocked);
// in an app, of people only the lines that are one of the game's
// reactions (docs/app.md#chat-in-the-app); what an AI player says (not a
// lesson's coach line) only while the device has AI chat on for this kind
// of table (kj.prefs botChat, botChatPractice; docs/frontend.md#chat).
export function chatShown(m) {
  if (hidden(m)) return false;
  if (m.sys || m.seat < 0 || m.coach) return true;
  if (!m.bot) return app.typing || reactions().includes(m.text);
  return practice() ? !!prefs.botChatPractice : !!prefs.botChat;
}

// Who a person is to the page outside the call: their seat and name, as a
// chat line names its writer (docs/frontend.md#blocking).
export const writer = (seat, name) => `${seat}:${name}`;

// The writers this page hides at once while a block or report of theirs
// waits for the server's answer (safety.js): their lines, of that seat and
// name, leave the chat before the server's chat log comes without them.
export const blocking = new Set();

// Whether the writer of chat line m is hidden (blocking); the table's and
// the AI players' lines never are.
export const hidden = (m, mine = blocking) => !(m.sys || m.bot || m.seat < 0) && mine.has(writer(m.seat, m.name));

// The blocks, their ends and the reports sent and not yet answered, oldest
// first (safety.js): each {sent, keys, ok(), release()}. The server answers each
// with a chat log, or refuses it with an error (docs/frontend.md#blocking).
export const pending = [];

// A chat log that answers (not a join's): the oldest pending is answered
// (ok: its toast), and released once the log shows (chatSet).
export function answered() {
  const a = pending.shift();
  a?.ok();
  return a || null;
}

// The player sheet (safety.js, loaded at the first tap), for the player at
// seat, or for the writer of chat line m, who may sit elsewhere now or
// have left the table since.
const loadSafety = () => import('./safety.js');
export function openPlayer(seat, m = null) {
  sound.play('click');
  loadSafety().then(x => x.openPlayer(seat, m && { name: m.name, bot: !!m.bot, ts: m.ts }), notLoaded);
}
function openPeople() {
  sound.play('click');
  loadSafety().then(x => x.openPeople(), notLoaded);
}
// The rules sheet (safety.js), with the name field holding name: go(name)
// once the player accepted the rules (home.withName). A second call while
// safety.js loads (Meedoen tapped as an invite's sheet comes) replaces the
// first, so one sheet opens, the latest.
let rulesWanted = null;
export function openRules(name, go) {
  const loading = !!rulesWanted;
  rulesWanted = { name, go };
  if (loading) return;
  const take = () => { const w = rulesWanted; rulesWanted = null; return w; };
  loadSafety().then(x => { const w = take(); x.openRules(w.name, w.go); }, () => { take(); notLoaded(); });
}
const notLoaded = () => toast('Laden lukte niet', { sub: 'Controleer je internet en probeer het nog eens.', kind: 'error' });
// The server took a report (`reported`).
export const onReported = () => loadSafety().then(x => x.onReported()).catch(() => {});

// Ends the speech bubble at seat (the game's table.hush), of a person just
// blocked.
export const hush = seat => game.table?.hush?.(seat);

// A seat on the table or in the lobby that opens the player sheet: a
// button for screen readers ("Kees, opties"), while a person sits there or
// an AI player whose chat can be switched. The game calls it with every
// render; the listeners go on once. A tap while the game holds a card
// lifted (Twee tikken; game.table.lifted) is the table's: it puts the card
// down, as a tap beside the hand does.
export function seatTap(el, s, seat) {
  const p = s.players[seat];
  const on = !!p && seat !== s.you;
  if (!('tap' in el.dataset)) {
    const go = () => { if (el.dataset.tap) openPlayer(Number(el.dataset.tap)); };
    el.addEventListener('click', () => { if (!game.table?.lifted?.()) go(); });
    el.addEventListener('keydown', e => {
      if ((e.key === 'Enter' || e.key === ' ') && el.dataset.tap) {
        e.preventDefault();
        go();
      }
    });
  }
  el.dataset.tap = on ? String(seat) : '';
  el.classList.toggle('tappable', on);
  if (on) {
    el.setAttribute('role', 'button');
    el.tabIndex = 0;
    el.setAttribute('aria-label', `${shownName(p)}, opties`);
  } else {
    el.removeAttribute('role');
    el.removeAttribute('tabindex');
    el.removeAttribute('aria-label');
  }
}

function msgEl(m) {
  const s = app.s;
  const sys = m.sys || m.seat < 0;
  const mine = s && m.seat === s.you && !sys;
  const team = s && !sys && m.seat >= 0 ? game.chatCls?.(s, m.seat) || '' : ''; // a side's colour, where the game has sides
  const name = m.name || 'Speler';
  // Another's name opens the player sheet (also of one who left since).
  return h('div', { class: 'msg' + (sys ? ' sys' : '') + (mine ? ' mine' : '') + (m.bot ? ' bot' : '') + (m.coach ? ' coach-msg' : '') },
    sys ? null : mine ? h('span', { class: 'msg-name ' + team, text: name })
      : h('button', { class: 'msg-name ' + team, type: 'button', text: name, 'aria-label': `${name}, opties`, onclick: () => openPlayer(m.seat, m) }),
    h('span', { class: 'msg-text' }, suitify(m.text)));
}

export function chatAdd(m, live = true) {
  const atEnd = C.list.scrollHeight - C.list.scrollTop - C.list.clientHeight < 40;
  log.push(m);
  if (log.length > 120) log.shift();
  // A line of an AI player with AI chat off stays in the log, unseen: it
  // shows once the chat is switched on (chatRefresh).
  if (!chatShown(m)) return;
  C.list.append(msgEl(m));
  while (C.list.children.length > 120) C.list.firstChild.remove();
  if (atEnd || m.seat === app.s?.you) C.list.scrollTop = C.list.scrollHeight;
  if (!live) return;
  const mine = app.s && m.seat === app.s.you && !m.sys;
  if (!mine) {
    // Juf Jannie's explanations come with every trick in training: no sound.
    if (!m.sys && !m.coach) sound.play('chat');
    // The badge means a person wrote: system lines do not count, and bot
    // chatter already shows as a speech bubble at the table.
    if (!m.sys && !m.bot && m.seat >= 0 && !chatVisible()) { unread++; badge(); }
  }
}

// The chat log as the server sends it, which replaces the lines shown;
// answer: the block or report it answers (answered), released now that
// the log shows without the person's lines.
export function chatSet(msgs, answer = null) {
  answer?.release();
  log = [...(msgs || [])];
  C.list.replaceChildren(...log.filter(chatShown).map(msgEl));
  C.list.scrollTop = C.list.scrollHeight;
}

// Re-renders the log, e.g. once the first state tells who sits where.
export function chatRefresh() {
  chatSet(log);
}

// With each state the page shows: Spelers aan tafel beside the chat at a
// table with another person (one who left counts), as in the ⋯ menu; and
// on the website, over the field, who at the table plays in an app
// (players[i].app) and reads no typed lines.
export function chatState(s) {
  const others = s.players.some((p, seat) => seat !== s.you && p && !p.bot);
  for (const b of C.people) b.hidden = !others;
  if (C.inApp) {
    const names = s.players.flatMap((p, seat) => (seat !== s.you && p?.app && !p.blocked ? [p.name] : []));
    const text = !names.length ? ''
      : names.length === 1 ? `${names[0]} speelt in de app en ziet geen getypte berichten, alleen reacties.`
        : `${listNames(names)} spelen in de app en zien geen getypte berichten, alleen reacties.`;
    if (C.inApp.textContent !== text) C.inApp.textContent = text;
    C.inApp.hidden = !text;
  }
}

export function chatReset() {
  log = [];
  blocking.clear(); // a person is the room's
  pending.length = 0;
  for (const b of C.people) b.hidden = true;
  if (C.inApp) C.inApp.hidden = true;
  C.list.replaceChildren();
  clearUnread();
  setChat(false);
}

// ---------- the side column ----------

// On a wide screen in a room the chat is a column beside the table, with
// two tabs: Chat, and the game's manual in its place (openManual). The tab
// chosen stays on the device (kj.side) and comes back when a room next
// shows on a wide screen; so does the column's size (kj.sideSize): its
// own width, large, or closed, with the table over the whole width until
// the chat or the help button brings it back. On a narrower screen, and
// on the home screen, there is no column: the chat is a drawer and the
// manual a modal (docs/frontend.md#the-side-column).
let side = store.get('side', '') === 'manual' ? 'manual' : 'chat'; // the tab chosen
let size = ['large', 'closed'].includes(store.get('sideSize', '')) ? store.get('sideSize', '') : ''; // '' its own width
let docked = null;  // the manual in the column, as openManual returned it
let asked = false;  // the game was asked for its manual for this column
const sideWide = () => wideMQ.matches && inRoom();
const sideOpen = () => sideWide() && size !== 'closed';
const manualShown = () => !!docked && side === 'manual';

// The column's size is chosen: large or its own width (the button beside
// the tabs), closed (its ✕), or open again (the chat or help button).
function sizeSide(to) {
  const was = size;
  size = to;
  store.set('sideSize', to);
  dropDrawer();
  renderSide();
  // Back at the chat: what came in meanwhile is read.
  if (was === 'closed' && to !== 'closed' && side === 'chat') {
    clearUnread();
    C.list.scrollTop = C.list.scrollHeight;
  }
  // The button pressed is gone with the column: the focus goes to the
  // chat button that came in its place.
  if (to === 'closed') $$('.tb-chat').find(b => b.offsetParent)?.focus();
}

// On a wide screen in a room the drawer is not in use: one left open on a
// narrower screen is shut, so a closed column does not show it.
function dropDrawer() {
  if (!chatOpen || !sideWide()) return;
  chatOpen = false;
  document.body.classList.remove('chat-open');
  syncHistory();
}

// Opens a game's manual: in the side column on a wide screen in a room,
// without a modal, so the table stays in use; anywhere else as openModal
// with the same arguments, whose result it returns. In the column it
// returns {id, body, docked, close}: body is the element that holds the
// manual, docked is true until the column lets the manual go (a narrower
// window, another room, close) and close() gives the column back to the
// chat. quiet: the manual comes for the column by itself (the tab coming
// back, a game writing its docked manual again), not at the player's
// tap: it takes the column's pane without choosing its tab, and where
// there is no column (the room was left or the window narrowed while the
// manual loaded) nothing opens and the result is null.
export function openManual(opts, quiet = false) {
  if (!sideWide()) return quiet ? null : openModal(opts);
  const { id = '', cls = '', body = [] } = opts;
  if (id) byId(id)?.close(true);
  undock();
  C.man.className = `side-man ${cls}`;
  C.man.replaceChildren(...[body].flat(Infinity).filter(k => k != null && k !== false));
  const m = docked = { id, body: C.man, docked: true, close: () => { if (docked === m) { undock(); renderSide(); } } };
  asked = true;
  if (quiet) renderSide();
  else {
    // The help button brings a closed column back, at the manual: the tab
    // is chosen first, so a line unread in the chat keeps its badge.
    if (size === 'closed') {
      side = 'manual';
      sizeSide('');
    }
    pickSide('manual');
  }
  return m;
}

function undock() {
  if (!docked) return;
  docked.docked = false;
  docked = null;
  C.man.replaceChildren();
  C.man.className = 'side-man';
}

// A tab of the column is chosen: by a tap or a key, or by the manual
// opening there. Handleiding with nothing in the column asks the game for
// its manual (game.home.help.open, quietly: the tap made its own sound),
// which lands in openManual.
function pickSide(which) {
  side = which;
  store.set('side', which);
  if (which === 'manual' && !docked) {
    asked = true;
    game.home?.help?.open?.(true);
  }
  renderSide();
  if (which === 'chat' && chatVisible()) {
    clearUnread();
    C.list.scrollTop = C.list.scrollHeight;
  }
}

// Brings the column in line with the screen: when a room shows and with
// every update of it (main.js), and when the window crosses the column's
// width. Without a column the manual in it goes (it opens as a modal from
// there on); with one, the tab chosen last comes back, the manual asked
// from the game once per column.
export function syncSide() {
  if (!C.root) return;
  dropDrawer();
  if (!sideWide()) {
    undock();
    asked = false;
  } else if (side === 'manual' && !docked && !asked && size !== 'closed') {
    asked = true;
    game.home?.help?.open?.(true);
  }
  renderSide();
  if (unread && chatVisible()) clearUnread();
}

// The tabs and panes as they are now, when that changed: the manual's
// pane shows only on a wide screen in a room (the stylesheet hides the
// tabs elsewhere).
let sideKey = '';
function renderSide() {
  if (!C.root) return;
  const wide = sideWide();
  const man = wide && manualShown();
  if (sideKey === `${wide} ${man} ${size}`) return;
  sideKey = `${wide} ${man} ${size}`;
  document.body.classList.toggle('side-closed', size === 'closed');
  document.body.classList.toggle('side-large', size === 'large');
  const large = size === 'large';
  C.grow.replaceChildren(icon(large ? 'shrink' : 'grow'));
  C.grow.setAttribute('aria-label', large ? 'Kleiner maken' : 'Groter maken');
  C.grow.title = large ? 'Kleiner maken: terug naar de gewone breedte' : 'Groter maken: meer ruimte om te lezen';
  C.root.classList.toggle('manual', man);
  C.root.setAttribute('aria-label', wide ? `${CHAT} en ${C.manualName.toLowerCase()}` : CHAT);
  for (const [which, pane] of [['chat', C.chat], ['manual', C.man]]) {
    const on = (which === 'manual') === man;
    C.tabs[which].setAttribute('aria-selected', String(on));
    C.tabs[which].tabIndex = on ? 0 : -1;
    // The panes are tab panels only while the tabs show.
    if (wide) {
      pane.setAttribute('role', 'tabpanel');
      pane.setAttribute('aria-labelledby', `side-tab-${which}`);
    } else {
      pane.removeAttribute('role');
      pane.removeAttribute('aria-labelledby');
    }
  }
}
