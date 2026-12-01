// Klaverjas as in the app (docs/app.md#the-page-in-the-app): the bundle of
// scripts/app-bundle served as the app's own files, with KJ_APP set as a
// native shell sets it, on a phone. Checks that
//   - Snel spelen plays a whole match (4 potjes) on the engine, with no
//     connection to the server at all, and its lobby (Spelers of regels
//     wijzigen) offers no code to pass on;
//   - Oefenen and a lesson start on the engine too;
//   - a reload in a match on the engine (the app's process ended) comes
//     back to the home screen saying the game is gone, still without the
//     server;
//   - Nieuw spel makes the table on the server, where a guest on the
//     website joins it by its code;
//   - offline, a table on the server is neither opened nor made and the
//     home screen stays free; an engine that cannot run goes home saying so;
//   - with a store (the test store), the free tier: one game a day, then
//     the sheet Onbeperkt spelen for a match, an Oefenen match and a lesson
//     alike, a table with friends or a code too; Sterk, Analyse van de AI
//     and matches of more than 8 potjes locked, a free match playing 8;
//     the free month offered; bought from a lock, the lock gone and its
//     choice made.
//
//   APP_SERVER=http://127.0.0.1:18300 scripts/app-bundle klaverjas
//   GAME=klaverjas scripts/dev-server 18300 -fast -origin 127.0.0.1:18131
//   scripts/chrome 9301
//   cd test/ui && node app-mobile.mjs [--url http://127.0.0.1:18300] [--cdp URL] [--bundle DIR]
//
// The bundle is served on 127.0.0.1:18131 (HTTP_PORT), the app's origin
// for the server's websocket check (-origin). About three minutes.
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { args, connect, openPage, VIEWPORTS, press, waitFor, sleep, playLegal, finish, closeModal } from './app-lib.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const A = args();
const argv = process.argv.slice(2);
const BUNDLE = path.resolve(argv.includes('--bundle') ? argv[argv.indexOf('--bundle') + 1] : path.join(HERE, '../../build/app/klaverjas/www'));
const HTTP_PORT = Number(process.env.HTTP_PORT) || 18131;
const TYPES = {
  '.html': 'text/html; charset=utf-8', '.js': 'text/javascript; charset=utf-8', '.css': 'text/css; charset=utf-8',
  '.svg': 'image/svg+xml', '.png': 'image/png', '.wasm': 'application/wasm', '.webmanifest': 'application/manifest+json',
};

// The app's files as its shell serves them: a room's address (/ABCD) is
// the page too, so a reload in a room loads the page.
function serveBundle() {
  const server = http.createServer((req, res) => {
    let p = new URL(req.url, 'http://x').pathname;
    if (p === '/' || /^\/[A-Za-z]{4}\/?$/.test(p)) p = '/index.html';
    const file = path.join(BUNDLE, path.normalize(p));
    if (!file.startsWith(BUNDLE + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile()) {
      res.writeHead(404).end();
      return;
    }
    res.writeHead(200, { 'content-type': TYPES[path.extname(file)] || 'application/octet-stream' });
    res.end(fs.readFileSync(file));
  });
  return new Promise(ok => server.listen(HTTP_PORT, '127.0.0.1', () => ok(server)));
}

// Before the page: KJ_APP as a shell may add to the bundle's app-config.js
// (fast for the tests), and a note of every websocket the
// page opens (window.__ws), so a game on the engine can show it opened none;
// and Snel spelen's options of 4 potjes, at tempo snel (Instellingen).
function shellInit(server, store) {
  window.KJ_APP = { server, fast: true, platform: 'test', ...(store ? { store } : {}) };
  // Snel spelen as the user last chose: short and quick.
  if (!localStorage.getItem('kj.opts')) localStorage.setItem('kj.opts', JSON.stringify({ hands: 4 }));
  if (!localStorage.getItem('kj.prefs')) localStorage.setItem('kj.prefs', JSON.stringify({ v: 2, tempo: 'snel' }));
  window.__ws = [];
  const W = window.WebSocket;
  window.WebSocket = class extends W {
    constructor(url, p) {
      super(url, p);
      window.__ws.push(String(url));
    }
  };
}

const sockets = P => P.page.evaluate(() => window.__ws);

async function noServer(P, when) {
  const ws = await sockets(P);
  if (ws.length) throw new Error(`${when}: the page connected to ${ws.join(', ')}`);
}

async function appPage(browser, label, store = '') {
  const P = await openPage(browser, VIEWPORTS.phone, label);
  await P.page.evaluateOnNewDocument(shellInit, A.url, store);
  await P.page.goto(`http://127.0.0.1:${HTTP_PORT}/`, { waitUntil: 'networkidle0' });
  await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home screen' });
  return P;
}

// Acts whenever the table asks, until the game-over overlay shows.
async function playToEnd(P) {
  const deadline = Date.now() + 6 * 60000;
  let hands = 0;
  for (;;) {
    if (Date.now() > deadline) throw new Error('the match did not finish in time');
    const st = await P.page.evaluate(() => ({
      over: !!document.querySelector('.m-over.open'),
      trump: !!document.querySelector('.panel-trump .suit-btn:not(:disabled)'),
      bid: !!document.querySelector('.panel-bid .btn-go:not(:disabled)'),
      play: !!document.querySelector('.hand.my-turn .card.legal'),
      summary: !!document.querySelector('.m-summary.open .btn-go:not(:disabled)'),
    }));
    if (st.over) return hands;
    if (st.trump) await press(P, '.panel-trump .suit-btn.advised:not(:disabled), .panel-trump .suit-btn:not(:disabled)');
    else if (st.bid) await press(P, '.panel-bid .btn-pass');
    else if (st.play) await playLegal(P);
    else if (st.summary && (await press(P, '.m-summary .btn-go:not(:disabled)', { timeout: 1500 }).catch(() => null))) hands++;
    await sleep(150);
  }
}

async function quick(browser) {
  const P = await appPage(browser, 'engine');
  try {
    await press(P, '#btn-quick');
    await waitFor(P, () => document.body.dataset.screen === 'game' && document.querySelector('.hand .card'), { label: 'the table' });
    await playToEnd(P);
    const score = await P.page.$$eval('.os b', els => els.map(e => e.textContent).join('-'));
    await noServer(P, 'Snel spelen');
    console.log(`  engine: Snel spelen played to game over (${score}), no server connection`);
    await press(P, '.m-over .btn-setup');
    await waitFor(P, () => document.body.dataset.screen === 'lobby', { label: 'the lobby after the match' });
    if (!(await P.page.$eval('.lb-code', e => e.hidden))) throw new Error('the lobby of a game on the engine shows its code');
    await noServer(P, 'the lobby');
    console.log('  engine: its lobby shows no code to pass on');
  } catch (e) {
    P.errors.push(`[engine] ${e.message || e}`);
  }
  await P.ctx.close();
  return P.errors;
}

// Offline (Chromium's offline mode, after the page loaded): a table on the
// server is neither opened nor made, and the home screen stays free; a game against the
// AI whose engine cannot be fetched (in a browser the engine is fetched at
// the first game, so offline stands in for a device that cannot run it)
// goes home saying so, and the page stops trying.
async function offline(browser) {
  const P = await appPage(browser, 'offline');
  try {
    await P.page.setOfflineMode(true);
    await P.page.evaluate(() => import('/js/util.js').then(u => u.app.join('ABCD')));
    await waitFor(P, () => [...document.querySelectorAll('.toast')].some(t => t.textContent.includes('Geen internet: tafel ABCD is niet geopend.')), { label: 'the toast for a table offline' });
    const st = await P.page.evaluate(() => ({ path: location.pathname, busy: document.querySelector('#btn-quick').disabled }));
    if (st.path !== '/' || st.busy) throw new Error(`a table offline: ${JSON.stringify(st)}`);
    await press(P, '#btn-new');
    await waitFor(P, () => document.querySelector('.m-new.open #btn-friends'), { label: 'Nieuw spel\'s options offline' });
    await sleep(450);
    await press(P, '.m-new.open #btn-friends');
    await waitFor(P, () => [...document.querySelectorAll('.toast')].some(t => t.textContent.includes('Geen internet: met vrienden spelen kan nu niet.')), { label: 'the toast for a table with friends offline' });
    console.log('  offline: a table on the server is neither opened nor made; the home screen stays free');
    await press(P, '#btn-quick');
    await waitFor(P, () => [...document.querySelectorAll('.toast')].some(t => t.textContent === 'Spelen tegen de AI lukt niet op dit toestel.'), { label: 'the toast for an engine that cannot run' });
    await sleep(6000); // a reconnect would have come by now (5 s at most)
    const after = await P.page.evaluate(() => ({ screen: document.body.dataset.screen, banner: !document.getElementById('net-banner').hidden, busy: document.querySelector('#btn-quick').disabled }));
    if (after.screen !== 'home' || after.banner || after.busy) throw new Error(`an engine that cannot run: ${JSON.stringify(after)}`);
    await noServer(P, 'offline');
    console.log('  offline: an engine that cannot run goes home saying so, without a banner');
  } catch (e) {
    P.errors.push(`[offline] ${e.message || e}`);
  }
  await P.ctx.close();
  // The engine's files refused offline are this flow's point, not a fault.
  return P.errors.filter(e => !e.includes('ERR_INTERNET_DISCONNECTED'));
}

async function training(browser) {
  const P = await appPage(browser, 'training');
  try {
    for (const lesson of ['vrij', 'a lesson']) {
      await press(P, '#btn-train');
      await waitFor(P, () => document.querySelector('.m-train.open #btn-train-go'), { label: 'training sheet' });
      await sleep(300);
      const id = lesson === 'vrij' ? 'train-lesson-vrij'
        : await P.page.$eval('.m-train [id^="train-lesson-"]:not(#train-lesson-vrij)', e => e.id);
      await press(P, '#' + id);
      await press(P, '#btn-train-go');
      await waitFor(P, () => document.body.dataset.screen === 'game' && document.querySelector('.hand .card'), { label: `${id} at the table` });
      await noServer(P, id);
      console.log(`  engine: ${id} started on the engine`);
      // Back home for the next one.
      if (lesson === 'vrij') {
        await P.page.evaluate(() => import('/js/util.js').then(u => u.app.leave()));
        await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home again' });
      }
    }
    // The app's process ended mid-match: its engine and the match are gone.
    await P.page.reload({ waitUntil: 'networkidle0' });
    await waitFor(P, () => document.body.dataset.screen === 'home' && document.querySelector('.toast'), { label: 'home with a toast after the reload' });
    const toast = await P.page.$eval('.toast', e => e.textContent);
    await noServer(P, 'the reload');
    // The failed join on the engine is what the page logs; it is expected.
    P.errors.splice(0, P.errors.length, ...P.errors.filter(e => !/console: /.test(e)));
    console.log(`  engine: after a reload mid-match, home with "${toast}", no server connection`);
  } catch (e) {
    P.errors.push(`[training] ${e.message || e}`);
  }
  await P.ctx.close();
  return P.errors;
}

async function table(browser) {
  const P = await appPage(browser, 'table');
  const G = await openPage(browser, VIEWPORTS.desktop, 'guest');
  try {
    await P.page.evaluate(() => localStorage.setItem('kj.name', 'App'));
    await P.page.reload({ waitUntil: 'networkidle0' });
    await press(P, '#btn-new');
    await waitFor(P, () => document.querySelector('.m-new.open #btn-friends'), { label: 'new game sheet' });
    await sleep(450);
    await press(P, '.m-new.open #btn-friends');
    await waitFor(P, () => /^\/[A-Z]{4}$/.test(location.pathname) && document.body.dataset.screen === 'lobby', { label: 'lobby on the server' });
    const code = await P.page.evaluate(() => location.pathname.slice(1));
    const ws = await sockets(P);
    if (!ws.length || !ws.every(u => u.startsWith(A_URL_WS))) throw new Error(`Nieuw spel connected to ${ws.join(', ') || 'nothing'}, want ${A_URL_WS}/ws`);
    const link = await P.page.evaluate(() => import('/js/util.js').then(u => `${globalThis.KJ_APP.server}/${u.app.code}`));
    await G.page.evaluateOnNewDocument(() => localStorage.setItem('kj.name', 'Gast'));
    await G.page.goto(link, { waitUntil: 'networkidle0' });
    await waitFor(P, () => [...document.querySelectorAll('.lb-seats .ls-name')].some(e => e.textContent.includes('Gast')), { label: 'the guest at the app\'s table' });
    console.log(`  server: Nieuw spel made ${code} on the server, a guest on the website joined it`);
  } catch (e) {
    P.errors.push(`[table] ${e.message || e}`);
  }
  await G.ctx.close();
  await P.ctx.close();
  return [...P.errors, ...G.errors];
}

// Starts a game of kind ('quick', 'vrij' or 'lesson'), then: at the table,
// back home; or the sheet Onbeperkt spelen, whose reason it returns.
async function startGame(P, kind) {
  if (kind === 'quick') await press(P, '#btn-quick');
  else {
    await press(P, '#btn-train');
    await waitFor(P, () => document.querySelector('.m-train.open #btn-train-go'), { label: 'training sheet' });
    await sleep(300);
    const id = kind === 'vrij' ? 'train-lesson-vrij' : await P.page.$eval('.m-train [id^="train-lesson-"]:not(#train-lesson-vrij)', e => e.id);
    await press(P, '#' + id);
    await press(P, '#btn-train-go');
  }
  await waitFor(P, () => document.querySelector('.m-plan.open') || (document.body.dataset.screen === 'game' && document.querySelector('.hand .card')),
    { label: `${kind}: the table or the sheet` });
  const why = await P.page.evaluate(() => document.querySelector('.m-plan.open .plan-why')?.textContent || '');
  if (why) {
    await closeModal(P);
    return why;
  }
  await P.page.evaluate(() => import('/js/util.js').then(u => u.app.leave()));
  await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home again' });
  return '';
}

async function freeTier(browser) {
  const P = await appPage(browser, 'free tier', 'test');
  try {
    await P.page.evaluate(() => localStorage.setItem('kj.name', 'App'));
    await P.page.reload({ waitUntil: 'networkidle0' });
    await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home screen' });
    // Sterk locked in Oefenen's options.
    await press(P, '#btn-train');
    await waitFor(P, () => document.querySelector('.m-train.open'), { label: 'training sheet' });
    await sleep(300);
    const sterk = await P.page.$$eval('.m-train .seg-btn', els => els.filter(e => e.textContent === 'Sterk').map(e => e.classList.contains('locked')));
    if (String(sterk) !== 'true') throw new Error(`Sterk in Oefenen: locked ${sterk}`);
    await P.page.evaluate(() => [...document.querySelectorAll('.m-train .seg-btn')].find(e => e.textContent === 'Sterk').click());
    await waitFor(P, () => document.querySelector('.m-plan.open .plan-why')?.textContent.includes('sterke bots'), { label: 'the sheet for Sterk' });
    await closeModal(P);
    await closeModal(P);
    const why = await P.page.evaluate(() => Promise.all([import('/js/util.js'), import('/js/panels.js')]).then(([u, p]) => ({ locked: u.app.locked('why'), on: p.whyOn() })));
    if (!why.locked || why.on) throw new Error(`Analyse van de AI: ${JSON.stringify(why)}`);
    // Nieuw spel's options lock Sterk and the matches of more than 8
    // potjes; a lock opens the sheet with its reason.
    await press(P, '#btn-new');
    await waitFor(P, () => document.querySelector('.m-new.open #btn-solo')?.textContent === 'Spelen tegen de AI', { label: 'Nieuw spel\'s options' });
    await sleep(450);
    const locks = await P.page.$$eval('.m-new.open .seg-btn.locked', els => els.map(e => e.textContent));
    if (locks.join() !== '12,16,20,24,Sterk') throw new Error(`the locks of Nieuw spel's options: ${locks.join()}`);
    await P.page.evaluate(() => [...document.querySelectorAll('.m-new.open .seg-btn.locked')].find(e => e.textContent === '16').click());
    await waitFor(P, () => document.querySelector('.m-plan.open .plan-why')?.textContent.includes('meer dan 8 potjes'), { label: 'the sheet for 16 potjes' });
    await closeModal(P);
    await closeModal(P);
    await noServer(P, 'the locks in the free tier');
    console.log('  free tier: Sterk, Analyse van de AI and matches of more than 8 potjes are locked; each opens the sheet with its reason');
    // Today's game, from Nieuw spel's options against AI players, on the
    // engine, played to the end: Nog een partij opens the sheet, and its
    // button works again after it.
    await press(P, '#btn-new');
    await waitFor(P, () => document.querySelector('.m-new.open #btn-solo'), { label: 'Nieuw spel\'s options' });
    await sleep(450); // the sheet slides up: a tap measured before lands on what then lies there
    await press(P, '.m-new.open #btn-solo');
    await waitFor(P, () => document.querySelector('.m-plan.open') || (document.body.dataset.screen === 'game' && document.querySelector('.hand .card')), { label: 'the free match' });
    const whyNew = await P.page.evaluate(() => document.querySelector('.m-plan.open .plan-why')?.textContent || '');
    if (whyNew) throw new Error(`Nieuw spel against AI players opened the sheet: ${whyNew}`);
    await noServer(P, 'the free match from Nieuw spel');
    // A locked match length, remembered or the default 16, plays as 8; the
    // match here plays the 4 the check keeps for speed.
    const fixed = await P.page.evaluate(() => import('/js/util.js').then(u => [u.app.freeOpts({}).hands, u.app.freeOpts({ hands: 24, ai: 'sterk' }), u.app.s?.opts?.hands]));
    if (JSON.stringify(fixed) !== '[8,{"hands":8,"ai":"normaal"},4]') throw new Error(`the free tier's options: ${JSON.stringify(fixed)}`);
    await playToEnd(P);
    await sleep(800);
    await press(P, '.m-over .btn-go:not(:disabled)');
    await waitFor(P, () => document.querySelector('.m-plan.open .plan-why')?.textContent.includes('gratis spel van vandaag'), { label: 'the sheet for Nog een partij' });
    await closeModal(P);
    const again = await P.page.$eval('.m-over .btn-go', e => ({ disabled: e.disabled, text: e.textContent }));
    if (again.disabled || again.text !== 'Nog een partij') throw new Error(`after the sheet, the button: ${JSON.stringify(again)}`);
    await P.page.evaluate(() => import('/js/util.js').then(u => u.app.leave()));
    await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home after the match' });
    console.log('  free tier: Nieuw spel against AI players played today\'s game on the engine (a longer match playing as 8 potjes); Nog een partij after it opens the sheet; its button works again');
    // After today's game a table with friends, made or joined by a code,
    // opens the sheet too; nothing connects to the server.
    await press(P, '#btn-new');
    await waitFor(P, () => document.querySelector('.m-new.open #btn-friends'), { label: 'Nieuw spel\'s options after today\'s game' });
    await sleep(450);
    await press(P, '.m-new.open #btn-friends');
    await waitFor(P, () => document.querySelector('.m-plan.open .plan-why')?.textContent.includes('gratis spel van vandaag'), { label: 'the sheet for Met vrienden spelen' });
    await closeModal(P);
    await P.page.type('#join-code', 'ABCD');
    await waitFor(P, () => document.querySelector('.m-plan.open .plan-why')?.textContent.includes('gratis spel van vandaag'), { label: 'the sheet for a code' });
    await closeModal(P);
    await P.page.$eval('#join-code', e => { e.value = ''; });
    await noServer(P, 'a table after today\'s game');
    console.log('  free tier: after today\'s game, Met vrienden spelen and a code open the sheet');
    // Today's game played (the count set again, so that midnight cannot
    // fall in between): a match, an Oefenen match and a lesson each open the
    // sheet instead.
    const played = day => P.page.evaluate(d => {
      const t = new Date();
      d ||= `${t.getFullYear()}-${String(t.getMonth() + 1).padStart(2, '0')}-${String(t.getDate()).padStart(2, '0')}`;
      localStorage.setItem('kj.free', JSON.stringify({ day: d, played: 1, room: '' }));
    }, day);
    await played();
    for (const kind of ['quick', 'vrij', 'lesson']) {
      const why = await startGame(P, kind);
      if (!why.includes('gratis spel van vandaag')) throw new Error(`${kind} after today's game gave "${why}"`);
    }
    // A new day: a lesson is its game, and a match after it opens the sheet.
    await played('2000-01-01');
    if (await startGame(P, 'lesson')) throw new Error('a lesson on a new day did not start');
    const after = await startGame(P, 'quick');
    if (!after.includes('gratis spel van vandaag')) throw new Error(`a match after the day's lesson gave "${after}"`);
    await noServer(P, 'the free tier');
    console.log('  free tier: after today\'s game, a match, an Oefenen match and a lesson open the sheet; on a new day a lesson is the game');
    // The sheet from Sterk's lock in Nieuw spel's options: the store's price
    // after a free month; bought, Sterk is chosen there without a lock, and
    // no lock is left; a match starts.
    await press(P, '#btn-new');
    await waitFor(P, () => document.querySelector('.m-new.open .seg-btn.locked'), { label: 'Nieuw spel\'s options with Sterk locked' });
    await sleep(450);
    await P.page.evaluate(() => [...document.querySelectorAll('.m-new.open .seg-btn.locked')].find(e => e.textContent === 'Sterk').click());
    await waitFor(P, () => document.querySelector('.m-plan.open .plan-act.btn-go'), { label: 'the sheet from Sterk\'s lock' });
    const buy = await P.page.$eval('.m-plan .plan-act.btn-go', e => e.textContent);
    const note = await P.page.$eval('.m-plan .plan-act.btn-go + .sheet-note', e => e.textContent);
    if (!buy.includes('0,99 per maand') || !note.startsWith('De eerste maand is gratis.')) throw new Error(`the buy button says "${buy}", below it "${note}"`);
    await press(P, '.m-plan .plan-act.btn-go');
    await waitFor(P, () => !document.querySelector('.m-plan.open'), { label: 'the sheet closed after buying' });
    const bought = await P.page.evaluate(() => [...document.querySelectorAll('.m-new.open .seg-btn')].filter(e => e.textContent === 'Sterk').map(e => ({ locked: e.classList.contains('locked'), on: e.getAttribute('aria-checked') })));
    if (JSON.stringify(bought) !== '[{"locked":false,"on":"true"}]') throw new Error(`Sterk after buying: ${JSON.stringify(bought)}`);
    const opts = await P.page.evaluate(() => JSON.parse(localStorage.getItem('kj.opts') || '{}').ai);
    if (opts !== 'sterk') throw new Error(`the options after buying keep ai ${opts}`);
    if (await P.page.$('.m-new.open .seg-btn.locked')) throw new Error('a lock left in Nieuw spel\'s options after buying');
    await closeModal(P);
    if (await startGame(P, 'quick')) throw new Error('a match after buying did not start');
    // Stopped in the sheet, the store offers no second free month.
    await press(P, '#btn-plan');
    await waitFor(P, () => [...document.querySelectorAll('.m-plan.open .plan-act')].some(b => b.textContent === 'Testabonnement stoppen'), { label: 'the sheet with the subscription' });
    await P.page.evaluate(() => [...document.querySelectorAll('.m-plan .plan-act')].find(b => b.textContent === 'Testabonnement stoppen').click());
    await waitFor(P, () => document.querySelector('.m-plan.open .plan-act.btn-go'), { label: 'the sheet after stopping' });
    const later = await P.page.$eval('.m-plan .plan-act.btn-go + .sheet-note', e => e.textContent);
    if (later.includes('gratis')) throw new Error(`after stopping, below the buy button: "${later}"`);
    await closeModal(P);
    console.log(`  free tier: bought from Sterk's lock with "${buy}" ("${note}"), Sterk is chosen without a lock, a second match starts; stopped, no second free month`);
  } catch (e) {
    P.errors.push(`[free tier] ${e.message || e}`);
  }
  await P.ctx.close();
  return P.errors;
}

const A_URL_WS = A.url.replace(/^http/, 'ws');
if (!fs.existsSync(path.join(BUNDLE, 'engine.wasm'))) {
  console.error(`no bundle in ${BUNDLE}: run APP_SERVER=${A.url} scripts/app-bundle klaverjas`);
  process.exit(2);
}
const server = await serveBundle();
const browser = await connect(A.cdp);
const errors = [];
try {
  for (const flow of [quick, training, table, freeTier, offline]) errors.push(...(await flow(browser)));
} finally {
  await browser.disconnect();
  server.close();
}
finish(errors, 'app-mobile: ok');
