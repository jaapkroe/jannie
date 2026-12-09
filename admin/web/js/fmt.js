// The admin page's pure helpers, without the DOM (admin/test/fmt.test.mjs):
// numbers, sizes and times in Dutch, versions, days in Amsterdam, the periods and
// the one before, the charts' buckets and scales, the state in the URL's
// fragment, the games' colours, and cards as text.

const TZ = 'Europe/Amsterdam';
const NUM = new Intl.NumberFormat('nl-NL');
const DEC = new Intl.NumberFormat('nl-NL', { maximumFractionDigits: 1 });
export const MONTHS = ['jan', 'feb', 'mrt', 'apr', 'mei', 'jun', 'jul', 'aug', 'sep', 'okt', 'nov', 'dec'];
const MONTH_NAMES = ['januari', 'februari', 'maart', 'april', 'mei', 'juni', 'juli', 'augustus', 'september', 'oktober',
  'november', 'december'];

const two = v => String(v).padStart(2, '0');

// 1.234
export const num = n => NUM.format(n);

// A version with every commit cut to its first 7 characters, as git
// shortens them: "5b5dc66" for a commit of 40, "5b5dc66.da4fba9" for a game
// of the overlay (both commits); the rest ("-dirty", "dev") as it is.
export const shortVersion = v => String(v ?? '').replace(/\b([0-9a-f]{7})[0-9a-f]+\b/g, '$1');

// "44%" of part in whole; "–" without a whole.
export const pct = (part, whole) => (whole ? `${Math.round((100 * part) / whole)}%` : '–');

// 9:05, 1:02:10; "–" for none.
export function duration(secs) {
  if (!(secs >= 0)) return '–';
  const s = Math.round(secs);
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60;
  return h ? `${h}:${two(m)}:${two(s % 60)}` : `${m}:${two(s % 60)}`;
}

// "24 min", "1 u 5 min"; "–" for none.
export function minutes(secs) {
  if (!(secs >= 0)) return '–';
  const m = Math.round(secs / 60);
  return m >= 60 ? `${Math.floor(m / 60)} u ${m % 60} min` : `${m} min`;
}

// "13 dagen", "5 uur", "12 min": how long since a start, in its largest unit.
export function uptime(secs) {
  if (!(secs >= 0)) return '–';
  const d = Math.floor(secs / 86400), h = Math.floor(secs / 3600), m = Math.floor(secs / 60);
  if (d >= 2) return `${d} dagen`;
  if (h >= 2) return `${h} uur`;
  return `${m} min`;
}

// "512 kB", "15,6 MB", "8,6 TB": bytes in powers of 1000.
export function bytes(n) {
  const units = ['B', 'kB', 'MB', 'GB', 'TB', 'PB'];
  let i = 0;
  while (n >= 1000 && i < units.length - 1) { n /= 1000; i++; }
  return `${i ? DEC.format(n >= 100 ? Math.round(n) : n) : n} ${units[i]}`;
}

// 0,5
export const decimal = n => DEC.format(n);

const PARTS = new Intl.DateTimeFormat('en-GB', {
  timeZone: TZ, year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: 'numeric', hourCycle: 'h23',
});

// The Amsterdam clock at instant t (ms or a Date): {y, m (1–12), d, H, M}.
export function wall(t) {
  const o = {};
  for (const p of PARTS.formatToParts(t)) o[p.type] = Number(p.value);
  return { y: o.year, m: o.month, d: o.day, H: o.hour, M: o.minute };
}

// The instant Amsterdam's clock shows H:M on day y-m-d; m and d may run
// over, as in Date.UTC.
export function instant(y, m, d, H = 0, M = 0) {
  const want = Date.UTC(y, m - 1, d, H, M);
  let t = want;
  for (let i = 0; i < 2; i++) {
    const w = wall(t);
    t = want - (Date.UTC(w.y, w.m - 1, w.d, w.H, w.M) - t);
  }
  return t;
}

// The instant Amsterdam's day y-m-d starts.
export const midnight = (y, m, d) => instant(y, m, d);

// "29 nov 13:58" in Amsterdam.
export const dateTime = t => { const w = wall(t); return `${w.d} ${MONTHS[w.m - 1]} ${w.H}:${two(w.M)}`; };
// "29 nov 2026" in Amsterdam.
export const dateLong = t => { const w = wall(t); return `${w.d} ${MONTHS[w.m - 1]} ${w.y}`; };
// "29 nov" in Amsterdam.
export const dateShort = t => { const w = wall(t); return `${w.d} ${MONTHS[w.m - 1]}`; };
// "13:58" in Amsterdam.
export const clock = t => { const w = wall(t); return `${w.H}:${two(w.M)}`; };

// "13:58" today, else "28 nov 13:58", as seen at now.
export function when(t, now = Date.now()) {
  const a = wall(t), b = wall(now);
  return a.y === b.y && a.m === b.m && a.d === b.d ? clock(t) : dateTime(t);
}

// The period buttons; a period is one of their keys, a month "2026-11"
// (the Klassement's), or a span of days "2026-11-01..2026-11-14".
export const PERIODS = [['vandaag', 'Vandaag'], ['7d', '7 dagen'], ['30d', '30 dagen'], ['12m', '12 maanden'], ['alles', 'Alles'],
  ['aangepast', 'Aangepast']];
const MONTH = /^(\d{4})-(\d{2})$/;
const SPAN = /^(\d{4})-(\d{2})-(\d{2})\.\.(\d{4})-(\d{2})-(\d{2})$/;

// The month of now, "2026-11", in Amsterdam.
export const thisMonth = (now = Date.now()) => { const w = wall(now); return `${w.y}-${two(w.m)}`; };

// Month "2026-11" moved by n months: "2026-12", "2027-01".
export function monthStep(month, n) {
  const [, y, m] = MONTH.exec(month);
  const d = new Date(Date.UTC(+y, +m - 1 + n, 1));
  return `${d.getUTCFullYear()}-${two(d.getUTCMonth() + 1)}`;
}

// "november 2026"
export const monthName = month => { const [, y, m] = MONTH.exec(month); return `${MONTH_NAMES[+m - 1]} ${y}`; };

// The kind of period p for its button: a key of PERIODS, or 'maand'.
export function periodKind(p) {
  if (MONTH.test(p)) return 'maand';
  if (SPAN.test(p)) return 'aangepast';
  return PERIODS.some(([k]) => k === p) && p !== 'aangepast' ? p : '30d';
}

// The days of a span "2026-11-01..2026-11-14", or of now's last 7 days.
export function spanDays(p, now = Date.now()) {
  const m = SPAN.exec(p);
  if (m) return [`${m[1]}-${m[2]}-${m[3]}`, `${m[4]}-${m[5]}-${m[6]}`];
  const w = wall(now), a = wall(midnight(w.y, w.m, w.d - 6) + 3600e3);
  return [`${a.y}-${two(a.m)}-${two(a.d)}`, `${w.y}-${two(w.m)}-${two(w.d)}`];
}

// Period p as instants [from, to), Amsterdam's days; null bounds for
// Alles. An unknown p is 30 days.
export function periodRange(p, now = Date.now()) {
  const w = wall(now), month = MONTH.exec(p), span = SPAN.exec(p);
  if (month) return { from: midnight(+month[1], +month[2], 1), to: midnight(+month[1], +month[2] + 1, 1) };
  if (span) {
    const [a, b] = spanDays(p).sort().map(s => s.split('-').map(Number));
    return { from: midnight(...a), to: midnight(b[0], b[1], b[2] + 1) };
  }
  const tomorrow = midnight(w.y, w.m, w.d + 1);
  switch (p) {
    case 'vandaag': return { from: midnight(w.y, w.m, w.d), to: tomorrow };
    case '7d': return { from: midnight(w.y, w.m, w.d - 6), to: tomorrow };
    case '12m': return { from: midnight(w.y, w.m - 11, 1), to: midnight(w.y, w.m + 1, 1) };
    case 'alles': return { from: null, to: null };
    default: return { from: midnight(w.y, w.m, w.d - 29), to: tomorrow };
  }
}

// The period before p of its length, for the comparisons: yesterday, the
// days or months before, the month before; null for Alles. A period that
// runs to now (Vandaag, 7 dagen, 30 dagen, 12 maanden, this month) is
// set against the one before up to the same moment, its span moved back
// by its length: today until 9:41 against yesterday until 9:41. A span of
// days (Aangepast) and a month gone by keep the whole period before.
export function previousRange(p, now = Date.now()) {
  const r = periodRange(p, now);
  if (r.from == null) return null;
  const a = wall(r.from + 3600e3), month = MONTH.exec(p);
  const [days, months] = month ? [0, 1] : p === '12m' ? [0, 12] : [Math.round((r.to - r.from) / 864e5), 0];
  const prev = { from: midnight(a.y, a.m - months, a.d - days), to: r.from };
  if (SPAN.test(p) || now >= r.to) return prev;
  const w = wall(now);
  return { from: prev.from, to: Math.min(prev.to, instant(w.y, w.m - months, w.d - days, w.H, w.M) + (now % 60e3)) };
}

// Period p in words, after a count: "vandaag", "in de laatste 7 dagen",
// "in november 2026", "van 1 nov tot en met 14 nov 2026", "in alle
// logboeken".
export function periodWords(p) {
  const month = MONTH.exec(p), span = SPAN.exec(p);
  if (month) return `in ${monthName(p)}`;
  if (span) {
    const [a, b] = spanDays(p).sort();
    const day = (s, year) => { const [y, m, d] = s.split('-'); return `${+d} ${MONTHS[+m - 1]}${year ? ` ${y}` : ''}`; };
    return `van ${day(a, a.slice(0, 4) !== b.slice(0, 4))} tot en met ${day(b, true)}`;
  }
  return { vandaag: 'vandaag', '7d': 'in de laatste 7 dagen', '12m': 'in de laatste 12 maanden', alles: 'in alle logboeken' }[p]
    || 'in de laatste 30 dagen';
}

// What the comparisons compare with (previousRange): "gisteren tot
// 9:41", "de 7 dagen ervoor, tot hetzelfde moment", "oktober 2026"; null
// for Alles.
export function previousWords(p, now = Date.now()) {
  if (p === 'alles') return null;
  const r = periodRange(p, now), open = !SPAN.test(p) && now < r.to;
  const upTo = open ? ', tot hetzelfde moment' : '';
  if (MONTH.test(p)) return monthName(monthStep(p, -1)) + upTo;
  if (p === 'vandaag') return `gisteren tot ${clock(now)}`;
  if (p === '12m') return `de 12 maanden ervoor${upTo}`;
  const days = Math.round((r.to - r.from) / 864e5);
  return (days === 1 ? 'de dag ervoor' : `de ${days} dagen ervoor`) + upTo;
}

// The change of value against before: up, down or level, and its text,
// "+12%", "−3 pt" (kind 'pt', for shares in percent), "nieuw"; null when
// there is nothing to compare.
export function delta(value, before, kind = '%') {
  if (before == null || value == null || Number.isNaN(value) || Number.isNaN(before)) return null;
  const sign = d => (d > 0 ? '+' : d < 0 ? '−' : '±');
  if (kind === 'pt') {
    const d = Math.round(value - before);
    return { dir: Math.sign(d), text: `${sign(d)}${Math.abs(d)} pt` };
  }
  if (!before) return value ? { dir: 1, text: 'nieuw' } : { dir: 0, text: '±0%' };
  const d = Math.round((100 * (value - before)) / before);
  return { dir: Math.sign(d), text: `${sign(d)}${num(Math.abs(d))}%` };
}

// The unit of a chart over [from, to): hours for a day or two, days up to
// 45 days (a month and a half reads as days), weeks beyond.
export function unitFor(from, to) {
  const days = (to - from) / 864e5;
  return days <= 2.05 ? 'hour' : days <= 45.05 ? 'day' : 'week';
}

// The Monday Amsterdam's week of instant t starts on, as y, m, d.
function monday(t) {
  const w = wall(t), dow = new Date(Date.UTC(w.y, w.m - 1, w.d)).getUTCDay();
  const d = new Date(Date.UTC(w.y, w.m - 1, w.d - ((dow + 6) % 7)));
  return [d.getUTCFullYear(), d.getUTCMonth() + 1, d.getUTCDate()];
}

// The bucket of instant t: its Amsterdam day ("2026-10-25"), the day its
// week starts on, a Monday, or its hour as UTC's ("2026-10-25T00"), since
// Amsterdam's clock shows 2:00 twice on the day summer time ends.
export function bucketOf(t, unit) {
  if (unit === 'hour') return new Date(t).toISOString().slice(0, 13);
  const [y, m, d] = unit === 'week' ? monday(t) : (w => [w.y, w.m, w.d])(wall(t));
  return `${y}-${two(m)}-${two(d)}`;
}

// The buckets of [from, to) in unit, in order: {key, start, label}, the
// first week from its Monday.
export function buckets(from, to, unit) {
  const out = [];
  let t = unit === 'week' ? midnight(...monday(from)) : from;
  while (t < to) {
    const w = wall(t), next = unit === 'hour' ? t + 3600e3 : unit === 'day' ? midnight(w.y, w.m, w.d + 1) : midnight(w.y, w.m, w.d + 7);
    out.push({ key: bucketOf(t, unit), start: t, end: next,
      label: unit === 'hour' ? `${w.H}:00` : `${w.d} ${MONTHS[w.m - 1]}` });
    t = next;
  }
  return out;
}

// The series of a chart: per game its counts in each bucket of list, from
// the server's matches per UTC hour ({"2026-11-29T13": 2}).
export function series(list, unit, hours) {
  const at = new Map(list.map((b, i) => [b.key, i]));
  const out = list.map(() => 0);
  for (const [h, n] of Object.entries(hours || {})) {
    const i = at.get(bucketOf(Date.parse(`${h}:00:00Z`), unit));
    if (i !== undefined) out[i] += n;
  }
  return out;
}

// The span of the server's hours ({"2026-11-29T13": 2}, of every game):
// [from, to) of their Amsterdam days, for Alles; null for none.
export function hoursSpan(hourMaps) {
  let lo = Infinity, hi = -Infinity;
  for (const hours of hourMaps) {
    for (const h of Object.keys(hours || {})) {
      const t = Date.parse(`${h}:00:00Z`);
      lo = Math.min(lo, t);
      hi = Math.max(hi, t);
    }
  }
  if (lo > hi) return null;
  const a = wall(lo), b = wall(hi);
  return { from: midnight(a.y, a.m, a.d), to: midnight(b.y, b.m, b.d + 1) };
}

// An axis's scale for values up to max: the step of its grid lines (1, 2
// or 5 times a power of ten, at most four steps; as gridStep in
// platform/web/js/chart.js) and the top.
export function scale(max) {
  const m = Math.max(1, max);
  for (let p = 1; ; p *= 10) {
    for (const step of [p, 2 * p, 5 * p]) if (m / step <= 4) return { step, top: Math.ceil(m / step) * step };
  }
}

// A donut's slices: the counts largest first, at most max of them, each at
// least minShare of the whole; the rest, with any of label overig, as one
// overig at the end.
export function slices(counts, { max = 5, minShare = 0.04 } = {}) {
  const all = Object.entries(counts || {}).filter(([, n]) => n > 0);
  const total = all.reduce((t, [, n]) => t + n, 0);
  const named = all.filter(([k]) => k !== 'overig').sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1));
  const keep = named.filter(([, n], i) => i < max && n >= minShare * total);
  const rest = total - keep.reduce((t, [, n]) => t + n, 0);
  return [...keep.map(([label, value]) => ({ label, value })), ...(rest ? [{ label: 'overig', value: rest }] : [])];
}

// The games' colours: the three games each their own, a fourth game
// butter and any later one slate, in the order of all, every game's
// list, so that a filter never changes a game's colour.
const HUES = { klaverjas: 'mint', toepen: 'peach', bridge: 'peri' };
export function hues(all) {
  const out = {};
  let other = 0;
  for (const g of all) out[g] = HUES[g] || (other++ ? 'slate' : 'butter');
  return out;
}

// Games in the order of their colours, then by name.
const ORDER = ['mint', 'peach', 'peri', 'butter', 'slate'];
export const byHue = (games, hue) => [...games].sort((a, b) => ORDER.indexOf(hue[a]) - ORDER.indexOf(hue[b]) || (a < b ? -1 : 1));

// "Klaverjas"
export const title = game => game.charAt(0).toUpperCase() + game.slice(1);

// A report's reason in words, by its code (docs/protocol.md#client--server).
const REASONS = { grof: 'grof of beledigend', seksueel: 'seksueel of naakt', bedreigend: 'bedreigend of pesten', anders: 'iets anders' };
export const reasonText = code => REASONS[code] || code;

// The tag of an open report: the reporters of its person's open reports,
// and those of them who wait, having helped ban someone in the last 24
// hours (docs/admin.md#the-ban-rule).
export function openTag(reporters, waiting = 0) {
  const n = reporters === 1 ? 'één melder' : `${num(reporters)} melders`;
  return waiting ? `Open: ${n}, ${num(waiting)} ${waiting === 1 ? 'wacht' : 'wachten'}` : `Open: ${n}`;
}

// What a game calls a round, one or more: klaverjas's potje, bridge's
// spel, any other game's ronde.
const ROUNDS = { klaverjas: ['potje', 'potjes'], bridge: ['spel', 'spellen'] };
export const roundWord = (game, n = 1) => (ROUNDS[game] || ['ronde', 'rondes'])[n === 1 ? 0 : 1];

// The page's state, from and to the URL's fragment:
// "#klassement?spel=toepen&p=2026-11&min=3&tegen=ai". The screen and its
// arguments, the game ('' for every one), the period ('' for the
// screen's own default), a search, the Klassement's fewest matches and
// opponents. The fragment never leaves the browser, so a search may be
// kept there; the defaults are left out.
const DEFAULTS = { spel: '', p: '', q: '', min: '5', tegen: '' };
export function parseHash(hash) {
  const [path, query = ''] = hash.replace(/^#\/?/, '').split('?');
  const [screen, ...args] = path.split('/').map(s => { try { return decodeURIComponent(s); } catch { return ''; } });
  const q = new URLSearchParams(query);
  const out = { screen: screen || 'start', args };
  for (const [k, v] of Object.entries(DEFAULTS)) out[k] = q.get(k) || v;
  return out;
}

export function formatHash(s) {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(DEFAULTS)) if (s[k] && String(s[k]) !== v) q.set(k, s[k]);
  const path = [s.screen || 'start', ...(s.args || [])].map(encodeURIComponent).join('/');
  return `#${path}${q.size ? `?${q}` : ''}`;
}

// An object's values as [key, text], a nested object's under "key.sub".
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

// The Klassement's order: by key, the best first (the largest, or for
// best in a game of low scores the lowest), then by the default order,
// gewonnen, winst % and partijen; rate is a row's share won.
export const rate = r => (r.matches ? r.won / r.matches : 0);
export function rankOrder(key, low = false) {
  const val = (r, k) => {
    if (k === 'rate') return rate(r);
    const v = r[k];
    if (v == null) return -Infinity;
    return k === 'best' && low ? -v : v;
  };
  return (a, b) => {
    if (key === 'name') return a.name.localeCompare(b.name, 'nl');
    for (const k of [key, 'won', 'rate', 'matches']) {
      const x = val(b, k), y = val(a, k);
      if (x !== y) return x > y ? 1 : -1;
    }
    return a.name.localeCompare(b.name, 'nl');
  };
}
