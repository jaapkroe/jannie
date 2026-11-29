// Overzicht (docs/admin.md#overzicht): per game the matches of the
// period by how they ended, per day, and what the tables were like.
import { bars, duration, num, pct } from '../fmt.js';
import { STATUS, barTable, chart, h, kpi } from '../ui.js';

export async function render(ctx) {
  const { games } = await ctx.api(`/api/overview?${ctx.query()}`);
  if (!games.length) return h('p', { class: 'dim', text: 'Geen spellen: er is geen logboek gekoppeld.' });
  return h('div', {}, games.map(g => block(g, ctx)));
}

function block(g, ctx) {
  const sec = h('section', { class: 'game' }, h('h2', { text: g.game }));
  if (g.error) {
    sec.append(h('p', { class: 'error', text: g.error }));
    return sec;
  }
  sec.append(h('div', { class: 'kpis' },
    kpi('partijen', num(g.matches), ctx.link({ screen: 'partijen', spel: g.game, q: '' })),
    kpi('uitgespeeld', pct(g.finished, g.matches)),
    kpi('mediane duur', g.finished ? duration(g.median) : '–'),
    kpi('namen', num(g.names)),
    kpi('adressen', num(g.addresses)),
    kpi('feedback', num(g.feedback), ctx.link({ screen: 'feedback', spel: g.game }))));
  if (g.own) sec.append(h('p', { class: 'dim', text: `${num(g.own)} ${g.own === 1 ? 'partij' : 'partijen'} met alleen eigen namen niet meegeteld.` }));
  if (!g.matches) {
    sec.append(h('p', { class: 'dim', text: 'Geen partijen in deze periode.' }));
    return sec;
  }
  sec.append(chart(bars(ctx.range, g.hours), ctx.width),
    h('div', { class: 'tables' },
      barTable('Afloop', Object.fromEntries(STATUS.map((s, k) => [s, [g.finished, g.abandoned, g.open][k]]))),
      barTable('Mensen aan tafel', g.people),
      barTable('Verlaten in potje', g.closed),
      barTable('Apparaten', g.devices),
      barTable('Versies', g.versions),
      barTable('Overige velden', g.extra, 10, g.matches),
      barTable('Opties', g.options, 40, g.matches)));
  return sec;
}
