// The player sheet and what it leads to (docs/frontend.md#the-player-sheet),
// for every game: a tap on a name (a seat at the table or in the lobby, a
// line in the chat, a row of Spelers aan tafel) opens it. A person's sheet
// has, in the call, Beeld van … and Geluid van … on this device, then
// Blokkeren (or Opheffen) and Melden…; an AI player's the switch of the AI
// players' chat; one's own the microphone and the camera in the call.
// Also the rules sheet, before a name first reaches other people. Loaded
// at the first tap (panels.openPlayer, panels.openRules).
import { sound } from './sound.js';
import { app, h, toast, avatar, cap, prefs, savePrefs, RULES, rulesURL } from './util.js';
import * as panels from './panels.js';

// The reasons of a report, each [code, label] (the server knows the codes;
// docs/protocol.md#client--server).
export const REASONS = [
  ['grof', 'Grof of beledigend'],
  ['seksueel', 'Seksueel of naakt'],
  ['bedreigend', 'Bedreigend of pesten'],
  ['anders', 'Iets anders'],
];
const TEXT_MAX = 300; // a report's text, as the server cuts it

let reporting = ''; // the name of the person reported, until `reported`

// What the player at seat is in state s, for their sheet and their row:
// "jij", "AI-speler", "vertrokken", "verbinding weg", "belt mee",
// "geblokkeerd", joined by " · "; "aan tafel" for none of these.
export function stateText(s, seat) {
  const p = s?.players[seat];
  if (!p) return '';
  if (p.bot) return 'AI-speler';
  const parts = [];
  if (seat === s.you) parts.push('jij');
  if (p.left) parts.push('vertrokken');
  else if (!p.connected) parts.push('verbinding weg');
  else if (p.call) parts.push('belt mee');
  if (p.blocked) parts.push('geblokkeerd');
  return parts.join(' · ') || 'aan tafel';
}

// Whether this page's player blocked the person p at seat: in the state,
// or just now, before the server's state says so.
const isBlocked = (seat, p) => !!p && (!!p.blocked || panels.blocking.has(panels.writer(seat, p.name)));

// The sheet of the player at seat. from: the chat line's writer ({name,
// bot, ts}) when the sheet comes from a line. A person no longer at that
// seat who sits at another now (they moved in the lobby) gets their sheet
// there; one at none (left, or someone else sits there now) a sheet with
// Melden… alone; an AI player no longer there none. From a line,
// Blokkeren and Melden… send its seat and ts, by which the server finds
// the line's writer (docs/protocol.md#client--server).
export function openPlayer(seat, from = null) {
  const s = app.s;
  if (!s) return;
  let p = s.players[seat];
  if (from?.bot && !p?.bot) return;
  const line = from && !from.bot ? { seat, ts: from.ts || 0 } : null;
  if (line && (!p || p.left || p.bot || p.name !== from.name)) {
    // The one other person of that name; with none, or two of it, the
    // server finds the line's writer by its ts.
    const now = s.players.flatMap((q, k) => (k !== s.you && q && !q.bot && !q.left && q.name === from.name ? [k] : []));
    if (now.length !== 1) {
      departedSheet(line, from.name);
      return;
    }
    seat = now[0];
    p = s.players[seat];
  }
  if (!p) return;
  if (p.left) departedSheet({ seat, ts: 0 }, p.name);
  else if (seat === s.you) ownSheet(s, p);
  else if (p.bot) botSheet(p);
  else personSheet(s, seat, p, line);
}

const GONE = 'Die speler zit daar niet meer.';

// The top of a sheet: the face, the name and what the player is.
function head(p, name, state) {
  return h('div', { class: 'pl-head' }, avatar(p, 'pl-av'),
    h('div', { class: 'pl-who' }, h('b', { class: 'pl-name', text: name }), h('span', { class: 'pl-state', text: cap(state) })));
}

function sheet(title, body, cls = '') {
  return panels.openModal({ id: 'player', title, cls: 'm-sheet m-player ' + cls, body });
}

// A person's sheet shows their name, also when blocked: the table shows
// "Geblokkeerd" in its place, this sheet is opened on purpose. line: the
// chat line it came from ({seat, ts}), or null. At the tap of Blokkeren or
// Melden… the seat must still hold this person, so a sheet left open while
// seats change never blocks or reports someone else.
function personSheet(s, seat, p, line) {
  const name = p.name;
  const still = () => {
    const q = app.s?.players[seat];
    return !!q && !q.bot && !q.left && q.name === name;
  };
  const tap = fn => () => {
    m.close(true);
    if (still()) fn();
    else toast(GONE);
  };
  const blocked = isBlocked(seat, p);
  const call = app.call;
  // Picture and sound on this device, while both are in the call.
  const person = p.call?.person;
  const both = !!call?.inCall() && person != null;
  const body = [head(p, name, stateText(s, seat) + (blocked && !p.blocked ? ' · geblokkeerd' : ''))];
  if (both) {
    body.push(h('section', { class: 'set-group pl-media' },
      panels.toggleRow(`Beeld van ${name}`, '', call.seesPerson(person), on => call.showPerson(person, on)),
      panels.toggleRow(`Geluid van ${name}`, '', call.hearsPerson(person), on => call.hearPerson(person, on)),
      h('p', { class: 'set-note', text: `Alleen op dit toestel, zolang je aan deze tafel zit. ${name} merkt er niets van.` })));
  }
  body.push(h('p', { class: 'pl-note', text: blocked
    ? `Je ziet de berichten van ${name} niet en jullie bellen niet met elkaar.`
    : `Blokkeren: je ziet de berichten van ${name} niet meer en jullie bellen niet meer met elkaar. ${name} krijgt daar geen bericht van.` }));
  body.push(h('div', { class: 'sheet-foot btn-row' },
    h('button', { class: 'btn btn-ghost', type: 'button', onclick: tap(() => block(seat, p, !blocked, line)) }, blocked ? 'Opheffen' : 'Blokkeren'),
    h('button', { class: 'btn btn-danger', type: 'button', onclick: tap(() => openReport(seat, name, line, still)) }, 'Melden…')));
  const m = sheet(name, body);
}

// Someone who wrote in the chat, or whose seat shows them gone, and is no
// longer at the table: they can still be reported (the server keeps the
// last people to leave), by the line ({seat, ts}) or by seat and name.
function departedSheet(line, name) {
  const m = sheet(name, [
    h('div', { class: 'pl-head' }, avatar({ name }, 'pl-av'),
      h('div', { class: 'pl-who' }, h('b', { class: 'pl-name', text: name }), h('span', { class: 'pl-state', text: 'Niet meer aan tafel' }))),
    h('div', { class: 'sheet-foot btn-row' },
      h('button', { class: 'btn btn-danger', type: 'button', onclick: () => { m.close(true); openReport(line.seat, name, line); } }, 'Melden…')),
  ]);
}

function botSheet(p) {
  sheet(p.name, [head(p, p.name, 'AI-speler'), h('section', { class: 'set-group' }, panels.botChatRow())]);
}

// One's own: the microphone and the camera, in the call.
function ownSheet(s, p) {
  const own = app.call?.own();
  sheet('Jij', [head(p, p.name, stateText(s, s.you)),
    own ? h('section', { class: 'set-group' },
      panels.toggleRow('Microfoon', 'De anderen horen je', own.mic, own.setMic),
      panels.toggleRow('Camera', 'Je beeld staat op je plaats aan tafel', own.cam, own.setCam)) : null]);
}

// Sends msg, a block, its end or a report, that waits for the server's
// answer (panels.pending; docs/frontend.md#blocking). Until it comes this
// page hides the lines of the writers keys ("seat:name") and the bubble
// at seat, and p's picture and sound in the call (players[i].call.person)
// are off. The answer, a chat log without the person, releases them once
// it shows: the server leaves the person out from then on, and their
// picture and sound go back to what this device chose, for after
// Opheffen. ok gives the answer's toast. A refusal releases them too,
// and the person shows again.
function sendWaiting(msg, keys, p, seat, ok) {
  const call = app.call;
  const n = p?.call?.person;
  const media = n != null && call ? { heard: call.hearsPerson(n), seen: call.seesPerson(n) } : null;
  for (const k of keys) panels.blocking.add(k);
  if (media) {
    call.hearPerson(n, false);
    call.showPerson(n, false);
  }
  if (keys.length) panels.chatRefresh();
  if (p) panels.hush(seat);
  panels.pending.push({
    keys, ok,
    release() {
      for (const k of keys) if (!panels.pending.some(x => x.keys.includes(k))) panels.blocking.delete(k);
      if (media) {
        call.hearPerson(n, media.heard);
        call.showPerson(n, media.seen);
      }
    },
    sent: app.send(msg),
  });
}

// What a block or report from a chat line adds to its message: the line's
// seat and ts, by which the server finds its writer.
const byLine = line => (line?.ts ? { seat: line.seat, ts: line.ts } : {});

// The keys a block or report hides at once: the person's lines of the
// line's seat and of the seat they hold now.
const hideKeys = (seat, name, line) => [...new Set([panels.writer(line?.seat ?? seat, name), panels.writer(seat, name)])];

// Blokkeren (on) or Opheffen of p at seat, from a chat line or not. A
// block hides the person at once, their lines of the line's seat and of
// the seat they hold now; the toast comes with the server's answer.
function block(seat, p, on, line) {
  sound.play('click');
  const name = p.name;
  sendWaiting({ t: 'block', seat, name, on, ...byLine(line) }, on ? hideKeys(seat, name, line) : [],
    on ? p : null, seat, () => toast(on ? `${name} is geblokkeerd.` : `${name} is niet meer geblokkeerd.`, on ? { sub: 'Opheffen kan via de naam.' } : {}));
}

// The report sheet: why (one of REASONS), what happened (optional) and
// Melden, which also blocks the person (the server does; this page hides
// them at once). still: whether the seat still holds the person, for a
// report from their sheet.
function openReport(seat, name, line = null, still = null) {
  sound.play('click');
  let reason = '';
  const send = h('button', { class: 'btn btn-danger btn-block', type: 'button', disabled: true, onclick: () => {
    sound.play('click');
    m.close(true);
    if (still && !still()) toast(GONE);
    else report(seat, name, reason, text.value.trim().slice(0, TEXT_MAX), line);
  } }, 'Melden');
  const radios = REASONS.map(([code, label]) => h('label', { class: 'rep-reason' },
    h('input', { type: 'radio', name: 'rep-reason', value: code, onchange: () => { reason = code; send.disabled = false; } }),
    h('span', { text: label })));
  const text = h('textarea', { class: 'field rep-text', maxLength: TEXT_MAX, rows: 3, 'aria-label': 'Wat gebeurde er? (niet verplicht)', placeholder: 'Wat gebeurde er? (niet verplicht)' });
  const m = panels.openModal({
    id: 'report', title: `${name} melden`, cls: 'm-sheet m-player m-report', body: [
      h('fieldset', { class: 'rep-reasons' }, h('legend', { text: 'Waarom meld je deze speler?' }), radios),
      text,
      h('p', { class: 'pl-note', text: `${name} wordt ook geblokkeerd.` }),
      h('div', { class: 'sheet-foot' }, send),
    ],
  });
}

// Melden: as a block, the person hidden at once (the server blocks them
// with the report); the toast comes with `reported` (onReported).
function report(seat, name, reason, text, line) {
  reporting = name;
  const p = app.s?.players[seat];
  sendWaiting({ t: 'report', seat, name, reason, text, ...byLine(line) }, hideKeys(seat, name, line),
    p && !p.bot && !p.left && p.name === name ? p : null, seat, () => {});
}

// The server took the report.
export function onReported() {
  const name = reporting;
  reporting = '';
  toast('De melding is ontvangen.', { sub: name ? `Je ziet en hoort ${name} niet meer.` : '', ms: 5000 });
}

// The rules of the table, as the rules sheet says them.
export const RULE_LINES = [
  'Een tafel vind je alleen met de code: speel met mensen die je kent.',
  'Grof, kwetsend of seksueel gedrag, in woord of beeld, hoort hier niet: wie dat doet, wordt geweerd.',
  'Last van iemand? Tik op de naam: Blokkeren of Melden.',
];

const rulesLink = () => h('a', { class: 'rules-link', href: rulesURL(), target: '_blank', rel: 'noopener noreferrer', text: 'Tafelregels lezen' });

// The rules sheet (docs/frontend.md#the-rules-sheet): the first time on
// this device that a name would reach other people (a table for friends,
// Meedoen, an invite link), the name field (name in it) with the rules of
// the table. Akkoord with a name keeps that this device accepted the rules
// (kj.prefs rules) and gives go the name; Terug, Escape and back leave it.
export function openRules(name, go) {
  const field = h('input', {
    id: 'rules-name', class: 'field field-name', type: 'text', maxLength: 20, value: name, placeholder: 'Hoe heet je?',
    autocomplete: 'nickname', autocapitalize: 'words', spellcheck: false, enterKeyHint: 'done',
  });
  const ask = h('p', { class: 'rules-ask', role: 'status' });
  const accept = () => {
    const v = field.value.replace(/\s+/g, ' ').trim().slice(0, 20);
    if (!v) {
      ask.textContent = 'Vul je naam in, dan weten de anderen aan tafel wie je bent.';
      field.focus();
      return;
    }
    sound.play('click');
    prefs.rules = RULES;
    savePrefs();
    m.close(true);
    go(v);
  };
  field.addEventListener('input', () => { ask.textContent = ''; });
  field.addEventListener('keydown', e => {
    if (e.key !== 'Enter' || e.isComposing) return;
    e.preventDefault();
    accept();
  });
  const m = panels.openModal({
    id: 'rules', title: 'Met anderen aan tafel', cls: 'm-sheet m-rules', body: [
      h('label', { class: 'rules-lbl', for: 'rules-name', text: 'Je naam aan tafel' }), field, ask,
      h('ul', { class: 'rules-list' }, RULE_LINES.map(t => h('li', { text: t }))),
      h('div', { class: 'sheet-foot' }, rulesLink(),
        h('div', { class: 'btn-row' },
          h('button', { class: 'btn btn-ghost', type: 'button', onclick: () => m.close() }, 'Terug'),
          h('button', { class: 'btn btn-go', type: 'button', id: 'btn-rules', onclick: accept }, 'Akkoord'))),
    ],
  });
  // A keyboard user types the name at once; on a touch screen the keyboard
  // would come up over the rules.
  if (!name && matchMedia('(pointer: fine)').matches) setTimeout(() => field.focus(), 60);
}

// Spelers aan tafel (the ⋯ menu, the chat's head): who sits at the table, oneself first,
// each with what they are and a tap to their sheet, and the link to the
// rules of the table under them.
export function openPeople() {
  const s = app.s;
  if (!s) return;
  const order = s.players.map((p, seat) => seat).filter(seat => s.players[seat]).sort((a, b) => (b === s.you) - (a === s.you));
  // A row's sheet takes the list's place: the list would not follow a block.
  const m = panels.openModal({
    id: 'people', title: 'Spelers aan tafel', cls: 'm-sheet m-people', body: [h('div', { class: 'pl-list' }, order.map(seat => {
      const p = s.players[seat];
      const state = stateText(s, seat) + (isBlocked(seat, p) && !p.blocked ? ' · geblokkeerd' : '');
      return h('button', { class: 'pl-row', type: 'button', onclick: () => { m.close(true); openPlayer(seat); } },
        avatar(p, 'pl-av'), h('span', { class: 'pl-who' }, h('b', { class: 'pl-name', text: p.name }), h('small', { class: 'pl-state', text: cap(state) })));
    })), h('p', { class: 'pl-foot' }, rulesLink())],
  });
}
