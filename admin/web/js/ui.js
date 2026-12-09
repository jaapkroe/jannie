// The admin page's DOM helpers and shared pieces. Elements come from tags
// and text only, never from HTML: names, feedback and User-Agents are
// typed by players.
import { emptyArt, errorArt, icon } from './art.js';
import { PERIODS, byHue, monthName, monthStep, periodKind, spanDays, thisMonth, title } from './fmt.js';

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

// A card of the grid, span columns of twelve wide, with a head (a title,
// a line under it, and controls on its right) when title is given.
export function card(span, title, { sub, tools = [], cls = '' } = {}, ...body) {
  return h('section', { class: `card s${span} ${cls}`.trim() },
    title ? h('div', { class: 'card-head' }, h('h2', { text: title }), tools, sub ? h('p', { text: sub }) : null) : null, body);
}

// A screen's head: its picture, title and a line.
export const head = (art, title, line) => h('div', { class: 'head' }, art, h('div', {}, h('h1', { text: title }), line ? h('p', { text: line }) : null));

// A KPI tile: its icon in a pastel circle, label, value and the change
// against the period before ({dir, text} of fmt.delta), with what that is.
export function kpi(iconName, tint, label, value, change, against) {
  return h('div', { class: 'card kpi' },
    h('span', { class: `ic u-${tint}` }, icon(iconName)),
    h('span', { class: 'l', text: label }),
    h('span', { class: 'v', text: value }),
    change ? h('span', { class: 'd' }, h('b', {}, icon(change.dir > 0 ? 'up' : change.dir < 0 ? 'down' : 'level', 'arr'), change.text),
      h('span', { text: `t.o.v. ${against}` })) : h('span', { class: 'd', text: against ? 'niet te vergelijken' : 'geen vergelijking bij Alles' }));
}

// The filter row: the periods (with month, a month picker first; none
// without period), and the games as chips, with all for a chip of every
// game. link(patch) is the fragment of the state with patch.
export function filters(ctx, { month = false, all = true, period = true } = {}) {
  const { state, link, games, hue } = ctx;
  const kind = period ? periodKind(state.p || ctx.period) : '';
  const p = state.p || ctx.period;
  const seg = period ? h('div', { class: 'seg', role: 'group', 'aria-label': 'Periode' },
    month ? h('a', { href: link({ p: /^\d{4}-\d{2}$/.test(p) ? p : thisMonth() }), text: 'Maand', 'aria-current': kind === 'maand' ? 'true' : null }) : null,
    PERIODS.map(([k, label]) => h('a', {
      href: k === 'aangepast' ? link({ p: spanDays(p).join('..') }) : link({ p: k }), text: label,
      'aria-current': kind === k ? 'true' : null,
    }))) : null;
  const row = h('div', { class: 'filters' }, seg);
  if (kind === 'maand') {
    const next = monthStep(p, 1), last = next > thisMonth();
    row.append(h('div', { class: 'stepper', role: 'group', 'aria-label': 'Maand' },
      h('a', { href: link({ p: monthStep(p, -1) }), 'aria-label': 'Vorige maand' }, icon('left', 'arr')),
      h('b', { text: monthName(p) }),
      h('a', { href: link({ p: next }), 'aria-label': 'Volgende maand', 'aria-disabled': last ? 'true' : null }, icon('right', 'arr'))));
  }
  if (kind === 'aangepast') {
    const [a, b] = spanDays(p);
    const from = h('input', { type: 'date', value: a, 'aria-label': 'Van' }), to = h('input', { type: 'date', value: b, 'aria-label': 'Tot en met' });
    row.append(h('form', { class: 'dates', onsubmit: e => {
      e.preventDefault();
      if (from.value && to.value) location.hash = link({ p: `${from.value}..${to.value}` });
    } }, h('label', {}, 'Van', from), h('label', {}, 't/m', to), h('button', { class: 'btn small', type: 'submit', text: 'Toon' })));
  }
  row.append(h('div', { class: 'chips', role: 'group', 'aria-label': 'Spel' },
    all ? h('a', { class: 'chip plain', href: link({ spel: '' }), text: 'Alle spellen', 'aria-current': state.spel ? null : 'true' }) : null,
    byHue(games, hue).map(g => h('a', { class: `chip h-${hue[g]}`, href: link({ spel: g }), 'aria-current': (all ? state.spel : ctx.game) === g ? 'true' : null },
      h('i', { class: 'dot' }), title(g)))));
  return row;
}

// Tabs of games within a card: a button per game, the chosen pressed;
// pick(game) shows one.
export function gameTabs(games, hue, chosen, pick) {
  const tabs = h('div', { class: 'tabs', role: 'group', 'aria-label': 'Spel' });
  const draw = current => tabs.replaceChildren(...games.map(g => h('button', {
    type: 'button', class: `h-${hue[g]}`, 'aria-pressed': g === current ? 'true' : 'false',
    onclick: () => { draw(g); pick(g); },
  }, h('i', { class: 'dot' }), title(g))));
  draw(chosen);
  return tabs;
}

// A line said for a moment at the foot of the screen, and to a screen
// reader (aria-live); a node of code in it can be selected.
let toastTimer = 0;
export function toast(...kids) {
  let el = document.getElementById('toast');
  if (!el) {
    el = h('div', { id: 'toast', class: 'toast', role: 'status', 'aria-live': 'polite' });
    document.body.append(el);
  }
  el.replaceChildren(...kids);
  el.classList.add('on');
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.remove('on'), 2600);
  return el;
}

// Copies text: to the clipboard where the browser allows it, said in the
// toast; else the toast shows it selected, for the keyboard.
export async function copy(text) {
  try {
    await navigator.clipboard.writeText(text);
    toast(icon('check'), h('span', { text: `Gekopieerd: ${text}` }));
    return true;
  } catch {
    const code = h('code', { text });
    toast(h('span', { text: 'Kopieer met Ctrl+C: ' }), code);
    const r = document.createRange();
    r.selectNodeContents(code);
    getSelection().removeAllRanges();
    getSelection().addRange(r);
    return false;
  }
}

// A command to copy, shown in full with its button.
export function command(text) {
  const btn = h('button', { type: 'button', class: 'copy', 'aria-label': `Kopieer ${text}`, onclick: () => copy(text) },
    icon('copy'), h('span', { text: 'Kopieer' }));
  return h('div', { class: 'cmd' }, h('code', { text }), btn);
}

// A command to copy as a small chip, label, with the command as its title.
export const copyChip = (label, text) => h('button', { type: 'button', class: 'cmd-chip', title: text, 'aria-label': `Kopieer ${text}`,
  onclick: () => copy(text) }, icon('copy'), label);

// A friendly empty state, and one for a log that cannot be read.
export const empty = (title, line, small = false) => h('div', { class: `empty${small ? ' small' : ''}` }, emptyArt(), h('b', { text: title }),
  line ? h('p', { text: line }) : null);
export const failed = (title, line) => h('div', { class: 'empty' }, errorArt(), h('b', { text: title }), line ? h('p', { text: line }) : null);

// A table: columns {label, n (numeric), cls} and rows of cells, text or
// nodes; rows as cards on a phone with list.
export function table(cols, rows, { list = false } = {}) {
  return h('div', { class: 'tbl-wrap' }, h('table', { class: `tbl${list ? ' rows' : ''}` },
    h('thead', {}, h('tr', {}, cols.map(c => h('th', { class: c.n ? 'n' : null, scope: 'col', text: c.label })))),
    h('tbody', {}, tableRows(cols, rows))));
}

// The rows of a table of cols, to add to it later.
export function tableRows(cols, rows) {
  return rows.map(r => h('tr', {}, r.map((cell, i) => h('td', {
    class: [cols[i].n ? 'n' : '', cols[i].cls || ''].join(' ').trim() || null, 'data-l': cols[i].tag || null,
  }, cell ?? ''))));
}

// A thin bar of share (0–1) in the hue of the element around it.
export function meter(share) {
  const fill = h('i');
  fill.style.width = `${Math.max(0, Math.min(1, share)) * 100}%`;
  return h('span', { class: 'meter' }, fill);
}

// A game's name as a tag in its hue.
export const gameTag = (game, hue) => h('span', { class: `tag game h-${hue}` }, h('i', { class: 'dot' }), title(game));
