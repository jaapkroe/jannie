// What toepen's app checks share (toepen-app.mjs, toepen-android.mjs):
// playing a round at toepen's table by tapping.
import { pressEl, sleep } from './app-lib.mjs';

// Presses the table's action button with this label, if it is there.
export async function act(P, label) {
  for (const b of await P.page.$$('.tp-actions .btn:not(:disabled)')) {
    if ((await b.evaluate(e => e.querySelector('b')?.textContent)) === label) {
      await pressEl(P, b);
      return true;
    }
  }
  return false;
}

// Answers the table until the round is over: its summary opens, or, alone
// with bots, the next deal fills the hand again after a card was played.
// Goes along with every toep, lays away in the koningsspel, plays a legal
// card.
export async function playRound(P) {
  const deadline = Date.now() + 90000;
  let played = false;
  let cards = 0;
  while (Date.now() < deadline) {
    const st = await P.page.evaluate(() => ({
      over: !!document.querySelector('.tp-summary.open'),
      cards: document.querySelectorAll('.tp-hand .card').length,
      labels: [...document.querySelectorAll('.tp-actions .btn:not(:disabled) b')].map(b => b.textContent),
      lay: [...document.querySelectorAll('.tp-actions .btn b')].some(b => b.textContent === 'Wegleggen'),
      play: !!document.querySelector('.tp-hand.mine .card.legal'),
    }));
    if (st.over || (played && st.cards > cards)) return;
    cards = st.cards;
    const answer = ['Geen', 'Laten gaan', 'Meegaan'].find(l => st.labels.includes(l));
    if (answer) await act(P, answer);
    else if (st.lay) {
      if (!(await act(P, 'Wegleggen'))) {
        const el = await P.page.$('.tp-hand .card:not(.selected)');
        if (el) await pressEl(P, el);
      }
    } else if (st.play) {
      const el = await P.page.$('.tp-hand.mine .card.legal');
      if (el) {
        await pressEl(P, el);
        played = true;
      }
    }
    await sleep(150);
  }
  throw new Error('the round did not end in time');
}
