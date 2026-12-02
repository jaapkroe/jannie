// Toepjannie, toepen's Android app, in the emulator
// (games/toepen/README.md#the-app): the debug build of the play flavor, the
// one for Google Play, driven over the WebView's DevTools. Checks that
//   - the shell shows the page from its assets, with KJ_APP and its bridge,
//     and the app is free (docs/app.md#a-free-app): no free tier although
//     a debug build of the play flavor names its test store;
//   - in flight mode, Snel spelen plays a round on the engine;
//   - with the network back, Score bijhouden keeps a sheet on the server and
//     Met vrienden spelen makes a table there: both of the server's
//     websockets let the app's origin in.
//
//   APP_SERVER=http://10.0.2.2:18400 scripts/app-bundle toepen
//   scripts/gradle -Pgame=toepen assemblePlayDebug
//   GAME=toepen scripts/dev-server 18400 -fast   # the apps' origins need no -origin
//   scripts/android-emulator                      # podman stop kj-android
//   cd test/ui && node toepen-android.mjs
//
// The emulator reaches the development machine at 10.0.2.2. Screenshots go
// to test/ui/out/toepen-android-*.png. About two minutes.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { args, connect, press, waitFor, sleep, has, type, closeModal, finish } from './app-lib.mjs';
import { playRound } from './toepen-lib.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));
args();
const APP_ID = fs.readFileSync(path.join(HERE, '../../games/toepen/toepen.mk'), 'utf8').match(/^APP_ID = (.+)$/m)[1];
const APK = '/src/platform/app/android/app/build/outputs/apk/play/debug/app-play-debug.apk';
const DEVTOOLS_PORT = 9353;
const OUT = path.join(HERE, 'out');

// adb in the emulator's container; a pidof that finds nothing gives ''.
function adb(...a) {
  try {
    return execFileSync('podman', ['exec', 'kj-android', 'adb', ...a], { encoding: 'utf8' });
  } catch (e) {
    if (a[1] === 'pidof') return '';
    throw e;
  }
}
function shot(label) {
  fs.mkdirSync(OUT, { recursive: true });
  fs.writeFileSync(path.join(OUT, `toepen-android-${label}.png`),
    execFileSync('podman', ['exec', 'kj-android', 'adb', 'exec-out', 'screencap', '-p'], { maxBuffer: 64 << 20 }));
}
const airplane = on => adb('shell', 'cmd', 'connectivity', 'airplane-mode', on ? 'enable' : 'disable');
const shellReady = P => waitFor(P, () => typeof navigator.share === 'function' && document.body.dataset.screen === 'home',
  { label: 'the home screen with the shell\'s share', timeout: 30000 });

// Starts the app afresh, on a screen that is on, and connects to its WebView.
async function startApp() {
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
  const browser = await connect(`http://127.0.0.1:${DEVTOOLS_PORT}`);
  let page;
  for (let i = 0; i < 50 && !page; i++) {
    page = (await browser.pages()).find(p => p.url().startsWith('https://appassets.androidplatform.net/'));
    if (!page) await sleep(200);
  }
  if (!page) throw new Error('no page of the app');
  const P = { page, errors: [], name: 'android', touch: true };
  page.on('pageerror', e => P.errors.push(`[android] pageerror: ${e.message}`));
  await shellReady(P);
  return { browser, P };
}

// A reload of the page, at the test pace.
async function reload(P) {
  await P.page.reload({ waitUntil: 'load' });
  await shellReady(P);
  await P.page.evaluate(() => { globalThis.KJ_APP.fast = true; });
}

const errors = [];
try { adb('uninstall', APP_ID); } catch { /* not installed */ }
adb('install', APK);
const { browser, P } = await startApp();
try {
  const env = await P.page.evaluate(() => import('/js/util.js').then(u => ({
    app: globalThis.KJ_APP, bridge: typeof globalThis.KJNative, tier: !!(u.app.locked || u.app.upsell), plan: !!document.querySelector('#btn-plan'),
  })));
  if (!env.app?.server || env.bridge !== 'object') throw new Error(`no KJ_APP or KJNative in the page: ${JSON.stringify(env)}`);
  if (env.app.free !== true || env.tier || env.plan) throw new Error(`not a free app: ${JSON.stringify(env)}`);
  console.log(`  toepen-android: the page with KJ_APP (server ${env.app.server}, free) and KJNative, no free tier`);
  shot('home');

  airplane(true);
  await reload(P);
  await press(P, '#btn-quick');
  await waitFor(P, () => document.querySelector('.m-plan.open') || (document.body.dataset.screen === 'game' && document.querySelector('.tp-hand .card')),
    { label: 'the table', timeout: 60000 });
  if (await has(P, '.m-plan.open')) throw new Error('Snel spelen opened the sheet Onbeperkt spelen');
  shot('table');
  await playRound(P);
  console.log('  toepen-android: in flight mode, Snel spelen played a round on the engine');
  await P.page.evaluate(() => import('/js/util.js').then(u => u.app.leave()));

  airplane(false);
  await reload(P);
  await waitFor(P, () => navigator.onLine, { label: 'the network back', timeout: 30000 });
  await press(P, '#btn-score');
  await waitFor(P, () => document.querySelector('.sc-modal.open .sc-names'), { label: 'Score bijhouden' });
  await sleep(300);
  await type(P, '.sc-names .sc-name-row:nth-child(1) .sc-name-in', 'App');
  await type(P, '.sc-names .sc-name-row:nth-child(2) .sc-name-in', 'Kees');
  await P.page.$eval('.sc-modal .btn-go.btn-big', e => e.scrollIntoView({ block: 'center' }));
  await press(P, '.sc-modal .btn-go.btn-big');
  await waitFor(P, () => document.querySelector('.sc-root .sc-live.on'), { label: 'the sheet, live on the server', timeout: 30000 });
  const code = await P.page.evaluate(() => new URLSearchParams(location.search).get('score'));
  console.log(`  toepen-android: Score bijhouden keeps sheet ${code} on the server`);
  shot('score');

  // The sheet stays the page's address, so a reload opens it again.
  await reload(P);
  await waitFor(P, () => document.querySelector('.sc-modal.open'), { label: 'the sheet again after a reload' });
  await closeModal(P);
  await type(P, '#name', 'App');
  await press(P, '#btn-new');
  await waitFor(P, () => document.querySelector('.m-new.open #btn-friends'), { label: 'new game sheet' });
  await sleep(450);
  await press(P, '.m-new.open #btn-friends');
  await waitFor(P, () => /^\/[A-Z]{4}$/.test(location.pathname) && document.body.dataset.screen === 'lobby', { label: 'the lobby on the server', timeout: 30000 });
  console.log(`  toepen-android: Met vrienden spelen made ${await P.page.evaluate(() => location.pathname.slice(1))} on the server`);
  shot('lobby');
} catch (e) {
  errors.push(`[android] ${e.message}`);
} finally {
  try { airplane(false); } catch { /* the emulator is gone */ }
  await browser.disconnect();
}
errors.push(...P.errors);
finish(errors, 'toepen-android: ok');
