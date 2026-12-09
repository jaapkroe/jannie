// The admin page's pure helpers (admin/web/js/fmt.js): Dutch numbers,
// sizes and durations, Amsterdam days across the DST changes of 2026,
// the periods and the one before, the month picker across the year's
// end, the charts' days and weeks, the comparisons, the donut's folding,
// the games' colours, the fragment's round trip, the Klassement's order,
// cards as text and an open report's tag. No DOM; milliseconds.
//   node --test admin/test/fmt.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  actsText, bucketOf, buckets, bytes, byHue, cardText, dateTime, delta, duration, flat, formatHash, hoursSpan, hues, instant, midnight,
  minutes, monthName, monthStep, num, openTag, parseHash, pct, periodKind, periodRange, periodWords, previousRange, previousWords, rankOrder,
  scale, series, shortVersion, slices, spanDays, thisMonth, unitFor, uptime, valueText, when,
} from '../web/js/fmt.js';

const at = s => Date.parse(s);

test('numbers, shares, sizes and durations in Dutch', () => {
  assert.equal(num(1234567), '1.234.567');
  assert.equal(pct(1, 3), '33%');
  assert.equal(pct(1, 0), '–');
  assert.equal(duration(552), '9:12');
  assert.equal(duration(3730), '1:02:10');
  assert.equal(duration(NaN), '–');
  assert.deepEqual([0, 1430, 3900, -1].map(minutes), ['0 min', '24 min', '1 u 5 min', '–']);
  assert.deepEqual([600, 5 * 3600, 30 * 3600, 13 * 86400 + 5].map(uptime), ['10 min', '5 uur', '30 uur', '13 dagen']);
  assert.deepEqual([512, 15_568_735, 1_177_297, 8_634_346_897_408, 999_999].map(bytes), ['512 B', '15,6 MB', '1,2 MB', '8,6 TB', '1.000 kB']);
});

// Versions with each commit cut to 7 characters: a game's commit of 40, an
// overlay game's two commits, -dirty, and what is no commit.
test('versions with short commits', () => {
  const sha = '5b5dc66f0e1d2c3b4a5968778695a4b3c2d1e0f9';
  assert.equal(shortVersion(sha), '5b5dc66');
  assert.equal(shortVersion(`${sha}.da4fba91f171`), '5b5dc66.da4fba9');
  assert.equal(shortVersion(`${sha}.da4fba91f171-dirty`), '5b5dc66.da4fba9-dirty');
  assert.equal(shortVersion('f2427b6'), 'f2427b6');
  assert.equal(shortVersion('dev'), 'dev');
  assert.equal(shortVersion(undefined), '');
});

test('Amsterdam days and times, summer and winter time', () => {
  // Summer time (+2) ended at 03:00 on 25 October 2026: that day has 25 hours.
  assert.equal(midnight(2026, 10, 25), at('2026-10-24T22:00:00Z'));
  assert.equal(midnight(2026, 10, 26), at('2026-10-25T23:00:00Z'));
  assert.equal(midnight(2026, 3, 30), at('2026-03-29T22:00:00Z'));
  assert.equal(midnight(2026, 13, 1), at('2026-12-31T23:00:00Z'));
  assert.equal(instant(2026, 10, 25, 10, 0), at('2026-10-25T09:00:00Z'));
  assert.equal(instant(2026, 3, 29, 10, 0), at('2026-03-29T08:00:00Z'));
  assert.equal(bucketOf(at('2026-10-24T21:59:00Z'), 'day'), '2026-10-24');
  assert.equal(bucketOf(at('2026-10-24T22:00:00Z'), 'day'), '2026-10-25');
  assert.equal(bucketOf(at('2026-10-25T22:59:00Z'), 'day'), '2026-10-25');
  assert.equal(bucketOf(at('2026-10-25T00:30:00Z'), 'hour'), '2026-10-25T00');
  assert.equal(bucketOf(at('2026-10-25T01:30:00Z'), 'hour'), '2026-10-25T01');
  assert.equal(dateTime(at('2026-11-29T12:58:00Z')), '29 nov 13:58');
  assert.equal(when(at('2026-11-29T12:58:00Z'), at('2026-11-29T20:00:00Z')), '13:58');
  assert.equal(when(at('2026-11-28T12:58:00Z'), at('2026-11-29T20:00:00Z')), '28 nov 13:58');
});

test('periods in Amsterdam, and the period of equal length before', () => {
  const now = at('2026-10-25T12:00:00Z');
  assert.deepEqual(periodRange('vandaag', now), { from: at('2026-10-24T22:00:00Z'), to: at('2026-10-25T23:00:00Z') });
  assert.deepEqual(periodRange('7d', now), { from: at('2026-10-18T22:00:00Z'), to: at('2026-10-25T23:00:00Z') });
  assert.deepEqual(periodRange('30d', now), periodRange('onzin', now));
  assert.deepEqual(periodRange('12m', now), { from: at('2025-10-31T23:00:00Z'), to: at('2026-10-31T23:00:00Z') });
  assert.deepEqual(periodRange('alles', now), { from: null, to: null });
  assert.deepEqual(periodRange('2026-11-01..2026-11-14'), { from: at('2026-10-31T23:00:00Z'), to: at('2026-11-14T23:00:00Z') });
  assert.deepEqual(periodRange('2026-11-14..2026-11-01'), periodRange('2026-11-01..2026-11-14'));
  assert.equal(previousRange('alles', now), null);
  assert.deepEqual(['vandaag', '7d', '30d', '12m', 'alles', '2026-11', '2026-11-01..2026-11-14', '2025-12-30..2026-01-02'].map(periodWords),
    ['vandaag', 'in de laatste 7 dagen', 'in de laatste 30 dagen', 'in de laatste 12 maanden', 'in alle logboeken', 'in november 2026',
      'van 1 nov tot en met 14 nov 2026', 'van 30 dec 2025 tot en met 2 jan 2026']);

  assert.deepEqual(['2026-11', '2026-11-01..2026-11-14', 'alles', 'aangepast', 'x'].map(periodKind), ['maand', 'aangepast', 'alles', '30d', '30d']);
  assert.deepEqual(spanDays('x', at('2026-11-29T12:00:00Z')), ['2026-11-23', '2026-11-29']);
});

test('the period before: up to the same moment for a period that runs to now, whole otherwise', () => {
  // Sunday 29 November 2026, 9:41 in Amsterdam.
  const now = at('2026-11-29T08:41:00Z');
  assert.deepEqual(previousRange('vandaag', now), { from: at('2026-11-27T23:00:00Z'), to: at('2026-11-28T08:41:00Z') });
  assert.deepEqual(previousRange('7d', now), { from: at('2026-11-15T23:00:00Z'), to: at('2026-11-22T08:41:00Z') });
  assert.deepEqual(previousRange('30d', now), { from: at('2026-09-30T22:00:00Z'), to: at('2026-10-30T08:41:00Z') });
  assert.deepEqual(previousRange('12m', now), { from: at('2024-11-30T23:00:00Z'), to: at('2025-11-29T08:41:00Z') });
  assert.deepEqual(previousRange('2026-11', now), { from: at('2026-09-30T22:00:00Z'), to: at('2026-10-29T08:41:00Z') });
  // Closed: a month gone by, and a span of days, even one that ends today.
  assert.deepEqual(previousRange('2026-10', now), { from: at('2026-08-31T22:00:00Z'), to: at('2026-09-30T22:00:00Z') });
  assert.deepEqual(previousRange('2026-11-23..2026-11-29', now), { from: at('2026-11-15T23:00:00Z'), to: at('2026-11-22T23:00:00Z') });
  assert.deepEqual(previousRange('2026-11-01..2026-11-14', now), { from: at('2026-10-17T22:00:00Z'), to: at('2026-10-31T23:00:00Z') });
  // On the day summer time ends, 13:00 against 13:00 of the day before.
  assert.deepEqual(previousRange('vandaag', at('2026-10-25T12:00:00Z')), { from: at('2026-10-23T22:00:00Z'), to: at('2026-10-24T11:00:00Z') });
  // The day after each change, 10:00 against 10:00 on the earlier clock:
  // 25 October 10:00 is winter time, 19 October and 23 March 10:00 are
  // not, 29 March 10:00 is summer time.
  assert.deepEqual(previousRange('vandaag', at('2026-10-26T09:00:00Z')), { from: at('2026-10-24T22:00:00Z'), to: at('2026-10-25T09:00:00Z') });
  assert.deepEqual(previousRange('7d', at('2026-10-26T09:00:00Z')), { from: at('2026-10-12T22:00:00Z'), to: at('2026-10-19T08:00:00Z') });
  assert.deepEqual(previousRange('vandaag', at('2026-03-30T08:00:00Z')), { from: at('2026-03-28T23:00:00Z'), to: at('2026-03-29T08:00:00Z') });
  assert.deepEqual(previousRange('7d', at('2026-03-30T08:00:00Z')), { from: at('2026-03-16T23:00:00Z'), to: at('2026-03-23T09:00:00Z') });
  // A week after each change, 7 dagen ends on the change day: 1 November
  // 10:00 against 25 October 10:00 (winter), 5 April against 29 March (summer).
  assert.deepEqual(previousRange('7d', at('2026-11-01T09:00:00Z')).to, at('2026-10-25T09:00:00Z'));
  assert.deepEqual(previousRange('7d', at('2026-04-05T08:00:00Z')).to, at('2026-03-29T08:00:00Z'));
  assert.deepEqual(['vandaag', '7d', '12m', 'alles', '2026-11', '2026-10', '2026-11-01..2026-11-14'].map(p => previousWords(p, now)),
    ['gisteren tot 9:41', 'de 7 dagen ervoor, tot hetzelfde moment', 'de 12 maanden ervoor, tot hetzelfde moment', null,
      'oktober 2026, tot hetzelfde moment', 'september 2026', 'de 14 dagen ervoor']);
});

test('the month picker: Amsterdam months across DST and the year\'s end', () => {
  assert.equal(monthStep('2026-12', 1), '2027-01');
  assert.equal(monthStep('2027-01', -1), '2026-12');
  assert.equal(monthStep('2026-11', -13), '2025-10');
  assert.equal(monthName('2026-11'), 'november 2026');
  // New Year's Eve 23:30 UTC is already January in Amsterdam.
  assert.equal(thisMonth(at('2026-12-31T22:59:00Z')), '2026-12');
  assert.equal(thisMonth(at('2026-12-31T23:30:00Z')), '2027-01');
  // October has its 25-hour day, March its 23-hour one.
  assert.deepEqual(periodRange('2026-10'), { from: at('2026-09-30T22:00:00Z'), to: at('2026-10-31T23:00:00Z') });
  assert.deepEqual(periodRange('2026-03'), { from: at('2026-02-28T23:00:00Z'), to: at('2026-03-31T22:00:00Z') });
  assert.deepEqual(periodRange('2027-01'), { from: at('2026-12-31T23:00:00Z'), to: at('2027-01-31T23:00:00Z') });
  assert.deepEqual(previousRange('2027-01', at('2027-03-01T12:00:00Z')), periodRange('2026-12'));
});

test('a chart\'s buckets: hours, days, then weeks from their Monday', () => {
  assert.deepEqual([[0, 864e5], [0, 2 * 864e5], [0, 3 * 864e5], [0, 45 * 864e5], [0, 46 * 864e5]].map(([a, b]) => unitFor(a, b)),
    ['hour', 'hour', 'day', 'day', 'week']);
  const oct = periodRange('2026-10');
  const days = buckets(oct.from, oct.to, 'day');
  assert.equal(days.length, 31);
  assert.equal(days[24].key, '2026-10-25');
  assert.equal(days[24].end - days[24].start, 25 * 3600e3);
  const hours = { '2026-10-24T21': 1, '2026-10-24T22': 1, '2026-10-25T22': 1, '2026-10-25T23': 2, '2026-11-01T10': 9 };
  assert.deepEqual(series(days, 'day', hours).slice(23, 26), [1, 2, 2]);
  // Weeks: 12 months from 1 December 2025, a Monday; summer time starts
  // on 29 March, ends on 25 October.
  const year = { from: midnight(2025, 12, 1), to: midnight(2026, 12, 1) };
  const weeks = buckets(year.from, year.to, 'week');
  assert.equal(weeks.length, 53);
  assert.equal(weeks[0].key, '2025-12-01');
  assert.ok(weeks.every(w => new Date(`${w.key}T12:00:00Z`).getUTCDay() === 1));
  assert.equal(weeks.find(w => w.key === '2026-03-23').end - weeks.find(w => w.key === '2026-03-23').start, 7 * 864e5 - 3600e3);
  assert.equal(weeks.find(w => w.key === '2026-10-19').end - weeks.find(w => w.key === '2026-10-19').start, 7 * 864e5 + 3600e3);
  // Sunday 25 October 23:30 Amsterdam (22:30 UTC) is that week's; Monday 00:30 (23:30 UTC) the next.
  assert.equal(bucketOf(at('2026-10-25T22:30:00Z'), 'week'), '2026-10-19');
  assert.equal(bucketOf(at('2026-10-25T23:30:00Z'), 'week'), '2026-10-26');
  assert.deepEqual(series(weeks, 'week', { '2026-10-25T22': 3, '2026-10-25T23': 4 }).slice(46, 48), [3, 4]);
  // A period starting mid-week begins at its Monday.
  assert.equal(buckets(midnight(2026, 11, 4), midnight(2026, 11, 20), 'week')[0].key, '2026-11-02');
  assert.deepEqual(hoursSpan([{ '2026-10-24T22': 1 }, { '2026-11-02T08': 1 }, {}]), { from: at('2026-10-24T22:00:00Z'), to: at('2026-11-02T23:00:00Z') });
  assert.equal(hoursSpan([{}]), null);
  assert.equal(buckets(...Object.values(periodRange('vandaag', at('2026-10-25T12:00:00Z'))), 'hour').length, 25);
});

test('the comparison with the period before', () => {
  assert.deepEqual(delta(112, 100), { dir: 1, text: '+12%' });
  assert.deepEqual(delta(90, 100), { dir: -1, text: '−10%' });
  assert.deepEqual(delta(5, 0), { dir: 1, text: 'nieuw' });
  assert.deepEqual(delta(0, 0), { dir: 0, text: '±0%' });
  assert.deepEqual(delta(61.6, 64.9, 'pt'), { dir: -1, text: '−3 pt' });
  assert.deepEqual(delta(1500, 100), { dir: 1, text: '+1.400%' });
  assert.equal(delta(5, null), null);
});

test('the axis scale: 1, 2 or 5 times a power of ten, at most four steps', () => {
  assert.deepEqual(scale(0), { step: 1, top: 1 });
  assert.deepEqual(scale(7), { step: 2, top: 8 });
  assert.deepEqual(scale(41), { step: 20, top: 60 });
  assert.deepEqual(scale(100), { step: 50, top: 100 });
});

test('donut slices: largest first, small ones and the tail folded into overig', () => {
  assert.deepEqual(slices({ iPhone: 50, Android: 30, Mac: 10, Windows: 6, Linux: 2, iPad: 1, overig: 1 }), [
    { label: 'iPhone', value: 50 }, { label: 'Android', value: 30 }, { label: 'Mac', value: 10 }, { label: 'Windows', value: 6 },
    { label: 'overig', value: 4 }]);
  assert.deepEqual(slices({ a: 5, b: 5, c: 5, d: 5, e: 5, f: 5 }, { max: 3 }).map(s => s.value), [5, 5, 5, 15]);
  assert.deepEqual(slices({ a: 0 }), []);
});

test('the games\' colours follow the game, never the filter or the order', () => {
  const all = ['bridge', 'hartenjagen', 'klaverjas', 'pesten', 'toepen'];
  assert.deepEqual(hues(all), { bridge: 'peri', hartenjagen: 'butter', klaverjas: 'mint', pesten: 'slate', toepen: 'peach' });
  assert.deepEqual(byHue(['toepen', 'pesten', 'klaverjas', 'hartenjagen', 'bridge'], hues(all)),
    ['klaverjas', 'toepen', 'bridge', 'hartenjagen', 'pesten']);
});

test('the fragment round trip, defaults left out', () => {
  for (const s of [
    { screen: 'start', args: [], spel: '', p: '', q: '', min: '5', tegen: '' },
    { screen: 'partijen', args: [], spel: 'toepen', p: '2026-11-01..2026-11-14', q: 'Anna de Vries & co?', min: '5', tegen: '' },
    { screen: 'klassement', args: [], spel: 'klaverjas', p: '2026-11', q: '', min: '1', tegen: 'ai' },
    { screen: 'partij', args: ['klaverjas', '3f9c0a1b2c3d'], spel: '', p: '7d', q: '', min: '5', tegen: '' },
  ]) assert.deepEqual(parseHash(formatHash(s)), s);
  assert.equal(formatHash({ screen: 'statistieken', args: [], spel: '', p: '', min: '5' }), '#statistieken');
  assert.deepEqual(parseHash(''), parseHash('#start'));
  assert.deepEqual(parseHash('#partij/%E0%A4%A/x').args, ['', 'x']);
});

test('the Klassement\'s order: by a column, then gewonnen, winst % and partijen', () => {
  const r = (name, matches, won, best) => ({ name, matches, won, best });
  const rows = [r('Bep', 10, 4, 12), r('Anna', 6, 4, 0), r('Cor', 8, 6, null), r('Dirk', 12, 6, 3)];
  assert.deepEqual([...rows].sort(rankOrder('won')).map(x => x.name), ['Cor', 'Dirk', 'Anna', 'Bep']);
  assert.deepEqual([...rows].sort(rankOrder('matches')).map(x => x.name), ['Dirk', 'Bep', 'Cor', 'Anna']);
  assert.deepEqual([...rows].sort(rankOrder('rate')).map(x => x.name), ['Cor', 'Anna', 'Dirk', 'Bep']);
  assert.deepEqual([...rows].sort(rankOrder('best')).map(x => x.name), ['Bep', 'Dirk', 'Anna', 'Cor']);
  assert.deepEqual([...rows].sort(rankOrder('best', true)).map(x => x.name), ['Anna', 'Dirk', 'Bep', 'Cor']);
  assert.deepEqual([...rows].sort(rankOrder('name')).map(x => x.name), ['Anna', 'Bep', 'Cor', 'Dirk']);
});

test('cards as glyphs where they are clearly cards, other text as it is', () => {
  const t = s => s.replaceAll('︎', '');
  assert.equal(t(cardText('7SAS9HTDJCQHKD10S')), '♠7 ♠A ♥9 ♦10 ♣B ♥V ♦H ♠10');
  assert.equal(cardText('ABCD'), null);
  assert.equal(t(actsText('1tH 1AS 2b1 3a90 0dJS7H 2t 4x7SAS')), '1t♥ 1♠A 2b1 3a90 0d ♠B ♥7 2t 4x ♠7 ♠A');
  assert.equal(t(valueText('cards', ['7SAS', '', '9H'])), '♠7 ♠A | – | ♥9');
  assert.equal(t(valueText('turned', 'H')), '♥');
  assert.equal(valueText('room', 'KDAS'), 'KDAS');
  assert.equal(valueText('text', 'x'.repeat(100)).length, 80);
  assert.deepEqual(flat({ hands: 16, signals: { aas: true }, lesson: '' }), [['hands', '16'], ['signals.aas', 'true'], ['lesson', '']]);
});

// An open report's tag: its reporters, and those who wait apart.
test('the tag of an open report', () => {
  assert.deepEqual([[1, 0], [2, 0], [1, 1], [2, 1], [3, 2]].map(([n, w]) => openTag(n, w)),
    ['Open: één melder', 'Open: 2 melders', 'Open: één melder, 1 wacht', 'Open: 2 melders, 1 wacht', 'Open: 3 melders, 2 wachten']);
});
