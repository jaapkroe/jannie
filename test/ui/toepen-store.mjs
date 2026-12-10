// Toepjannie's screenshots for the App Store (games/toepen/app/store.md#screenshots):
// the app's bundle as toepen-app.mjs serves it, as on iOS, at the two sizes
// App Store Connect asks of an app for iPhone (with Dynamic Island, medium
// display: 6.3", 1206 × 2622) and iPad (13", 2064 × 2752), into test/ui/out/store/<size>-<n>-<what>.png: the
// home screen, Nieuw spel's sheet, a round at the table on the player's
// turn, and a score sheet with two rounds.
//
//   APP_SERVER=http://127.0.0.1:18400 scripts/app-bundle toepen
//   GAME=toepen scripts/dev-server 18400 -fast -origin 127.0.0.1:18131
//   scripts/chrome 9301
//   cd test/ui && node toepen-store.mjs --url http://127.0.0.1:18400 [--cdp URL]
//
// The bundle is served on 127.0.0.1:18131 (HTTP_PORT). About a minute.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { args, connect, openPage, OUT, press, pressEl, waitFor, sleep, type, closeModal, finish } from './app-lib.mjs';
import { serveBundle } from './site.mjs';
import { act } from './toepen-lib.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const A = args();
const BUNDLE = path.join(HERE, '../../build/app/toepen/www');
const HTTP_PORT = Number(process.env.HTTP_PORT) || 18131;
const DIR = path.join(OUT, 'store');
const SIZES = {
  iphone: { width: 402, height: 874, isMobile: true, hasTouch: true, deviceScaleFactor: 3 },
  ipad: { width: 1032, height: 1376, isMobile: true, hasTouch: true, deviceScaleFactor: 2 },
};

// Before the page: KJ_APP as the iOS shell adds to app-config.js, a name,
// and Analyse van de AI on, so the robot shows at the table.
function shellInit(server) {
  window.KJ_APP = { server, store: 'test' };
  localStorage.setItem('kj.name', 'Anna');
  const { rules } = JSON.parse(localStorage.getItem('kj.prefs') || '{}'); // openPage's
  localStorage.setItem('kj.prefs', JSON.stringify({ rules, why: true }));
}

async function shoot(P, file) {
  fs.mkdirSync(DIR, { recursive: true });
  await sleep(500);
  await P.page.screenshot({ path: path.join(DIR, `${P.name}-${file}.png`), captureBeyondViewport: false });
  console.log(`  ${P.name}: ${file}`);
}

async function open(browser, size) {
  const P = await openPage(browser, SIZES[size], size);
  await P.page.evaluateOnNewDocument(shellInit, A.url);
  await P.page.goto(`http://127.0.0.1:${HTTP_PORT}/`, { waitUntil: 'networkidle0' });
  await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home screen' });
  return P;
}

async function shots(browser, size) {
  const P = await open(browser, size);
  try {
    await shoot(P, '1-home');
    await press(P, '#btn-new');
    await waitFor(P, () => document.querySelector('.m-new.open #btn-friends'), { label: 'new game sheet' });
    await shoot(P, '2-nieuw-spel');
    await closeModal(P);
    // Snel spelen: one card played, then the table on the player's next turn.
    await press(P, '#btn-quick');
    let played = false;
    const deadline = Date.now() + 90000;
    for (;;) {
      if (Date.now() > deadline) throw new Error('no turn at the table');
      const legal = await P.page.$('.tp-hand.mine .card.legal');
      if (legal && played) break;
      if (legal) {
        await pressEl(P, legal);
        played = true;
      } else if (!(await act(P, 'Geen')) && !(await act(P, 'Laten gaan')) && !(await act(P, 'Meegaan'))) {
        if (await P.page.$('.tp-summary.open')) await closeModal(P);
        await sleep(200);
      }
    }
    await shoot(P, '3-tafel');
    await P.page.evaluate(() => import('/js/util.js').then(u => u.app.leave()));
    await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home again' });
    // Score bijhouden: three names and two rounds.
    await press(P, '#btn-score');
    await waitFor(P, () => document.querySelector('.sc-modal.open .sc-names'), { label: 'Score bijhouden' });
    await sleep(300);
    for (const [k, name] of [[1, 'Kees'], [2, 'Mia'], [3, 'Joost']]) {
      await P.page.$eval(`.sc-names .sc-name-row:nth-child(${k + 1}) .sc-name-in`, e => e.scrollIntoView({ block: 'center' }));
      await type(P, `.sc-names .sc-name-row:nth-child(${k + 1}) .sc-name-in`, name);
    }
    await P.page.$eval('.sc-modal .btn-go.btn-big', e => e.scrollIntoView({ block: 'center' }));
    await press(P, '.sc-modal .btn-go.btn-big');
    await waitFor(P, () => document.querySelector('.sc-root .sc-live.on') && document.querySelector('[data-key="w0"]'), { label: 'the sheet' });
    for (const [w, weg] of [['w1', 'p2'], ['w0', ''], ['w3', '']]) {
      await P.page.$eval(`[data-key="${w}"]`, e => e.scrollIntoView({ block: 'center' }));
      await press(P, `[data-key="${w}"]`);
      if (weg) await press(P, `[data-key="${weg}"]`);
      const n = await P.page.$$eval('.sc-table tbody tr', r => r.length).catch(() => 0);
      await P.page.$eval('[data-key="save"]', e => e.scrollIntoView({ block: 'center' }));
      await press(P, '[data-key="save"]:not(:disabled)');
      await waitFor(P, k => document.querySelectorAll('.sc-table tbody tr').length > k, { label: 'a round saved' }, n);
    }
    await P.page.evaluate(() => document.querySelector('.sc-modal .dlg-body')?.scrollTo(0, 0));
    await shoot(P, '4-score');
  } catch (e) {
    P.errors.push(`[${size}] ${e.message || e}`);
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
  for (const size of Object.keys(SIZES)) errors.push(...(await shots(browser, size)));
} finally {
  await browser.disconnect();
  server.close();
}
finish(errors, `toepen-store: ok, screenshots in ${DIR}`);
