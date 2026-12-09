// Toepjannie, toepen's Android app, in the emulator
// (games/toepen/README.md#the-app): the debug build of the play flavor, the
// one for Google Play, driven over the WebView's DevTools. Checks that
//   - the shell shows the page from its assets, with KJ_APP and its bridge,
//     and the app is free (docs/app.md#a-free-app): no billing permission,
//     and no free tier although a debug build of the play flavor names its
//     test store;
//   - in flight mode, Snel spelen plays a round on the engine;
//   - with the network back, Score bijhouden keeps a sheet on the server and
//     Met vrienden spelen makes a table there: both of the server's
//     websockets let the app's origin in;
//   - the page's getUserMedia, as a call asks (docs/app.md#android), brings
//     up the system's question: refused, the request fails and the page
//     runs on; asked again and allowed, the page has the microphone; a
//     request for both is refused at once while the camera's permission is
//     missing, the camera on its own brings up the question, and allowed,
//     the page has both. About 15 s of the check.
//
//   APP_SERVER=http://10.0.2.2:18400 scripts/app-bundle toepen
//   scripts/gradle -Pgame=toepen assemblePlayDebug
//   GAME=toepen scripts/dev-server 18400 -fast   # the apps' origins need no -origin
//   scripts/android-emulator                      # podman stop kj-android
//   cd test/ui && node toepen-android.mjs
//
// The emulator reaches the development machine at 10.0.2.2. Screenshots go
// to test/ui/out/toepen-android-*.png. About a minute.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { args, press, waitFor, sleep, has, type, closeModal, finish, adb, androidShot, airplane, startAndroidApp } from './app-lib.mjs';
import { playRound } from './toepen-lib.mjs';

const HERE = path.dirname(fileURLToPath(import.meta.url));
args();
const APP_ID = fs.readFileSync(path.join(HERE, '../../games/toepen/toepen.mk'), 'utf8').match(/^APP_ID = (.+)$/m)[1];
const APK = '/src/platform/app/android/app/build/outputs/apk/play/debug/app-play-debug.apk';
const DEVTOOLS_PORT = 9353;

const shot = label => androidShot(`toepen-android-${label}`);
const shellReady = P => waitFor(P, () => typeof navigator.share === 'function' && document.body.dataset.screen === 'home',
  { label: 'the home screen with the shell\'s share', timeout: 30000 });

// A reload of the page, at the test pace.
async function reload(P) {
  await P.page.reload({ waitUntil: 'load' });
  await shellReady(P);
  await P.page.evaluate(() => { globalThis.KJ_APP.fast = true; });
}

// getUserMedia in the page with these constraints, not awaited: settled()
// gives {got, ms}, got the kinds of the tracks it got ("audio+video"),
// stopped at once, or the name of its error, after ms.
const askMedia = (P, c) => P.page.evaluate(c => {
  const t0 = performance.now();
  window.__media = navigator.mediaDevices.getUserMedia(c).then(s => {
    const kinds = s.getTracks().map(t => t.kind).sort().join('+');
    s.getTracks().forEach(t => t.stop());
    return kinds;
  }, e => e.name).then(got => ({ got, ms: Math.round(performance.now() - t0) }));
}, c);
const settled = P => P.page.evaluate(() => window.__media);

// Taps the button with this id in the system's question for a permission
// (permission_deny_button, permission_allow_foreground_only_button), once
// the question shows.
async function answer(button) {
  const id = new RegExp(`resource-id="com\\.android\\.permissioncontroller:id/${button}"[^>]*bounds="\\[(\\d+),(\\d+)\\]\\[(\\d+),(\\d+)\\]"`);
  for (let i = 0; i < 20; i++) {
    let m = null;
    try {
      adb('shell', 'uiautomator', 'dump', '/data/local/tmp/ui.xml');
      m = adb('shell', 'cat', '/data/local/tmp/ui.xml').match(id);
    } catch { /* the screen was not idle */ }
    if (m) {
      adb('shell', 'input', 'tap', String((+m[1] + +m[3]) >> 1), String((+m[2] + +m[4]) >> 1));
      return;
    }
    await sleep(250);
  }
  throw new Error(`no system question with ${button}`);
}

const errors = [];
try { adb('uninstall', APP_ID); } catch { /* not installed */ }
adb('install', APK);
const { browser, P } = await startAndroidApp(APP_ID, DEVTOOLS_PORT, shellReady);
try {
  // A free app's play flavor has no store's code (docs/app.md#a-free-app).
  if (adb('shell', 'dumpsys', 'package', APP_ID).includes('com.android.vending.BILLING')) throw new Error('the app asks for the billing permission');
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
  // The first table with others on this device: the rules of the table.
  await press(P, '.m-rules.open #btn-rules');
  await waitFor(P, () => /^\/[A-Z]{4}$/.test(location.pathname) && document.body.dataset.screen === 'lobby', { label: 'the lobby on the server', timeout: 30000 });
  console.log(`  toepen-android: Met vrienden spelen made ${await P.page.evaluate(() => location.pathname.slice(1))} on the server`);
  shot('lobby');

  // The microphone and camera, as a call asks for them (docs/app.md#android).
  await askMedia(P, { audio: true });
  await answer('permission_deny_button');
  const refused = await settled(P);
  if (refused.got !== 'NotAllowedError') throw new Error(`a refused microphone gave ${refused.got}`);
  if (!adb('shell', 'pidof', APP_ID).trim() || !(await has(P, 'body[data-screen="lobby"]'))) throw new Error('the app did not run on after a refusal');
  await askMedia(P, { audio: true });
  await answer('permission_allow_foreground_only_button');
  const mic = await settled(P);
  if (mic.got !== 'audio') throw new Error(`an allowed microphone gave ${mic.got}`);
  // Both, with the camera's permission missing: refused before the page's
  // 0.8 s, so the page asks for each on its own (docs/frontend.md#calling).
  await askMedia(P, { audio: true, video: true });
  const early = await settled(P);
  if (early.got !== 'NotAllowedError' || early.ms > 800) throw new Error(`both, without the camera's permission, gave ${early.got} after ${early.ms} ms`);
  await askMedia(P, { video: true });
  await answer('permission_allow_foreground_only_button');
  const cam = await settled(P);
  if (cam.got !== 'video') throw new Error(`an allowed camera gave ${cam.got}`);
  await askMedia(P, { audio: true, video: true });
  const both = await settled(P);
  if (both.got !== 'audio+video') throw new Error(`both, allowed, gave ${both.got}`);
  console.log('  toepen-android: the system asks for the microphone and the camera; refused, getUserMedia fails; allowed, the page has them');
} catch (e) {
  errors.push(`[android] ${e.message}`);
} finally {
  try { airplane(false); } catch { /* the emulator is gone */ }
  await browser.disconnect();
}
errors.push(...P.errors);
finish(errors, 'toepen-android: ok');
