// The admin page's pure helpers (admin/web/js/fmt.js): Dutch numbers and
// durations, Amsterdam days across the DST change of 25 October 2026, the
// periods, the fragment's round trip, the chart's scale and cards as
// text. No DOM; milliseconds.
//   node --test admin/test/fmt.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  actsText, bars, bucketOf, buckets, cardText, dateTime, duration, flat, formatHash, midnight, num, parseHash,
  pct, periodRange, periodWords, recentMonths, scale, valueText,
} from '../web/js/fmt.js';

const at = s => Date.parse(s);

test('numbers, shares and durations in Dutch', () => {
  assert.equal(num(1234567), '1.234.567');
  assert.equal(pct(1, 3), '33%');
  assert.equal(pct(1, 0), '–');
  assert.equal(duration(0), '0:00');
  assert.equal(duration(552), '9:12');
  assert.equal(duration(3730), '1:02:10');
  assert.equal(duration(NaN), '–');
  assert.equal(duration(-1), '–');
});

test('Amsterdam days and times, summer and winter time', () => {
  // Summer time (+2) ended at 03:00 on 25 October 2026: that day has 25 hours.
  assert.equal(midnight(2026, 10, 25), at('2026-10-24T22:00:00Z'));
  assert.equal(midnight(2026, 10, 26), at('2026-10-25T23:00:00Z'));
  assert.equal(midnight(2026, 3, 29), at('2026-03-28T23:00:00Z'));
  assert.equal(midnight(2026, 3, 30), at('2026-03-29T22:00:00Z'));
  assert.equal(midnight(2026, 13, 1), at('2026-12-31T23:00:00Z'));
  assert.equal(bucketOf(at('2026-10-24T21:59:00Z'), 'day'), '2026-10-24');
  assert.equal(bucketOf(at('2026-10-24T22:00:00Z'), 'day'), '2026-10-25');
  assert.equal(bucketOf(at('2026-10-25T22:59:00Z'), 'day'), '2026-10-25');
  assert.equal(bucketOf(at('2026-10-25T23:00:00Z'), 'day'), '2026-10-26');
  assert.equal(bucketOf(at('2026-10-31T23:30:00Z'), 'month'), '2026-11');
  assert.equal(dateTime(at('2026-11-29T12:58:00Z')), '29 nov 13:58');
  // 2:00 twice in Amsterdam: two buckets.
  assert.equal(bucketOf(at('2026-10-25T00:30:00Z'), 'hour'), '2026-10-25T00');
  assert.equal(bucketOf(at('2026-10-25T01:30:00Z'), 'hour'), '2026-10-25T01');
});

test('periods: today, days, twelve months and a month, in Amsterdam', () => {
  const now = at('2026-10-25T12:00:00Z');
  assert.deepEqual(periodRange('vandaag', now), { from: at('2026-10-24T22:00:00Z'), to: at('2026-10-25T23:00:00Z'), unit: 'hour' });
  assert.deepEqual(periodRange('7d', now), { from: at('2026-10-18T22:00:00Z'), to: at('2026-10-25T23:00:00Z'), unit: 'day' });
  assert.deepEqual(periodRange('30d', now), periodRange('onzin', now));
  assert.equal(buckets(periodRange('30d', now)).length, 30);
  assert.deepEqual(periodRange('12m', now), { from: at('2025-10-31T23:00:00Z'), to: at('2026-10-31T23:00:00Z'), unit: 'month' });
  assert.deepEqual(periodRange('2026-10'), { from: at('2026-09-30T22:00:00Z'), to: at('2026-10-31T23:00:00Z'), unit: 'day' });
  assert.equal(buckets(periodRange('vandaag', now)).length, 25);
  assert.equal(buckets(periodRange('12m', now)).length, 12);
  assert.deepEqual(recentMonths(at('2026-01-15T12:00:00Z')).slice(0, 2), [['2026-01', 'jan 2026'], ['2025-12', 'dec 2025']]);
  assert.deepEqual(['vandaag', '7d', '30d', '12m', '2026-11', 'onzin'].map(periodWords),
    ['vandaag', 'in de laatste 7 dagen', 'in de laatste 30 dagen', 'in de laatste 12 maanden', 'in nov 2026', 'in de laatste 30 dagen']);
});

test('bars: the server\'s UTC hours into Amsterdam days', () => {
  const r = periodRange('2026-10');
  const b = bars(r, { '2026-10-24T21': [1, 0, 0], '2026-10-24T22': [0, 1, 0], '2026-10-25T22': [0, 0, 1], '2026-10-25T23': [2, 0, 0], '2026-11-01T10': [9, 9, 9] });
  assert.equal(b.length, 31);
  assert.deepEqual(b[23], { label: '24 okt', vals: [1, 0, 0] });
  assert.deepEqual(b[24], { label: '25 okt', vals: [0, 1, 1] });
  assert.deepEqual(b[25], { label: '26 okt', vals: [2, 0, 0] });
  assert.equal(b.reduce((t, x) => t + x.vals[0] + x.vals[1] + x.vals[2], 0), 5);
  // Today, 25 October: 25 hours, the two at 2:00 apart.
  const today = bars(periodRange('vandaag', at('2026-10-25T12:00:00Z')), { '2026-10-25T00': [1, 0, 0], '2026-10-25T01': [0, 1, 0] });
  assert.equal(today.length, 25);
  assert.deepEqual(today.slice(2, 4), [{ label: '2:00', vals: [1, 0, 0] }, { label: '2:00', vals: [0, 1, 0] }]);
});

test('the chart\'s scale: 1, 2 or 5 times a power of ten, at most four steps', () => {
  assert.deepEqual(scale(0), { step: 1, top: 1 });
  assert.deepEqual(scale(3), { step: 1, top: 3 });
  assert.deepEqual(scale(7), { step: 2, top: 8 });
  assert.deepEqual(scale(12), { step: 5, top: 15 });
  assert.deepEqual(scale(41), { step: 20, top: 60 });
  assert.deepEqual(scale(100), { step: 50, top: 100 });
});

test('the fragment round trip, defaults left out', () => {
  for (const s of [
    { screen: 'overzicht', args: [], spel: '', p: '30d', q: '' },
    { screen: 'partijen', args: [], spel: 'toepen', p: '2026-11', q: 'Anna de Vries & co?' },
    { screen: 'partij', args: ['klaverjas', '3f9c0a1b2c3d'], spel: '', p: '7d', q: '' },
  ]) assert.deepEqual(parseHash(formatHash(s)), s);
  assert.equal(formatHash({ screen: 'overzicht', args: [], spel: '', p: '30d', q: '' }), '#overzicht');
  assert.deepEqual(parseHash(''), { screen: 'overzicht', args: [], spel: '', p: '30d', q: '' });
  assert.deepEqual(parseHash('#partij/%E0%A4%A/x').args, ['', 'x']);
});

test('cards as glyphs where they are clearly cards, other text as it is', () => {
  const t = s => s.replaceAll('︎', '');
  assert.equal(t(cardText('7SAS9HTDJCQHKD10S')), '♠7 ♠A ♥9 ♦10 ♣B ♥V ♦H ♠10');
  assert.equal(cardText('ABCD'), null);
  assert.equal(cardText(''), null);
  assert.equal(t(actsText('1tH 1AS 2b1 3a90 0dJS7H 2t 4x7SAS')), '1t♥ 1♠A 2b1 3a90 0d ♠B ♥7 2t 4x ♠7 ♠A');
  assert.equal(t(valueText('cards', ['7SAS', '', '9H'])), '♠7 ♠A | – | ♥9');
  assert.equal(t(valueText('turned', 'H')), '♥');
  assert.equal(valueText('room', 'KDAS'), 'KDAS');
  assert.equal(valueText('name', 'AS'), 'AS');
  assert.equal(valueText('result', { points: [1, 2] }), '{"points":[1,2]}');
  assert.equal(valueText('text', 'x'.repeat(100)).length, 80);
  assert.deepEqual(flat({ hands: 16, signals: { aas: true }, lesson: '' }), [['hands', '16'], ['signals.aas', 'true'], ['lesson', '']]);
});
