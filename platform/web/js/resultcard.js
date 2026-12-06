// Deel uitslag (docs/frontend.md#game-over): the result of a match as a
// square picture in the look of the game-over screen, drawn on a canvas in
// the browser and handed to the device's share sheet with the game's line
// and the site's address, or saved where the browser cannot share a file.
// Nothing goes to the server. panels.shareResult imports it at the first
// tap, so no page load fetches it. layout() is pure: what the card shows,
// as shapes that paint() draws (test/ui/resultcard.test.mjs).
import { toast, shareSheet, faceOf } from './util.js';
import { COLORS, scale } from './chart.js';

export const SIZE = 1080;                  // the card's width and height, in pixels
const M = 60;                              // the margin around the panel
const PAD = 40;                            // the panel's padding
export const INNER = SIZE - 2 * (M + PAD); // the width inside the panel
const TOP = 132;                           // the panel's top and bottom
const BOTTOM = 950;
const GOLD = ['#fff2c4', '#f6c94f', '#c98a1d']; // the game-over title's gold

// The largest size from max down to min at which text fits width w; else
// text shortened with an ellipsis at min, a bot's " (AI)" kept.
// measure(text, size, weight) is a text's width in pixels.
export function fit(measure, text, w, max, min, weight) {
  for (let size = max; ; size = Math.max(min, size - 2)) {
    if (measure(text, size, weight) <= w) return { text, size };
    if (size === min) break;
  }
  const [, head, ai = ''] = /^(.*?)( \(AI\))?$/.exec(text);
  let base = head;
  // By characters, not code units: an emoji in a name stays whole.
  while (base && measure(base.trimEnd() + '…' + ai, min, weight) > w) base = Array.from(base).slice(0, -1).join('');
  return { text: base.trimEnd() + '…' + ai, size: min };
}

// The title on one line, or on two: split after its " en ", so that no
// name breaks ("Anna en / Kees winnen"), else at the space nearest its
// middle.
function titleLines(measure, title) {
  if (measure(title, 64, 900) <= INNER) return [fit(measure, title, INNER, 88, 64, 900)];
  const en = title.indexOf(' en ');
  const mid = i => Math.abs(i - title.length / 2);
  const cut = en > 0 ? en + 3 : [...title.matchAll(/ /g)].map(m => m.index).sort((a, b) => mid(a) - mid(b))[0];
  if (cut === undefined) return [fit(measure, title, INNER, 64, 40, 900)];
  const lines = [title.slice(0, cut), title.slice(cut + 1)].map(t => fit(measure, t, INNER, 72, 40, 900));
  const size = Math.min(...lines.map(l => l.size));
  return lines.map(l => ({ ...l, size }));
}

// What the card shows, as shapes for paint(), from card: game (its name),
// cta and site (under the panel: "Zelf klaverjassen?" and the site's host),
// emoji (over the title, or none), title, win (a gold title), sub, the
// scores as boxes ({names, value, note, color, top}: klaverjas) or as the
// course of the match (toepen: course(), below), date and seed. A colour
// may name the site's stylesheet: var(--…).
export function layout(card, measure) {
  const ops = [{ t: 'bg' }];
  const text = (s, x, y, size, weight, color, align = 'center', max = INNER, alpha = 1) =>
    ops.push({ t: 'text', text: s, x, y, size, weight, color, align, max, alpha });
  // The brand: the site's icon and the game's name, in gold.
  const brand = fit(measure, card.game, 700, 54, 36, 900);
  const bx = (SIZE - (82 + measure(brand.text, brand.size, 900))) / 2;
  ops.push({ t: 'icon', x: bx, y: 34, size: 64 });
  text(brand.text, bx + 82, 68, brand.size, 900, 'gold', 'left', 700);
  // The panel, as the game-over dialog.
  ops.push({ t: 'rect', x: M, y: TOP, w: SIZE - 2 * M, h: BOTTOM - TOP, r: 44, fill: 'var(--panel-solid)', stroke: 'rgba(255, 255, 255, 0.1)', line: 2 });
  const first = ops.length;
  let y = TOP + PAD;
  if (card.emoji) {
    text(card.emoji, SIZE / 2, y + 46, 84, 400, 'var(--ink)');
    y += 100;
  }
  for (const l of titleLines(measure, card.title)) {
    text(l.text, SIZE / 2, y + l.size * 0.55, l.size, 900, card.win ? 'gold' : 'var(--ink)');
    y += l.size * 1.1;
  }
  if (card.sub) {
    const f = fit(measure, card.sub, INNER, 32, 22, 700);
    text(f.text, SIZE / 2, y + 26, f.size, 700, 'var(--ink-2)');
    y += 52;
  }
  // The scores under them, and the whole in the middle of the panel, over
  // the date and the seed, small, at its foot.
  const foot = [card.date, card.seed ? `seed ${card.seed}` : ''].filter(Boolean).join(' · ');
  const end = BOTTOM - PAD - (foot ? 40 : 0);
  if (card.course) course(ops, text, card.course, measure, y + 36, end);
  else boxes(ops, text, card.scores || [], measure, y + 36);
  const low = o => (o.pts ? Math.max(...o.pts.map(p => p[1])) : o.y + (o.h ?? o.r ?? o.size / 2));
  const dy = (end - Math.max(...ops.slice(first).map(low))) / 2;
  for (const o of ops.slice(first)) {
    if (o.pts) o.pts = o.pts.map(([px, py]) => [px, py + dy]);
    else o.y += dy;
  }
  if (foot) text(foot, SIZE / 2, BOTTOM - PAD + 4, 24, 600, 'var(--ink-3)');
  // Under the panel: the invitation and the site's address.
  const cta = card.cta ? card.cta + ' ' : '';
  const size = fit(measure, cta + card.site, SIZE - 2 * M, 38, 24, 800).size;
  const cx = (SIZE - measure(cta + card.site, size, 800)) / 2;
  if (cta) text(cta, cx, 1012, size, 800, 'var(--ink-2)', 'left', SIZE - 2 * M);
  text(card.site, cx + measure(cta, size, 800), 1012, size, 800, 'gold', 'left', SIZE - 2 * M);
  return ops;
}

// Klaverjas's score boxes side by side with a dash between them, from top:
// the names in their colour, the score and a note (roem, pits); a gold ring
// around the winner's. Under the longest title there is room for them.
function boxes(ops, text, scores, measure, top) {
  const n = scores.length || 1;
  const gap = n > 2 ? 44 : 72;
  const w = (INNER - gap * (n - 1)) / n;
  const lines = Math.max(1, ...scores.map(b => b.names.length));
  const h = 30 + lines * 46 + 116 + (scores.some(b => b.note) ? 42 : 0) + 30;
  scores.forEach((b, i) => {
    const x = M + PAD + i * (w + gap);
    const room = w - 36;
    if (i) text('–', x - gap / 2, top + h / 2, 52, 400, 'var(--ink-3)');
    ops.push({ t: 'rect', x, y: top, w, h, r: 36, fill: 'rgba(255, 255, 255, 0.05)', ...(b.top ? { stroke: 'var(--gold)', line: 4 } : {}) });
    const put = (s, y, max, min, weight, color) => {
      const f = fit(measure, s, room, max, min, weight);
      text(f.text, x + w / 2, top + y, f.size, weight, color, 'center', room);
    };
    b.names.forEach((name, j) => put(name, 53 + j * 46, 36, 22, 800, b.color));
    put(String(b.value), 90 + lines * 46, 100, 40, 900, 'var(--ink)');
    if (b.note) put(b.note, 166 + lines * 46, 28, 18, 700, 'var(--ink-3)');
  });
}

// Toepen's course of the match from top to end (docs/frontend.md#game-over),
// from c: lines, the key in its order ({k, name, player, value, top, out}:
// line k, the winner's trophy, the name and points of a player who is out
// dimmed as on the screen, the face kept in its line's colour), pts (pts[i][k]: line k's points after i rounds), ends (the last
// i each line reaches) and limit ({value, label}, dashed). Two keys to a
// row, each with the face in its line's colour, and under them the chart
// of the screen's Verloop (chart.js) on its scale, with no chart before the
// first round. Line k has slot k of the screen's colours.
function course(ops, text, c, measure, top, end) {
  const { lines, pts } = c;
  const color = k => COLORS[k % COLORS.length];
  const x0 = M + PAD;
  const gap = 40;
  const kw = (INNER - gap) / 2;
  const kh = 58;
  const d = 44;
  lines.forEach((l, j) => {
    const x = x0 + (j % 2) * (kw + gap);
    const cy = top + Math.floor(j / 2) * kh + kh / 2;
    const alpha = l.out ? 0.6 : 1;
    ops.push({ t: 'face', x: x + d / 2, y: cy, r: d / 2, fill: color(l.k), text: faceOf(l.player) });
    text(String(l.value), x + kw, cy, 32, 800, 'var(--ink)', 'right', 64, alpha);
    const nameX = x + d + 14;
    const room = x + kw - 76 - (l.top ? 48 : 0) - nameX;
    const f = fit(measure, l.name, room, 30, 22, 800);
    text(f.text, nameX, cy, f.size, 800, 'var(--ink)', 'left', room, alpha);
    if (l.top) text('🏆', nameX + measure(f.text, f.size, 800) + 26, cy, 30, 400, 'var(--ink)', 'center', 40);
  });
  const N = pts.length - 1;
  const n = lines.length;
  if (N < 1 || !n) return;
  const boxY = top + Math.ceil(n / 2) * kh + 16;
  ops.push({ t: 'rect', x: x0, y: boxY, w: INNER, h: end - boxY, r: 28, fill: 'rgba(255, 255, 255, 0.04)' });
  const { yMin, yMax, ticks } = scale(pts.flat(), c.limit?.value);
  const left = x0 + 24 + 14 * Math.max(...ticks.map(v => String(v).length));
  const right = x0 + INNER - 32;
  const pt = boxY + 32;
  const pb = end - 62;
  const x = i => left + (i / N) * (right - left);
  const y = v => pt + ((yMax - v) / (yMax - yMin || 1)) * (pb - pt);
  const line = (p, stroke, width, dash) => ops.push({ t: 'path', pts: p, stroke, line: width, dash });
  for (const v of ticks) {
    line([[left, y(v)], [right, y(v)]], 'rgba(255, 255, 255, 0.08)', 2);
    text(String(v), left - 12, y(v), 22, 600, 'var(--ink-3)', 'right', left - x0 - 18);
  }
  const every = [1, 2, 5, 10, 20, 50, 100].find(e => ((right - left) / N) * e >= 56) || 100;
  for (let i = 0; i <= N; i += every) text(String(i), x(i), end - 26, 22, 600, 'var(--ink-3)', 'center', 56);
  // The limit's label under its line, at the left: a dot ends at or over
  // the limit (a player out) or at the right (the winner), so none is there.
  if (c.limit) {
    line([[left, y(c.limit.value)], [right, y(c.limit.value)]], 'var(--ink-2)', 3, [10, 8]);
    text(c.limit.label, left + 8, y(c.limit.value) + 36, 22, 700, 'var(--ink-2)', 'left', right - left - 16);
  }
  // The lines in seat order, the same for everyone, equal ones side by
  // side, then a dot at each one's end.
  const ks = lines.map(l => l.k).sort((a, b) => a - b);
  const last = k => Math.min(N, c.ends?.[k] ?? N);
  const dodge = k => (k - (n - 1) / 2) * 4;
  for (const k of ks) line(pts.slice(0, last(k) + 1).map((p, i) => [x(i), y(p[k]) + dodge(k)]), color(k), 6);
  for (const k of ks) ops.push({ t: 'dot', x: x(last(k)), y: y(pts[last(k)][k]) + dodge(k), r: 10, fill: color(k), stroke: 'var(--panel-solid)', line: 4 });
}

// Draws layout()'s shapes on ctx in font (a CSS font family), with the
// site's colours from its stylesheet; icon is an image or null.
export function paint(ctx, ops, icon, font) {
  const root = getComputedStyle(document.documentElement);
  const css = c => c.replace(/var\((--[\w-]+)\)/g, (_, v) => root.getPropertyValue(v).trim() || '#888');
  const grad = (y0, y1, stops) => {
    const g = ctx.createLinearGradient(0, y0, 0, y1);
    stops.forEach((c, i) => g.addColorStop(i / (stops.length - 1), css(c)));
    return g;
  };
  const write = (o, color) => {
    ctx.font = `${o.weight} ${o.size}px ${font}`;
    ctx.textAlign = o.align;
    ctx.textBaseline = 'middle';
    ctx.fillStyle = color;
    ctx.fillText(o.text, o.x, o.y);
  };
  for (const o of ops) {
    ctx.save();
    ctx.globalAlpha = o.alpha ?? 1;
    if (o.t === 'bg') {
      ctx.fillStyle = grad(0, SIZE, ['var(--felt-3)', 'var(--bg)', 'var(--bg-2)']);
      ctx.fillRect(0, 0, SIZE, SIZE);
    } else if (o.t === 'rect') {
      ctx.beginPath();
      if (ctx.roundRect) ctx.roundRect(o.x, o.y, o.w, o.h, o.r);
      else ctx.rect(o.x, o.y, o.w, o.h); // Safari before 16: square corners
      ctx.fillStyle = css(o.fill);
      ctx.fill();
      ctx.lineWidth = o.line;
      ctx.strokeStyle = css(o.stroke || 'transparent');
      if (o.stroke) ctx.stroke();
    } else if (o.t === 'path') {
      ctx.beginPath();
      o.pts.forEach(([x, y], i) => (i ? ctx.lineTo(x, y) : ctx.moveTo(x, y)));
      ctx.lineWidth = o.line;
      ctx.lineCap = ctx.lineJoin = 'round';
      ctx.setLineDash(o.dash || []);
      ctx.strokeStyle = css(o.stroke);
      ctx.stroke();
    } else if (o.t === 'face' || o.t === 'dot') {
      ctx.beginPath();
      ctx.arc(o.x, o.y, o.r, 0, 2 * Math.PI);
      ctx.fillStyle = css(o.fill);
      ctx.fill();
      if (o.stroke) {
        ctx.lineWidth = o.line;
        ctx.strokeStyle = css(o.stroke);
        ctx.stroke();
      }
      if (o.text) write({ ...o, size: o.r, weight: 900, align: 'center' }, '#fff');
    } else if (o.t === 'icon' && icon) {
      try { ctx.drawImage(icon, o.x, o.y, o.size, o.size); } catch { /* an icon the browser cannot draw: none */ }
    } else if (o.t === 'text' && o.color === 'gold') {
      ctx.shadowColor = 'rgba(60, 30, 0, 0.5)';
      ctx.shadowOffsetY = Math.max(2, o.size / 20);
      write(o, grad(o.y - o.size / 2, o.y + o.size / 2, GOLD));
    } else if (o.t === 'text') write(o, css(o.color));
    ctx.restore();
  }
}

// The site's icon (its link rel=icon), or null.
async function siteIcon() {
  const href = document.querySelector('link[rel~="icon"]')?.href;
  if (!href) return null;
  const img = new Image(128, 128);
  img.src = href;
  return img.decode().then(() => img, () => null);
}

// The card as a PNG blob, drawn once the site's fonts are there.
export async function render(card) {
  await document.fonts?.ready;
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = SIZE;
  const ctx = canvas.getContext('2d');
  const font = getComputedStyle(document.documentElement).getPropertyValue('--font').trim() || 'system-ui, sans-serif';
  const measure = (text, size, weight) => {
    ctx.font = `${weight} ${size}px ${font}`;
    return ctx.measureText(text).width;
  };
  paint(ctx, layout(card, measure), await siteIcon(), font);
  const blob = await new Promise(done => canvas.toBlob(done, 'image/png'));
  if (!blob) throw new Error('no PNG');
  return blob;
}

let busy = false; // a card on its way: another tap waits for it

// Shares card (as layout() reads it, with link: the site's address): the
// picture, the game's line and the address in the share sheet; in an app
// whose shell takes no file (mobile.js), the line and the address; where
// neither can be shared, the picture is saved.
export async function share(card) {
  if (busy) return;
  busy = true;
  try {
    const date = new Date().toLocaleDateString('nl-NL', { day: 'numeric', month: 'long', year: 'numeric' });
    const blob = await render({ date, ...card, site: new URL(card.link).host });
    const name = `${card.game.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-uitslag.png`;
    const data = { files: [new File([blob], name, { type: 'image/png' })], text: card.cta, url: card.link };
    const shared = navigator.canShare?.(data) ? await shareSheet(data)
      : !!globalThis.KJ_APP && await shareSheet({ text: card.cta, url: card.link });
    if (!shared) save(blob, name);
  } finally {
    busy = false;
  }
}

function save(blob, name) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60000);
  toast('Afbeelding opgeslagen', { sub: name });
}
