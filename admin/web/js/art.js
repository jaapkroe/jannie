// The admin page's illustrations and icons, drawn here as SVG and themed
// by the classes of admin.css (a-*, ico, and a game's hue h-*), never by
// colours in the markup: the games' little pictures, the screens' heads,
// the empty and failing states, the hero of Start, and the line icons.

const NS = 'http://www.w3.org/2000/svg';

// An SVG element with attributes and children.
export function s(tag, attrs = {}, ...kids) {
  const el = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) if (v != null) el.setAttribute(k, v);
  for (const kid of kids.flat()) if (kid) el.append(kid);
  return el;
}

const box = (w, h, cls, ...kids) => s('svg', { viewBox: `0 0 ${w} ${h}`, class: cls, 'aria-hidden': 'true', focusable: 'false' }, ...kids);
const g = (attrs, ...kids) => s('g', attrs, ...kids);

// The suits, about 18 units high around (0, 0).
const SUIT = {
  club: () => g({}, s('circle', { cx: 0, cy: -4.5, r: 4.3 }), s('circle', { cx: -4.6, cy: 1.6, r: 4.3 }), s('circle', { cx: 4.6, cy: 1.6, r: 4.3 }),
    s('path', { d: 'M-1.3 1 L1.3 1 L2.8 9 L-2.8 9 Z' })),
  spade: () => s('path', { d: 'M0 -9C4 -5 9 -2 9 2.5a4.3 4.3 0 0 1-7.4 3L3 9H-3l1.4-3.5A4.3 4.3 0 0 1-9 2.5C-9-2-4-5 0-9Z' }),
  heart: () => s('path', { d: 'M0 8C-5 4-9 1-9-3a4.5 4.5 0 0 1 9-1.5A4.5 4.5 0 0 1 9-3c0 4-4 7-9 11Z' }),
  diamond: () => s('path', { d: 'M0-9 7 0 0 9-7 0Z' }),
};
const suit = (name, x, y, k, cls) => g({ transform: `translate(${x} ${y}) scale(${k})`, class: cls }, SUIT[name]());

// A playing card w × h at (x, y), turned by deg about its bottom centre,
// its face paper or a tint, with a suit in the middle.
function card(x, y, w, h, deg, face, pip) {
  const cx = x + w / 2, by = y + h;
  return g({ transform: `rotate(${deg} ${cx} ${by})` },
    s('rect', { x, y, width: w, height: h, rx: Math.max(3, w / 6), class: face }),
    face === 'a-paper' ? s('rect', { x, y, width: w, height: h, rx: Math.max(3, w / 6), class: 'a-edge' }) : null,
    pip ? suit(pip, cx, y + h * 0.48, w / 30, 'a-c') : null);
}

// A four-pointed sparkle of size r at (x, y).
const sparkle = (x, y, r, cls = 'a-spark') =>
  s('path', { class: cls, d: `M${x} ${y - r}Q${x} ${y} ${x + r} ${y}Q${x} ${y} ${x} ${y + r}Q${x} ${y} ${x - r} ${y}Q${x} ${y} ${x} ${y - r}Z` });

// A game's picture, 64 × 64, in its hue: klaverjas a fan with a club,
// toepen two cards and the matches it counts with, bridge four cards
// with a spade, any other game a die before a card.
export function gameArt(game, hue) {
  const k = { klaverjas: klaverjas, toepen: toepen, bridge: bridge }[game] || other;
  return box(64, 64, `art h-${hue}`, k());
}
function klaverjas() {
  return g({}, card(19, 14, 24, 33, -18, 'a-t2'), card(20, 12, 24, 33, 16, 'a-t2'), card(20, 13, 24, 34, 0, 'a-paper', 'club'));
}
function toepen() {
  const match = (x, y, deg) => g({ transform: `rotate(${deg} ${x} ${y})` },
    s('rect', { x, y, width: 26, height: 3.4, rx: 1.7, class: 'a-t2' }), s('circle', { cx: x + 26, cy: y + 1.7, r: 2.9, class: 'a-c' }));
  return g({}, card(14, 9, 22, 31, -12, 'a-t2'), card(24, 9, 22, 31, 10, 'a-paper', 'heart'),
    match(13, 46, -4), match(15, 52, 3), match(20, 57, -2));
}
function bridge() {
  return g({}, card(19, 15, 22, 31, -27, 'a-t2'), card(20, 14, 22, 31, -9, 'a-t2'), card(21, 14, 22, 31, 9, 'a-t2'),
    card(21, 13, 22, 32, 25, 'a-paper', 'spade'));
}
function other() {
  const pip = (x, y) => s('circle', { cx: x, cy: y, r: 2.3, class: 'a-c' });
  return g({}, card(13, 12, 22, 31, -14, 'a-t2'),
    g({ transform: 'rotate(10 38 38)' }, s('rect', { x: 24, y: 24, width: 28, height: 28, rx: 7, class: 'a-paper' }),
      s('rect', { x: 24, y: 24, width: 28, height: 28, rx: 7, class: 'a-edge' }), pip(31, 31), pip(38, 38), pip(45, 45), pip(45, 31), pip(31, 45)));
}

// Start's hero, 300 × 170: a table with a card of each game, a little
// chart floating over it, sparkles.
export function heroArt() {
  return box(300, 170, 'art',
    s('ellipse', { cx: 150, cy: 150, rx: 128, ry: 18, class: 'a-shade' }),
    s('ellipse', { cx: 150, cy: 138, rx: 128, ry: 26, class: 'a-white' }),
    g({ class: 'h-peri' }, card(96, 66, 40, 56, -22, 'a-t2'), card(98, 64, 40, 56, -8, 'a-paper', 'spade')),
    g({ class: 'h-peach' }, card(132, 62, 40, 56, 6, 'a-paper', 'heart')),
    g({ class: 'h-mint' }, card(166, 66, 40, 56, 20, 'a-paper', 'club')),
    g({ transform: 'translate(206 14) rotate(6)' },
      s('rect', { x: 0, y: 0, width: 74, height: 54, rx: 12, class: 'a-white' }),
      s('rect', { x: 0, y: 0, width: 74, height: 54, rx: 12, class: 'a-edge' }),
      g({ class: 'h-mint' }, s('path', { d: 'M10 40 22 30 33 34 46 20 62 24', class: 'a-cs' })),
      g({ class: 'h-peach' }, s('path', { d: 'M10 44 24 40 36 42 50 34 62 36', class: 'a-cs' }))),
    g({ transform: 'translate(22 34)' },
      s('circle', { cx: 22, cy: 22, r: 22, class: 'a-white' }),
      g({ class: 'h-peri' }, s('path', { d: 'M22 6a16 16 0 0 1 15.2 11', class: 'a-cs' })),
      g({ class: 'h-peach' }, s('path', { d: 'M38 22a16 16 0 0 1-9 14.4', class: 'a-cs' })),
      g({ class: 'h-mint' }, s('path', { d: 'M24.5 37.8A16 16 0 1 1 18 6.5', class: 'a-cs' }))),
    sparkle(190, 92, 6), sparkle(86, 112, 5), sparkle(282, 88, 5), sparkle(78, 24, 4));
}

// The screens' heads, 64 × 64: a pastel tile each, with Statistieken's
// bars in the games' hues, the Klassement's podium and star, the list of
// Partijen, Feedback's speech bubbles, the flag of Meldingen.
export function headArt(screen) {
  const tile = cls => s('rect', { width: 64, height: 64, rx: 18, class: cls });
  const paper = (x, y, w, hh, r = 4) => s('rect', { x, y, width: w, height: hh, rx: r, class: 'a-paper' });
  const draw = {
    statistieken: () => g({}, tile('a-sky'), paper(10, 13, 44, 38, 9),
      g({ class: 'h-mint' }, s('rect', { x: 17, y: 31, width: 6, height: 13, rx: 3, class: 'a-c' })),
      g({ class: 'h-peach' }, s('rect', { x: 26, y: 21, width: 6, height: 23, rx: 3, class: 'a-c' })),
      g({ class: 'h-peri' }, s('rect', { x: 35, y: 26, width: 6, height: 18, rx: 3, class: 'a-c' })),
      s('circle', { cx: 46.5, cy: 21.5, r: 4, class: 'a-sky' }), s('path', { d: 'M46.5 17.5a4 4 0 0 1 4 4h-4z', class: 'a-sky-i' }),
      sparkle(55, 9, 4)),
    klassement: () => g({}, tile('a-lilac'),
      paper(9, 38, 15, 17), paper(25, 30, 14, 25), paper(40, 42, 15, 13),
      s('text', { x: 16.5, y: 50.5, 'text-anchor': 'middle', class: 'a-lilac-i art-num' }, '2'),
      s('text', { x: 32, y: 45.5, 'text-anchor': 'middle', class: 'a-lilac-i art-num' }, '1'),
      s('text', { x: 47.5, y: 52.5, 'text-anchor': 'middle', class: 'a-lilac-i art-num' }, '3'),
      s('path', { d: 'M32 9.5l2.6 5.3 5.8.8-4.2 4.1 1 5.8-5.2-2.7-5.2 2.7 1-5.8-4.2-4.1 5.8-.8z', class: 'a-gold' }),
      sparkle(13, 17, 3.5), sparkle(52, 23, 3.5)),
    partijen: () => g({}, tile('a-rose'),
      ['h-mint', 'h-peach', 'h-peri'].map((hue, k) => g({ class: hue }, paper(11, 13 + 14 * k, 42, 10, 5),
        s('circle', { cx: 17.5, cy: 18 + 14 * k, r: 2.6, class: 'a-c' }), s('rect', { x: 23, y: 16.8 + 14 * k, width: 22 - 6 * k, height: 2.4, rx: 1.2, class: 'a-t2' })))),
    feedback: () => g({}, tile('a-sand'),
      s('path', { d: 'M14 12h28a6 6 0 0 1 6 6v12a6 6 0 0 1-6 6H27l-7 6v-6h-6a6 6 0 0 1-6-6V18a6 6 0 0 1 6-6z', class: 'a-paper' }),
      s('path', { d: 'M15 21h24M15 28h15', class: 'a-pline' }),
      s('path', { d: 'M38 34h12a5 5 0 0 1 5 5v5a5 5 0 0 1-5 5h-1v5l-5-5h-6a5 5 0 0 1-5-5v-5a5 5 0 0 1 5-5z', class: 'a-lilac-i' })),
    meldingen: () => g({}, tile('a-rose'),
      s('rect', { x: 16, y: 11, width: 4.5, height: 43, rx: 2.25, class: 'a-rose-i' }),
      s('path', { d: 'M20.5 14c7-4 12 3 19 0s9 0 9 0v19s-2-3-9 0-12-4-19 0z', class: 'a-paper' }),
      s('path', { d: 'M27 22h14M27 28h9', class: 'a-pline' }),
      sparkle(52, 46, 4), sparkle(10, 20, 3)),
  }[screen];
  return box(64, 64, 'art', draw ? draw() : null);
}

// No matches: an empty table, a magnifier over a card's outline.
export function emptyArt() {
  return box(180, 128, 'art',
    s('ellipse', { cx: 90, cy: 108, rx: 76, ry: 13, class: 'a-shade' }),
    s('ellipse', { cx: 90, cy: 100, rx: 76, ry: 16, class: 'a-lilac' }),
    s('rect', { x: 66, y: 34, width: 40, height: 56, rx: 8, class: 'a-paper' }),
    s('rect', { x: 66, y: 34, width: 40, height: 56, rx: 8, class: 'a-edge' }),
    s('path', { d: 'M78 52h16M78 62h10', class: 'a-pline' }),
    s('circle', { cx: 112, cy: 44, r: 16, class: 'a-sky' }), s('circle', { cx: 112, cy: 44, r: 16, class: 'a-line' }),
    s('path', { d: 'M124 56l12 12', class: 'a-line' }),
    sparkle(48, 40, 6), sparkle(142, 26, 5), sparkle(40, 76, 4));
}

// A log that cannot be read: a sheet with a torn corner and a warning.
export function errorArt() {
  return box(180, 128, 'art',
    s('ellipse', { cx: 90, cy: 112, rx: 60, ry: 10, class: 'a-shade' }),
    s('path', { d: 'M60 16h44l18 18v66a8 8 0 0 1-8 8H60a8 8 0 0 1-8-8V24a8 8 0 0 1 8-8z', class: 'a-paper' }),
    s('path', { d: 'M60 16h44l18 18v66a8 8 0 0 1-8 8H60a8 8 0 0 1-8-8V24a8 8 0 0 1 8-8z', class: 'a-edge' }),
    s('path', { d: 'M104 16v12a6 6 0 0 0 6 6h12', class: 'a-edge' }),
    s('path', { d: 'M64 48h40M64 60h30M64 72h36', class: 'a-pline' }),
    s('circle', { cx: 120, cy: 86, r: 18, class: 'a-rose' }),
    s('path', { d: 'M120 77v11', class: 'a-line err-mark' }), s('circle', { cx: 120, cy: 95, r: 1.8, class: 'a-rose-i' }),
    sparkle(40, 36, 5), sparkle(146, 40, 4));
}

// The machine: a server with a pulse.
export function machineArt() {
  return box(44, 44, 'art',
    s('rect', { x: 0, y: 0, width: 44, height: 44, rx: 14, class: 'a-lilac' }),
    s('rect', { x: 10, y: 10, width: 24, height: 10, rx: 3, class: 'a-white' }),
    s('rect', { x: 10, y: 24, width: 24, height: 10, rx: 3, class: 'a-white' }),
    s('circle', { cx: 15, cy: 15, r: 1.6, class: 'a-lilac-i' }), s('circle', { cx: 15, cy: 29, r: 1.6, class: 'a-lilac-i' }),
    s('path', { d: 'M20 15h10M20 29h10', class: 'a-line' }));
}

// The line icons, 24 × 24, stroked in the text's colour.
const ICONS = {
  start: 'M4 11 12 4.5 20 11v8a1.5 1.5 0 0 1-1.5 1.5H15v-6H9v6H5.5A1.5 1.5 0 0 1 4 19z',
  statistieken: 'M4 20h16M7.5 16v-5M12 16V7M16.5 16v-8',
  klassement: 'M8 4h8v5a4 4 0 0 1-8 0zM8 6H5.5a2.5 2.5 0 0 0 2.6 4M16 6h2.5a2.5 2.5 0 0 1-2.6 4M12 13v3.5M8.5 20h7M10 16.5h4V20h-4z',
  partijen: 'M10 3.5h8.5a2 2 0 0 1 2 2V16M5.5 7h8a2 2 0 0 1 2 2v10.5a2 2 0 0 1-2 2h-8a2 2 0 0 1-2-2V9a2 2 0 0 1 2-2z',
  feedback: 'M5 4.5h14a2 2 0 0 1 2 2V15a2 2 0 0 1-2 2h-7l-4.5 3.5V17H5a2 2 0 0 1-2-2V6.5a2 2 0 0 1 2-2zM8 9h8M8 12.5h5',
  cards: 'M10 3.5h8.5a2 2 0 0 1 2 2V16M5.5 7h8a2 2 0 0 1 2 2v10.5a2 2 0 0 1-2 2h-8a2 2 0 0 1-2-2V9a2 2 0 0 1 2-2z',
  people: 'M9 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 20a6.5 6.5 0 0 1 13 0M16 4.3a3.5 3.5 0 0 1 0 6.4M18.5 14.5A6.5 6.5 0 0 1 21.5 20',
  flag: 'M5 21V4.5M5 4.5c4-2 6 2 10 0s4 0 4 0v9s-1-2-4 0-6-2-10 0',
  clock: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 7.5V12l3 2',
  chat: 'M5 4.5h14a2 2 0 0 1 2 2V15a2 2 0 0 1-2 2h-7l-4.5 3.5V17H5a2 2 0 0 1-2-2V6.5a2 2 0 0 1 2-2z',
  power: 'M12 3v8M7 6.3a7.5 7.5 0 1 0 10 0',
  pulse: 'M3 12h4l2.5-6 4 12 2.5-6H21',
  chip: 'M8 7h8a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1V8a1 1 0 0 1 1-1zM10 3.5V7M14 3.5V7M10 17v3.5M14 17v3.5M3.5 10H7M3.5 14H7M17 10h3.5M17 14h3.5',
  disk: 'M12 8c4.4 0 8-1.3 8-3s-3.6-3-8-3-8 1.3-8 3 3.6 3 8 3zM4 5v14c0 1.7 3.6 3 8 3s8-1.3 8-3V5M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3',
  copy: 'M9 9h10a1.5 1.5 0 0 1 1.5 1.5v9A1.5 1.5 0 0 1 19 21H9a1.5 1.5 0 0 1-1.5-1.5v-9A1.5 1.5 0 0 1 9 9zM15.5 9V5A1.5 1.5 0 0 0 14 3.5H5A1.5 1.5 0 0 0 3.5 5v9A1.5 1.5 0 0 0 5 15.5h2.5',
  check: 'M5 12.5l4.5 4.5L19 7.5',
  up: 'M12 19V5M6 11l6-6 6 6',
  down: 'M12 5v14M6 13l6 6 6-6',
  level: 'M5 12h14',
  left: 'M15 5l-7 7 7 7',
  right: 'M9 5l7 7-7 7',
  arrow: 'M5 12h14M13 6l6 6-6 6',
  back: 'M19 12H5M11 6l-6 6 6 6',
};
export const icon = (name, cls = '') => box(24, 24, `ico ${cls}`.trim(), s('path', { d: ICONS[name] }));
