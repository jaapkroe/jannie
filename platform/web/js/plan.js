// The free tier of an app from a store (docs/app.md#the-free-tier), loaded by
// mobile.js. Without a subscription a player plays one game a day of any
// kind (a match, against the AI or with people, an Oefenen match or a
// lesson), not against Sterk, without Analyse van de AI and without the
// choices the game locks (game.freeLocks: the longest matches, say); with
// Onbeperkt spelen, everything. A store may give its first month free. The store is the shell's
// (Google Play, the App Store), or a test store in a build that has none to
// ask; an app without a store (F-Droid) has no limits.
import { app, h, icon, store, toast } from './util.js';
import * as panels from './panels.js';

// The texts that name what a player plays free each day, the game's own
// where its module has them (game.freeTexts, through panels). leftNote and
// free are the owner's words (1 December 2026).
const TEXT = {
  used: 'Je hebt je gratis spel van vandaag gespeeld.',
  left: 'Vandaag nog één gratis spel',
  leftNote: 'Zonder abonnement speel je één kort spel per dag.',
  done: 'Je spel van vandaag is gespeeld',
  free: 'Zonder abonnement speel je één kort spel per dag.',
};
const text = key => panels.freeText(key) || TEXT[key];

// Why the sheet opened: today's game played, or a locked choice (the
// game's own by its key, game.freeLocks).
const WHY = {
  used: () => text('used'),
  sterk: () => 'Tegen sterke bots speel je met een abonnement.',
  why: () => 'De analyse van de AI krijg je met een abonnement.',
};
const why = reason => WHY[reason]?.() || panels.freeLocks().find(l => l.key === reason)?.why || '';

// What locks a choice without the subscription: Sterk, the analysis
// ('why'), or a rule of the game's, which matches its values or its test.
// The reason the sheet gives, or ''.
function lockOf(key, value) {
  if (key === 'ai' && value === 'sterk') return 'sterk';
  if (key === 'why') return 'why';
  const l = panels.freeLocks().find(r => r.key === key && (r.test ? r.test(value) : r.values.includes(value)));
  return l ? key : '';
}
// Apple's standard terms of use for an app, which a subscription in the App
// Store links to (guideline 3.1.2), with the privacy policy (APP_PRIVACY).
const APPLE_TERMS = 'https://www.apple.com/legal/internet-services/itunes/dev/stdeula/';

let shop = null;   // {test, plan(), buy(), restore()}: each a promise of {full, price, trial}
let full = true;   // a subscription (or no store at all)
let price = '';    // the store's price a month, as it shows it ("€ 0,99")
let trial = '';    // the free trial the store offers this player, as ISO 8601 ("P1M"), or ''
let answered = false; // the store gave a plan in this page load
let sheet = null;  // {body, render} of the sheet, while it may be on screen
let storeName = '';
let apple = false;
const capital = t => t.charAt(0).toUpperCase() + t.slice(1);

// Today, local time, as 2026-11-30.
function today(now = new Date()) {
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;
}

// Today's game without a subscription (kj.free): {day, played, room}, room
// being the code where the last one was counted.
function counts() {
  const c = store.json('free', {});
  return c.day === today() ? c : { day: today(), played: 0, room: c.room || '' };
}
const left = () => (counts().played || 0) < 1;

// Starts the free tier with the shell's store: shop as above, name the
// store's name for the texts, appStore whether it is Apple's. Until the store
// answers, the plan is the one it gave last (kj.plan), so a slow store keeps
// nobody waiting; an answer without full (the store could not be asked) is
// none.
export function init(s, name, appStore = false) {
  shop = s;
  storeName = name;
  apple = appStore;
  const last = store.json('plan', {});
  full = last.full === true;
  price = last.price || '';
  trial = last.trial || '';
  app.locked = (key, value) => (!full && lockOf(key, value)) || false;
  app.upsell = reason => open(reason);
  app.planRow = planRow;
  app.online = allowOnline;
  app.freeOpts = fixOpts;
  refresh();
  // Back from the store's own screens (a purchase, a cancellation).
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') refresh(); });
}

async function refresh(p = shop.plan()) {
  const r = await Promise.resolve(p).catch(() => ({}));
  if (typeof r.full === 'boolean') full = r.full;
  // The trial comes with the price: an answer without the product (iOS
  // offline) keeps both.
  if (r.price) {
    price = r.price;
    trial = typeof r.trial === 'string' ? r.trial : '';
  }
  if (typeof r.full === 'boolean') {
    answered = true;
    store.setJSON('plan', { full, price, trial });
  }
  panels.refreshPrefs();
  panels.planChanged();
  if (sheet?.body.isConnected) sheet.render();
}

// Whether a game against bots may start now: while today's game is not
// played. When not, the sheet says why.
export const allow = () => gate(left(), 'used');

// Whether a table on the server, with other people, may be made or joined
// by code (app.online): while today's game is left, or for the table it
// was played at (a rejoin).
const allowOnline = code => gate(left() || (!!code && counts().room === code), 'used');

// Refused, the sheet says why; before the store's first answer it asks
// again, and the sheet follows the answer (a subscriber on a new phone).
function gate(ok, why) {
  if (!shop || full || ok) return true;
  if (!answered) refresh();
  open(why);
  return false;
}

// Options for a new game without a subscription: Sterk plays as Normaal,
// and a locked choice of the game's, or its default when locked, as the
// rule's fallback (the longest match as 8 potjes, say).
export function fixOpts(opts) {
  if (!shop || full) return opts;
  const out = { ...opts };
  if (lockOf('ai', out.ai)) out.ai = 'normaal';
  for (const l of panels.freeLocks()) {
    if (!('fallback' in l)) continue;
    const v = out[l.key] ?? panels.gameDefaults()[l.key];
    if (lockOf(l.key, v)) out[l.key] = l.fallback;
  }
  return out;
}

const playing = s => !!s && s.phase !== 'lobby' && s.phase !== 'gameOver';

// Counts a game as it starts: seen to begin (from the lobby or the end of
// the last one), or found running in a room other than the last counted.
export function seen(prev, next) {
  if (!shop || full || !playing(next)) return;
  const c = counts();
  const began = prev && prev.code === next.code && !playing(prev);
  if (!began && c.room === next.code) return;
  if (!began && prev?.code === next.code) return;
  // Today's game played: a match someone else begins at this table (a
  // host's next one) is not the player's; the page leaves it, after the
  // update in hand.
  if (!left()) {
    setTimeout(() => {
      app.leave();
      open('used');
    });
    return;
  }
  store.setJSON('free', { ...c, played: (c.played || 0) + 1, room: next.code });
}

// The line of Instellingen: today's game, or the subscription.
function planRow() {
  if (!shop) return null;
  const [line, note] = full
    ? ['Je hebt een abonnement', `Opzeggen doe je in ${storeName}.`]
    : left()
      ? [text('left'), text('leftNote')]
      : [text('done'), 'Morgen kun je weer gratis spelen.'];
  return h('section', { class: 'set-group' },
    h('h3', { text: 'Onbeperkt spelen' }),
    h('div', { class: 'set-row col' },
      h('span', { class: 'set-txt' }, h('b', { text: line }), h('small', { text: note })),
      h('button', { class: 'btn btn-ghost btn-block', type: 'button', onclick: () => open('') }, full ? 'Abonnement' : 'Onbeperkt spelen')));
}

// The sheet Onbeperkt spelen, with the reason it opened (today's game
// played, a locked choice) or none.
function open(reason) {
  const reasonText = why(reason);
  const busy = on => { for (const b of body.querySelectorAll('button.plan-act')) b.disabled = on; };
  const act = async (f, done) => {
    busy(true);
    await refresh(f());
    busy(false);
    if (full) {
      m.close(true);
      toast(done);
    } else render();
  };
  const contact = globalThis.KJ_APP?.contact;
  const privacy = globalThis.KJ_APP?.privacy;
  const render = () => body.replaceChildren(...[
    reasonText && !full ? h('p', { class: 'plan-why', text: reasonText }) : null,
    full
      ? h('p', { text: 'Bedankt voor je steun. Je speelt zo vaak je wilt, ook online met vrienden.' })
      : h('p', { text: text('free') }),
    full ? null : h('p', { text: 'Steun ons met een abonnement en je kunt zo vaak spelen als je wilt, je krijgt een AI-spelanalyse en sterkere bots om tegen te spelen!' }),
    full ? null : h('button', {
      class: 'btn btn-go btn-big btn-block btn-start plan-act', type: 'button', disabled: !price,
      onclick: () => act(() => shop.buy(), 'Bedankt voor je steun.'),
    }, icon('play'), h('span', {}, h('b', { text: 'Onbeperkt spelen' }), price ? h('small', { text: `${price} per maand` }) : null)),
    full || price ? null : h('p', { class: 'sheet-note', text: `${capital(storeName)} is nu niet bereikbaar.` }),
    h('p', { class: 'sheet-note', text: full ? `Opzeggen doe je in ${storeName}.` : renewal() }),
    h('button', { class: 'btn btn-ghost btn-block plan-act', type: 'button', onclick: () => act(() => shop.restore(), 'Je abonnement is hersteld.') }, 'Aankopen herstellen'),
    shop.test ? h('p', { class: 'sheet-note', text: 'Dit is een testwinkel. Je betaalt niets.' }) : null,
    shop.test && full ? h('button', { class: 'btn btn-ghost btn-block plan-act', type: 'button', onclick: () => { shop.stop(); full = false; refresh().then(render); } }, 'Testabonnement stoppen') : null,
    contact ? h('p', { class: 'sheet-note' }, 'Vragen? ', h('a', { href: `mailto:${contact}`, text: contact })) : null,
    privacy || apple ? h('p', { class: 'sheet-note plan-links' },
      privacy ? h('a', { href: privacy, text: 'Privacy' }) : null, privacy && apple ? ' · ' : null,
      apple ? h('a', { href: APPLE_TERMS, text: 'Gebruiksvoorwaarden' }) : null) : null,
  ].filter(Boolean));
  const body = h('div', { class: 'plan-body' });
  sheet = { body, render };
  render();
  const m = panels.openModal({ id: 'plan', title: 'Onbeperkt spelen', cls: 'm-plan', body });
}

// The note below the buy button: a free trial, and how the subscription
// renews. The price stays the plainest on the sheet (the App Store wants it
// so), so a free month is told here.
function renewal() {
  const free = trialWords(trial);
  return free ? `${capital(free)}. Daarna betaal je per maand, tot je het abonnement opzegt in ${storeName}.`
    : `Je betaalt per maand. Het abonnement loopt door tot je het opzegt in ${storeName}.`;
}

// A free trial as the store gives its length (ISO 8601: "P1M", "P2W"), in
// words: 'de eerste maand is gratis', or '' for none.
const UNITS = { D: ['de', 'dag', 'dagen'], W: ['de', 'week', 'weken'], M: ['de', 'maand', 'maanden'], Y: ['het', 'jaar', 'jaar'] };
function trialWords(iso) {
  const m = /^P([1-9][0-9]*)([DWMY])$/.exec(iso);
  if (!m) return '';
  const [the, one, more] = UNITS[m[2]];
  return m[1] === '1' ? `${the} eerste ${one} is gratis` : `de eerste ${m[1]} ${more} zijn gratis`;
}

// The test store of a build with no store to ask: a subscription is a word
// in this device's storage (kj.testplan: '1' bought, '0' stopped), bought
// and stopped by a tap. Like the real stores it offers a free month until
// the first purchase.
const testPlan = () => {
  const v = store.get('testplan', '');
  return { full: v === '1', price: '€\u00a00,99', trial: v ? '' : 'P1M' };
};
export const testShop = () => ({
  test: true,
  plan: async () => testPlan(),
  buy: async () => { store.set('testplan', '1'); return testPlan(); },
  restore: async () => testPlan(),
  stop: () => store.set('testplan', '0'),
});
