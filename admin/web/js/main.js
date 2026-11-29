// The admin page (docs/admin.md#screens): the screens, each a module
// loaded on its first visit; the filters, the game and the period, kept
// in the URL's fragment across screens; and the requests to the API.
import { PERIODS, formatHash, parseHash, periodRange, recentMonths } from './fmt.js';
import { h } from './ui.js';

const NAV = [['overzicht', 'Overzicht'], ['partijen', 'Partijen'], ['feedback', 'Feedback']];
const MODULES = { overzicht: 'overview', partijen: 'matches', partij: 'match', feedback: 'feedback' };
const main = document.getElementById('main');
let state = parseHash(location.hash);
let games = [];
let shown = 0; // the render whose answer may still be shown

// api asks the admin for path, a search with body as a POST; it throws
// the server's message, Dutch, on a refusal.
async function api(path, body) {
  let res;
  try {
    res = await fetch(path, body ? { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : {});
  } catch {
    throw new Error('Geen verbinding met de beheerserver.');
  }
  if (!res.ok) throw new Error((await res.text()).trim() || `Fout ${res.status}.`);
  return res.json();
}

// The fragment of the state with patch; a screen of its own starts
// without arguments.
const link = patch => formatHash({ ...state, ...(patch.screen && patch.screen !== state.screen ? { args: [] } : {}), ...patch });

// The filters of the state, for a request: the game and the period.
function filter() {
  const r = periodRange(state.p);
  const iso = t => new Date(t).toISOString().replace('.000Z', 'Z');
  return { game: state.spel, from: iso(r.from), to: iso(r.to) };
}

// The filters as a GET's query, with extra fields ({offset}); never a
// name or an address, which go in a POST's body.
function query(extra = {}) {
  const q = new URLSearchParams({ ...filter(), ...extra });
  if (!state.spel) q.delete('game');
  return q.toString();
}

function bar() {
  const nav = document.getElementById('nav');
  nav.replaceChildren(...NAV.map(([s, label]) => h('a', {
    href: link({ screen: s, q: s === 'partijen' ? state.q : '' }), text: label,
    'aria-current': s === state.screen || (s === 'partijen' && state.screen === 'partij') ? 'page' : null,
  })));
  const game = h('select', { 'aria-label': 'Spel', onchange: e => { location.hash = link({ spel: e.target.value }); } },
    h('option', { value: '', text: 'Alle spellen' }), games.map(g => h('option', { value: g, text: g, selected: g === state.spel })));
  const months = recentMonths();
  const month = h('select', { 'aria-label': 'Maand', class: months.some(([m]) => m === state.p) ? 'on' : null,
    onchange: e => { location.hash = link({ p: e.target.value }); } },
  h('option', { value: '', text: 'Maand…', disabled: true, selected: !months.some(([m]) => m === state.p) }),
  months.map(([m, label]) => h('option', { value: m, text: label, selected: m === state.p })));
  const periods = h('div', { class: 'seg', role: 'group', 'aria-label': 'Periode' },
    PERIODS.map(([p, label]) => h('a', { href: link({ p }), text: label, 'aria-current': p === state.p ? 'true' : null })));
  document.getElementById('filters').replaceChildren(game, periods, month);
}

async function render() {
  state = parseHash(location.hash);
  bar();
  const mine = ++shown;
  main.classList.add('loading');
  let view;
  try {
    const mod = await import(`./screens/${MODULES[state.screen] || 'overview'}.js`);
    view = await mod.render({ state, api, link, filter, query, range: periodRange(state.p), width: main.clientWidth });
  } catch (e) {
    view = h('p', { class: 'error', text: e.message });
  }
  if (mine !== shown) return;
  main.classList.remove('loading');
  main.replaceChildren(view);
}

addEventListener('hashchange', render);
api('/api/games').then(r => {
  games = r.games;
  document.getElementById('version').textContent = `versie ${r.version}`;
}, () => {}).finally(render);
