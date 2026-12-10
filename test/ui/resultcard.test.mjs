// platform/web/js/resultcard.js's layout without a browser: node --test test/ui/resultcard.test.mjs
// (a stand-in measure: wide letters 0.9 em, the others 0.56 em).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// util.js, which resultcard.js imports, reads media queries and kj.prefs when it loads.
globalThis.matchMedia = () => ({ matches: false, addEventListener() {} });
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const { layout, fit, SIZE, INNER } = await import('../../platform/web/js/resultcard.js');
const { COLORS } = await import('../../platform/web/js/chart.js');

const measure = (text, size) => [...text].reduce((w, ch) => w + (/[MW🏆]/.test(ch) ? 0.9 : 0.56) * size, 0);
const LONG = ['Wilhelmina v. Dongen', 'MMMMMMMMMMMMMMMMMMMM', 'Bartholomeus de Wit', 'Kees de Visser (AI)', 'WWWWWWWWWWWWWWWWWWWW', 'Juf Jannie (AI)'];
const card = more => ({ game: 'Klaverjas', cta: 'Zelf klaverjassen?', site: 'klaverjas.example.org', date: '30 november 2026', seed: '482913', win: true, ...more });
const boxes = n => card({
  emoji: '🏆', title: `${LONG[0]} en ${LONG[1]} winnen`, sub: '16 potjes · Gedraaid/Rotterdams',
  scores: Array.from({ length: n }, (_, k) => ({ names: n === 2 ? [LONG[2 * k], LONG[2 * k + 1]] : [LONG[k]], value: 1534, note: '340 roem · 2 pitten', color: 'var(--wij)', top: !k })),
});
// Toepen's card of n players over rounds rounds to 15: seat k takes
// 1 + k % 3 points a round, up to 15 + k, and goes out in the round it
// reaches 15; seat 1 wins with 1 a round, up to 14. The keys come in points
// order, the winner first, so a key's place is not its line's seat.
const course = (n, rounds) => {
  const seats = LONG.slice(0, n).map((_, k) => k);
  const pts = Array.from({ length: rounds + 1 }, (_, i) => seats.map(k => (k === 1 ? Math.min(14, i) : Math.min(15 + k, i * (1 + k % 3)))));
  const order = seats.slice().sort((a, b) => pts[rounds][a] - pts[rounds][b] || a - b);
  return card({
    game: 'Toepen', title: `${LONG[1]} wint het spel`, sub: '23 potjes getoept en gebluft, en toen was er nog maar één.', // the longest of toepen's lines
    course: {
      pts, limit: { value: 15, label: 'eruit bij 15' },
      ends: seats.map(k => {
        const i = pts.findIndex(p => p[k] >= 15);
        return i < 0 ? rounds : i;
      }),
      lines: order.map(k => ({ k, name: LONG[k], player: { name: LONG[k], bot: k % 2 === 1, emoji: '👴' }, value: pts[rounds][k], top: k === 1, out: k !== 1 })),
    },
  });
};
// Six players over one round, won by the last seat on 0 points: its dot,
// pushed down most of all, is the lowest, beside the round's number.
const swept = () => {
  const c = course(6, 1);
  const pts = [[0, 0, 0, 0, 0, 0], [15, 15, 16, 15, 17, 0]];
  const lines = [5, 0, 1, 3, 2, 4].map(k => ({ k, name: LONG[k], player: { name: LONG[k] }, value: pts[1][k], top: k === 5, out: k !== 5 }));
  return { ...c, course: { ...c.course, pts, ends: [1, 1, 1, 1, 1, 1], lines } };
};
const scoresOf = c => c.scores || c.course.lines;
const inside = (a, b) => a.x >= b.x - 0.5 && a.y >= b.y - 0.5 && a.x + a.w <= b.x + b.w + 0.5 && a.y + a.h <= b.y + b.h + 0.5;
const apart = (a, b) => a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y;

// Every text fits the width it was given and stays on the card; the score
// boxes, or toepen's keys (their faces) and its chart, lie inside the
// panel and apart from each other and from the texts above them, the
// chart's lines and dots inside its box and the dots clear of its texts,
// and each key in the colour of its line, which ends at its round with the
// dot of that colour. Klaverjas with two scores of two
// names, three and four; toepen with two to six players over 24 rounds,
// four and six (swept) over one round and three before any (keys, no
// chart); names of 20 letters. A few ms.
test('the card keeps every text and score inside its room', () => {
  for (const c of [boxes(2), boxes(3), boxes(4), ...[2, 3, 4, 5, 6].map(n => course(n, 24)), course(4, 1), swept(), course(3, 0)]) {
    const ops = layout(c, measure);
    const label = `${c.game} ${scoresOf(c).length}${c.course ? ` over ${c.course.pts.length - 1}` : ''}`;
    for (const o of ops.filter(o => o.t === 'text')) {
      const w = measure(o.text, o.size);
      assert.ok(w <= o.max + 0.5, `${label}: "${o.text}" is ${w} wide, room ${o.max}`);
      const x0 = o.align === 'center' ? o.x - w / 2 : o.align === 'right' ? o.x - w : o.x;
      assert.ok(x0 >= 40 && x0 + w <= SIZE - 40 && o.y - o.size / 2 >= 0 && o.y + o.size / 2 <= SIZE, `${label}: "${o.text}" off the card`);
    }
    const [panel, ...boxed] = ops.filter(o => o.t === 'rect');
    const keys = ops.filter(o => o.t === 'face').map(o => ({ x: o.x - o.r, y: o.y - o.r, w: 2 * o.r, h: 2 * o.r }));
    const shapes = c.scores ? boxed : [...keys, ...boxed];
    assert.equal(c.scores ? boxed.length : keys.length, scoresOf(c).length, label);
    assert.equal(boxed.length, c.scores ? c.scores.length : c.course.pts.length > 1 ? 1 : 0, `${label}: the chart's box`);
    const above = Math.max(...ops.filter(o => o.t === 'text' && o.text === c.sub).map(o => o.y + o.size / 2));
    shapes.forEach((a, i) => {
      assert.ok(inside(a, panel) && a.y > above, `${label}: score ${i} out of its place`);
      shapes.slice(i + 1).forEach(b => assert.ok(apart(a, b), `${label}: scores overlap`));
    });
    if (!c.course) continue;
    const faces = ops.filter(o => o.t === 'face');
    c.course.lines.forEach((l, j) => assert.equal(faces[j].fill, COLORS[l.k], `${label}: key ${j}'s colour`));
    if (!boxed.length) continue;
    const plot = boxed[0];
    assert.ok(plot.h >= 240, `${label}: the chart is ${plot.h} high`);
    const marks = [...ops.filter(o => o.t === 'path').flatMap(o => o.pts.map(([x, y]) => ({ x, y, w: 0, h: 0 }))),
      ...ops.filter(o => o.t === 'dot').map(o => ({ x: o.x - o.r, y: o.y - o.r, w: 2 * o.r, h: 2 * o.r }))];
    marks.forEach(m => assert.ok(inside(m, plot), `${label}: a mark of the chart at ${m.x}, ${m.y} out of its box`));
    const texts = ops.filter(o => o.t === 'text').map(o => {
      const w = measure(o.text, o.size);
      return { text: o.text, x: o.align === 'center' ? o.x - w / 2 : o.align === 'right' ? o.x - w : o.x, y: o.y - o.size / 2, w, h: o.size };
    });
    for (const d of ops.filter(o => o.t === 'dot')) {
      const box = { x: d.x - d.r - d.line / 2, y: d.y - d.r - d.line / 2, w: 2 * d.r + d.line, h: 2 * d.r + d.line };
      texts.forEach(t => assert.ok(apart(box, t), `${label}: a dot at ${d.x}, ${d.y} over "${t.text}"`));
    }
    assert.equal(ops.filter(o => o.t === 'path' && o.line === 6).length, scoresOf(c).length, `${label}: a line per player`);
    for (const { k } of c.course.lines) {
      const path = ops.find(o => o.t === 'path' && o.line === 6 && o.stroke === COLORS[k]);
      const dot = ops.find(o => o.t === 'dot' && o.fill === COLORS[k]);
      assert.equal(path.pts.length, c.course.ends[k] + 1, `${label}: line ${k} ends at round ${c.course.ends[k]}`);
      assert.deepEqual([dot.x, dot.y], path.pts.at(-1), `${label}: line ${k}'s dot at its end`);
    }
  }
});

// A name too long for its room keeps a bot's " (AI)" after the ellipsis; a
// title too long for one line splits after its "en", so no name breaks,
// else at the space nearest its middle; the foot has the date and the
// seed, or the date alone. A few ms.
test('a long name shortens with its (AI) kept; a long title splits; the foot has date and seed', () => {
  const f = fit(measure, 'Wilhelmina v. Dongen (AI)', 300, 30, 26, 800);
  assert.match(f.text, /^Wilh.*… \(AI\)$/);
  assert.ok(measure(f.text, f.size) <= 300 && f.size === 26);
  assert.deepEqual(fit(measure, 'Piet', INNER, 36, 22, 800), { text: 'Piet', size: 36 });
  const title = t => layout(card({ title: t, scores: [] }), measure).filter(o => o.t === 'text' && o.color === 'gold' && o.y > 200 && o.y < 950).map(o => o.text);
  assert.deepEqual(title('Sjaak (AI) en Opa Dirk (AI) winnen'), ['Sjaak (AI) en', 'Opa Dirk (AI) winnen']);
  assert.deepEqual(title('Tante Truus (AI) wint het spel'), ['Tante Truus (AI)', 'wint het spel']);
  assert.deepEqual(title('Kees wint'), ['Kees wint']);
  const foot = c => layout(c, measure).filter(o => o.t === 'text' && o.text.startsWith('30 november')).map(o => o.text);
  assert.deepEqual(foot(boxes(2)), ['30 november 2026 · seed 482913']);
  assert.deepEqual(foot({ ...boxes(2), seed: '' }), ['30 november 2026']);
});

// The card reads the seed from the table's line at game over: the line
// nameSeed writes (platform/server/matchlog.go) matches the pattern of
// seedSaid in panels.js, so a change of either wording fails here. A few ms.
test('the server\'s seed line is the one the card reads', () => {
  const go = readFileSync(new URL('../../platform/server/matchlog.go', import.meta.url), 'utf8');
  const js = readFileSync(new URL('../../platform/web/js/panels.js', import.meta.url), 'utf8');
  const format = /nameSeed\(\) \{\s*r\.sysChat\("([^"]+)"/.exec(go)?.[1];
  const pattern = /const m = \/(.+)\/\.exec\(log\[i\]\.text/.exec(js)?.[1];
  assert.ok(format && pattern, `format ${format}, pattern ${pattern}`);
  assert.equal(new RegExp(pattern).exec(format.replace('%d', '482913'))?.[1], '482913');
});
