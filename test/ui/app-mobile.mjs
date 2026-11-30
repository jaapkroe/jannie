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
//     website joins it by its code.
//
//   APP_SERVER=http://127.0.0.1:18300 scripts/app-bundle klaverjas
//   GAME=klaverjas scripts/dev-server 18300 -fast -origin 127.0.0.1:18131
//   scripts/chrome 9301
//   cd test/ui && node app-mobile.mjs [--url http://127.0.0.1:18300] [--cdp URL] [--bundle DIR]
//
// The bundle is served on 127.0.0.1:18131 (HTTP_PORT), the app's origin
// for the server's websocket check (-origin). About two minutes.
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { args, connect, openPage, VIEWPORTS, press, waitFor, sleep, playLegal, finish } from './app-lib.mjs';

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
// and Snel spelen's options of 4 potjes at tempo snel.
function shellInit(server) {
  window.KJ_APP = { server, fast: true, platform: 'test' };
  // Snel spelen as the user last chose: short and quick.
  if (!localStorage.getItem('kj.opts')) localStorage.setItem('kj.opts', JSON.stringify({ hands: 4, tempo: 'snel' }));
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

async function appPage(browser, label) {
  const P = await openPage(browser, VIEWPORTS.phone, label);
  await P.page.evaluateOnNewDocument(shellInit, A.url);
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
    await waitFor(P, () => document.querySelector('.m-new.open #btn-create'), { label: 'new game sheet' });
    await sleep(300);
    await press(P, '#btn-create');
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

const A_URL_WS = A.url.replace(/^http/, 'ws');
if (!fs.existsSync(path.join(BUNDLE, 'engine.wasm'))) {
  console.error(`no bundle in ${BUNDLE}: run APP_SERVER=${A.url} scripts/app-bundle klaverjas`);
  process.exit(2);
}
const server = await serveBundle();
const browser = await connect(A.cdp);
const errors = [];
try {
  for (const flow of [quick, training, table]) errors.push(...(await flow(browser)));
} finally {
  await browser.disconnect();
  server.close();
}
finish(errors, 'app-mobile: ok');
