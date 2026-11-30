// Partij (docs/admin.md#partij): one match, its players with their full
// address and device, its options, seed and outcome, then every record
// as a timeline, and the lines as written.
import { gameArt, icon } from '../art.js';
import { clock, dateLong, duration, flat, num, roundWord, shortVersion, title, valueText } from '../fmt.js';
import { card, h, table } from '../ui.js';

export async function render(ctx) {
  const [game = '', id = ''] = ctx.state.args;
  const d = await ctx.api(`/api/match/${encodeURIComponent(game)}/${encodeURIComponent(id)}`);
  const hue = ctx.hue[d.game] || 'slate';
  const recs = d.lines.map(l => { try { return JSON.parse(l); } catch { return { t: '?' }; } });
  const m = recs.find(r => r.t === 'match') || {};
  const end = recs.find(r => r.t === 'end'), close = recs.find(r => r.t === 'close');
  const t0 = Date.parse(m.at || recs[0].at);
  const outcome = end ? `uitgespeeld, ${(end.total || []).join('–')}, ${winners(end, m.players || [], d.players)}`
    : close ? `verlaten in ${roundWord(d.game)} ${close.hand} (${close.reason})` : 'afgebroken of bezig: geen einde in het logboek';
  const last = end || [...recs].reverse().find(r => !['close', 'feedback', 'review'].includes(r.t));
  const facts = [['Begin', `${dateLong(t0)}, ${clock(t0)}`], ['Duur', duration((Date.parse(last?.at) - t0) / 1000)],
    ['Afloop', outcome], ['Versie', shortVersion(m.version) || '–'], ['Seed', m.seed ?? '–'], ['Partij', d.id]];
  const raw = h('pre', { hidden: true });
  raw.textContent = d.lines.join('\n');
  const toggle = h('button', { type: 'button', class: 'toggle', 'aria-pressed': 'false', text: 'Ruwe regels', onclick: () => {
    raw.hidden = !raw.hidden;
    toggle.setAttribute('aria-pressed', !raw.hidden);
  } });
  return h('div', {},
    h('p', {}, h('a', { class: 'btn soft small', href: ctx.link({ screen: 'partijen', args: [] }) }, icon('back', 'arr'), 'Partijen')),
    h('div', { class: `head h-${hue}` }, h('div', { class: 'game-top' }, gameArt(d.game, hue),
      h('div', {}, h('h1', { text: `${title(d.game)}, tafel ${m.room || '–'}` }), h('p', { text: outcome })))),
    h('div', { class: 'grid' },
      card(12, null, {}, h('dl', { class: 'facts' }, facts.map(([k, v]) => h('div', {}, h('dt', { text: k }), h('dd', { text: String(v) }))))),
      card(12, 'Spelers', { sub: 'Met het volledige adres en apparaat; alleen hier te zien.' },
        table([{ label: 'Plaats', n: true }, { label: 'Naam' }, { label: 'Soort' }, { label: 'Adres' }, { label: 'Apparaat' }, { label: 'Vanaf' }],
          d.players.map(p => [String(p.seat), p.bot === STAND_IN ? 'Invaller' : p.name || (p.bot ? title(p.bot) : '–'),
            p.bot ? ['AI', p.level, p.bot === STAND_IN && p.name ? `voor ${p.name}` : ''].filter(Boolean).join(', ') : 'mens', p.ip || '',
            p.device ? h('details', {}, h('summary', { text: p.family }), h('code', { text: p.device })) : '',
            p.hand ? `${roundWord(d.game)} ${p.hand}` : 'begin']))),
      card(12, 'Opties', {}, h('div', { class: 'opts' }, [...flat(m.opts || {}), ...Object.entries(m).filter(([k, v]) => !KNOWN.has(k) && typeof v !== 'object')]
        .map(([k, v]) => h('span', { class: 'tag', text: `${k}=${v}` })))),
      card(12, 'Tijdlijn', { tools: [toggle], sub: d.cut ? `De eerste ${num(d.lines.length)} regels van deze partij; tik er een aan voor alle velden.`
        : 'Elk record van de partij; tik er een aan voor alle velden.' }, raw,
        h('ol', { class: `timeline h-${hue}` }, recs.map(r => h('li', {}, h('details', {},
          h('summary', {}, h('span', { class: 'n', text: `+${duration((Date.parse(r.at) - t0) / 1000)}` }), h('b', { text: r.t }),
            h('span', { text: brief(r, d) })),
          h('pre', { text: JSON.stringify(r, null, 2) }))))))));
}

// Who won: the names at the winning seats at the end (each seat plays
// for its own total, or with four seats and two totals in pairs, seat %
// 2), or gelijkspel for a shared top (docs/admin.md#the-data).
function winners(end, seated, changes) {
  const total = end.total || [];
  if (end.winner < 0) return 'gelijkspel';
  const atEnd = new Map();
  for (const p of changes) atEnd.set(p.seat, p);
  const n = seated.length;
  const of = s => (total.length === n ? s : total.length === 2 && n === 4 ? s % 2 : -1);
  const names = [...atEnd.values()].filter(p => of(p.seat) === end.winner).map(who);
  return names.length ? `gewonnen door ${names.join(' en ')}` : `winnaar ${end.winner}`;
}

// The fields of the table's match record; the others are a game's own.
const KNOWN = new Set(['t', 'match', 'room', 'at', 'version', 'game', 'seed', 'opts', 'players']);

// A record's fields in short: its scalar values and cards (glyphs), not
// what nests, which the record shows opened; the match record without what
// the page shows above it. Klaverjas's hand and toepen's round lead with
// their outcome: "gehaald 124–58", "gewonnen door Anna, inzet 2".
function brief(r, d) {
  const skip = r.t === 'match' ? KNOWN : new Set(['t', 'match', 'at']);
  const res = r.result && typeof r.result === 'object' ? r.result : null;
  const parts = [];
  if (d.game === 'klaverjas' && r.t === 'hand' && Array.isArray(res?.score)) {
    parts.push(`${res.pit ? 'pit' : res.nat ? 'nat' : 'gehaald'} ${res.score.join('–')}`);
  }
  if (d.game === 'toepen' && r.t === 'round' && res?.winner >= 0) {
    parts.push(`gewonnen door ${holder(d.players, res.winner, r.hand || 0)}${res.stake ? `, inzet ${res.stake}` : ''}`);
  }
  for (const [k, v] of Object.entries(r)) {
    if (skip.has(k) || (v && typeof v === 'object' && !(Array.isArray(v) && v.every(x => x === null || typeof x !== 'object')))) continue;
    parts.push(`${k} ${valueText(k, v)}`);
  }
  const text = parts.join(' · ');
  return text.length > 240 ? `${text.slice(0, 239)}…` : text;
}

// Who held seat in round hand: the last of players (the match record's,
// then the seat records', each from its round) for that seat by then.
function holder(players, seat, hand) {
  const p = players.filter(x => x.seat === seat && (x.hand || 0) <= hand).at(-1);
  return p ? who(p) : `plaats ${seat}`;
}

// The bot of a seat record that an AI plays for an absent person, who
// keeps the seat (docs/admin.md#the-data).
const STAND_IN = 'invaller';

// A player's name in a sentence: an AI by the name the log gives it ("Opa
// Dirk (AI)"), a stand-in by the person it plays for.
const who = p => (p.bot && p.bot !== STAND_IN ? p.name || `${title(p.bot)} (AI)` : p.name || '–');
