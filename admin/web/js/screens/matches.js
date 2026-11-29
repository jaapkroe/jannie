// Partijen (docs/admin.md#partijen): the matches of the period, newest
// first, a hundred at a time; or those of one name or address, with a
// summary line. The search travels in a POST's body, never in a URL.
import { dateLong, dateTime, duration, num, pct, periodWords } from '../fmt.js';
import { STATUS, h, table, tableRows } from '../ui.js';

const STATUSES = { finished: STATUS[0], abandoned: STATUS[1], open: STATUS[2] };
const HEAD = ['Begin', 'Spel', 'Tafel', 'Spelers', 'Potjes#', 'Duur#', 'Afloop'];

export async function render(ctx) {
  const q = ctx.state.q;
  const input = h('input', { type: 'search', value: q, placeholder: 'Naam of adres', 'aria-label': 'Zoek een naam of adres', autocomplete: 'off' });
  const form = h('form', { class: 'search', onsubmit: e => { e.preventDefault(); location.hash = ctx.link({ q: input.value.trim() }); } },
    input, h('button', { type: 'submit', text: 'Zoeken' }), q ? h('a', { href: ctx.link({ q: '' }), text: 'Wissen' }) : null);
  const page = offset => (q ? ctx.api('/api/search', { ...ctx.filter(), q, offset }) : ctx.api(`/api/matches?${ctx.query({ offset })}`));
  const out = await page(0);
  const box = h('div', {}, form,
    Object.entries(out.errors || {}).map(([g, e]) => h('p', { class: 'error', text: `${g}: ${e}` })),
    h('p', { class: 'summary', text: q ? summary(q, periodWords(ctx.state.p), out) : `${num(out.total)} ${out.total === 1 ? 'partij' : 'partijen'}` +
      (out.own ? `; ${num(out.own)} met alleen eigen namen niet getoond.` : '.') }));
  if (!out.total) return box;
  const t = table(HEAD, []);
  const add = list => t.querySelector('tbody').append(...tableRows(HEAD, list.map(m => row(m, ctx))));
  add(out.matches);
  box.append(t);
  let shown = out.matches.length;
  if (shown < out.total) {
    // By offset: a match that starts between two pages repeats one row.
    const failed = h('p', { class: 'error', hidden: true });
    const more = h('button', { type: 'button', class: 'more', text: 'Meer laden', onclick: async () => {
      more.disabled = true;
      try {
        const next = await page(shown);
        add(next.matches);
        shown += next.matches.length;
        failed.hidden = true;
        if (shown >= next.total || !next.matches.length) more.remove();
      } catch (e) {
        failed.textContent = e.message;
        failed.hidden = false;
      }
      more.disabled = false;
    } });
    box.append(more, failed);
  }
  return box;
}

// The search's summary, over the chosen game and period: "Anna in nov
// 2026: 12 partijen (klaverjas 9, toepen 3), 3 nov 2026 tot 28 nov 2026,
// 67% uitgespeeld, 2 adressen."
function summary(q, when, { total, summary: s }) {
  if (!total) return `Geen partijen met ${s.kind === 'address' ? 'adres' : 'naam'} ${q} ${when}.`;
  const games = Object.entries(s.perGame).map(([g, n]) => `${g} ${num(n)}`).join(', ');
  const others = s.kind === 'address' ? `${num(s.others)} ${s.others === 1 ? 'naam' : 'namen'}` : `${num(s.others)} ${s.others === 1 ? 'adres' : 'adressen'}`;
  return `${q} ${when}: ${num(total)} ${total === 1 ? 'partij' : 'partijen'} (${games}), ${dateLong(Date.parse(s.first))} tot ` +
    `${dateLong(Date.parse(s.last))}, ${pct(s.finished, total)} uitgespeeld, ${others}.`;
}

function row(m, ctx) {
  const people = m.players.filter(p => !p.bot).map(p => p.name || '–');
  const bots = m.players.filter(p => p.bot);
  const levels = [...new Set(bots.map(p => p.level))].join(', ');
  const who = [...new Set(people)].join(', ') + (bots.length ? `${people.length ? ', ' : ''}${bots.length} AI${levels ? ` (${levels})` : ''}` : '');
  const end = m.status === 'finished' && m.total ? `${STATUSES.finished} ${m.total.join('–')}` : STATUSES[m.status];
  return [h('a', { href: ctx.link({ screen: 'partij', args: [m.game, m.id] }), text: dateTime(Date.parse(m.at)) }),
    m.game, m.room, who, num(m.hands), duration(m.secs),
    h('span', {}, end, m.feedback ? h('span', { class: 'tag', text: 'feedback' }) : null)];
}
