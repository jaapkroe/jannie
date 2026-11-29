// Feedback (docs/admin.md#feedback): what players wrote in the period,
// newest first, in full, with a link to its match.
import { headArt, icon } from '../art.js';
import { dateTime, num, periodRange, periodWords, roundWord, title } from '../fmt.js';
import { card, empty, filters, gameTag, h, head } from '../ui.js';

export async function render(ctx) {
  const p = ctx.state.p || '30d';
  ctx = { ...ctx, period: '30d' };
  const out = await ctx.api(`/api/feedback?${ctx.query(periodRange(p), { game: ctx.state.spel })}`);
  const n = out.feedback.length;
  return h('div', {}, head(headArt('feedback'), 'Feedback', 'Wat spelers schreven, de nieuwste eerst, met de partij erbij.'), filters(ctx),
    h('div', { class: 'grid' },
      Object.entries(out.errors || {}).map(([g, e]) => card(12, null, {}, h('p', { class: 'error-line', text: `Het logboek van ${title(g)} is niet leesbaar. ${e}` }))),
      n ? h('p', { class: 'summary span12', text: out.total > n ? `De nieuwste ${num(n)} van ${num(out.total)} keer feedback ${periodWords(p)}.`
        : `${num(n)} keer feedback ${periodWords(p)}.` }) : null,
      n ? out.feedback.map(f => card(12, null, { cls: `note h-${ctx.hue[f.game] || 'slate'}` },
        h('span', { class: 'av' }, icon('chat')),
        h('div', {},
          h('div', { class: 'meta' }, h('b', { text: f.name || '–' }), gameTag(f.game, ctx.hue[f.game] || 'slate'), h('span', { text: dateTime(Date.parse(f.at)) }),
            f.hand ? h('span', { text: `${roundWord(f.game)} ${f.hand}${f.trick ? `, slag ${f.trick}` : ''}` }) : null,
            h('a', { href: ctx.link({ screen: 'partij', args: [f.game, f.match] }), text: 'Bekijk de partij' })),
          h('p', { class: 'text', text: f.text }))))
        : card(12, null, {}, empty('Geen feedback in deze periode', `Niemand schreef iets ${periodWords(p)}.`))));
}
