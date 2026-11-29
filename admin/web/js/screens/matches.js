// Partijen (docs/admin.md#partijen): the matches of the period, newest
// first, a hundred at a time; or those of one name or address, with a
// summary line. The search travels in a POST's body, never in a URL.
import { headArt, icon } from '../art.js';
import { dateLong, dateTime, duration, num, pct, periodRange, periodWords, title } from '../fmt.js';
import { card, empty, filters, gameTag, h, head, table, tableRows } from '../ui.js';

const STATUS = { finished: ['uitgespeeld', 'done'], abandoned: ['verlaten', 'left'], open: ['afgebroken of bezig', ''] };
const COLS = [{ label: 'Begin', cls: 'first' }, { label: 'Spel' }, { label: 'Spelers', cls: 'wrap' }, { label: 'Tafel', tag: 'tafel' },
  { label: 'Rondes', n: true, tag: 'rondes' }, { label: 'Duur', n: true, tag: 'duur' }, { label: 'Afloop' }];

export async function render(ctx) {
  const p = ctx.state.p || '30d';
  ctx = { ...ctx, period: '30d' };
  const q = ctx.state.q, game = ctx.state.spel, range = periodRange(p);
  const input = h('input', { type: 'search', value: q, placeholder: 'Naam of IP-adres', 'aria-label': 'Zoek een naam of adres', autocomplete: 'off' });
  const form = h('form', { class: 'search', onsubmit: e => { e.preventDefault(); location.hash = ctx.link({ q: input.value.trim() }); } },
    input, h('button', { class: 'btn', type: 'submit', text: 'Zoeken' }), q ? h('a', { class: 'btn soft', href: ctx.link({ q: '' }), text: 'Wissen' }) : null);
  const iso = t => (t == null ? undefined : new Date(t).toISOString());
  const page = offset => (q ? ctx.api('/api/search', { game, from: iso(range.from), to: iso(range.to), q, offset })
    : ctx.api(`/api/matches?${ctx.query(range, { game, offset })}`));
  const out = await page(0);
  const top = h('div', {}, head(headArt('partijen'), 'Partijen', 'Elke partij uit het logboek, de nieuwste eerst. Zoek op een naam of een IP-adres.'),
    filters(ctx));
  const box = card(12, null, {}, form,
    Object.entries(out.errors || {}).map(([g, e]) => h('p', { class: 'error-line', text: `Het logboek van ${title(g)} is niet leesbaar. ${e}` })),
    h('p', { class: 'summary', text: q ? summary(q, periodWords(p), out) : `${num(out.total)} ${out.total === 1 ? 'partij' : 'partijen'} ${periodWords(p)}` +
      (out.own ? `; ${num(out.own)} met alleen eigen namen niet getoond.` : '.') }));
  if (!out.total) {
    box.append(empty(q ? 'Niets gevonden' : 'Geen partijen in deze periode', q ? 'Probeer een andere schrijfwijze of een langere periode.' : 'Kies een langere periode of een ander spel.'));
    return h('div', {}, top, h('div', { class: 'grid' }, box));
  }
  const t = table(COLS, []);
  const add = list => t.querySelector('tbody').append(...tableRows(COLS, list.map(m => row(m, ctx))));
  t.querySelector('table').classList.add('rows');
  add(out.matches);
  box.append(t);
  let shown = out.matches.length;
  if (shown < out.total) {
    // By offset: a match that starts between two pages repeats one row.
    const failed = h('p', { class: 'error-line', hidden: true });
    const more = h('button', { type: 'button', class: 'btn soft more', text: 'Meer laden', onclick: async () => {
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
  return h('div', {}, top, h('div', { class: 'grid' }, box));
}

// The search's summary, over the chosen game and period: "Anna in
// november 2026: 12 partijen (klaverjas 9, toepen 3), 3 nov 2026 tot 28
// nov 2026, 67% uitgespeeld, 2 adressen."
function summary(q, words, { total, summary: s }) {
  if (!total) return `Geen partijen met ${s.kind === 'address' ? 'adres' : 'naam'} ${q} ${words}.`;
  const games = Object.entries(s.perGame).map(([g, n]) => `${g} ${num(n)}`).join(', ');
  const others = s.kind === 'address' ? `${num(s.others)} ${s.others === 1 ? 'naam' : 'namen'}` : `${num(s.others)} ${s.others === 1 ? 'adres' : 'adressen'}`;
  return `${q} ${words}: ${num(total)} ${total === 1 ? 'partij' : 'partijen'} (${games}), ${dateLong(Date.parse(s.first))} tot ` +
    `${dateLong(Date.parse(s.last))}, ${pct(s.finished, total)} uitgespeeld, ${others}.`;
}

function row(m, ctx) {
  const people = m.players.filter(p => !p.bot).map(p => p.name || '–');
  const bots = m.players.filter(p => p.bot);
  const levels = [...new Set(bots.map(p => p.level))].join(', ');
  const who = [...new Set(people)].join(', ') + (bots.length ? `${people.length ? ', ' : ''}${bots.length} AI${levels ? ` (${levels})` : ''}` : '');
  const [word, cls] = STATUS[m.status] || STATUS.open;
  return [h('a', { href: ctx.link({ screen: 'partij', args: [m.game, m.id] }), text: dateTime(Date.parse(m.at)) }),
    gameTag(m.game, ctx.hue[m.game] || 'slate'), who, m.room, m.rounds ? num(m.rounds) : '–', duration(m.secs),
    h('span', { class: 'st-cell' }, h('span', { class: `st ${cls}`, text: m.status === 'finished' && m.total ? `${word} ${m.total.join('–')}` : word }),
      m.feedback ? h('span', { class: 'tag' }, icon('chat', 'tiny'), 'feedback') : null)];
}
