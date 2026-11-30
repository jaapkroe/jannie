// Start (docs/admin.md#start): per game what runs and what to type, the
// matches in play by the log's estimate and today's, the version of the
// newest match; and the machine as the admin sees it.
import { gameArt, heroArt, icon, machineArt } from '../art.js';
import { byHue, bytes, decimal, num, periodRange, shortVersion, title, uptime, when } from '../fmt.js';
import { card, command, copyChip, failed, h, meter } from '../ui.js';

export async function render(ctx) {
  const now = Date.now();
  const out = await ctx.api(`/api/start?${ctx.query(periodRange('vandaag', now))}`);
  const games = byHue(out.games.map(g => g.game), ctx.hue).map(n => out.games.find(g => g.game === n));
  const playing = games.reduce((t, g) => t + g.playing, 0), today = games.reduce((t, g) => t + g.today, 0);
  const span = games.length >= 3 ? 4 : games.length === 2 ? 6 : 12;
  return h('div', { class: 'grid' },
    card(12, null, { cls: 'hero' },
      h('h1', { text: 'Start' }),
      h('p', { class: 'lead', text: 'Wat er draait, uit de logboeken, met de opdrachten erbij.' }),
      h('ul', { class: 'facts-row' },
        h('li', {}, h('b', { text: num(games.length) }), games.length === 1 ? 'spel' : 'spellen'),
        h('li', {}, h('b', { text: num(playing) }), 'bezig'),
        h('li', {}, h('b', { text: num(today) }), 'vandaag')),
      h('div', { class: 'cmds' }, h('span', { class: 'what', text: 'Alle spellen bijwerken' }), command('git pull && make deploy GAME=all')),
      heroArt()),
    games.map(g => gameCard(g, ctx.hue[g.game], span, now)),
    h('p', { class: 'footnote span12', text: 'Bezig: geschat uit het log, partijen zonder einde met een mens aan tafel en een regel in de ' +
      'laatste 30 minuten. Versie en Laatste: de nieuwste partij in het log. Een knop kopieert zijn opdracht.' }),
    machineCard(out.machine));
}

function gameCard(g, hue, span, now) {
  const written = g.written && Date.parse(g.written) > 0 ? when(Date.parse(g.written), now) : null;
  const top = h('div', { class: 'game-top' }, gameArt(g.game, hue),
    h('div', {}, h('h2', { text: title(g.game) }), g.version ? h('span', { class: 'tag', text: `versie ${shortVersion(g.version)}`, title: g.version }) : null,
      g.error ? null : h('span', { class: 'logline' }, 'Logboek ', h('b', { text: bytes(g.bytes) }), written ? [', bijgewerkt ', h('b', { text: written })] : null)));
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
    h('div', { class: 'cmd-chips', role: 'group', 'aria-label': `Opdrachten voor ${title(g.game)}` },
      [['playing', `make playing GAME=${g.game}`], ['status', `make status GAME=${g.game}`], ['deploy', `make deploy GAME=${g.game}`],
        ['logs', `make logs GAME=${g.game}`], ['herstart', `systemctl --user restart ${g.game}-pod.service`]].map(([label, cmd]) => copyChip(label, cmd))));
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
      h('p', { text: 'De machine zoals de beheerpagina haar ziet, vanuit haar container; de schijf is die met de logboeken.' })),
    m.error ? h('p', { class: 'error-line', text: m.error }) : null,
    h('div', { class: 'machine' },
      gauge('power', 'Aan', m.uptime ? uptime(m.uptime) : '–', null, null, 'sinds de laatste start'),
      gauge('pulse', 'Belasting', decimal(m.load), `bij ${num(m.cpus)} cpu's`, m.cpus ? m.load / m.cpus : null,
        `1 min; 15 min: ${decimal(m.load15)}`),
      gauge('chip', 'Geheugen', m.memTotal ? bytes(m.memFree) : '–', m.memTotal ? `vrij van ${bytes(m.memTotal)}` : null, used, null),
      m.disks.map(d => gauge('disk', m.disks.length > 1 ? `Schijf van ${d.games.map(title).join(', ')}` : 'Schijf',
        bytes(d.free), `vrij van ${bytes(d.size)}`, d.size ? 1 - d.free / d.size : null, null))));
}
