// The admin page's pure helpers, without the DOM (admin/test/fmt.test.mjs):
// numbers and times in Dutch, days in Amsterdam, the periods, the state
// in the URL's fragment, the chart's scale and cards as text.

const TZ = 'Europe/Amsterdam';
const NUM = new Intl.NumberFormat('nl-NL');
export const MONTHS = ['jan', 'feb', 'mrt', 'apr', 'mei', 'jun', 'jul', 'aug', 'sep', 'okt', 'nov', 'dec'];

const two = v => String(v).padStart(2, '0');

// 1.234
export const num = n => NUM.format(n);

// "44%" of part in whole; "–" without a whole.
export const pct = (part, whole) => (whole ? `${Math.round((100 * part) / whole)}%` : '–');

// 9:05, 1:02:10; "–" for none.
export function duration(secs) {
  if (!(secs >= 0)) return '–';
  const s = Math.round(secs);
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60;
  return h ? `${h}:${two(m)}:${two(s % 60)}` : `${m}:${two(s % 60)}`;
}

const PARTS = new Intl.DateTimeFormat('en-GB', {
  timeZone: TZ, year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', hourCycle: 'h23',
});

// The Amsterdam clock at instant t (ms or a Date): {y, m (1–12), d, H, M}.
export function wall(t) {
  const o = {};
  for (const p of PARTS.formatToParts(t)) o[p.type] = Number(p.value);
  return { y: o.year, m: o.month, d: o.day, H: o.hour, M: o.minute };
}

// The instant Amsterdam's day y-m-d starts; m and d may run over, as in
// Date.UTC.
export function midnight(y, m, d) {
  const day = Date.UTC(y, m - 1, d);
  let t = day;
  for (let i = 0; i < 2; i++) {
    const w = wall(t);
    t = day - (Date.UTC(w.y, w.m - 1, w.d, w.H, w.M) - t);
  }
  return t;
}

// "29 nov 13:58" in Amsterdam.
export const dateTime = t => { const w = wall(t); return `${w.d} ${MONTHS[w.m - 1]} ${w.H}:${two(w.M)}`; };
// "29 nov 2026" in Amsterdam.
export const dateLong = t => { const w = wall(t); return `${w.d} ${MONTHS[w.m - 1]} ${w.y}`; };

// The periods of the filter bar; a month is "2026-11".
export const PERIODS = [['vandaag', 'vandaag'], ['7d', '7 d'], ['30d', '30 d'], ['12m', '12 mnd']];

// The months the filter bar offers, newest first: the twelve up to now's.
export function recentMonths(now = Date.now()) {
  const w = wall(now);
  return Array.from({ length: 12 }, (_, i) => {
    const d = new Date(Date.UTC(w.y, w.m - 1 - i, 1));
    return [`${d.getUTCFullYear()}-${two(d.getUTCMonth() + 1)}`, `${MONTHS[d.getUTCMonth()]} ${d.getUTCFullYear()}`];
  });
}

// Period p as instants [from, to) and the bars' unit: today by the hour,
// days, twelve months by the month, or a month "2026-11" by the day; an
// unknown p is 30 days. Every day is Amsterdam's.
export function periodRange(p, now = Date.now()) {
  const w = wall(now), m = /^(\d{4})-(\d{2})$/.exec(p);
  if (p === 'vandaag') return { from: midnight(w.y, w.m, w.d), to: midnight(w.y, w.m, w.d + 1), unit: 'hour' };
  if (p === '7d') return { from: midnight(w.y, w.m, w.d - 6), to: midnight(w.y, w.m, w.d + 1), unit: 'day' };
  if (p === '12m') return { from: midnight(w.y, w.m - 11, 1), to: midnight(w.y, w.m + 1, 1), unit: 'month' };
  if (m) return { from: midnight(+m[1], +m[2], 1), to: midnight(+m[1], +m[2] + 1, 1), unit: 'day' };
  return { from: midnight(w.y, w.m, w.d - 29), to: midnight(w.y, w.m, w.d + 1), unit: 'day' };
}

// The bucket of instant t: its Amsterdam day ("2026-10-25") or month
// ("2026-10"), or its hour, as UTC's ("2026-10-25T00"), since the
// Amsterdam clock shows 2:00 twice on the day summer time ends.
export function bucketOf(t, unit) {
  if (unit === 'hour') return new Date(t).toISOString().slice(0, 13);
  const w = wall(t), month = `${w.y}-${two(w.m)}`;
  return unit === 'month' ? month : `${month}-${two(w.d)}`;
}

// Period p in words, after a name: "vandaag", "in de laatste 30 dagen",
// "in nov 2026".
export function periodWords(p) {
  const m = /^(\d{4})-(\d{2})$/.exec(p);
  if (m) return `in ${MONTHS[+m[2] - 1]} ${m[1]}`;
  return { vandaag: 'vandaag', '7d': 'in de laatste 7 dagen', '12m': 'in de laatste 12 maanden' }[p] || 'in de laatste 30 dagen';
}

// The buckets of range r, in order: {key, label}.
export function buckets(r) {
  const out = [];
  const step = { hour: () => 3600e3, day: t => { const w = wall(t); return midnight(w.y, w.m, w.d + 1) - t; },
    month: t => { const w = wall(t); return midnight(w.y, w.m + 1, 1) - t; } }[r.unit];
  for (let t = r.from; t < r.to; t += step(t)) {
    const w = wall(t);
    out.push({ key: bucketOf(t, r.unit), label: r.unit === 'hour' ? `${w.H}:00` : r.unit === 'month' ? `${MONTHS[w.m - 1]} ${w.y}` : `${w.d} ${MONTHS[w.m - 1]}` });
  }
  return out;
}

// The bars of range r from the server's counts per UTC hour
// ({"2026-11-29T13": [finished, abandoned, open]}): per bucket its
// label and three counts.
export function bars(r, hours) {
  const list = buckets(r), at = new Map(list.map((b, i) => [b.key, i]));
  const out = list.map(b => ({ label: b.label, vals: [0, 0, 0] }));
  for (const [h, vals] of Object.entries(hours || {})) {
    const i = at.get(bucketOf(Date.parse(`${h}:00:00Z`), r.unit));
    if (i !== undefined) vals.forEach((v, k) => { out[i].vals[k] += v; });
  }
  return out;
}

// The chart's scale for counts up to max: the step of its grid lines (1,
// 2 or 5 times a power of ten, at most four steps; as gridStep in
// platform/web/js/chart.js) and the top.
export function scale(max) {
  const m = Math.max(1, max);
  for (let p = 1; ; p *= 10) {
    for (const step of [p, 2 * p, 5 * p]) if (m / step <= 4) return { step, top: Math.ceil(m / step) * step };
  }
}

// The page's state, from and to the URL's fragment:
// "#partij/klaverjas/3f9c?spel=klaverjas&p=2026-11&q=Anna". The screen
// and its arguments, the game ('' for every one), the period and a
// search. The fragment never leaves the browser, so a search may be kept
// there; the defaults are left out.
export function parseHash(hash) {
  const [path, query = ''] = hash.replace(/^#/, '').split('?');
  const [screen, ...args] = path.split('/').map(s => { try { return decodeURIComponent(s); } catch { return ''; } });
  const q = new URLSearchParams(query);
  return { screen: screen || 'overzicht', args, spel: q.get('spel') || '', p: q.get('p') || '30d', q: q.get('q') || '' };
}

export function formatHash(s) {
  const q = new URLSearchParams();
  if (s.spel) q.set('spel', s.spel);
  if (s.p && s.p !== '30d') q.set('p', s.p);
  if (s.q) q.set('q', s.q);
  const path = [s.screen || 'overzicht', ...(s.args || [])].map(encodeURIComponent).join('/');
  return `#${path}${q.size ? `?${q}` : ''}`;
}

// An object's values as [key, text], a nested object's under "key.sub",
// as the server counts the options.
export function flat(obj, prefix = '') {
  return Object.entries(obj).flatMap(([k, v]) => (v && typeof v === 'object' && !Array.isArray(v)
    ? flat(v, `${prefix}${k}.`) : [[prefix + k, typeof v === 'string' ? v : JSON.stringify(v)]]));
}

// Cards as the games show them: the suit's glyph, kept as text (U+FE0E)
// so that iOS draws no emoji, and the rank letter of the Dutch cards
// (as RANKS in platform/web/js/cards.js).
const SUITS = { C: '♣', D: '♦', H: '♥', S: '♠' };
const RANKS = { T: '10', J: 'B', Q: 'V', K: 'H' };
const CARD = /(10|[2-9TJQKA])([CDHS])/g;
const CARDS = /^(?:(?:10|[2-9TJQKA])[CDHS])+$/;
const glyph = s => `${SUITS[s]}︎`;

// "7SAS9H" → "♠7 ♠A ♥9"; null for what is not only cards.
export function cardText(s) {
  if (typeof s !== 'string' || !CARDS.test(s)) return null;
  return [...s.matchAll(CARD)].map(([, r, u]) => glyph(u) + (RANKS[r] || r)).join(' ');
}

// A hand's decisions, "0tH 1AS 2dJS7H", with their cards and suits as
// glyphs: "0t♥ 1♠A 2d♠B ♥7". A token keeps its seat and its letter.
export function actsText(s) {
  return s.split(' ').map(tok => {
    const m = /^(\d)([a-z]?)(.*)$/.exec(tok);
    if (!m) return tok;
    const cards = cardText(m[3]);
    if (cards) return `${m[1]}${m[2]}${m[2] ? ' ' : ''}${cards}`;
    return m[2] === 't' && SUITS[m[3]] ? `${m[1]}t${glyph(m[3])}` : tok;
  }).join(' ');
}

// The keys whose values are clearly cards or a suit.
const CARD_KEYS = new Set(['cards', 'talon', 'discards', 'card', 'turned', 'trump']);

// A record's value as short text: cards and suits under the keys that
// hold them as glyphs, other text as it is, the rest as JSON cut at max.
export function valueText(key, v, max = 80) {
  let out;
  if (key === 'acts' && typeof v === 'string') out = actsText(v);
  else if (CARD_KEYS.has(key) && typeof v === 'string') out = cardText(v) ?? (SUITS[v] ? glyph(v) : v);
  else if (CARD_KEYS.has(key) && Array.isArray(v) && v.every(x => typeof x === 'string')) out = v.map(x => cardText(x) ?? (x || '–')).join(' | ');
  else out = typeof v === 'string' ? v : JSON.stringify(v);
  return out.length > max ? `${out.slice(0, max - 1)}…` : out;
}
