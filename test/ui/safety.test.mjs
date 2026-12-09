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
const { waiting, lineText, listNames } = await import('../../platform/web/js/call.js');
const { stateText, REASONS } = await import('../../platform/web/js/safety.js');
const { blockedPerson, seatTap } = await import('../../platform/web/js/panels.js');
const { shownName } = await import('../../platform/web/js/util.js');

// A table of four as the server sends it to seat 0 (Anna): Kees and Ellen
// in the call, Piet at the table but not, a bot, persons 1 to 4.
const table = () => ({
  code: 'ABCD', you: 0, players: [
    { name: 'Anna', person: 1, connected: true, call: { id: 'a1', mic: true, cam: true } },
    { name: 'Kees', person: 2, connected: true, call: { id: 'k1', mic: true, cam: false } },
    { name: 'Ellen', person: 3, connected: true, call: { id: 'e1', mic: false, cam: true } },
    { name: 'Opa Dirk (AI)', bot: true, connected: true, call: null },
  ],
});

// Who waits for our microphone and camera: the others in the call, not
// those confirmed or put off with Niet nu, never ourselves, a bot or
// someone out of the call; a server without persons names nobody.
test('the newcomers are the others in the call not confirmed or put off', () => {
  const s = table();
  assert.deepEqual(waiting(s, new Set(), new Set()), [{ person: 2, name: 'Kees' }, { person: 3, name: 'Ellen' }]);
  assert.deepEqual(waiting(s, new Set([2]), new Set()), [{ person: 3, name: 'Ellen' }]);
  assert.deepEqual(waiting(s, new Set([2]), new Set([3])), []);
  s.players[2].call = null; // Ellen hangs up, or is blocked (call null)
  assert.deepEqual(waiting(s, new Set(), new Set()), [{ person: 2, name: 'Kees' }]);
  s.players[1].connected = false;
  assert.deepEqual(waiting(s, new Set(), new Set()), []);
  const old = table();
  for (const p of old.players) delete p.person;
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

// A line hides when its writer (the person at its seat as it came) is
// blocked here, at once, or in the state, and stays hidden once they left;
// a line of nobody's (a bot's, the table's) never.
test('the lines of a person blocked hide, also after they left', () => {
  const s = table();
  assert.equal(blockedPerson(2, s, new Set()), false);
  assert.equal(blockedPerson(2, s, new Set([2])), true, 'blocked here, before the state says so');
  s.players[1].blocked = true;
  assert.equal(blockedPerson(2, s, new Set()), true, 'blocked in the state');
  s.players[1] = { name: 'Kees', left: true, connected: false, call: null };
  assert.equal(blockedPerson(2, s, new Set([2])), true, 'left, still hidden');
  assert.equal(blockedPerson(2, s, new Set()), false, 'left, and blocked nowhere');
  s.players[1] = { name: 'Wim', person: 5, connected: true, call: null, blocked: true };
  assert.equal(blockedPerson(2, s, new Set()), false, 'someone else blocked in that seat later');
  assert.equal(blockedPerson(undefined, s, new Set([2])), false);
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
  s.players[2] = { name: 'Ellen', person: 3, connected: true, call: null };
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
