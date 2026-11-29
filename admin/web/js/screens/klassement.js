// Klassement (docs/admin.md#klassement): per game and period the people's
// results, from the log alone: matches won, lost and drawn, the share won,
// their best total, and per game what that game counts. Sortable; a month
// at a time by default.
import { headArt, icon } from '../art.js';
import { byHue, num, pct, periodRange, periodWords, rankOrder, rate, thisMonth, title } from '../fmt.js';
import { card, empty, failed, filters, h, head, meter } from '../ui.js';

const AGAINST = [['', 'Alle'], ['mensen', 'Met andere mensen'], ['ai', 'Alleen AI']];

// The columns of a game: label, key to sort by, the cell; core ones show
// on a phone too, the others there in a row's detail.
function columns(game, low, ties) {
  const n = (label, key, cell, core = false) => ({ label, key, cell: cell || (r => num(r[key])), core });
  const cols = [n('Partijen', 'matches', null, true), n('Gewonnen', 'won', null, true),
    n('Winst %', 'rate', r => h('span', { class: 'ratebar' }, h('span', { text: pct(r.won, r.matches) }), meter(rate(r))), true),
    n('Verloren', 'lost')];
  if (ties) cols.push(n('Gelijk', 'tied'));
  cols.push(n(low ? 'Laagste score' : 'Hoogste score', 'best', r => (r.best == null ? '–' : num(r.best))));
  if (game === 'klaverjas') {
    cols.push(n('Pitten', 'pits'), n('Hoogste roem', 'roem'),
      n('Troef gekozen', 'trumps', r => (r.trumps ? `${num(r.trumps)} · ${pct(r.made, r.trumps)} gehaald` : '–')));
  }
  if (game === 'toepen') cols.push(n('Zonder strafpunt', 'clean'), n('Geslaagde toepen', 'toeps'), n('Was niet gecontroleerd', 'washes'));
  return cols;
}

// What a game's own columns count, under the table.
const NOTES = {
  klaverjas: 'Pitten: potjes waarin hun kant alle slagen haalde. Hoogste roem: de meeste roem van hun kant in één potje, zonder de 100 van een pit. ' +
    'Troef gekozen: potjes waarin zij troef kozen, en hoe vaak hun kant die haalde.',
  toepen: 'Zonder strafpunt: gewonnen met 0 strafpunten. Geslaagde toepen: rondes die zij wonnen nadat zij toepten. ' +
    'Was niet gecontroleerd: een vuile was die zij meldden en die niemand controleerde.',
};

export async function render(ctx) {
  const month = thisMonth();
  const p = ctx.state.p || month;
  const games = byHue(ctx.games, ctx.hue);
  const game = games.includes(ctx.state.spel) ? ctx.state.spel : games[0];
  ctx = { ...ctx, period: month, game };
  const min = Math.max(1, Number.parseInt(ctx.state.min, 10) || 5);
  const tegen = AGAINST.some(([k]) => k === ctx.state.tegen) ? ctx.state.tegen : '';
  const top = head(headArt('klassement'), 'Klassement', `Wie ${periodWords(p)} het vaakst won, per spel. Alleen mensen, uit het logboek.`);
  if (!game) return h('div', {}, top, card(12, null, {}, empty('Geen spellen', 'Er is geen logboek gekoppeld.')));
  let out;
  try {
    out = await ctx.api(`/api/ranking/${encodeURIComponent(game)}?${ctx.query(periodRange(p), { against: { mensen: 'people', ai: 'ai' }[tegen] })}`);
  } catch (e) {
    return h('div', {}, top, filters(ctx, { month: true, all: false }),
      h('div', { class: 'grid' }, card(12, null, {}, failed(`Het logboek van ${title(game)} is niet leesbaar`, e.message))));
  }
  const rows = out.rows.filter(r => r.matches >= min);
  const cols = columns(game, out.low, rows.some(r => r.tied));
  const controls = h('div', { class: 'filters' },
    h('div', { class: 'seg', role: 'group', 'aria-label': 'Tegen' },
      AGAINST.map(([k, label]) => h('a', { href: ctx.link({ tegen: k }), text: label, 'aria-current': k === tegen ? 'true' : null }))),
    h('div', { class: 'field' }, 'Minimaal',
      h('span', { class: 'stepper small', role: 'group', 'aria-label': 'Minimaal aantal partijen' },
        h('a', { href: ctx.link({ min: String(Math.max(1, min - 1)) }), 'aria-label': 'Minder', 'aria-disabled': min <= 1 ? 'true' : null, text: '−' }),
        h('b', { text: num(min) }),
        h('a', { href: ctx.link({ min: String(min + 1) }), 'aria-label': 'Meer', text: '+' })),
      min === 1 ? 'partij' : 'partijen'));
  let body;
  if (!rows.length) {
    body = card(12, null, {}, empty('Nog niemand in het klassement',
      `Niemand speelde ${periodWords(p)} minstens ${num(min)} ${min === 1 ? 'partij' : 'partijen'} ${title(game)} uit${tegen ? ' met deze tegenstanders' : ''}.`));
  } else {
    body = card(12, `${title(game)}: ${num(rows.length)} ${rows.length === 1 ? 'speler' : 'spelers'}`, {
      sub: `Uitgespeelde partijen tellen voor wie aan het eind op de plaats zat; een potje of ronde voor wie toen speelde.${out.rows.length >= 500 ? ' De 500 namen met de meeste partijen.' : ''}`,
    }, sortable(cols, rows, out.low), NOTES[game] ? h('p', { class: 'card-foot', text: NOTES[game] }) : null);
    body.classList.add(`h-${ctx.hue[game]}`);
  }
  return h('div', {}, top, filters(ctx, { month: true, all: false }), controls, h('div', { class: 'grid' }, body));
}

// The rows shown before Toon alle.
const FIRST = 25;

// The table, sorted by a column on a tap of its head, gewonnen first; the
// first FIRST rows until Toon alle. On a phone the columns that are not
// core open under their row with a tap.
function sortable(cols, rows, low) {
  let key = 'won', all = rows.length <= FIRST;
  const thead = h('thead'), tbody = h('tbody'), foot = h('div', { class: 'tbl-foot' });
  const cls = c => (c.core ? 'n' : 'n x');
  const draw = () => {
    const sorted = [...rows].sort(rankOrder(key, low));
    thead.replaceChildren(h('tr', {},
      h('th', { scope: 'col', class: 'stick', 'aria-sort': key === 'name' ? 'ascending' : null },
        h('button', { type: 'button', onclick: () => { key = 'name'; draw(); } }, 'Naam')),
      cols.map(c => h('th', { scope: 'col', class: cls(c), 'aria-sort': c.key === key ? 'descending' : null },
        h('button', { type: 'button', onclick: () => { key = c.key; draw(); } }, c.label, c.key === key ? icon('down', 'arr') : null))),
      h('th', { scope: 'col', class: 'expand' }, h('span', { class: 'sr', text: 'Meer' }))));
    tbody.replaceChildren(...(all ? sorted : sorted.slice(0, FIRST)).flatMap((r, i) => {
      const more = h('tr', { class: 'more', hidden: true }, h('td', { colspan: cols.length + 2 },
        h('dl', {}, cols.filter(c => !c.core).map(c => h('div', {}, h('dt', { text: c.label }), h('dd', {}, c.cell(r)))))));
      const btn = h('button', { type: 'button', class: 'expand-btn', 'aria-expanded': 'false', 'aria-label': `Meer van ${r.name}` }, icon('down', 'arr'));
      const row = h('tr', {},
        h('td', { class: 'stick' }, h('span', { class: 'faint tabular', text: `${i + 1}  ` }), h('b', { text: r.name })),
        cols.map(c => h('td', { class: cls(c) }, c.cell(r))), h('td', { class: 'expand' }, btn));
      const toggle = () => {
        more.hidden = !more.hidden;
        btn.setAttribute('aria-expanded', String(!more.hidden));
        row.classList.toggle('open', !more.hidden);
      };
      btn.addEventListener('click', e => { e.stopPropagation(); toggle(); });
      row.addEventListener('click', () => { if (getComputedStyle(btn).display !== 'none') toggle(); });
      return [row, more];
    }));
    foot.replaceChildren(...(all ? [] : [h('button', { type: 'button', class: 'btn soft', text: `Toon alle ${num(rows.length)}`,
      onclick: () => { all = true; draw(); } })]));
  };
  draw();
  return h('div', {}, h('div', { class: 'tbl-wrap' }, h('table', { class: 'tbl rank' }, thead, tbody)), foot);
}
