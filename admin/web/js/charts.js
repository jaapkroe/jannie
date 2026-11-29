// The admin page's charts, plain SVG: a time chart of a series per game
// (an area of its tint under a line of its hue, a legend and labels at
// the lines' ends, a crosshair with every series' value, a table to read
// instead), and a donut with its parts listed beside it. Each draws at
// the width its card gives it, and again when that changes.
import { s } from './art.js';
import { num, pct, scale, title } from './fmt.js';
import { h, table } from './ui.js';

let ids = 0;

// Draws draw(width) into wrap now and whenever wrap's width changes.
function sized(wrap, draw) {
  let width = 0;
  new ResizeObserver(([e]) => {
    const w = Math.round(e.contentRect.width);
    if (w > 0 && Math.abs(w - width) > 4) {
      width = w;
      wrap.replaceChildren(...[draw(w)].flat());
    }
  }).observe(wrap);
}

// A monotone curve through points [[x, y], …] (Steffen's, as d3's
// monotoneX): smooth, and never above or below its neighbours, so a count
// never dips below 0.
function curve(p) {
  const n = p.length;
  if (n < 3) return p.map(([x, y], i) => `${i ? 'L' : 'M'}${x} ${y}`).join('');
  const sign = v => (v < 0 ? -1 : 1), t = [];
  for (let i = 1; i < n - 1; i++) {
    const h0 = p[i][0] - p[i - 1][0], h1 = p[i + 1][0] - p[i][0];
    const s0 = (p[i][1] - p[i - 1][1]) / h0, s1 = (p[i + 1][1] - p[i][1]) / h1, q = (s0 * h1 + s1 * h0) / (h0 + h1);
    t[i] = (sign(s0) + sign(s1)) * Math.min(Math.abs(s0), Math.abs(s1), 0.5 * Math.abs(q)) || 0;
  }
  const edge = (a, b, tb) => (3 * (p[b][1] - p[a][1])) / (p[b][0] - p[a][0]) / 2 - tb / 2;
  t[0] = edge(0, 1, t[1]);
  t[n - 1] = edge(n - 2, n - 1, t[n - 2]);
  let out = `M${p[0][0]} ${p[0][1]}`;
  for (let i = 0; i < n - 1; i++) {
    const dx = (p[i + 1][0] - p[i][0]) / 3;
    out += `C${r1(p[i][0] + dx)} ${r1(p[i][1] + t[i] * dx)} ${r1(p[i + 1][0] - dx)} ${r1(p[i + 1][1] - t[i + 1] * dx)} ${p[i + 1][0]} ${p[i + 1][1]}`;
  }
  return out;
}

const r1 = v => Math.round(v * 10) / 10;

// A time chart of series [{game, hue, values}] over buckets list
// ({label, long}), a value per bucket; label is what the axis says, long
// the tooltip's title. what names a value ("partijen").
export function timeChart(list, series, what, aria) {
  const wrap = h('div', { class: 'chart-wrap' });
  const id = `tc${++ids}`;
  sized(wrap, W => {
    const narrow = W < 520;
    const H = narrow ? 210 : 250, L = 34, T = 14, B = 28, R = narrow ? 10 : 92;
    const pw = W - L - R, ph = H - T - B, n = list.length;
    const { step, top } = scale(Math.max(0, ...series.flatMap(x => x.values)));
    const x = i => r1(L + (n === 1 ? pw / 2 : (i * pw) / (n - 1)));
    const y = v => r1(T + ph - (ph * v) / top);
    const svg = s('svg', { viewBox: `0 0 ${W} ${H}`, width: W, height: H, class: 'chart', role: 'img', tabindex: 0, 'aria-label': aria });
    const defs = s('defs');
    svg.append(defs);
    for (let v = 0; v <= top; v += step) {
      svg.append(s('line', { x1: L, x2: W - R + (narrow ? 0 : 6), y1: y(v), y2: y(v), class: v ? 'gl' : 'base' }),
        s('text', { x: L - 8, y: y(v) + 4, 'text-anchor': 'end' }, num(v)));
    }
    // A few dates under the axis, evenly spread, the first and last kept inside.
    const marks = Math.min(n, Math.max(2, Math.floor(pw / (narrow ? 70 : 90))));
    for (let k = 0; k < marks; k++) {
      const i = marks === 1 ? 0 : Math.round((k * (n - 1)) / (marks - 1));
      svg.append(s('text', { x: x(i), y: H - 8, 'text-anchor': n === 1 ? 'middle' : k === 0 ? 'start' : k === marks - 1 ? 'end' : 'middle' }, list[i].label));
    }
    const pts = series.map(sr => sr.values.map((v, i) => [x(i), y(v)]));
    const plot = s('g', { class: 'plot' });
    svg.append(plot);
    series.forEach((sr, k) => {
      defs.append(s('linearGradient', { id: `${id}-${k}`, x1: 0, x2: 0, y1: 0, y2: 1, class: `h-${sr.hue}` },
        s('stop', { offset: '0%', class: 'stop-a' }), s('stop', { offset: '100%', class: 'stop-b' })));
      const line = curve(pts[k]);
      plot.append(s('path', { d: `${line}L${x(n - 1)} ${y(0)}L${x(0)} ${y(0)}Z`, class: `area h-${sr.hue}`, fill: `url(#${id}-${k})` }));
    });
    series.forEach((sr, k) => plot.append(s('path', { d: curve(pts[k]), class: `line h-${sr.hue}` })));
    // The lines' ends: a dot each, and its game's name with the last value
    // where it does not run into another; the legend names every game.
    const placed = [];
    series.map((sr, k) => ({ sr, k, yy: pts[k][n - 1][1] })).sort((a, b) => a.yy - b.yy).forEach(({ sr, k, yy }) => {
      plot.append(s('circle', { cx: x(n - 1), cy: yy, r: 4, class: `end h-${sr.hue}` }));
      if (narrow || placed.some(p => Math.abs(p - yy) < 15)) return;
      placed.push(yy);
      plot.append(s('text', { x: x(n - 1) + 10, y: yy + 4, class: 'lbl' }, title(sr.game), s('tspan', { class: 'faint', dx: 5 }, num(sr.values[n - 1]))));
    });
    // The crosshair: the nearest bucket's line, a dot per series and a tip.
    const xhair = s('line', { y1: T, y2: T + ph, class: 'xhair', visibility: 'hidden' });
    const hots = series.map(sr => s('circle', { r: 4.5, class: `hot h-${sr.hue}`, visibility: 'hidden' }));
    const hit = s('rect', { x: L, y: T, width: Math.max(1, pw), height: ph, class: 'hit' });
    svg.append(xhair, ...hots, hit);
    const tip = h('div', { class: 'tip', hidden: true });
    let at = n - 1;
    const show = i => {
      at = Math.max(0, Math.min(n - 1, i));
      const xx = x(at);
      xhair.setAttribute('x1', xx);
      xhair.setAttribute('x2', xx);
      xhair.setAttribute('visibility', 'visible');
      hots.forEach((c, k) => { c.setAttribute('cx', xx); c.setAttribute('cy', pts[k][at][1]); c.setAttribute('visibility', 'visible'); });
      const rows = series.map(sr => ({ sr, v: sr.values[at] })).sort((a, b) => b.v - a.v);
      tip.replaceChildren(h('div', { class: 't', text: list[at].long }),
        ...rows.map(({ sr, v }) => h('div', { class: `r h-${sr.hue}` }, h('i'), h('b', { text: num(v) }), h('span', { text: title(sr.game) }))),
        ...(series.length > 1 ? [h('div', { class: 'r' }, h('i', { class: 'none' }), h('b', { text: num(rows.reduce((t, r) => t + r.v, 0)) }), h('span', { text: `${what} samen` }))] : []));
      tip.hidden = false;
      const tw = tip.offsetWidth;
      tip.style.left = `${xx + 14 + tw > W ? Math.max(0, xx - 14 - tw) : xx + 14}px`;
      tip.style.top = `${T}px`;
    };
    const hide = () => {
      tip.hidden = true;
      xhair.setAttribute('visibility', 'hidden');
      hots.forEach(c => c.setAttribute('visibility', 'hidden'));
    };
    const nearest = e => {
      const r = svg.getBoundingClientRect();
      const px = ((e.clientX - r.left) * W) / r.width;
      return n === 1 ? 0 : Math.round(((px - L) * (n - 1)) / pw);
    };
    hit.addEventListener('pointermove', e => show(nearest(e)));
    hit.addEventListener('pointerdown', e => show(nearest(e)));
    svg.addEventListener('pointerleave', hide);
    svg.addEventListener('focus', () => show(at));
    svg.addEventListener('blur', hide);
    svg.addEventListener('keydown', e => {
      const step = { ArrowLeft: -1, ArrowRight: 1, Home: -n, End: n }[e.key];
      if (step) { e.preventDefault(); show(at + step); }
      if (e.key === 'Escape') hide();
    });
    return [svg, tip];
  });
  const legend = h('div', { class: 'legend' }, series.map(sr => h('span', { class: `h-${sr.hue}` }, h('i'), title(sr.game))));
  return h('div', {}, wrap, series.length > 1 ? legend : null);
}

// The time chart's data as a table: a row per bucket, newest first, a
// column per game and their sum.
export function timeTable(list, series) {
  const cols = [{ label: 'Periode' }, ...series.map(sr => ({ label: title(sr.game), n: true })), ...(series.length > 1 ? [{ label: 'Samen', n: true }] : [])];
  const rows = list.map((b, i) => [b.long, ...series.map(sr => num(sr.values[i])),
    ...(series.length > 1 ? [num(series.reduce((t, sr) => t + sr.values[i], 0))] : [])]).reverse();
  const t = table(cols, rows);
  t.classList.add('scrolly');
  return t;
}

// A donut of parts [{label, value, cls}] with the whole in its middle
// (big over small) and the parts listed beside it with their shares;
// hovering or focusing a part shows it in the middle.
export function donut(parts, big, small) {
  const total = parts.reduce((t, p) => t + p.value, 0);
  const R = 66, C = 2 * Math.PI * R, gap = parts.length > 1 ? (2.5 / C) * 100 : 0;
  const svg = s('svg', { viewBox: '0 0 168 168', role: 'img', 'aria-label': `${big} ${small}` },
    s('circle', { cx: 84, cy: 84, r: R, class: 'track', 'stroke-width': 22 }));
  const mid = h('div', { class: 'mid' });
  const centre = (b, t) => mid.replaceChildren(h('b', { text: b }), h('span', { text: t }));
  centre(big, small);
  let start = 0;
  const segs = parts.map(p => {
    const len = (100 * p.value) / total;
    const seg = s('circle', { cx: 84, cy: 84, r: R, pathLength: 100, class: `seg ${p.cls}`, 'stroke-width': 22,
      'stroke-dasharray': `${Math.max(0.01, len - gap)} ${100 - Math.max(0.01, len - gap)}`, 'stroke-dashoffset': -start });
    start += len;
    return seg;
  });
  svg.append(...segs);
  const items = parts.map((p, i) => h('li', { class: p.cls, tabindex: 0 },
    h('i'), h('span', { text: p.label }), h('b', { text: num(p.value) }), h('em', { text: pct(p.value, total) })));
  const focus = i => {
    segs.forEach((sg, k) => sg.classList.toggle('dim', i != null && k !== i));
    items.forEach((it, k) => it.classList.toggle('on', k === i));
    if (i == null) centre(big, small);
    else centre(pct(parts[i].value, total), parts[i].label);
  };
  [...segs, ...items].forEach((el, k) => {
    const i = k % parts.length;
    el.addEventListener('pointerenter', () => focus(i));
    el.addEventListener('pointerleave', () => focus(null));
  });
  items.forEach((it, i) => { it.addEventListener('focus', () => focus(i)); it.addEventListener('blur', () => focus(null)); });
  return h('div', { class: 'donut-box' }, h('div', { class: 'donut' }, svg, mid), h('ul', { class: 'parts' }, items));
}
