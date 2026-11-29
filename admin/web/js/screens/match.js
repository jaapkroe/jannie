// Partij (docs/admin.md#partij): one match, its players with their full
// address and device, its options, seed and outcome, then every record
// as a timeline, and the lines as written.
import { dateLong, dateTime, duration, flat, valueText } from '../fmt.js';
import { h, table } from '../ui.js';

export async function render(ctx) {
  const [game = '', id = ''] = ctx.state.args;
  const d = await ctx.api(`/api/match/${encodeURIComponent(game)}/${encodeURIComponent(id)}`);
  const recs = d.lines.map(l => { try { return JSON.parse(l); } catch { return { t: '?' }; } });
  const m = recs.find(r => r.t === 'match') || {};
  const end = recs.find(r => r.t === 'end'), close = recs.find(r => r.t === 'close');
  const t0 = Date.parse(m.at || recs[0].at);
  const outcome = end ? `uitgespeeld, ${(end.total || []).join('–')} (winnaar ${end.winner})`
    : close ? `verlaten in potje ${close.hand} (${close.reason})` : 'afgebroken of bezig: geen einde in het logboek';
  const last = end || [...recs].reverse().find(r => !['close', 'feedback', 'review'].includes(r.t));
  const facts = [['Begin', `${dateTime(t0)}, ${dateLong(t0)}`], ['Duur', duration((Date.parse(last?.at) - t0) / 1000)],
    ['Versie', m.version || '–'], ['Seed', m.seed ?? '–'], ['Afloop', outcome], ['Partij', d.id]];
  const raw = h('pre', { class: 'raw', hidden: true });
  raw.textContent = d.lines.join('\n');
  return h('div', {},
    h('p', {}, h('a', { href: ctx.link({ screen: 'partijen', args: [] }), text: '← Partijen' })),
    h('h2', { text: `${d.game}, tafel ${m.room || '–'}` }),
    h('dl', { class: 'facts' }, facts.map(([k, v]) => [h('dt', { text: k }), h('dd', { text: String(v) })])),
    h('h3', { text: 'Spelers' }),
    table(['Plaats#', 'Naam', 'Soort', 'Adres', 'Apparaat', 'Vanaf'], d.players.map(p => [
      String(p.seat), p.name || '–', p.bot ? `AI ${p.bot}${p.level ? ` (${p.level})` : ''}` : 'mens', p.ip || '',
      p.device ? h('details', {}, h('summary', { text: p.family }), h('code', { text: p.device })) : '',
      p.hand ? `potje ${p.hand}` : 'begin'])),
    h('h3', { text: 'Opties' }),
    h('p', { class: 'opts' }, [...flat(m.opts || {}), ...Object.entries(m).filter(([k, v]) => !KNOWN.has(k) && typeof v !== 'object')]
      .map(([k, v]) => h('span', { class: 'tag', text: `${k}=${v}` }))),
    h('h3', {}, 'Tijdlijn ', h('button', { type: 'button', class: 'more', text: 'Ruwe regels',
      onclick: () => { raw.hidden = !raw.hidden; } })),
    raw,
    h('ol', { class: 'timeline' }, recs.map(r => h('li', {}, h('details', {},
      h('summary', {}, h('span', { class: 'n dim', text: `+${duration((Date.parse(r.at) - t0) / 1000)}` }), h('b', { text: r.t }), h('span', { text: brief(r) })),
      h('pre', { text: JSON.stringify(r, null, 2) }))))));
}

// The fields of the table's match record; the others are a game's own.
const KNOWN = new Set(['t', 'match', 'room', 'at', 'version', 'game', 'seed', 'opts', 'players']);

// A record's fields in short, cards as glyphs; the match record without
// what the page shows above it.
function brief(r) {
  const skip = r.t === 'match' ? KNOWN : new Set(['t', 'match', 'at']);
  const text = Object.entries(r).filter(([k]) => !skip.has(k)).map(([k, v]) => `${k} ${valueText(k, v)}`).join(' · ');
  return text.length > 240 ? `${text.slice(0, 239)}…` : text;
}
