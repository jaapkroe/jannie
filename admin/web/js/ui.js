// The admin page's DOM helpers. Elements come from tags and text only,
// never from HTML: names, feedback and User-Agents are typed by players.
import { num, pct, scale } from './fmt.js';

// An element: props are attributes, 'class', 'text' (its text) or an
// 'on…' listener; children are nodes or text, null left out.
export function h(tag, props = {}, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v == null || v === false) continue;
    if (k === 'class') el.className = v;
    else if (k === 'text') el.textContent = v;
    else if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? '' : v);
  }
  for (const kid of kids.flat(Infinity)) if (kid != null && kid !== false) el.append(kid);
  return el;
}

const svg = (tag, attrs = {}, ...kids) => {
  const el = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
  el.append(...kids);
  return el;
};

// A table in a box of its own, which scrolls sideways on a narrow
// screen: the column titles (a numeric one ends in '#', "Potjes#") and
// rows of cells, text or nodes.
export function table(head, rows) {
  const n = head.map(c => c.endsWith('#'));
  return h('div', { class: 'scroll' }, h('table', {},
    h('thead', {}, h('tr', {}, head.map((c, i) => h('th', { class: n[i] ? 'n' : null, text: c.replace(/#$/, '') })))),
    h('tbody', {}, tableRows(head, rows))));
}

// The rows of a table with head, to add to it later.
export function tableRows(head, rows) {
  const n = head.map(c => c.endsWith('#'));
  return rows.map(r => h('tr', {}, r.map((c, i) => h('td', { class: n[i] ? 'n' : null }, c ?? ''))));
}

// A titled table of counts by label, the largest first, each with its
// share of whole (default: of their sum) and a bar; at most limit rows,
// the rest as "overig".
export function barTable(title, counts, limit = 10, whole = 0) {
  const rows = Object.entries(counts || {}).filter(([, c]) => c).sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1));
  const total = whole || rows.reduce((t, [, c]) => t + c, 0);
  if (rows.length > limit) rows.push(['overig', rows.splice(limit - 1).reduce((t, [, c]) => t + c, 0)]);
  const max = Math.max(1, ...rows.map(([, c]) => c));
  return h('section', { class: 'counts' }, h('h3', { text: title }), rows.length
    ? h('table', {}, h('tbody', {}, rows.map(([label, c]) => {
      const bar = h('span', { class: 'bar' });
      bar.style.width = `${(100 * c) / max}%`;
      return h('tr', {}, h('td', { text: label || '–' }), h('td', { class: 'n', text: num(c) }),
        h('td', { class: 'n dim', text: pct(c, total) }), h('td', { class: 'barcell' }, bar));
    })))
    : h('p', { class: 'dim', text: 'Geen.' }));
}

// How a match ended, by the order of the server's counts.
export const STATUS = ['uitgespeeld', 'verlaten', 'afgebroken of bezig'];

// The stacked bars of the matches per bucket ({label, vals}), width px
// wide, with the grid's counts, a few labels under it, a tooltip per bar
// and the legend.
export function chart(list, width) {
  const W = Math.max(280, Math.round(width)), H = 150, L = 30, B = 20;
  const { step, top } = scale(Math.max(...list.map(b => b.vals[0] + b.vals[1] + b.vals[2])));
  const bw = (W - L) / Math.max(1, list.length);
  const y = v => H - B - ((H - B - 8) * v) / top;
  const g = svg('svg', { viewBox: `0 0 ${W} ${H}`, width: W, height: H, class: 'chart', role: 'img',
    'aria-label': 'Partijen per dag of maand' });
  for (let v = 0; v <= top; v += step) {
    g.append(svg('line', { x1: L, x2: W, y1: y(v), y2: y(v), class: 'grid' }),
      svg('text', { x: L - 6, y: y(v) + 4, 'text-anchor': 'end' }, num(v)));
  }
  const marks = new Set([0, Math.floor((list.length - 1) / 2), list.length - 1]);
  list.forEach((b, i) => {
    const x = L + i * bw;
    const col = svg('g', {}, svg('title', {}, `${b.label}: ${b.vals.map((v, k) => `${v} ${STATUS[k]}`).join(', ')}`),
      svg('rect', { x, width: bw, y: 0, height: H - B, class: 'hit' }));
    let base = 0;
    b.vals.forEach((v, k) => {
      if (v) col.append(svg('rect', { x: x + bw * 0.12, width: Math.max(1, bw * 0.76), y: y(base + v), height: y(base) - y(base + v), class: `s${k}` }));
      base += v;
    });
    if (marks.has(i)) col.append(svg('text', { x: x + bw / 2, y: H - 5, 'text-anchor': i === 0 ? 'start' : i === list.length - 1 ? 'end' : 'middle' }, b.label));
    g.append(col);
  });
  return h('figure', { class: 'chartbox' }, g,
    h('figcaption', { class: 'legend' }, STATUS.map((s, k) => h('span', {}, h('i', { class: `s${k}` }), s))));
}

// A figure with its label.
export const kpi = (label, value, href) => h(href ? 'a' : 'div', { class: 'kpi', href }, h('b', { text: value }), h('span', { text: label }));
