// Statistieken (docs/admin.md#statistieken): over a period and a game or
// all of them, the figures against the period before, the matches over
// time per game, the games' and the devices' shares, the highest scores
// and the Klassement's top five.
import { headArt, icon } from '../art.js';
import {
  buckets, byHue, dateLong, dateShort, delta, hoursSpan, minutes, MONTHS, num, pct, periodRange, periodWords, previousRange,
  previousWords, rate, roundWord, series, slices, title, unitFor, wall,
} from '../fmt.js';
import { donut, timeChart, timeTable } from '../charts.js';
import { card, empty, failed, filters, gameTabs, h, head, kpi, meter } from '../ui.js';

export async function render(ctx) {
  const p = ctx.state.p || '30d';
  ctx = { ...ctx, period: '30d' };
  const game = ctx.state.spel;
  const range = periodRange(p), before = previousRange(p);
  const [o, prev] = await Promise.all([
    ctx.api(`/api/stats?${ctx.query(range, { game })}`),
    before ? ctx.api(`/api/stats?${ctx.query(before, { game })}`) : null,
  ]);
  const games = byHue(o.games.map(g => g.game), ctx.hue).map(n => o.games.find(g => g.game === n));
  const ok = games.filter(g => !g.error);
  const against = previousWords(p);
  const share = x => (x.matches ? (100 * x.finished) / x.matches : null);
  const grid = h('div', { class: 'grid' },
    h('div', { class: 'kpis' },
      kpi('cards', 'lilac', 'Partijen', num(o.matches), prev && delta(o.matches, prev.matches), against),
      kpi('people', 'sky', 'Spelers', num(o.players), prev && delta(o.players, prev.players), against),
      kpi('flag', 'rose', 'Uitgespeeld', pct(o.finished, o.matches), prev && share(o) != null && share(prev) != null ? delta(share(o), share(prev), 'pt') : null, against),
      kpi('clock', 'sand', 'Mediaan duur', o.finished ? minutes(o.median) : '–', prev && o.finished && prev.finished ? delta(o.median, prev.median) : null, against),
      kpi('chat', 'slate', 'Feedback', num(o.feedback), prev && delta(o.feedback, prev.feedback), against)),
    games.filter(g => g.error).map(g => card(12, null, {}, failed(`Het logboek van ${title(g.game)} is niet leesbaar`, g.error))));
  if (!o.matches) {
    grid.append(card(12, null, {}, empty('Geen partijen in deze periode', p === 'alles' ? 'Er staat nog geen partij in de logboeken.'
      : `Er staat niets in het logboek ${periodWords(p)}. Kies een langere periode of een ander spel.`)));
  } else {
    const played = ok.filter(g => g.matches);
    grid.append(timeCard(ok, range, ctx));
    if (played.length > 1) {
      grid.append(card(4, 'Partijen per spel', { sub: periodWords(p) },
        donut(played.map(g => ({ label: title(g.game), value: g.matches, cls: `h-${ctx.hue[g.game]}` })), num(o.matches), 'partijen')));
    }
    const side = played.length > 1 ? 4 : 6;
    grid.append(card(side, 'Apparaten', { sub: 'Per persoon per partij, uit de browser' },
      donut(slices(o.devices).map((x, i) => ({ label: x.label === 'overig' ? 'Overig' : x.label, value: x.value,
        cls: x.label === 'overig' ? 'dev5' : `dev${Math.min(i, 4)}` })), num(Object.values(o.devices).reduce((t, n) => t + n, 0)), 'keer aan tafel'),
      h('p', { class: 'card-foot', text: 'Een iPad meldt zich meestal als Mac.' })),
    leadersCard(ok, ctx, p, side), scoresCard(ok, ctx));
  }
  if (o.own) grid.append(h('p', { class: 'faint small span12', text: `${num(o.own)} ${o.own === 1 ? 'partij' : 'partijen'} met alleen eigen namen niet meegeteld.` }));
  return h('div', {}, head(headArt('statistieken'), 'Statistieken', `De partijen ${periodWords(p)}${game ? ` van ${title(game)}` : ', alle spellen'}.`),
    filters(ctx), grid);
}

// The matches over time, a series per game, by the hour, day or week, up
// to now.
function timeCard(games, range, ctx) {
  const r = range.from == null ? hoursSpan(games.map(g => g.hours)) : range;
  const unit = unitFor(r.from, r.to), now = Date.now();
  const list = buckets(r.from, r.to, unit).filter(b => b.start <= now)
    .map(b => ({ ...b, long: long(b, unit) + (b.start < r.from || b.end > Math.min(r.to, now) ? ' (deels)' : '') }));
  const ser = games.map(g => ({ game: g.game, hue: ctx.hue[g.game], values: series(list, unit, g.hours) }));
  const word = { hour: 'uur', day: 'dag', week: 'week' }[unit];
  const body = h('div', {}, timeChart(list, ser, 'partijen', `Partijen per ${word} per spel`));
  const toggle = h('button', { type: 'button', class: 'toggle', 'aria-pressed': 'false', text: 'Tabel', onclick: () => {
    const on = toggle.getAttribute('aria-pressed') !== 'true';
    toggle.setAttribute('aria-pressed', on);
    body.replaceChildren(on ? timeTable(list, ser) : timeChart(list, ser, 'partijen', `Partijen per ${word} per spel`));
  } });
  return card(12, `Partijen per ${word}`, { tools: [toggle], sub: 'Per spel, naar het begin van de partij' }, body);
}

// A bucket's name in the tooltip and the table.
function long(b, unit) {
  const w = wall(b.start);
  if (unit === 'hour') return `${dateShort(b.start)}, ${w.H}:00–${w.H + 1}:00`;
  if (unit === 'week') return `week van ${dateShort(b.start)} ${w.y}`;
  return `${w.d} ${MONTHS[w.m - 1]} ${w.y}`;
}

// The highest scores per game, tabs when there is more than one; ten, in
// two columns on a wide screen.
function scoresCard(games, ctx) {
  const withTop = games.filter(g => g.top.length);
  const body = h('div', {});
  const show = name => {
    const g = withTop.find(x => x.game === name);
    body.replaceChildren(h('ol', { class: `ranks two h-${ctx.hue[g.game]}` }, g.top.map((s, i) => h('li', {},
      h('span', { class: 'pos', text: i + 1 }),
      h('a', { class: 'who', href: ctx.link({ screen: 'partij', args: [g.game, s.id] }) },
        h('b', { text: s.winners.map(w => (w.bot ? w.name || `${title(w.bot)} (AI)` : w.name || '–')).join(', ') }),
        h('span', { text: [s.rounds ? `${num(s.rounds)} ${roundWord(g.game, s.rounds)}` : null, dateLong(Date.parse(s.at))].filter(Boolean).join(' · ') })),
      h('span', { class: 'val' }, h('b', { text: num(s.score) }), h('span', { text: g.low ? 'strafpunten' : 'punten' }))))),
    ...(g.low ? [h('p', { class: 'card-foot', text: `${title(g.game)} telt strafpunten: wie er het minst heeft, wint. Hier dus de laagste.` })] : []));
  };
  if (!withTop.length) return card(12, 'Hoogste scores', {}, empty('Nog geen uitslagen', 'Geen uitgespeelde partij gewonnen door een kant met een persoon.', true));
  show(withTop[0].game);
  return card(12, 'Hoogste scores', { tools: withTop.length > 1 ? [gameTabs(withTop.map(g => g.game), ctx.hue, withTop[0].game, show)] : [],
    sub: 'De score van de winnende kant aan het eind, met wie er toen zat; een tik opent de partij' }, body);
}

// The Klassement's top five per game: wins, then the share won.
function leadersCard(games, ctx, p, span) {
  const withRows = games.filter(g => g.leaders.length);
  const body = h('div', {});
  const show = name => {
    const g = withRows.find(x => x.game === name);
    body.replaceChildren(h('ol', { class: `ranks h-${ctx.hue[g.game]}` }, g.leaders.map((r, i) => h('li', {},
      h('span', { class: 'pos', text: i + 1 }),
      h('span', { class: 'who' }, h('b', { text: r.name }), h('span', { text: `${num(r.won)} van ${num(r.matches)} gewonnen` })),
      h('span', { class: 'val' }, h('b', { text: pct(r.won, r.matches) }), meter(rate(r)))))),
    h('a', { class: 'more-link', href: ctx.link({ screen: 'klassement', spel: g.game, p: ctx.state.p || '30d' }) }, 'Naar het klassement', icon('arrow', 'arr')));
  };
  if (!withRows.length) {
    return card(span, 'Klassement', { sub: 'Top 5, minstens 5 uitgespeelde partijen' },
      empty('Nog niemand met 5 partijen', `Wie ${periodWords(p)} minstens vijf partijen uitspeelde, staat hier.`, true));
  }
  show(withRows[0].game);
  return card(span, 'Klassement', { tools: withRows.length > 1 ? [gameTabs(withRows.map(g => g.game), ctx.hue, withRows[0].game, show)] : [],
    sub: 'Top 5, minstens 5 uitgespeelde partijen' }, body);
}
