// Feedback (docs/admin.md#feedback): what players wrote in the period,
// newest first, in full, with a link to its match.
import { dateTime, num } from '../fmt.js';
import { h } from '../ui.js';

export async function render(ctx) {
  const out = await ctx.api(`/api/feedback?${ctx.query()}`);
  return h('div', {},
    Object.entries(out.errors || {}).map(([g, e]) => h('p', { class: 'error', text: `${g}: ${e}` })),
    h('p', { class: 'summary', text: out.feedback.length ? `${num(out.feedback.length)} keer feedback.` : 'Geen feedback in deze periode.' }),
    out.feedback.map(f => h('article', { class: 'note' },
      h('p', { class: 'dim' }, `${dateTime(Date.parse(f.at))} · ${f.game} · ${f.name || '–'}`,
        f.hand ? ` · potje ${f.hand}${f.trick ? `, slag ${f.trick}` : ''}` : '', ' · ',
        h('a', { href: ctx.link({ screen: 'partij', args: [f.game, f.match] }), text: 'partij' })),
      h('p', { class: 'text', text: f.text }))));
}
