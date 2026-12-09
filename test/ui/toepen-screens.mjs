// Drives toepen's site through its screens at six viewport sizes and saves
// screenshots to test/ui/out/toepen-<viewport>-<label>.png. Fails on console
// errors, uncaught exceptions, failed requests, horizontal overflow or more
// than 16 HTTP requests on load.
//
//   GAME=toepen scripts/dev-server 18400 -fast && scripts/chrome 9301
//   cd test/ui && node toepen-screens.mjs --url http://127.0.0.1:18400 [--cdp http://127.0.0.1:9301] [--only phone,desktop] [--flows main,pass,over,aiOnly,score] [--dpr 2]
//
// The server from source deals and its bots play, so
// whether a bot's vuile was asks to be checked or a toep to be answered
// depends on the cards; those shots are taken when that happens. With -fast
// the time for a vuile was, a full trick and a round's summary last a
// fraction of a second: the page holds the server's next messages back for
// those shots (holdHook in app-lib.mjs).
import {
  args, VIEWPORTS, press, pressEl, type, snap, has, shown, closeModal, MANUAL, closeManual, waitFor, sleep, addressProxy,
  holdEvent, release, scenario, perViewport, finish, checkShare,
} from './app-lib.mjs';

const A = args();
const proxy = await addressProxy(A.url);
const BASE = proxy.url;
const names = A.only ? A.only.split(',') : Object.keys(VIEWPORTS);

// In the page before the app: Analyse van de AI on (the robot shows in
// the top bar), and the last state handed on kept as window.kjState.
function init() {
  const { rules } = JSON.parse(localStorage.getItem('kj.prefs') || '{}'); // openPage's
  localStorage.setItem('kj.prefs', JSON.stringify({ rules, why: true }));
  window.kjPatch = m => { if (m.t === 'update') window.kjState = m.s; };
}

async function home(P) {
  await P.page.goto(BASE + '/', { waitUntil: 'networkidle0' });
  await waitFor(P, () => document.querySelector('#btn-quick'), { label: 'home' });
  await type(P, '#name', 'Piet');
}

// A tool of the top bar; on a phone some live in the menu (Meer).
async function openTool(P, tool, menuText) {
  if (await shown(P, `.topbar .tb-${tool}`)) {
    await press(P, `.topbar .tb-${tool}`);
    return;
  }
  await press(P, '.topbar .tb-menu');
  await waitFor(P, () => document.querySelector('.m-menu.open'), { label: 'menu' });
  await sleep(250);
  const items = await P.page.$$('.m-menu .menu-item');
  for (const it of items) {
    if ((await it.evaluate(e => e.textContent.trim())) === menuText) {
      await pressEl(P, it);
      return;
    }
  }
  throw new Error(`[${P.name}] no menu item ${menuText}`);
}

// The new-game sheet with these options, then the lobby.
async function newGame(P, opts, label = '') {
  await press(P, '#btn-new');
  await waitFor(P, () => document.querySelector('.m-new.open'), { label: 'new game sheet' });
  await sleep(300);
  if (label) await snap(P, label);
  for (const [key, text] of Object.entries(opts)) {
    const btns = await P.page.$$(`.m-new .opt-row[data-key="${key}"] .seg-btn`);
    let done = false;
    for (const b of btns) {
      if ((await b.evaluate(e => e.textContent)) !== text) continue;
      await b.evaluate(e => e.scrollIntoView({ block: 'center' }));
      await sleep(200);
      await pressEl(P, b);
      done = true;
      break;
    }
    if (!done) throw new Error(`option ${key} ${text} not found`);
  }
  await press(P, '#btn-create');
  await waitFor(P, () => document.body.dataset.screen === 'lobby' && document.querySelector('.code-big span'), { label: 'lobby' });
}

// A button of the prompt row by its label.
async function act(P, label) {
  const btns = await P.page.$$('.tp-actions .btn:not(:disabled)');
  for (const b of btns) {
    if ((await b.evaluate(e => e.querySelector('b')?.textContent)) === label) {
      await pressEl(P, b);
      return true;
    }
  }
  return false;
}

// Plays a legal card: one tap, or on a touch screen with Twee tikken a
// first tap that lifts it and a second that plays. A tap that did not take
// is tried again, until the card left the hand.
async function playCard(P) {
  for (let tries = 0; tries < 3; tries++) {
    const el = await P.page.$('.tp-hand.mine .card.legal');
    if (!el) return tries > 0;
    const code = await el.evaluate(e => e.dataset.card);
    await pressEl(P, el);
    const two = P.touch && await P.page.evaluate(() => {
      try { const p = JSON.parse(localStorage.getItem('kj.prefs') || '{}'); return !!p.v && p.tap === 'two'; } catch { return false; }
    });
    if (two) {
      await sleep(300);
      const again = await P.page.$(`.tp-hand .card.selected[data-card="${code}"]`);
      if (again) await pressEl(P, again);
    }
    const gone = await P.page.waitForFunction(c => !document.querySelector(`.tp-hand.mine .card[data-card="${c}"]`),
      { timeout: 3000, polling: 100 }, code).then(() => true, () => false);
    if (gone) return true;
  }
  throw new Error(`[${P.name}] the card would not play`);
}

// What the table asks now.
const state = P => P.page.evaluate(() => {
  const labels = [...document.querySelectorAll('.tp-actions .btn:not(:disabled) b')].map(b => b.textContent);
  return {
    labels,
    lay: [...document.querySelectorAll('.tp-actions .btn b')].some(b => b.textContent === 'Wegleggen'),
    play: !!document.querySelector('.tp-hand.mine .card.legal'),
    summary: !!document.querySelector('.tp-summary.open .btn-go:not(:disabled)'),
    // Asked about a toep: how many others stay in for sure (not asked any
    // more), and how many are still asked after you.
    sure: (s => (s?.status || []).filter((st, k) => st === 'in' && k !== s.you && !(s.asking || []).includes(k)).length)(window.kjState),
    after: Math.max(0, (window.kjState?.asking?.length ?? 1) - 1),
    you: window.kjState?.you ?? -1,
    cards: window.kjState?.hand?.length ?? 0,
  };
});

// Plays until stop matches: answers every question of the table, toeps
// when told to, takes the shots of the prompts as they come (once each).
async function playUntil(P, stop, { timeout = 240000, toep = false, pass = false, ready = true, shots = {} } = {}) {
  const t0 = Date.now();
  while (Date.now() - t0 < timeout) {
    if (await has(P, stop)) return;
    const st = await state(P);
    const once = async (key, label) => {
      if (shots[key] && !shots[key].done) {
        shots[key].done = true;
        await sleep(400);
        await snap(P, label);
      }
    };
    if (st.labels.includes('Geen')) {
      await act(P, 'Geen');
    } else if (st.labels.includes('Laten gaan')) {
      await once('check', shots.check?.label);
      await act(P, 'Laten gaan');
    } else if (st.labels.includes('Meegaan')) {
      await once('toep', shots.toep?.label);
      // Pass when the round goes on after this answer (two stay for sure,
      // or one and more still to answer) and you hold cards to show,
      // holding what follows the pass, so the state after it stays on
      // screen: the client then catches up on the rest of the round in a
      // burst.
      const goesOn = st.sure >= 2 || st.sure >= 1 && st.after >= 1;
      if (pass && goesOn && st.cards > 0 && st.labels.includes('Passen')) {
        await P.page.evaluate(you => { window.kjHoldWhen = (s, m) => m.ev?.type === 'answer' && m.ev.seat === you && m.ev.stay === false; }, st.you);
        await act(P, 'Passen');
      } else {
        await act(P, 'Meegaan');
      }
    } else if (st.lay) {
      // The koningsspel: tap the cards to lay away (each once), then lay them away.
      await once('koning', shots.koning?.label);
      if (!(await act(P, 'Wegleggen'))) {
        const el = await P.page.$('.tp-hand .card:not(.selected)');
        if (el) await pressEl(P, el);
      }
    } else if (st.play) {
      if (!(toep && st.labels.includes('Toep!') && (await act(P, 'Toep!')))) await playCard(P);
    } else if (st.summary && ready) {
      await press(P, '.tp-summary .btn-go');
    }
    await sleep(150);
  }
  throw new Error(`[${P.name}] timeout playing until ${stop}`);
}

// Home, new game, lobby, the table with its questions and overlays, the
// summary of a round.
async function mainFlow(P) {
  const { page } = P;
  // Request budget (docs/frontend.md#request-budget): at most 17 requests
  // per page load with the websocket, so 16 over HTTP.
  const requests = [];
  const count = r => { if (!r.url().includes('/ws')) requests.push(r.url()); };
  page.on('request', count);
  await page.goto(BASE + '/', { waitUntil: 'networkidle0' });
  await waitFor(P, () => document.querySelector('#btn-quick'), { label: 'home' });
  page.off('request', count);
  if (requests.length > 16) throw new Error(`${requests.length} requests on page load:\n${requests.join('\n')}`);
  await snap(P, '01-home');
  await type(P, '#name', 'Piet');

  await newGame(P, { players: '4', tempo: 'Snel' }, '02-new-game');
  await sleep(300);
  await snap(P, '03-lobby');
  // The time for a vuile was begins.
  await P.page.evaluate(() => { window.kjHoldWhen = s => s.phase === 'was' && s.nextAt > 0; });
  await press(P, '#btn-start:not(:disabled)');

  // The time for a vuile was: every hand starts with it.
  await waitFor(P, () => [...document.querySelectorAll('.tp-actions .btn b')].some(b => b.textContent === 'Geen'), { label: 'vuile was?', timeout: 60000 });
  await sleep(400);
  await snap(P, '04-was');
  await act(P, 'Geen');
  await release(P);

  const shots = { check: { label: '05-check' }, toep: { label: '06-toep' } };
  await playUntil(P, '.tp-hand.mine .card.legal', { shots });
  await sleep(400);
  await snap(P, '07-my-turn');

  // Analyse van de AI is on and the bots are alone with you: the robot shows.
  await waitFor(P, () => document.querySelector('.topbar .tb-why:not([hidden])'), { label: 'the AI-reasoning tool' });
  await press(P, '.topbar .tb-why');
  await waitFor(P, () => document.querySelector('.tp-why.open .tp-why-advice'), { label: 'the reasoning of the AI', timeout: 60000 });
  await sleep(300);
  await snap(P, '08-why');
  await closeModal(P);

  // Your card, and the next ones until the trick has two or more.
  await holdEvent(P, 'play');
  await playCard(P);
  for (let k = 0; ; k++) {
    await waitFor(P, () => window.kjHeld(), { label: 'a card played' });
    await sleep(700); // its flight
    if (await P.page.evaluate(() => document.querySelectorAll('.tp-trick .card').length >= 2)) break;
    if (k >= 6) throw new Error(`[${P.name}] no trick with two cards`);
    await holdEvent(P, 'play');
    await release(P);
  }
  await snap(P, '09-trick');
  await release(P);

  await press(P, '.tp-pill');
  await waitFor(P, () => document.querySelector('.tp-stand.open'), { label: 'standings' });
  await sleep(300);
  await snap(P, '10-stand');
  await closeModal(P);

  await openTool(P, 'help', 'Spelregels toepen');
  // A modal, or on the desktop the side column's Spelregels beside the table.
  await waitFor(P, sel => document.querySelector(sel), { label: 'rules' }, `${MANUAL} .tp-man`);
  await sleep(300);
  await snap(P, '11-rules');
  await closeManual(P);

  await openTool(P, 'settings', 'Instellingen');
  await waitFor(P, () => document.querySelector('.m-settings.open'), { label: 'settings' });
  await sleep(300);
  await snap(P, '12-settings');
  await closeModal(P);

  if (await shown(P, '.topbar .tb-chat')) {
    await press(P, '.topbar .tb-chat');
    await waitFor(P, () => document.body.classList.contains('chat-open'), { label: 'chat drawer' });
    await sleep(350);
  }
  await type(P, '.chat-input', 'Hoi allemaal!');
  await page.keyboard.press('Enter');
  await sleep(1600);
  await snap(P, '13-chat');
  if (await has(P, 'body.chat-open')) await closeModal(P);

  await holdEvent(P, 'handEnd');
  await playUntil(P, '.tp-summary.open', { ready: false, shots });
  await sleep(1200);
  await snap(P, '14-summary');
  await release(P);
}

// Six players to 15: pass on a toep while the round goes on; your cards
// stay in sight, grey (the updates after the pass held until the shot).
async function passFlow(P) {
  await home(P);
  await newGame(P, { players: '6', limit: '15 punten', tempo: 'Snel' });
  await press(P, '#btn-start:not(:disabled)');
  await playUntil(P, '.tp-hand.out .card', { pass: true, timeout: 300000 });
  await sleep(400);
  await snap(P, '14b-passed');
  await release(P);
}

// Two players to the end, toeping where it can: game over, and Deel
// uitslag (checkShare).
async function overFlow(P) {
  await home(P);
  await newGame(P, { players: '2', tempo: 'Snel' });
  await press(P, '#btn-start:not(:disabled)');
  await playUntil(P, '.m-over.open', { toep: true, timeout: 420000, shots: { koning: { label: '16-koning' } } });
  await sleep(1200);
  await snap(P, '15-game-over');
  await checkShare(P, '15c-result-card');
  // The course of the score, between the standings and the rounds.
  await P.page.$eval('.tp-over .chart', e => e.scrollIntoView({ block: 'center' }));
  await sleep(300);
  await snap(P, '15a-verloop');
  // The overview of the last round (the total row comes after it; the
  // table scrolls on its own, so bring the row into view first), then the
  // round before with ‹ when there is one.
  const last = '.tp-over tbody tr.tp-st-tap:nth-last-child(2) .tp-st-open';
  await P.page.$eval(last, e => e.scrollIntoView({ block: 'center' }));
  await sleep(300);
  await press(P, last);
  await waitFor(P, () => document.querySelector('.tp-course.open .tp-cs-part'), { label: 'the overview of a round' });
  await sleep(400);
  await snap(P, '15b-round');
  const title = await P.page.$eval('.tp-course .dlg-head h2', e => e.textContent);
  if (!title.startsWith('Potje 1 ')) {
    await press(P, '.tp-course .dlg-head [aria-label="Vorig potje"]');
    await waitFor(P, t => document.querySelector('.tp-course .dlg-head h2')?.textContent !== t, { label: 'the round before' }, title);
  }
  await closeModal(P);
}

// A button of the choice once only AI players play on, by its label.
async function choose(P, label) {
  for (const b of await P.page.$$('.tp-ai-only .btn')) {
    if ((await b.evaluate(e => e.textContent)) !== label) continue;
    await pressEl(P, b);
    return;
  }
  throw new Error(`[${P.name}] no choice ${label}`);
}

// Six players to 10, never toeping and going along with every toep (the
// fastest way out), until out with AI players still in (another game when
// the cards would not have it): the choice on the table, the server's
// messages held from there. The script sends the choice `first` itself
// with the first state that has the choice: the server plays on behind
// the hold, and a tap after the shots may find its match over.
async function untilAIOnly(P, first = '') {
  for (let game = 1; ; game++) {
    await home(P);
    await newGame(P, { players: '6', tempo: 'Snel' });
    await P.page.evaluate(choice => {
      window.kjHoldWhen = s => {
        if (s.aiOnly && choice) window.kjSend({ t: 'aiOnly', choice });
        return !!s.aiOnly;
      };
    }, first);
    await press(P, '#btn-start:not(:disabled)');
    await playUntil(P, '.tp-ai-only, .m-over.open', { timeout: 420000 });
    if (await has(P, '.tp-ai-only')) break;
    if (game === 4) throw new Error(`[${P.name}] four games without only AI players left`);
  }
  await P.page.evaluate(() => { window.kjHoldWhen = s => !!s.aiOnly && s.phase !== 'handEnd'; });
  await release(P);
  await waitFor(P, () => !document.querySelector('.tp-summary.open') && document.querySelector('.tp-ai-only'), { label: 'the choice on the table' });
}

// Only AI players play on: the choice, what its buttons send and Nieuw
// spel; then, in a second game, the rest played out fast to game over
// with no summary of a round on the way.
async function aiOnlyFlow(P) {
  await untilAIOnly(P);
  await sleep(600);
  await snap(P, '17a-ai-only');
  await P.page.evaluate(() => { window.kjSent = []; });
  await choose(P, 'Toekijken');
  await choose(P, 'Versnellen');
  const sent = JSON.stringify(await P.page.evaluate(() => window.kjSent.filter(m => m.t === 'aiOnly')));
  if (sent !== '[{"t":"aiOnly","choice":"watch"},{"t":"aiOnly","choice":"fast"}]') throw new Error(`[${P.name}] the choices sent: ${sent}`);
  // Nieuw spel: the same table size and rules, AI players.
  await choose(P, 'Nieuw spel');
  await release(P);
  await waitFor(P, () => window.kjState?.handNo === 1 && window.kjState.players.length === 6 && !window.kjState.aiOnly
    && document.querySelector('.tp-hand .card') && !document.querySelector('.tp-ai-only'), { label: 'the new game' });
  await sleep(600);
  await snap(P, '17b-ai-only-new');
  await untilAIOnly(P, 'fast');
  await waitFor(P, () => document.querySelector('.tp-vote b')?.textContent.includes('versneld'), { label: 'played out fast' });
  await sleep(300);
  await snap(P, '17c-ai-only-fast');
  await P.page.evaluate(() => {
    window.kjSummary = false;
    new MutationObserver(() => { window.kjSummary ||= !!document.querySelector('.tp-summary.open'); })
      .observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ['class'] });
  });
  await release(P);
  await waitFor(P, () => document.querySelector('.m-over.open'), { label: 'game over after the fast rounds', timeout: 120000 });
  if (await P.page.evaluate(() => window.kjSummary)) throw new Error(`[${P.name}] the summary of a round played out fast was shown`);
  await sleep(1200);
  await snap(P, '17d-ai-only-over');
}

// Score bijhouden: a new sheet, two rounds, the players.
async function scoreFlow(P) {
  await home(P);
  await press(P, '#btn-score');
  await waitFor(P, () => document.querySelector('.sc-modal.open .sc-names'), { label: 'Score bijhouden' });
  await sleep(300);
  for (const [k, name] of [[1, 'Anna'], [2, 'Kees'], [3, 'Mia']]) {
    await P.page.$eval(`.sc-names .sc-name-row:nth-child(${k + 1}) .sc-name-in`, e => e.scrollIntoView({ block: 'center' }));
    await type(P, `.sc-names .sc-name-row:nth-child(${k + 1}) .sc-name-in`, name);
  }
  await snap(P, '20-score-start');
  await P.page.$eval('.sc-modal .btn-go.btn-big', e => e.scrollIntoView({ block: 'center' }));
  await press(P, '.sc-modal .btn-go.btn-big');
  await waitFor(P, () => document.querySelector('.sc-root .sc-live.on') && document.querySelector('[data-key="w0"]'), { label: 'the sheet' });
  await sleep(300);
  await snap(P, '21-score-sheet');
  for (const [w, weg] of [['w1', 'p2'], ['w0', '']]) {
    await P.page.$eval(`[data-key="${w}"]`, e => e.scrollIntoView({ block: 'center' }));
    await press(P, `[data-key="${w}"]`);
    if (weg) await press(P, `[data-key="${weg}"]`);
    const n = await P.page.$$eval('.sc-table tbody tr', r => r.length).catch(() => 0);
    await P.page.$eval('[data-key="save"]', e => e.scrollIntoView({ block: 'center' }));
    await press(P, '[data-key="save"]:not(:disabled)');
    await waitFor(P, k => document.querySelectorAll('.sc-table tbody tr').length > k, { label: 'a round saved' }, n);
  }
  await P.page.evaluate(() => document.querySelector('.sc-modal .chart')?.scrollIntoView({ block: 'center' }));
  await sleep(400);
  await snap(P, '22-score-rounds');
  await P.page.evaluate(() => document.querySelector('.sc-modal .dlg-body').scrollTo(0, 1e6));
  await sleep(300);
  await snap(P, '23-score-end');
  await press(P, '.sc-tool-btns .btn');
  await waitFor(P, () => document.querySelector('.sc-names-m.open'), { label: 'the players' });
  await sleep(300);
  await snap(P, '24-score-names');
}

const errors = await perViewport(A.cdp, names, async (browser, name) => {
  const errors = [];
  const flows = { main: mainFlow, pass: passFlow, over: overFlow, aiOnly: aiOnlyFlow, score: scoreFlow };
  for (const flow of A.flows ? A.flows.split(',').map(f => flows[f]) : Object.values(flows)) {
    errors.push(...(await scenario(browser, name, BASE, flow, { label: `toepen-${name}`, dpr: A.dpr, init })));
  }
  return errors;
});
proxy.close();
finish(errors, `ok: ${names.length} viewports, screenshots in test/ui/out/toepen-*`);
