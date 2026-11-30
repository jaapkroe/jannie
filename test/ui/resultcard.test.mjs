// platform/web/js/resultcard.js's layout without a browser: node --test test/ui/resultcard.test.mjs
// (a stand-in measure: wide letters 0.9 em, the others 0.56 em).
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

// util.js, which resultcard.js imports, reads media queries and kj.prefs when it loads.
globalThis.matchMedia = () => ({ matches: false, addEventListener() {} });
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
const { layout, fit, SIZE, INNER } = await import('../../platform/web/js/resultcard.js');

const measure = (text, size) => [...text].reduce((w, ch) => w + (/[MW🏆]/.test(ch) ? 0.9 : 0.56) * size, 0);
const LONG = ['Wilhelmina v. Dongen', 'MMMMMMMMMMMMMMMMMMMM', 'Bartholomeus de Wit', 'Kees de Visser (AI)', 'WWWWWWWWWWWWWWWWWWWW', 'Juf Jannie (AI)'];
const card = more => ({ game: 'Klaverjas', cta: 'Zelf klaverjassen?', site: 'klaverjas.kroes.dev', date: '30 november 2026', seed: '482913', win: true, ...more });
const boxes = n => card({
  emoji: '🏆', title: `${LONG[0]} en ${LONG[1]} winnen`, sub: '16 potjes · Gedraaid/Rotterdams',
  scores: Array.from({ length: n }, (_, k) => ({ names: n === 2 ? [LONG[2 * k], LONG[2 * k + 1]] : [LONG[k]], value: 1534, note: '340 roem · 2 pitten', color: 'var(--wij)', top: !k })),
});
const rows = n => card({
  game: 'Toepen', title: `${LONG[1]} wint het spel`, sub: '23 potjes getoept en gebluft, en toen was er nog maar één.', // the longest of toepen's lines
  rows: LONG.slice(0, n).map((name, k) => ({ name, player: { name, bot: k % 2 === 1, emoji: '👴' }, value: 9 + k, limit: 15, top: !k, out: !!k })),
});
const inside = (a, b) => a.x >= b.x - 0.5 && a.y >= b.y - 0.5 && a.x + a.w <= b.x + b.w + 0.5 && a.y + a.h <= b.y + b.h + 0.5;
const apart = (a, b) => a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y;

// Every text fits the width it was given and stays on the card; the score
// boxes or rows lie inside the panel and apart from each other and from the
// texts above them. Klaverjas with two scores of two names, three and
// four; toepen with two to six rows; names of 20 letters. A few ms.
test('the card keeps every text and score inside its room', () => {
  for (const c of [boxes(2), boxes(3), boxes(4), ...[2, 3, 4, 5, 6].map(rows)]) {
    const ops = layout(c, measure);
    const label = `${c.game} ${(c.scores || c.rows).length}`;
    for (const o of ops.filter(o => o.t === 'text')) {
      const w = measure(o.text, o.size);
      assert.ok(w <= o.max + 0.5, `${label}: "${o.text}" is ${w} wide, room ${o.max}`);
      const x0 = o.align === 'center' ? o.x - w / 2 : o.align === 'right' ? o.x - w : o.x;
      assert.ok(x0 >= 40 && x0 + w <= SIZE - 40 && o.y - o.size / 2 >= 0 && o.y + o.size / 2 <= SIZE, `${label}: "${o.text}" off the card`);
    }
    const [panel, ...shapes] = ops.filter(o => o.t === 'rect' && o.r !== 3);
    assert.equal(shapes.length, (c.scores || c.rows).length, label);
    const above = Math.max(...ops.filter(o => o.t === 'text' && o.text === c.sub).map(o => o.y + o.size / 2));
    shapes.forEach((a, i) => {
      assert.ok(inside(a, panel) && a.y > above, `${label}: score ${i} out of its place`);
      shapes.slice(i + 1).forEach(b => assert.ok(apart(a, b), `${label}: scores overlap`));
    });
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
