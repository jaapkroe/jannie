// Drives the admin's page (docs/admin.md#screens) through every screen at
// phone and desktop size, light and dark, against `make admin-dev` (the
// synthetic logs of admin/testdata), and saves screenshots to
// test/ui/out/admin-<viewport>-<scheme>-<label>.png. Fails on console
// errors, failed requests, a page wider than the screen and a screen
// without its content. About 20 s.
//
//   make admin-dev & scripts/chrome 9301
//   cd test/ui && node admin-screens.mjs [--url http://127.0.0.1:18099] [--cdp http://127.0.0.1:9301] [--only phone,desktop]
import { VIEWPORTS, args, finish, openPage, perViewport, press, shot, sleep, waitFor } from './app-lib.mjs';

const A = args();
const BASE = process.argv.includes('--url') ? A.url : 'http://127.0.0.1:18099';
const names = A.only ? A.only.split(',') : ['phone', 'desktop'];

// The page at fragment hash, once cond holds, then its screenshot; the
// page may be no wider than the screen (a wide table scrolls in its box).
async function screen(P, hash, cond, label) {
  await P.page.goto(`${BASE}/${hash}`, { waitUntil: 'networkidle0' });
  await waitFor(P, cond, { label });
  await snapshot(P, label);
}

async function snapshot(P, label) {
  await sleep(150);
  const wide = await P.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  if (wide > 1) throw new Error(`[${P.name}] ${label}: the page is ${wide} px wider than the screen`);
  await shot(P, label);
  console.log(`  ${P.name}: ${label}`);
}

async function flows(P) {
  await screen(P, '#overzicht?p=2026-11', () => document.querySelectorAll('.game .chart').length === 3, 'overzicht');
  await screen(P, '#overzicht?spel=klaverjas&p=2026-10', () => document.querySelector('.game .chart rect.s0'), 'overzicht-klaverjas-okt');
  await screen(P, '#partijen?p=2026-11', () => document.querySelectorAll('tbody tr').length > 40, 'partijen');
  await P.page.type('.search input', 'Anna');
  await P.page.keyboard.press('Enter');
  await waitFor(P, () => /^Anna in nov 2026: \d+ partijen/.test(document.querySelector('.summary')?.textContent), { label: 'search' });
  await snapshot(P, 'partijen-anna');
  if (!(await P.page.evaluate(() => location.hash.includes('q=Anna')))) throw new Error('the search is not in the fragment');
  // The newest match of October, which ended in November's file.
  await screen(P, '#partijen?spel=klaverjas&p=2026-10', () => document.querySelector('tbody tr a'), 'partijen-okt');
  await press(P, 'tbody tr a');
  await waitFor(P, () => document.querySelectorAll('.timeline li').length > 5, { label: 'match' });
  await press(P, '.timeline li:nth-child(2) summary');
  await snapshot(P, 'partij');
  await press(P, 'h3 .more');
  await snapshot(P, 'partij-ruw');
  await screen(P, '#feedback?p=2026-11', () => document.querySelectorAll('.note').length === 3, 'feedback');
}

const errors = await perViewport(A.cdp, names, async (browser, vp) => {
  const out = [];
  for (const scheme of ['light', 'dark']) {
    const P = await openPage(browser, VIEWPORTS[vp], `admin-${vp}-${scheme}`);
    await P.page.authenticate({ username: 'beheer', password: 'dev' });
    await P.page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: scheme }]);
    try {
      await flows(P);
    } catch (e) {
      await shot(P, 'zz-failure').catch(() => {});
      P.errors.push(`[${P.name}] ${e.message || e}`);
    } finally {
      await P.ctx.close().catch(() => {});
    }
    out.push(...P.errors);
  }
  return out;
});
finish(errors, 'admin screens: ok');
