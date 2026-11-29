// The free tier of an app from a store (docs/app.md#the-free-tier), loaded by
// mobile.js. Without a subscription a player plays, each week from Monday,
// one match, one lesson and one Oefenen match, not against Sterk and
// without Analyse van de AI; with Onbeperkt spelen, everything. The store
// is the shell's (Google Play, the App Store), or a test store in a build
// that has none to ask; an app without a store (F-Droid) has no limits.
import { app, h, icon, store, toast } from './util.js';
import * as panels from './panels.js';

// What a week allows without a subscription, by kind of game.
const KINDS = {
  match: { one: 'partij', many: 'partijen', used: 'Je gratis partij van deze week is gespeeld.' },
  lesson: { one: 'les', many: 'lessen', used: 'Je gratis les van deze week is gespeeld.' },
  train: { one: 'oefenpartij', many: 'oefenpartijen', used: 'Je gratis oefenpartij van deze week is gespeeld.' },
};
// Apple's standard terms of use for an app, which a subscription in the App
// Store links to (guideline 3.1.2), with the privacy policy (APP_PRIVACY).
const APPLE_TERMS = 'https://www.apple.com/legal/internet-services/itunes/dev/stdeula/';
const LOCKED = {
  sterk: 'AI-sterkte Sterk hoort bij Onbeperkt spelen.',
  why: 'Analyse van de AI hoort bij Onbeperkt spelen.',
};

let shop = null;   // {test, plan(), buy(), restore()}: each a promise of {full, price}
let full = true;   // a subscription (or no store at all)
let price = '';    // the store's price a month, as it shows it ("€ 0,99")
let storeName = '';
let apple = false;
const capital = t => t.charAt(0).toUpperCase() + t.slice(1);

// The kind of a game: a lesson, an Oefenen match or a match.
export const kindOf = ({ training, lesson }) => (training ? (lesson ? 'lesson' : 'train') : 'match');
export const kindOfState = s => kindOf({ training: !!s?.training, lesson: s?.opts?.lesson || '' });

// The Monday of this week, local time, as 2026-11-30.
function week(now = new Date()) {
  const d = new Date(now.getFullYear(), now.getMonth(), now.getDate() - ((now.getDay() + 6) % 7));
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

// This week's games without a subscription (kj.free): {week, match, lesson,
// train, room}, room being the code where the last one was counted.
function counts() {
  const c = store.json('free', {});
  return c.week === week() ? c : { week: week(), match: 0, lesson: 0, train: 0, room: c.room || '' };
}
const left = kind => Math.max(0, 1 - (counts()[kind] || 0));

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
  app.locked = (key, value) => !full && ((key === 'ai' && value === 'sterk') || key === 'why');
  app.upsell = reason => open(reason);
  app.planRow = planRow;
  refresh();
  // Back from the store's own screens (a purchase, a cancellation).
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'visible') refresh(); });
}

async function refresh(p = shop.plan()) {
  const r = await Promise.resolve(p).catch(() => ({}));
  if (typeof r.full === 'boolean') full = r.full;
  if (r.price) price = r.price;
  if (typeof r.full === 'boolean') store.setJSON('plan', { full, price });
  panels.refreshPrefs();
}

// Whether a game of kind may start now; when not, the sheet says why.
export function allow(kind) {
  if (!shop || full || left(kind) > 0) return true;
  open(kind);
  return false;
}

// Whether the room with code may be joined: the one whose match was counted
// last (a rejoin), or any while a match of its kind is left.
export function allowRoom(code, kind) {
  return !shop || full || counts().room === code || allow(kind);
}

// Options for a new game: without a subscription Sterk plays as Normaal.
export const fixOpts = opts => (app.locked?.('ai', opts.ai) ? { ...opts, ai: 'normaal' } : opts);

const playing = s => !!s && s.phase !== 'lobby' && s.phase !== 'gameOver';

// Counts a match as it starts: seen to begin (from the lobby or the end of
// the last one), or found running in a room other than the last counted.
export function seen(prev, next) {
  if (!shop || full || !playing(next)) return;
  const c = counts();
  const began = prev && prev.code === next.code && !playing(prev);
  if (!began && c.room === next.code) return;
  if (!began && prev?.code === next.code) return;
  const kind = kindOfState(next);
  store.setJSON('free', { ...c, [kind]: (c[kind] || 0) + 1, room: next.code });
}

// The line of Instellingen: what is left this week, or the subscription.
function planRow() {
  if (!shop) return null;
  const free = Object.entries(KINDS).map(([k, v]) => `${left(k)} ${left(k) === 1 ? v.one : v.many}`).join(', ');
  return h('section', { class: 'set-group' },
    h('h3', { text: 'Onbeperkt spelen' }),
    h('div', { class: 'set-row col' },
      h('span', { class: 'set-txt' },
        h('b', { text: full ? 'Je speelt onbeperkt' : `Gratis deze week nog: ${free}` }),
        h('small', { text: full ? `Je abonnement loopt via ${storeName}.` : 'Elke maandag begint een nieuwe week.' })),
      h('button', { class: 'btn btn-ghost btn-block', type: 'button', onclick: () => open('') }, full ? 'Abonnement' : 'Onbeperkt spelen')));
}

// The sheet Onbeperkt spelen, with the reason it opened (a kind of game
// used up, a locked choice) or none.
function open(reason) {
  const why = KINDS[reason]?.used || LOCKED[reason] || '';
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
    why && !full ? h('p', { class: 'plan-why', text: why }) : null,
    full
      ? h('p', { text: `Je speelt onbeperkt: elke partij, elke les en elk oefenpotje, met AI-sterkte Sterk en Analyse van de AI. Je abonnement beheer je in ${storeName}.` })
      : h('p', { text: 'Zonder abonnement speel je elke week (maandag tot en met zondag) één partij, één les en één oefenpartij, zonder AI-sterkte Sterk en zonder Analyse van de AI. De Spelanalyse en Terugkijken blijven.' }),
    full ? null : h('p', { text: 'Met Onbeperkt spelen speel je alles, zo vaak je wilt.' }),
    full ? null : h('button', {
      class: 'btn btn-go btn-big btn-block btn-start plan-act', type: 'button', disabled: !price,
      onclick: () => act(() => shop.buy(), 'Je speelt nu onbeperkt.'),
    }, icon('play'), h('span', {}, h('b', { text: 'Onbeperkt spelen' }), price ? h('small', { text: `${price} per maand` }) : null)),
    full || price ? null : h('p', { class: 'sheet-note', text: `${capital(storeName)} is nu niet bereikbaar.` }),
    full ? null : h('p', { class: 'sheet-note', text: `Het abonnement loopt per maand en verlengt zich vanzelf; opzeggen kan altijd in ${storeName}.` }),
    h('button', { class: 'btn btn-ghost btn-block plan-act', type: 'button', onclick: () => act(() => shop.restore(), 'Je abonnement is hersteld.') }, 'Aankopen herstellen'),
    shop.test ? h('p', { class: 'sheet-note', text: 'Testwinkel: er wordt niets betaald.' }) : null,
    shop.test && full ? h('button', { class: 'btn btn-ghost btn-block plan-act', type: 'button', onclick: () => { shop.stop(); full = false; refresh().then(render); } }, 'Testabonnement stoppen') : null,
    contact ? h('p', { class: 'sheet-note' }, 'Vragen? ', h('a', { href: `mailto:${contact}`, text: contact })) : null,
    privacy || apple ? h('p', { class: 'sheet-note plan-links' },
      privacy ? h('a', { href: privacy, text: 'Privacy' }) : null, privacy && apple ? ' · ' : null,
      apple ? h('a', { href: APPLE_TERMS, text: 'Gebruiksvoorwaarden' }) : null) : null,
  ].filter(Boolean));
  const body = h('div', { class: 'plan-body' });
  render();
  const m = panels.openModal({ id: 'plan', title: 'Onbeperkt spelen', cls: 'm-plan', body });
}

// The test store of a build with no store to ask: a subscription is a word
// in this device's storage (kj.testplan), bought and stopped by a tap.
export const testShop = () => ({
  test: true,
  plan: async () => ({ full: store.get('testplan', '') === '1', price: '€\u00a00,99' }),
  buy: async () => { store.set('testplan', '1'); return { full: true, price: '€\u00a00,99' }; },
  restore: async () => ({ full: store.get('testplan', '') === '1', price: '€\u00a00,99' }),
  stop: () => store.del('testplan'),
});
