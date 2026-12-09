// Meldingen (docs/admin.md#meldingen): who is banned in each game, from
// its ban file, with Opheffen; and every report, newest first, with what
// became of it and Weren for a person reported who is not banned.
import { headArt, icon } from '../art.js';
import { dateTime, num, openTag, reasonText, title } from '../fmt.js';
import { card, empty, filters, gameTag, h, head, table, toast } from '../ui.js';

// A device key as the screen shows it: its first eight digits.
const short = key => (key ? key.slice(0, 8) : '');

// A ban's comment without the kind and time the admin starts it with
// (docs/server.md#the-ban-file), which have columns of their own.
const who = note => note.replace(/^(?:automatisch|met de hand) \d{4}-\S+ /, '');

// A person of a report: the name, and the short key in grey.
const person = p => h('span', { class: 'who' }, h('b', { text: p.name || 'iemand' }),
  p.key ? h('code', { class: 'key', title: p.key, text: short(p.key) }) : h('span', { class: 'key', text: 'geen sleutel' }));

// What became of a report, as a tag: banned (by the rule or by hand),
// lifted, a person without a key, or the reporters of the person's open
// reports, those who wait apart.
function status(r) {
  switch (r.status) {
    case 'auto': return h('span', { class: 'tag bad', text: 'Geweerd, automatisch' });
    case 'hand': return h('span', { class: 'tag bad', text: 'Geweerd, met de hand' });
    case 'lifted': return h('span', { class: 'tag', text: 'Opgeheven' });
    case 'nokey': return h('span', { class: 'tag', text: 'Geen sleutel' });
  }
  return h('span', { class: 'tag warn', text: openTag(r.reporters || 0, r.waiting || 0),
    title: r.waiting ? 'Wie de afgelopen 24 uur al iemand liet weren, wacht: die melding telt mee bij een melding daarna.' : null });
}

// change asks the admin for a ban or a lift, after the owner confirmed it,
// shows the screen again and says how it went.
async function change(ctx, path, body, ask, done) {
  if (!confirm(ask)) return;
  let said;
  try {
    await ctx.api(path, body);
    said = [icon('check'), h('span', { text: done })];
  } catch (e) {
    said = [h('span', { text: e.message })];
  }
  await ctx.refresh();
  toast(...said);
}

export async function render(ctx) {
  const out = await ctx.api(`/api/reports?${ctx.query(null, { game: ctx.state.spel })}`);
  const bans = out.games.flatMap(g => g.bans.map(b => ({ ...b, game: g.game })));
  const n = out.reports.length;
  return h('div', {}, head(headArt('meldingen'), 'Meldingen',
    'Wie geweerd is, en wie wie meldde, de nieuwste eerst. Twee verschillende melders weren iemand vanzelf; wie de afgelopen 24 uur al iemand liet weren, wacht.'),
  filters(ctx, { period: false }),
  h('div', { class: 'grid' },
    out.games.filter(g => g.error).map(g => card(12, null, {}, h('p', { class: 'error-line', text: g.error }))),
    card(12, 'Geweerd', { sub: 'Uit het bestand met weringen van elk spel, ook wat daar met de hand in staat.' },
      bans.length ? table([{ label: 'Spel' }, { label: 'Wie', cls: 'wrap first' }, { label: 'Sleutel of adres', tag: 'Sleutel of adres' },
        { label: 'Sinds', tag: 'Sinds' }, { label: 'Soort' }, { label: '' }],
      bans.map(b => [gameTag(b.game, ctx.hue[b.game] || 'slate'), who(b.note) || '–',
        b.key ? h('code', { class: 'key', title: b.key, text: short(b.key) }) : h('code', { class: 'key', text: b.addr }),
        b.at ? dateTime(Date.parse(b.at)) : '–', b.hand ? 'met de hand' : 'automatisch',
        b.key ? h('button', { type: 'button', class: 'btn soft small', text: 'Opheffen',
          onclick: () => change(ctx, '/api/lift', { game: b.game, key: b.key }, `Wering opheffen bij ${title(b.game)}: ${who(b.note) || short(b.key)}?`,
            'Opgeheven: vanaf nu kan die speler weer aan tafel.') }) : null]), { list: true })
        : empty('Niemand geweerd', 'Het bestand met weringen is leeg of er is er nog geen.', true)),
    n ? h('p', { class: 'summary span12', text: out.total > n ? `De nieuwste ${num(n)} van ${num(out.total)} meldingen.`
      : `${num(n)} ${n === 1 ? 'melding' : 'meldingen'}.` }) : null,
    n ? out.reports.map(r => card(12, null, { cls: `note report h-${ctx.hue[r.game] || 'slate'}` },
      h('span', { class: 'av' }, icon('flag')),
      h('div', {},
        h('div', { class: 'meta' }, person(r.by), h('span', { text: 'meldde' }), person(r.of),
          h('span', { text: reasonText(r.reason) }), gameTag(r.game, ctx.hue[r.game] || 'slate'), h('span', { text: dateTime(Date.parse(r.at)) }),
          r.match ? h('a', { href: ctx.link({ screen: 'partij', args: [r.game, r.match] }), text: 'Bekijk de partij' })
            : h('span', { text: `tafel ${r.room}, in de lobby` }),
          r.left ? h('span', { text: 'was al vertrokken' }) : null),
        r.text ? h('p', { class: 'text', text: r.text }) : null,
        r.lines?.length ? h('details', { class: 'lines' }, h('summary', { text: `De laatste ${r.lines.length === 1 ? 'regel' : `${num(r.lines.length)} regels`} van ${r.of.name || 'iemand'}` }),
          h('ol', {}, r.lines.map(l => h('li', {}, h('span', { class: 'at', text: dateTime(Date.parse(l.at)) }), h('span', { text: l.text })))))
          : h('p', { class: 'small faint', text: `${r.of.name || 'Iemand'} typte niets in de chat.` }),
        h('div', { class: 'verdict' }, status(r), r.why ? h('span', { class: 'why', text: r.why }) : null,
          r.of.key && (r.status === 'open' || r.status === 'lifted') ? h('button', { type: 'button', class: 'btn small', text: 'Weren',
            onclick: () => change(ctx, '/api/ban', { game: r.game, key: r.of.key }, `${r.of.name || 'Deze speler'} weren bij ${title(r.game)}?`,
              `Geweerd: ${r.of.name || 'die speler'} kan geen tafel meer maken en nergens meer meedoen.`) }) : null))))
      : card(12, null, {}, empty('Geen meldingen', 'Niemand meldde iemand.'))));
}
