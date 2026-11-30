// Deel uitslag (docs/frontend.md#game-over): the result of a match as a
// square picture in the look of the game-over screen, drawn on a canvas in
// the browser and handed to the device's share sheet with the game's line
// and the site's address, or saved where the browser cannot share a file.
// Nothing goes to the server. panels.shareResult imports it at the first
// tap, so no page load fetches it. layout() is pure: what the card shows,
// as shapes that paint() draws (test/ui/resultcard.test.mjs).
import { toast, shareSheet, faceOf } from './util.js';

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
// scores as boxes ({names, value, note, color, top}: klaverjas) or rows
// ({name, player, value, limit, top, out}: toepen), date and seed. A
// colour may name the site's stylesheet: var(--…).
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
  (card.rows ? rows : boxes)(ops, text, card.rows || card.scores || [], measure, y + 36, end);
  const dy = (end - Math.max(...ops.slice(first).map(o => o.y + (o.h ?? o.r ?? o.size / 2)))) / 2;
  for (const o of ops.slice(first)) o.y += dy;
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

// Toepen's standings from top to at most end, a row per player: the face,
// the name, the winner's trophy, the meter of penalty points up to the
// limit and the points. A player who is out is dimmed, as on the screen.
function rows(ops, text, list, measure, top, end) {
  const n = list.length || 1;
  const h = Math.min(100, (end - top - 12 * (n - 1)) / n);
  const x = M + PAD;
  const right = x + INNER - 18;
  const meterX = right - 84 - 220;
  const cupX = meterX - 14 - h * 0.25;
  const d = h * 0.62;
  list.forEach((r, i) => {
    const y = top + i * (h + 12);
    const cy = y + h / 2;
    const alpha = r.out ? 0.6 : 1;
    ops.push({ t: 'rect', x, y, w: INNER, h, r: h * 0.26, fill: r.top ? 'rgba(242, 193, 78, 0.16)' : 'var(--soft)' });
    ops.push({ t: 'face', x: x + 18 + d / 2, y: cy, r: d / 2, fill: (r.player?.bot && r.player.color) || '#3f6d5e', text: faceOf(r.player), alpha });
    const nameX = x + 34 + d;
    const f = fit(measure, r.name, cupX - h * 0.3 - nameX, Math.min(38, h * 0.42), Math.min(26, h * 0.3), 800);
    text(f.text, nameX, cy, f.size, 800, 'var(--ink)', 'left', cupX - h * 0.3 - nameX, alpha);
    if (r.top) text('🏆', cupX, cy, h * 0.42, 400, 'var(--ink)', 'center', h * 0.5);
    const L = Math.max(1, r.limit);
    const pw = (220 - (L - 1) * 4) / L;
    for (let j = 0; j < L; j++) {
      ops.push({ t: 'rect', x: meterX + j * (pw + 4), y: cy - h * 0.16, w: pw, h: h * 0.32, r: 3, fill: j < r.value ? 'var(--zij)' : 'rgba(255, 255, 255, 0.14)', alpha });
    }
    text(String(r.value), right, cy, Math.min(44, h * 0.46), 800, 'var(--ink)', 'right', 70, alpha);
  });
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
    } else if (o.t === 'face') {
      ctx.beginPath();
      ctx.arc(o.x, o.y, o.r, 0, 2 * Math.PI);
      ctx.fillStyle = css(o.fill);
      ctx.fill();
      write({ ...o, size: o.r, weight: 900, align: 'center' }, '#fff');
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
