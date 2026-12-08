// Toepjannie, toepen as in its app (games/toepen/README.md#the-app): the
// bundle of scripts/app-bundle served as the app's own files, with KJ_APP
// set as a native shell sets it and a store named (the test store), on a
// phone. Checks that
//   - the app is free (docs/app.md#a-free-app): no free tier although a
//     store is named, nothing locked, no button for a subscription, and
//     Snel spelen starts twice in a row;
//   - each of those games plays a round on the engine, with no connection
//     to the server at all;
//   - Score bijhouden keeps its sheet on the server, whose website shows it
//     to a watcher by the link the app passes on;
//   - Nieuw spel's Met vrienden spelen makes a table on the server, where a
//     guest on the website joins it by its code;
//   - as on iOS (KJ_APP.platform), the app has no chat (docs/app.md#chat-in-the-app):
//     no chat button, no Chat or Bellen in Instellingen, no line or bubble
//     of what a guest writes, and no call;
//   - an app the server no longer speaks with (KJ_APP.build 0, toepen's
//     MinAppBuild 1; docs/server.md#apps-and-versions) is sent home from Met
//     vrienden spelen with its message, and Snel spelen still plays.
//
//   APP_SERVER=http://127.0.0.1:18400 scripts/app-bundle toepen
//   GAME=toepen scripts/dev-server 18400 -fast -origin 127.0.0.1:18131
//   scripts/chrome 9301
//   cd test/ui && node toepen-app.mjs --url http://127.0.0.1:18400 [--cdp URL]
//
// The bundle is served on 127.0.0.1:18131 (HTTP_PORT), the app's origin
// for the server's websocket checks (-origin). About a minute and a half.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { args, connect, openPage, VIEWPORTS, press, waitFor, sleep, has, type, finish, closeModal, appPage as appPageAt, sockets } from './app-lib.mjs';
import { serveBundle } from './site.mjs';
import { playRound } from './toepen-lib.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const A = args();
const BUNDLE = path.join(HERE, '../../build/app/toepen/www');
const HTTP_PORT = Number(process.env.HTTP_PORT) || 18131;
const A_URL_WS = A.url.replace(/^http/, 'ws');

// Before the page: KJ_APP as a shell adds to the bundle's app-config.js
// (fast for the tests, the test store, and what a flow sets: the platform,
// the build), a name, and a share sheet that keeps what it was given
// (window.__shared).
function shellInit(server, more = {}) {
  window.KJ_APP = { server, fast: true, platform: 'test', store: 'test', ...more };
  localStorage.setItem('kj.name', 'App');
  navigator.share = d => { window.__shared = d; return Promise.resolve(); };
}

const appPage = (browser, label, more = {}) => appPageAt(browser, `http://127.0.0.1:${HTTP_PORT}`, label, shellInit, A.url, more);

async function engine(browser) {
  const P = await appPage(browser, 'engine');
  try {
    const st = await P.page.evaluate(() => import('/js/util.js').then(u => ({
      free: globalThis.KJ_APP.free, tier: !!(u.app.locked || u.app.upsell), plan: !!document.querySelector('#btn-plan'),
    })));
    if (st.free !== true || st.tier || st.plan) throw new Error(`not a free app: ${JSON.stringify(st)}`);
    for (const n of [1, 2]) {
      await press(P, '#btn-quick');
      await waitFor(P, () => document.querySelector('.m-plan.open') || (document.body.dataset.screen === 'game' && document.querySelector('.tp-hand .card')),
        { label: `game ${n}: the table` });
      if (await has(P, '.m-plan.open')) throw new Error(`game ${n}: the sheet Onbeperkt spelen opened`);
      await playRound(P);
      const ws = await sockets(P);
      if (ws.length) throw new Error(`game ${n}: the page connected to ${ws.join(', ')}`);
      await P.page.evaluate(() => import('/js/util.js').then(u => u.app.leave()));
      await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home again' });
    }
    console.log('  engine: no free tier with a store named; Snel spelen twice in a row, a round each on the engine, no server connection');
  } catch (e) {
    P.errors.push(`[engine] ${e.message || e}`);
  }
  await P.ctx.close();
  return P.errors;
}

async function score(browser) {
  const P = await appPage(browser, 'score');
  const G = await openPage(browser, VIEWPORTS.desktop, 'watcher');
  try {
    await press(P, '#btn-score');
    await waitFor(P, () => document.querySelector('.sc-modal.open .sc-names'), { label: 'Score bijhouden' });
    await sleep(300);
    await type(P, '.sc-names .sc-name-row:nth-child(2) .sc-name-in', 'Kees');
    await P.page.$eval('.sc-modal .btn-go.btn-big', e => e.scrollIntoView({ block: 'center' }));
    await press(P, '.sc-modal .btn-go.btn-big');
    await waitFor(P, () => document.querySelector('.sc-root .sc-live.on') && document.querySelector('.sc-share'), { label: 'the sheet, live' });
    const ws = await sockets(P);
    if (!ws.length || !ws.every(u => u === `${A_URL_WS}/api/score`)) throw new Error(`the sheet connected to ${ws.join(', ') || 'nothing'}, want ${A_URL_WS}/api/score`);
    await press(P, '.sc-share');
    await waitFor(P, () => window.__shared?.url, { label: 'the link passed on' });
    const url = await P.page.evaluate(() => window.__shared.url);
    const code = (/[?]score=([A-Z]{4})$/.exec(url) || [])[1];
    if (!code || !url.startsWith(`${A.url}/`)) throw new Error(`the link passed on is ${url}, want ${A.url}/?score=CODE`);
    await G.page.goto(url, { waitUntil: 'networkidle0' });
    await waitFor(G, c => document.querySelector('.sc-root .sc-live.on') && document.querySelector('.sc-modal.open')?.textContent.includes(c),
      { label: 'the sheet for a watcher on the website' }, code);
    console.log(`  server: Score bijhouden made sheet ${code} on the server; its link ${url} shows it on the website`);
  } catch (e) {
    P.errors.push(`[score] ${e.message || e}`);
  }
  await G.ctx.close();
  await P.ctx.close();
  return [...P.errors, ...G.errors];
}

async function table(browser) {
  const P = await appPage(browser, 'table');
  const G = await openPage(browser, VIEWPORTS.desktop, 'guest');
  try {
    await press(P, '#btn-new');
    await waitFor(P, () => document.querySelector('.m-new.open #btn-friends'), { label: 'new game sheet' });
    await sleep(450);
    await press(P, '.m-new.open #btn-friends');
    await waitFor(P, () => document.querySelector('.m-plan.open') || (/^\/[A-Z]{4}$/.test(location.pathname) && document.body.dataset.screen === 'lobby'),
      { label: 'lobby on the server' });
    if (await has(P, '.m-plan.open')) throw new Error('Met vrienden spelen opened the sheet Onbeperkt spelen');
    const code = await P.page.evaluate(() => location.pathname.slice(1));
    const ws = await sockets(P);
    if (!ws.length || !ws.every(u => u.startsWith(`${A_URL_WS}/ws?app=`))) throw new Error(`Met vrienden spelen connected to ${ws.join(', ') || 'nothing'}, want ${A_URL_WS}/ws?app=BUILD`);
    await G.page.evaluateOnNewDocument(() => localStorage.setItem('kj.name', 'Gast'));
    await G.page.goto(`${A.url}/${code}`, { waitUntil: 'networkidle0' });
    await waitFor(P, () => [...document.querySelectorAll('.lb-seats .ls-name')].some(e => e.textContent.includes('Gast')), { label: 'the guest at the app\'s table' });
    console.log(`  server: Met vrienden spelen made ${code} on the server, a guest on the website joined it`);
  } catch (e) {
    P.errors.push(`[table] ${e.message || e}`);
  }
  await G.ctx.close();
  await P.ctx.close();
  return [...P.errors, ...G.errors];
}

// Met vrienden spelen from home: the lobby of a table on the server, or
// what the page said instead.
async function friends(P) {
  await press(P, '#btn-new');
  await waitFor(P, () => document.querySelector('.m-new.open #btn-friends'), { label: 'new game sheet' });
  await sleep(450);
  await press(P, '.m-new.open #btn-friends');
}

async function ios(browser) {
  const P = await appPage(browser, 'ios', { platform: 'ios' });
  const G = await openPage(browser, VIEWPORTS.desktop, 'guest');
  try {
    await friends(P);
    await waitFor(P, () => /^\/[A-Z]{4}$/.test(location.pathname) && document.body.dataset.screen === 'lobby', { label: 'lobby on the server' });
    if (await has(P, '.tb-chat')) throw new Error('a chat button in the lobby');
    await press(P, '.lobby-bar .tb-settings');
    await waitFor(P, () => document.querySelector('.modal.open .set-group'), { label: 'Instellingen' });
    const groups = await P.page.$$eval('.modal.open .set-group h3', hs => hs.map(h => h.textContent));
    if (groups.includes('Chat') || groups.includes('Bellen')) throw new Error(`Instellingen has ${groups.join(', ')}`);
    await closeModal(P);
    const code = await P.page.evaluate(() => location.pathname.slice(1));
    await G.page.evaluateOnNewDocument(() => localStorage.setItem('kj.name', 'Gast'));
    await G.page.goto(`${A.url}/${code}`, { waitUntil: 'networkidle0' });
    await waitFor(P, () => [...document.querySelectorAll('.lb-seats .ls-name')].some(e => e.textContent.includes('Gast')), { label: 'the guest at the table' });
    await G.page.evaluate(() => import('/js/util.js').then(u => u.app.send({ t: 'chat', text: 'Hoi daar' })));
    await waitFor(G, () => [...document.querySelectorAll('.chat-list .msg')].some(e => e.textContent.includes('Hoi daar')), { label: 'the guest\'s line on the website' });
    await sleep(1500);
    // No chat on the page, the guest's line not shown (as a bubble neither), no call.
    const st = await P.page.evaluate(() => Promise.all([import('/js/util.js'), import('/js/panels.js')]).then(([u, p]) => ({
      chat: u.app.chat, list: !!document.querySelector('.chat-list'), shown: p.chatShown({ seat: 1, name: 'Gast', text: 'Hoi daar' }), call: !!u.app.call,
    })));
    if (st.chat !== false || st.list || st.shown || st.call) throw new Error(`the app shows chat or calls: ${JSON.stringify(st)}`);
    // A 13" iPad across, wide enough for the column beside the table.
    await P.page.setViewport({ width: 1376, height: 1032, isMobile: true, hasTouch: true });
    await sleep(300);
    const wide = await P.page.evaluate(() => ({
      chat: !!document.querySelector('#chat, .chat-scrim'),
      columns: getComputedStyle(document.getElementById('app')).gridTemplateColumns.split(' ').length,
    }));
    if (wide.chat || wide.columns > 1) throw new Error(`a chat column on a wide screen: ${JSON.stringify(wide)}`);
    console.log(`  ios: no chat button, no Chat or Bellen in Instellingen; the guest's line at ${code} not shown, no call loaded, no column at 1376 wide`);
  } catch (e) {
    P.errors.push(`[ios] ${e.message || e}`);
  }
  await G.ctx.close();
  await P.ctx.close();
  return [...P.errors, ...G.errors];
}

async function old(browser) {
  const P = await appPage(browser, 'old', { build: 0 });
  try {
    await friends(P);
    await waitFor(P, () => document.body.dataset.screen === 'home' && [...document.querySelectorAll('.toast')].some(t => t.textContent === 'Werk de app bij om met anderen te spelen.'),
      { label: 'home, with the message to update' });
    const ws = await sockets(P);
    if (!ws.length || !ws.every(u => u === `${A_URL_WS}/ws?app=0`)) throw new Error(`connected to ${ws.join(', ') || 'nothing'}, want ${A_URL_WS}/ws?app=0`);
    await press(P, '#btn-quick');
    await waitFor(P, () => document.body.dataset.screen === 'game' && document.querySelector('.tp-hand .card'), { label: 'Snel spelen on the engine' });
    console.log('  old: build 0 is sent home from Met vrienden spelen, Snel spelen still plays');
  } catch (e) {
    P.errors.push(`[old] ${e.message || e}`);
  }
  await P.ctx.close();
  return P.errors;
}

if (!fs.existsSync(path.join(BUNDLE, 'engine.wasm')) || !fs.readFileSync(path.join(BUNDLE, 'app-config.js'), 'utf8').includes(`server: "${A.url}"`)) {
  console.error(`no bundle for ${A.url} in ${BUNDLE}: run APP_SERVER=${A.url} scripts/app-bundle toepen`);
  process.exit(2);
}
const server = await serveBundle(BUNDLE, HTTP_PORT);
const browser = await connect(A.cdp);
const errors = [];
try {
  for (const flow of [engine, score, table, ios, old]) errors.push(...(await flow(browser)));
} finally {
  await browser.disconnect();
  server.close();
}
finish(errors, 'toepen-app: ok');
