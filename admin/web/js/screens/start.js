// Start (docs/admin.md#start): per game what runs and what to type, the
// matches in play by the log's estimate and today's, the version of the
// newest match; and the machine as the admin sees it.
import { gameArt, heroArt, icon, machineArt } from '../art.js';
import { byHue, bytes, decimal, num, periodRange, title, uptime, when } from '../fmt.js';
import { card, command, failed, gameTag, h, meter } from '../ui.js';

export async function render(ctx) {
  const now = Date.now();
  const out = await ctx.api(`/api/start?${ctx.query(periodRange('vandaag', now))}`);
  const games = byHue(out.games.map(g => g.game), ctx.hue).map(n => out.games.find(g => g.game === n));
  const playing = games.reduce((t, g) => t + g.playing, 0), today = games.reduce((t, g) => t + g.today, 0);
  const span = games.length >= 3 ? 4 : games.length === 2 ? 6 : 12;
  return h('div', { class: 'grid' },
    card(12, null, { cls: 'hero' },
      h('div', {},
        h('h1', { text: 'Start' }),
        h('p', { text: 'De spellen op deze server zoals hun logboeken ze laten zien, en de opdrachten om ze bij te werken.' }),
        h('ul', { class: 'facts-row' },
          h('li', {}, h('b', { text: num(games.length) }), games.length === 1 ? 'spel' : 'spellen'),
          h('li', {}, h('b', { text: num(playing) }), 'bezig'),
          h('li', {}, h('b', { text: num(today) }), today === 1 ? 'partij vandaag' : 'partijen vandaag')),
        h('div', { class: 'cmds' }, h('span', { class: 'what', text: 'Alle spellen bijwerken' }), command('git pull && make deploy GAME=all'))),
      heroArt()),
    games.map(g => gameCard(g, ctx.hue[g.game], span, now)),
    machineCard(out.machine));
}

function gameCard(g, hue, span, now) {
  const top = h('div', { class: 'game-top' }, gameArt(g.game, hue),
    h('div', {}, h('h2', { text: title(g.game) }), g.version ? h('span', { class: 'tag', text: `versie ${g.version}` }) : null));
  if (g.error) return card(span, null, { cls: `game-card h-${hue}` }, top, failed(`Het logboek van ${title(g.game)} is niet leesbaar`, g.error));
  const stat = (label, value, unit, hot) => h('div', { class: `stat${hot ? ' hot' : ''}` },
    h('div', { class: 'l' }, hot ? h('i', { class: 'live on' }) : null, label),
    h('div', { class: 'v' }, value, unit ? h('small', { text: ` ${unit}` }) : null));
  const last = g.last && Date.parse(g.last) > 0 ? Date.parse(g.last) : null;
  return card(span, null, { cls: `game-card h-${hue}` }, top,
    h('div', { class: 'stats3' },
      stat('Bezig', num(g.playing), null, g.playing > 0),
      stat('Vandaag', num(g.today), g.today === 1 ? 'partij' : 'partijen'),
      stat('Laatste', last ? when(last, now) : '–')),
    h('p', { class: 'estimate', text: 'Bezig volgens het log: een mens aan tafel, geen einde, een regel in de laatste 30 minuten.' }),
    h('div', { class: 'logline' },
      h('span', {}, 'Logboek ', h('b', { text: bytes(g.bytes) })),
      g.written && Date.parse(g.written) > 0 ? h('span', {}, 'bijgewerkt ', h('b', { text: when(Date.parse(g.written), now) })) : null,
      h('span', { class: 'faint', text: 'versie volgens de nieuwste partij in het log' })),
    h('div', { class: 'cmds' }, [`make playing GAME=${g.game}`, `make status GAME=${g.game}`, `make deploy GAME=${g.game}`,
      `make logs GAME=${g.game}`, `systemctl --user restart ${g.game}-pod.service`].map(command)));
}

// The machine: up how long, its load against its processors, memory and
// the file systems of the logs, each with a bar that warns when nearly full.
function machineCard(m) {
  const gauge = (ico, label, value, unit, share, note) => h('div', {
    class: `gauge${share > 0.95 ? ' bad' : share > 0.8 ? ' warn' : ''}`,
  }, h('div', { class: 'l' }, icon(ico), label), h('div', { class: 'v' }, value, unit ? h('small', { text: ` ${unit}` }) : null),
  share == null ? null : meter(share), note ? h('div', { class: 'x', text: note }) : null);
  const used = m.memTotal ? 1 - m.memFree / m.memTotal : null;
  return card(12, null, { cls: 'machine-card' },
    h('div', { class: 'card-head machine-head' }, machineArt(), h('h2', { text: 'Machine' }),
      h('p', { text: 'De cijfers van de machine zoals de beheerpagina ze ziet, vanuit haar container.' })),
    m.error ? h('p', { class: 'error-line', text: m.error }) : null,
    h('div', { class: 'machine' },
      gauge('power', 'Aan', m.uptime ? uptime(m.uptime) : '–', null, null, 'sinds de machine voor het laatst opstartte'),
      gauge('pulse', 'Belasting', decimal(m.load), `bij ${num(m.cpus)} cpu's`, m.cpus ? m.load / m.cpus : null,
        `gemiddeld over 1 minuut; over 15: ${decimal(m.load15)}`),
      gauge('chip', 'Geheugen', m.memTotal ? bytes(m.memFree) : '–', 'vrij', used, m.memTotal ? `van ${bytes(m.memTotal)}` : null),
      m.disks.map(d => gauge('disk', m.disks.length > 1 ? `Schijf van ${d.games.map(title).join(', ')}` : 'Schijf met de logboeken',
        bytes(d.free), 'vrij', d.size ? 1 - d.free / d.size : null, `van ${bytes(d.size)}`))));
}
