// The admin page (docs/admin.md#screens): the screens, each a module
// loaded on its first visit; the state, kept in the URL's fragment across
// screens; the navigation; and the requests to the API.
import { formatHash, hues, parseHash, shortVersion } from './fmt.js';
import { h } from './ui.js';

const MODULES = { start: 'start', statistieken: 'stats', klassement: 'klassement', partijen: 'matches', partij: 'match', feedback: 'feedback',
  meldingen: 'meldingen' };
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

// The fragment of the state with patch; another screen starts without
// arguments.
const link = patch => formatHash({ ...state, ...(patch.screen && patch.screen !== state.screen ? { args: [] } : {}), ...patch });

// A GET's query: the period [from, to) (none for Alles), and extra fields
// ({game, offset, against}); never a name or an address, which go in a
// POST's body.
function query(range, extra = {}) {
  const iso = t => new Date(t).toISOString().replace('.000Z', 'Z');
  const q = new URLSearchParams();
  if (range?.from != null) q.set('from', iso(range.from));
  if (range?.to != null) q.set('to', iso(range.to));
  for (const [k, v] of Object.entries(extra)) if (v !== '' && v != null) q.set(k, v);
  return q.toString();
}

// The navigation: each screen keeps the game and the period; Partij is
// under Partijen, and on a phone, which has no tab for it, Meldingen under
// Feedback.
function nav() {
  for (const a of document.querySelectorAll('.nav a')) {
    const s = a.dataset.screen;
    a.href = link({ screen: s, q: s === 'partijen' ? state.q : '' });
    const on = s === state.screen || (s === 'partijen' && state.screen === 'partij');
    if (on) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
    a.toggleAttribute('data-under', s === 'feedback' && state.screen === 'meldingen');
  }
}

async function render() {
  state = parseHash(location.hash);
  if (!MODULES[state.screen]) state.screen = 'start';
  document.getElementById('toast')?.classList.remove('on'); // what it said belongs to the screen before
  nav();
  const mine = ++shown;
  main.classList.add('loading');
  let view;
  try {
    const mod = await import(`./screens/${MODULES[state.screen]}.js`);
    view = await mod.render({ state, api, link, query, games, hue: hues(games), refresh: render });
  } catch (e) {
    view = h('p', { class: 'error-line', text: e.message });
  }
  if (mine !== shown) return;
  main.classList.remove('loading');
  main.replaceChildren(view);
  if (main.dataset.screen !== state.screen) scrollTo(0, 0);
  main.dataset.screen = state.screen;
}

addEventListener('hashchange', render);
api('/api/games').then(r => {
  games = r.games;
  const v = document.getElementById('version');
  v.textContent = `Beheer, versie ${shortVersion(r.version)}`;
  v.title = r.version;
}, () => {}).finally(render);
