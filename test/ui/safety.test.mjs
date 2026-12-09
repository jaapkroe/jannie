// The pure parts of the player sheet, blocking and the newcomer rule
// (platform/web/js/safety.js, call.js, panels.js) without a browser:
//   node --test test/ui/safety.test.mjs
// A stand-in DOM just big enough for the modules to load. Under 0.1 s.
import { test } from 'node:test';
import assert from 'node:assert/strict';

class FakeNode {
  constructor(tag) {
    Object.assign(this, { tagName: String(tag).toUpperCase(), className: '', textContent: '', attrs: {}, kids: [], dataset: {}, listeners: 0, style: { setProperty() {} }, classList: { toggle() {} } });
  }
  setAttribute(k, v) { this.attrs[k] = v; }
  removeAttribute(k) { delete this.attrs[k]; }
  append(...k) { this.kids.push(...k); }
  addEventListener() { this.listeners++; }
}
const media = () => ({ matches: false, addEventListener() {} });
Object.assign(globalThis, {
  Node: FakeNode,
  matchMedia: media,
  addEventListener() {},
  history: { replaceState() {}, pushState() {}, go() {}, state: null },
  location: { pathname: '/', origin: 'http://localhost' },
  localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
  document: {
    createElement: tag => new FakeNode(tag),
    createElementNS: (ns, tag) => new FakeNode(tag),
    addEventListener() {},
    getElementById: () => null,
    body: new FakeNode('body'),
    documentElement: new FakeNode('html'),
  },
});
const { waiting, lineText } = await import('../../platform/web/js/call.js');
const { stateText, REASONS } = await import('../../platform/web/js/safety.js');
const { hidden, seatTap, writer, chatShown, pending, answered } = await import('../../platform/web/js/panels.js');
const { app, shownName, listNames } = await import('../../platform/web/js/util.js');

// A table of four as the server sends it to seat 0 (Anna): Anna, Kees and
// Ellen in the call, persons 1 to 3, and a bot.
const table = () => ({
  code: 'ABCD', you: 0, players: [
    { name: 'Anna', connected: true, call: { id: 'a1', mic: true, cam: true, person: 1 } },
    { name: 'Kees', connected: true, call: { id: 'k1', mic: true, cam: false, person: 2 } },
    { name: 'Ellen', connected: true, call: { id: 'e1', mic: false, cam: true, person: 3 } },
    { name: 'Opa Dirk (AI)', bot: true, connected: true, call: null },
  ],
});

// Who waits for our microphone and camera: the others in the call, not
// those confirmed (by person, or named before they joined, by seat and
// name) or put off with Niet nu, never ourselves, a bot or someone out of
// the call; a server without persons names nobody.
test('the newcomers are the others in the call not confirmed or put off', () => {
  const s = table();
  assert.deepEqual(waiting(s, new Set(), new Set()), [{ person: 2, name: 'Kees' }, { person: 3, name: 'Ellen' }]);
  assert.deepEqual(waiting(s, new Set([2]), new Set()), [{ person: 3, name: 'Ellen' }]);
  assert.deepEqual(waiting(s, new Set([writer(1, 'Kees')]), new Set()), [{ person: 3, name: 'Ellen' }]);
  assert.deepEqual(waiting(s, new Set([2]), new Set([3])), []);
  s.players[2].call = null; // Ellen hangs up, or is blocked (call null)
  assert.deepEqual(waiting(s, new Set(), new Set()), [{ person: 2, name: 'Kees' }]);
  s.players[1].connected = false;
  assert.deepEqual(waiting(s, new Set(), new Set()), []);
  s.players[1] = null; // an empty seat
  assert.deepEqual(waiting(s, new Set(), new Set()), []);
  const old = table();
  for (const p of old.players) if (p.call) delete p.call.person;
  assert.deepEqual(waiting(old, new Set(), new Set()), []);
  assert.deepEqual(waiting(null, new Set(), new Set()), []);
});

// The line's text and answer: by name for one, for several, and after
// Automatisch meebellen for everyone.
test('the newcomer line names who waits', () => {
  assert.deepEqual(lineText(['Ellen'], false), { text: 'Ellen belt mee en hoort en ziet jou nog niet.', go: 'Bel ook met Ellen' });
  assert.deepEqual(lineText(['Ellen', 'Kees'], false), { text: 'Ellen en Kees bellen mee en horen en zien jou nog niet.', go: 'Bel ook met hen' });
  assert.equal(lineText(['Ellen', 'Kees', 'Piet'], false).text, 'Ellen, Kees en Piet bellen mee en horen en zien jou nog niet.');
  assert.deepEqual(lineText(['Ellen'], true), { text: 'Je belt mee. De anderen horen en zien jou nog niet.', go: 'Laat je horen en zien' });
  assert.equal(listNames(['Anna']), 'Anna');
});

// A line hides while its writer (its seat and name) is hidden at once,
// as a block waiting for the server's answer does (panels.blocking); a
// line of someone else at that seat, or of nobody's (a bot's, the
// table's), never.
test('the lines of a person being blocked hide', () => {
  const kees = new Set([writer(1, 'Kees')]);
  const line = { seat: 1, name: 'Kees', text: 'hoi', ts: 1 };
  assert.equal(hidden(line, new Set()), false);
  assert.equal(hidden(line, kees), true);
  assert.equal(hidden({ ...line, name: 'Wim' }, kees), false, 'someone else at that seat');
  assert.equal(hidden({ ...line, seat: 2 }, kees), false, 'another seat');
  assert.equal(hidden({ ...line, bot: true }, kees), false);
  assert.equal(hidden({ seat: -1, name: '', text: 'Kees is terug.', sys: true }, kees), false);
});

// A chat log that answers takes the oldest block or report waiting: its
// toast (ok) now, its release when the log shows (panels.chatSet); none
// waiting, none.
test('a chat log answers the oldest block waiting', () => {
  const said = [];
  const act = id => ({ id, sent: true, keys: [], ok: () => said.push(id), release() {} });
  pending.push(act(1), act(2));
  assert.equal(answered().id, 1);
  assert.deepEqual([said, pending.map(a => a.id)], [[1], [2]]);
  assert.equal(answered().id, 2);
  assert.equal(answered(), null);
  assert.deepEqual(said, [1, 2]);
});

// In an app the chat shows of people only the game's reactions; the
// table's and the coach's lines show as on the website, which shows every
// line.
test('an app shows only the reactions of people', () => {
  const line = (text, more = {}) => ({ seat: 1, name: 'Kees', text, ...more });
  assert.equal(chatShown(line('Hallo allemaal')), true, 'the website');
  app.typing = false;
  try {
    assert.equal(chatShown(line('Hallo allemaal')), false);
    assert.equal(chatShown(line('👍')), true);
    assert.equal(chatShown(line('Goed gespeeld!')), true);
    assert.equal(chatShown({ seat: -1, name: '', text: 'Kees is terug.', sys: true }), true);
    assert.equal(chatShown(line('Kijk naar de troef.', { bot: true, coach: true })), true);
  } finally {
    app.typing = true;
  }
});

// What a player is, on their sheet and row; the name the table shows.
test('the state of a player and the name the table shows', () => {
  const s = table();
  assert.equal(stateText(s, 0), 'jij · belt mee');
  assert.equal(stateText(s, 1), 'belt mee');
  assert.equal(stateText(s, 3), 'AI-speler');
  s.players[1] = { ...s.players[1], call: null, blocked: true };
  assert.equal(stateText(s, 1), 'geblokkeerd');
  s.players[2] = { ...s.players[2], connected: false, call: null };
  assert.equal(stateText(s, 2), 'verbinding weg');
  s.players[2] = { name: 'Ellen', left: true, connected: false, call: null };
  assert.equal(stateText(s, 2), 'vertrokken');
  s.players[2] = { name: 'Ellen', connected: true, call: null };
  assert.equal(stateText(s, 2), 'aan tafel');
  assert.equal(stateText(s, 5), '');
  assert.equal(shownName(s.players[1]), 'Geblokkeerd');
  assert.equal(shownName(s.players[2]), 'Ellen');
  assert.deepEqual(REASONS.map(r => r[0]), ['grof', 'seksueel', 'bedreigend', 'anders']);
});

// A seat is a button to the sheet of another person or an AI player, not
// of oneself or an empty seat, named as the table names them; its two
// listeners go on once, however often the table renders it.
test('a seat opens the sheet of another, its listeners added once', () => {
  const s = table();
  const el = new FakeNode('div');
  for (const seat of [0, 0, 5, 0]) seatTap(el, s, seat);
  assert.deepEqual([el.attrs.role, el.dataset.tap], [undefined, '']);
  seatTap(el, s, 1);
  assert.deepEqual([el.attrs.role, el.attrs['aria-label'], el.dataset.tap], ['button', 'Kees, opties', '1']);
  s.players[1].blocked = true;
  seatTap(el, s, 1);
  assert.equal(el.attrs['aria-label'], 'Geblokkeerd, opties');
  seatTap(el, s, 3);
  assert.deepEqual([el.attrs.role, el.dataset.tap], ['button', '3']);
  assert.equal(el.listeners, 2);
});
