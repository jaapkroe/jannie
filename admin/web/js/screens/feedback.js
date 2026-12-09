// Feedback (docs/admin.md#feedback): what players wrote in the period,
// and who blocked or reported whom, newest first, in full, with a link to
// its match.
import { headArt, icon } from '../art.js';
import { dateTime, num, periodRange, periodWords, roundWord, title } from '../fmt.js';
import { card, empty, filters, gameTag, h, head } from '../ui.js';

// A report's reasons, by their codes (docs/protocol.md#client--server).
const REASONS = { grof: 'grof of beledigend', seksueel: 'seksueel of naakt', bedreigend: 'bedreigend of pesten', anders: 'iets anders' };

// What a block or report says: "blokkeerde Kees", "meldde Kees: grof of beledigend".
const deed = f => (f.kind === 'block' ? (f.on ? `blokkeerde ${f.of}` : `hief de blokkade van ${f.of} op`)
  : `meldde ${f.of}${f.reason ? `: ${REASONS[f.reason] || f.reason}` : ''}`);

// How many of each are listed: "3 keer feedback en 1 blokkade".
function counted(list) {
  const n = kind => list.filter(f => f.kind === kind).length;
  const parts = [n('feedback') && `${num(n('feedback'))} keer feedback`,
    n('block') && `${num(n('block'))} ${n('block') === 1 ? 'blokkade' : 'blokkades'}`,
    n('report') && `${num(n('report'))} ${n('report') === 1 ? 'melding' : 'meldingen'}`].filter(Boolean);
  return parts.length > 1 ? `${parts.slice(0, -1).join(', ')} en ${parts.at(-1)}` : parts[0];
}

export async function render(ctx) {
  const p = ctx.state.p || '30d';
  ctx = { ...ctx, period: '30d' };
  const out = await ctx.api(`/api/feedback?${ctx.query(periodRange(p), { game: ctx.state.spel })}`);
  const n = out.feedback.length;
  return h('div', {}, head(headArt('feedback'), 'Feedback', 'Wat spelers schreven, en wie ze blokkeerden of meldden, de nieuwste eerst, met de partij erbij.'), filters(ctx),
    h('div', { class: 'grid' },
      Object.entries(out.errors || {}).map(([g, e]) => card(12, null, {}, h('p', { class: 'error-line', text: `Het logboek van ${title(g)} is niet leesbaar. ${e}` }))),
      n ? h('p', { class: 'summary span12', text: out.total > n ? `De nieuwste ${num(n)} van ${num(out.total)} ${periodWords(p)}: ${counted(out.feedback)}.`
        : `${counted(out.feedback)} ${periodWords(p)}.` }) : null,
      n ? out.feedback.map(f => card(12, null, { cls: `note h-${ctx.hue[f.game] || 'slate'}` },
        h('span', { class: 'av' }, icon(f.kind === 'feedback' ? 'chat' : 'flag')),
        h('div', {},
          h('div', { class: 'meta' }, h('b', { text: f.name || '–' }), f.kind === 'feedback' ? null : h('span', { text: deed(f) }),
            gameTag(f.game, ctx.hue[f.game] || 'slate'), h('span', { text: dateTime(Date.parse(f.at)) }),
            f.hand ? h('span', { text: `${roundWord(f.game)} ${f.hand}${f.trick ? `, slag ${f.trick}` : ''}` }) : null,
            f.match ? h('a', { href: ctx.link({ screen: 'partij', args: [f.game, f.match] }), text: 'Bekijk de partij' })
              : h('span', { text: `tafel ${f.room}, in de lobby` })),
          f.text ? h('p', { class: 'text', text: f.text }) : null)))
        : card(12, null, {}, empty('Geen feedback in deze periode', `Niemand schreef iets ${periodWords(p)}.`))));
}
