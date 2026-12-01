// Klaverjas's Android app in the emulator (docs/app.md#android): the debug
// build of the fdroid flavor, driven over the WebView's DevTools. Checks that
//   - the shell shows the page from its assets, with KJ_APP and its bridge
//     (share through the shell), clear of the system bars;
//   - in flight mode, Snel spelen plays a whole match (4 potjes) on the engine,
//     and Deel uitslag opens the share sheet with the picture; with a native
//     engine in the bundle (APP_ENGINE=native scripts/app-bundle klaverjas,
//     docs/app.md#the-native-engine), the engine is a process of the app;
//   - Back closes a sheet;
//   - with the network back, Nieuw spel makes a table on the server, where a
//     guest on the website joins it by its code;
//   - after Home and the end of the app's process, the app comes back at
//     that table.
//
//   APP_SERVER=http://10.0.2.2:18300 scripts/app-bundle klaverjas
//   scripts/gradle -Pgame=klaverjas assembleFdroidDebug
//   GAME=klaverjas scripts/dev-server 18300 -fast
//   scripts/android-emulator && scripts/chrome 9301
//   cd test/ui && node app-android.mjs [--url http://127.0.0.1:18300] [--cdp URL]
//
// The emulator reaches the development machine at 10.0.2.2; --url is the
// same server as the host sees it, for the guest. Screenshots go to
// test/ui/out/android-*.png. About six minutes, most of it the match drawn
// without a GPU.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import puppeteer from 'puppeteer-core';
import { args, connect, openPage, VIEWPORTS, press, waitFor, sleep, playLegal, finish } from './app-lib.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));
const A = args();
const APP_ID = fs.readFileSync(path.join(HERE, '../../games/klaverjas/klaverjas.mk'), 'utf8').match(/^APP_ID = (.+)$/m)[1];
const APK = '/src/platform/app/android/app/build/outputs/apk/fdroid/debug/app-fdroid-debug.apk';
const DEVTOOLS_PORT = 9351;
const NATIVE = fs.existsSync(path.join(HERE, '../../build/engine/klaverjas/arm64-v8a/libengine.so'));
const OUT = path.join(HERE, 'out');

// adb in the emulator's container; a command that fails gives ''.
const adb = (...a) => { try { return execFileSync('podman', ['exec', 'kj-android', 'adb', ...a], { encoding: 'utf8' }); } catch (e) { if (a[1] === 'pidof') return ''; throw e; } };

function shot(label) {
  fs.mkdirSync(OUT, { recursive: true });
  fs.writeFileSync(path.join(OUT, `android-${label}.png`),
    execFileSync('podman', ['exec', 'kj-android', 'adb', 'exec-out', 'screencap', '-p'], { maxBuffer: 64 << 20 }));
}

// Starts the app afresh, on a screen that is on, and connects to its WebView.
async function startApp(screen = 'home') {
  adb('shell', 'svc', 'power', 'stayon', 'true');
  adb('shell', 'input', 'keyevent', 'KEYCODE_WAKEUP');
  adb('shell', 'wm', 'dismiss-keyguard');
  adb('shell', 'am', 'force-stop', APP_ID);
  adb('shell', 'am', 'start', '-W', '-n', `${APP_ID}/jannie.app.MainActivity`);
  let sock = '';
  for (let i = 0; i < 50 && !sock; i++) {
    const pid = adb('shell', 'pidof', APP_ID).trim();
    if (pid && adb('shell', 'cat', '/proc/net/unix').includes(`webview_devtools_remote_${pid}`)) sock = `webview_devtools_remote_${pid}`;
    else await sleep(200);
  }
  if (!sock) throw new Error('the app\'s WebView has no DevTools socket (a debug build?)');
  adb('forward', `tcp:${DEVTOOLS_PORT}`, `localabstract:${sock}`);
  const browser = await puppeteer.connect({ browserURL: `http://127.0.0.1:${DEVTOOLS_PORT}`, defaultViewport: null, protocolTimeout: 120000 });
  let page;
  for (let i = 0; i < 50 && !page; i++) {
    page = (await browser.pages()).find(p => p.url().startsWith('https://appassets.androidplatform.net/'));
    if (!page) await sleep(200);
  }
  if (!page) throw new Error('no page of the app');
  const P = { page, errors: [], name: 'android', touch: true };
  page.on('pageerror', e => P.errors.push(`[android] pageerror: ${e.message}`));
  await waitFor(P, s => document.body.dataset.screen === s, { label: `${screen} screen`, timeout: 30000 }, screen);
  return { browser, P };
}

async function playToEnd(P) {
  const deadline = Date.now() + 6 * 60000;
  for (;;) {
    if (Date.now() > deadline) throw new Error('the match did not finish in time');
    const st = await P.page.evaluate(() => ({
      over: !!document.querySelector('.m-over.open'),
      trump: !!document.querySelector('.panel-trump .suit-btn:not(:disabled)'),
      bid: !!document.querySelector('.panel-bid .btn-go:not(:disabled)'),
      play: !!document.querySelector('.hand.my-turn .card.legal'),
      summary: !!document.querySelector('.m-summary.open .btn-go:not(:disabled)'),
    }));
    if (st.over) return;
    if (st.trump) await press(P, '.panel-trump .suit-btn.advised:not(:disabled), .panel-trump .suit-btn:not(:disabled)');
    else if (st.bid) await press(P, '.panel-bid .btn-pass');
    else if (st.play) await playLegal(P);
    else if (st.summary) await press(P, '.m-summary .btn-go:not(:disabled)', { timeout: 1500 }).catch(() => null);
    await sleep(200);
  }
}

const airplane = on => adb('shell', 'cmd', 'connectivity', 'airplane-mode', on ? 'enable' : 'disable');

const errors = [];
try { adb('uninstall', APP_ID); } catch { /* not installed */ }
adb('install', APK);
let app = await startApp();
let { P } = app;
try {
  // The home screen is the page's first: mobile.js may still be asking the shell.
  await waitFor(P, () => typeof navigator.share === 'function', { label: 'the shell\'s share', timeout: 10000 }).catch(() => null);
  const env = await P.page.evaluate(() => ({ app: globalThis.KJ_APP, share: typeof navigator.share, bridge: typeof globalThis.KJNative }));
  if (!env.app?.server) throw new Error(`no KJ_APP in the page: ${JSON.stringify(env)}`);
  if (env.share !== 'function' || env.bridge !== 'object') throw new Error(`no bridge or share: ${JSON.stringify(env)}`);
  console.log(`  android: the page with KJ_APP (server ${env.app.server}), KJNative and share`);
  const display = Number(adb('shell', 'wm', 'size').match(/(\d+)x(\d+)/)[2]);
  const page = await P.page.evaluate(() => Math.round(innerHeight * devicePixelRatio));
  if (!adb('shell', 'pidof', 'com.android.systemui').trim()) {
    console.log(`  android: no system bars on this device (no SystemUI): their padding is not checked`);
  } else if (page > display - 40) {
    throw new Error(`the page is ${page} px high on a ${display} px display: under the system bars`);
  } else console.log(`  android: the page is ${page} px high on a ${display} px display, clear of the bars`);
  shot('home');

  // Short matches, as the player last chose them.
  await P.page.evaluate(() => {
    localStorage.setItem('kj.opts', JSON.stringify({ hands: 4 }));
    localStorage.setItem('kj.prefs', JSON.stringify({ ...JSON.parse(localStorage.getItem('kj.prefs') || '{}'), v: 2, tempo: 'snel' }));
  });
  airplane(true);
  await P.page.reload({ waitUntil: 'load' });
  await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home screen' });
  // The engine at the test pace (the worker starts with the first game).
  await P.page.evaluate(() => { globalThis.KJ_APP.fast = true; });
  await press(P, '#btn-quick');
  await waitFor(P, () => document.body.dataset.screen === 'game' && document.querySelector('.hand .card'), { label: 'the table' });
  await sleep(1500);
  shot('table');
  if (NATIVE) {
    const pid = adb('shell', 'pidof', 'libengine.so').trim();
    if (!pid) throw new Error('a native engine in the bundle, but no process of it at the table');
    console.log(`  android: the native engine plays, as process ${pid}`);
  }
  await playToEnd(P);
  const score = await P.page.$$eval('.os b', els => els.map(e => e.textContent).join('-'));
  console.log(`  android: in flight mode, Snel spelen played to game over (${score})`);
  shot('game-over');
  // Deel uitslag: the shell writes the picture to its cache and opens the
  // share sheet with it; Back closes the sheet, and the app is on top again.
  const onTop = async what => {
    for (let i = 0; i < 50; i++) {
      if (new RegExp(`ResumedActivity[^\\n]*${what}`).test(adb('shell', 'dumpsys', 'activity', 'activities'))) return true;
      await sleep(200);
    }
    return false;
  };
  await press(P, '.btn-share');
  const sheet = await onTop('ChooserActivity');
  const png = adb('shell', 'run-as', APP_ID, 'ls', '-l', 'cache/share/');
  if (!sheet || !/uitslag-\d+\.png/.test(png)) throw new Error(`Deel uitslag: no share sheet with the picture (${png.trim()})`);
  await sleep(1500);
  shot('share');
  adb('shell', 'input', 'keyevent', 'KEYCODE_BACK');
  if (!(await onTop('MainActivity'))) throw new Error('Deel uitslag: Back left the share sheet open');
  console.log('  android: Deel uitslag opened the share sheet with the picture, Back closed it');
  await P.page.evaluate(() => import('/js/util.js').then(u => u.app.leave()));
  airplane(false);

  // Back closes a sheet (Nieuw spel's, which asks for a name first).
  await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home again' });
  await P.page.evaluate(() => localStorage.setItem('kj.name', 'App'));
  await P.page.reload({ waitUntil: 'load' });
  await waitFor(P, () => document.body.dataset.screen === 'home', { label: 'home screen' });
  await press(P, '#btn-new');
  await waitFor(P, () => document.querySelector('.m-new.open'), { label: 'new game sheet' });
  await sleep(400);
  adb('shell', 'input', 'keyevent', 'KEYCODE_BACK');
  await waitFor(P, () => !document.querySelector('.m-new.open'), { label: 'the sheet closed by Back' });
  console.log('  android: Back closed the sheet');

  // A table on the server, joined from the website, once the network is
  // back for the page.
  await waitFor(P, () => navigator.onLine, { label: 'the network back', timeout: 30000 });
  await sleep(2000);
  await press(P, '#btn-new');
  await waitFor(P, () => document.querySelector('.m-new.open #btn-friends'), { label: 'new game sheet' });
  await sleep(400);
  await press(P, '.m-new.open #btn-friends');
  await waitFor(P, () => /^\/[A-Z]{4}$/.test(location.pathname) && document.body.dataset.screen === 'lobby', { label: 'lobby on the server', timeout: 30000 });
  const code = await P.page.evaluate(() => location.pathname.slice(1));
  const desktop = await connect(A.cdp);
  const G = await openPage(desktop, VIEWPORTS.desktop, 'guest');
  await G.page.evaluateOnNewDocument(() => localStorage.setItem('kj.name', 'Gast'));
  await G.page.goto(`${A.url}/${code}`, { waitUntil: 'networkidle0' });
  await waitFor(P, () => [...document.querySelectorAll('.lb-seats .ls-name')].some(e => e.textContent.includes('Gast')), { label: 'the guest at the app\'s table' });
  console.log(`  android: Nieuw spel made ${code} on the server, a guest on the website joined it`);

  // Home, then Android ends the app: it comes back at the table.
  adb('shell', 'input', 'keyevent', 'KEYCODE_HOME');
  await sleep(1500);
  await app.browser.disconnect();
  adb('shell', 'am', 'force-stop', APP_ID);
  app = await startApp('lobby');
  P = app.P;
  const back = await P.page.evaluate(() => location.pathname.slice(1));
  if (back !== code) throw new Error(`back at ${back}, want ${code}`);
  await waitFor(P, () => [...document.querySelectorAll('.lb-seats .ls-name')].some(e => e.textContent.includes('Gast')), { label: 'the guest still at the table' });
  console.log(`  android: after Home and the end of its process, the app came back at ${code}`);
  shot('lobby');
  errors.push(...G.errors);
  await G.ctx.close();
  await desktop.disconnect();
} catch (e) {
  errors.push(`[android] ${e.message || e}`);
  try { shot('zz-failure'); } catch { /* the emulator is gone */ }
} finally {
  try { airplane(false); } catch { /* the emulator is gone */ }
  errors.push(...P.errors);
  await app.browser.disconnect();
}
finish(errors, `app-android: ok (screenshots in ${OUT})`);
