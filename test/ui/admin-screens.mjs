// Drives the admin's page (docs/admin.md#screens) through every screen at
// phone and desktop size, light and dark, against `make admin-dev` (the
// synthetic logs of admin/testdata), and saves screenshots of whole pages to
// test/ui/out/admin-<viewport>-<scheme>-<label>.png. Fails on console
// errors, failed requests, a page wider than the screen, a control cut off
// at its row or the screen, and a screen without its content. About 60 s.
//
//   make admin-dev & scripts/chrome 9301
//   cd test/ui && node admin-screens.mjs [--url http://127.0.0.1:18099] [--cdp http://127.0.0.1:9301] [--only phone,desktop]
//     [--span 2026-10-01..2026-11-30] [--month 2026-11]
import fs from 'node:fs';
import path from 'node:path';
import { OUT, VIEWPORTS, args, finish, openPage, perViewport, press, sleep, waitFor } from './app-lib.mjs';

const A = args();
const BASE = process.argv.includes('--url') ? A.url : 'http://127.0.0.1:18099';
const names = A.only ? A.only.split(',') : ['phone', 'desktop'];
// The days and the month of admin/testdata's matches.
const SPAN = A.span || '2026-10-01..2026-11-30';
const MONTH = A.month || '2026-11';

// The page at fragment hash, once cond holds, then its screenshot.
async function screen(P, hash, cond, label) {
  await P.page.goto(`${BASE}/${hash}`, { waitUntil: 'networkidle0' });
  await waitFor(P, cond, { label });
  await snapshot(P, label);
}

// A screenshot of the whole page; the page may be no wider than the
// screen (a wide table scrolls in its box), and no control may be cut off.
async function snapshot(P, label) {
  await P.page.evaluate(() => scrollTo(0, 0));
  await sleep(500);
  const wide = await P.page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  if (wide > 1) throw new Error(`[${P.name}] ${label}: the page is ${wide} px wider than the screen`);
  await uncut(P, label);
  fs.mkdirSync(OUT, { recursive: true });
  // The whole page in a screen as tall as it, so that the phone's tab bar
  // ends it; a long list cut at 3200 px.
  const height = await P.page.evaluate(() => Math.min(document.documentElement.scrollHeight, 3200));
  await P.page.setViewport({ ...P.vp, height: Math.max(P.vp.height, height) });
  await sleep(400);
  await P.page.screenshot({ path: path.join(OUT, `${P.name}-${label}.png`) });
  await P.page.setViewport(P.vp);
  console.log(`  ${P.name}: ${label}`);
}

// Fails when a control runs past the screen's edge or out of a box that
// clips it, as a row that scrolls sideways would: every link, button,
// field, chip and tag of the screen and of the navigation, but those in a
// wide table's box, which scrolls on purpose.
async function uncut(P, label) {
  const cut = await P.page.evaluate(() => {
    const W = document.documentElement.clientWidth, out = [];
    for (const el of document.querySelectorAll('main :is(a, button, input, select, .chip, .tag), .nav a')) {
      const r = el.getBoundingClientRect();
      if (!r.width || el.closest('.tbl-wrap, pre')) continue;
      let bad = r.left < -0.5 || r.right > W + 0.5;
      for (let p = el.parentElement; !bad && p && p !== document.body; p = p.parentElement) {
        if (getComputedStyle(p).overflowX === 'visible') continue;
        const b = p.getBoundingClientRect();
        bad = r.left < b.left - 0.5 || r.right > b.right + 0.5;
      }
      if (bad) out.push((el.textContent || el.getAttribute('aria-label') || el.tagName).trim().slice(0, 30));
    }
    return out;
  });
  if (cut.length) throw new Error(`[${P.name}] ${label}: cut off: ${cut.slice(0, 6).join(' | ')}`);
}

// Presses selector's first match from the middle of the screen, clear of
// the phone's tab bar.
async function tap(P, selector) {
  await P.page.$eval(selector, el => el.scrollIntoView({ block: 'center' }));
  await sleep(200);
  await press(P, selector);
}

async function flows(P) {
  await screen(P, '#start', () => document.querySelectorAll('.game-card').length >= 1 && document.querySelector('.machine .gauge'), 'start');
  // A command chip copies its command, and the toast says which.
  await tap(P, '.game-card .cmd-chip:nth-child(3)');
  await waitFor(P, () => /deploy GAME=/.test(document.querySelector('.toast.on')?.textContent), { label: 'toast' });
  await P.page.screenshot({ path: path.join(OUT, `${P.name}-start-gekopieerd.png`) });
  console.log(`  ${P.name}: start-gekopieerd`);
  // The crosshair's tip over the chart first: after a full-page screenshot
  // headless Chromium sends the page no pointer events.
  await P.page.goto(`${BASE}/#statistieken?p=${SPAN}`, { waitUntil: 'networkidle0' });
  await waitFor(P, () => document.querySelector('.chart .line') && document.querySelectorAll('.donut').length >= 1, { label: 'statistieken' });
  await P.page.$eval('.chart', el => el.scrollIntoView({ block: 'center' }));
  await sleep(400);
  const hit = await P.page.$eval('.chart .hit', el => { const r = el.getBoundingClientRect(); return { x: r.x + r.width * 0.62, y: r.y + r.height / 2 }; });
  await P.page.mouse.move(hit.x, hit.y, { steps: 4 });
  await waitFor(P, () => document.querySelector('.tip:not([hidden])'), { label: 'tooltip' });
  await P.page.screenshot({ path: path.join(OUT, `${P.name}-statistieken-tip.png`) });
  console.log(`  ${P.name}: statistieken-tip`);
  await P.page.mouse.move(2, 2);
  await P.page.evaluate(() => scrollTo(0, 0));
  await snapshot(P, 'statistieken');
  await tap(P, '.card-head .toggle');
  await waitFor(P, () => document.querySelector('.card .tbl'), { label: 'table view' });
  await snapshot(P, 'statistieken-tabel');
  await screen(P, `#statistieken?spel=klaverjas&p=alles`, () => document.querySelector('.chart .line'), 'statistieken-klaverjas-alles');
  await screen(P, '#statistieken?p=2020-01-01..2020-01-31', () => document.querySelector('.empty'), 'statistieken-leeg');
  await screen(P, `#klassement?spel=klaverjas&p=${MONTH}&min=1`, () => document.querySelector('.tbl.rank tbody tr'), 'klassement-klaverjas');
  await tap(P, '.tbl.rank th:nth-child(4) button');
  await waitFor(P, () => document.querySelector('.tbl.rank th:nth-child(4)[aria-sort]'), { label: 'sorted' });
  if (P.vp.width < 900) {
    // On a phone the other columns open under their row.
    await tap(P, '.tbl.rank tbody tr:first-child .expand-btn');
    await waitFor(P, () => document.querySelector('.tbl.rank tr.more:not([hidden]) dd'), { label: 'row detail' });
  }
  await snapshot(P, 'klassement-klaverjas-winst');
  if (await P.page.$('.tbl-foot .btn')) {
    await tap(P, '.tbl-foot .btn');
    await waitFor(P, () => !document.querySelector('.tbl-foot .btn') && document.querySelectorAll('.tbl.rank tbody tr:not(.more)').length > 25,
      { label: 'Toon alle' });
  }
  await screen(P, `#klassement?spel=toepen&p=${SPAN}&min=1`, () => document.querySelector('.tbl.rank tbody tr'), 'klassement-toepen');
  await screen(P, `#klassement?spel=klaverjas&p=${MONTH}&min=1&tegen=ai`, () => document.querySelector('.tbl.rank tbody tr, .empty'), 'klassement-ai');
  await screen(P, `#partijen?p=${SPAN}`, () => document.querySelectorAll('tbody tr').length > 20, 'partijen');
  await P.page.type('.search input', 'Anna');
  await P.page.keyboard.press('Enter');
  await waitFor(P, () => /^Anna van .*: \d+ partijen/.test(document.querySelector('.summary')?.textContent), { label: 'search' });
  await snapshot(P, 'partijen-anna');
  if (!(await P.page.evaluate(() => location.hash.includes('q=Anna')))) throw new Error('the search is not in the fragment');
  await tap(P, 'tbody tr a');
  await waitFor(P, () => document.querySelectorAll('.timeline li').length > 3, { label: 'match' });
  await tap(P, '.timeline li:nth-child(2) summary');
  await snapshot(P, 'partij');
  await screen(P, `#feedback?p=${SPAN}`, () => document.querySelectorAll('.note').length >= 1, 'feedback');
  // Meldingen through Feedback's link, as on a phone, which has no tab for it.
  await tap(P, '.summary a[href^="#meldingen"]');
  await waitFor(P, () => document.querySelectorAll('.note.report').length >= 4 && document.querySelector('.tbl tbody tr'), { label: 'meldingen' });
  await tap(P, '.report details.lines summary');
  await waitFor(P, () => document.querySelector('.report details.lines[open] li'), { label: 'last lines' });
  // Weren asks first; dismissed, it changes nothing (admin/testdata stays as it is).
  let asked = '';
  P.page.once('dialog', d => { asked = d.message(); d.dismiss(); });
  await tap(P, '.verdict .btn');
  for (let i = 0; i < 50 && !asked; i++) await sleep(100);
  if (!/ weren bij /.test(asked)) throw new Error(`Weren asked ${JSON.stringify(asked)}`);
  await snapshot(P, 'meldingen');
}

const errors = await perViewport(A.cdp, names, async (browser, vp) => {
  const out = [];
  for (const scheme of ['light', 'dark']) {
    const P = await openPage(browser, VIEWPORTS[vp], `admin-${vp}-${scheme}`);
    await P.ctx.overridePermissions(BASE, ['clipboard-read', 'clipboard-sanitized-write']).catch(() => {});
    await P.page.authenticate({ username: 'beheer', password: 'dev' });
    await P.page.emulateMediaFeatures([{ name: 'prefers-color-scheme', value: scheme }, { name: 'prefers-reduced-motion', value: 'reduce' }]);
    try {
      await flows(P);
    } catch (e) {
      await P.page.screenshot({ path: path.join(OUT, `${P.name}-zz-failure.png`), fullPage: true }).catch(() => {});
      P.errors.push(`[${P.name}] ${e.message || e}`);
    } finally {
      await P.ctx.close().catch(() => {});
    }
    out.push(...P.errors);
  }
  return out;
});
finish(errors, 'admin screens: ok');
