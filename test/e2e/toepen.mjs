#!/usr/bin/env node
// Plays full matches of toepen over the websocket protocol
// (games/toepen/README.md#protocol) against a toepen server and checks
// invariants on every update, then keeps a score sheet with watchers
// (games/toepen/README.md#score-bijhouden). No dependencies: Node's global
// WebSocket, and lib.mjs for what the games' scripts share. The toepen
// site's `make e2e`.
//
//   node test/e2e/toepen.mjs http://127.0.0.1:18096          # the standard suite
//   node test/e2e/toepen.mjs --url ws://127.0.0.1:18096/ws --players 5 --humans 2 --ai sterk --limit 15 [--no-was] [--no-armoede] [--no-koning] [--no-boer] [--lijntoep]
//
// Exits 0 when every match finished with all invariants intact, 1 otherwise.
import { parseArgs } from 'node:util';
import { wsURL, SEED_LINE, rng, pick, Seat, seatTable, untilOver } from './lib.mjs';

const STALL_MS = 30000;
const IN_HAND = new Set(['discard', 'was', 'check', 'toep', 'play']);
const PHASES = new Set(['lobby', ...IN_HAND, 'handEnd', 'gameOver']);
// The keys of toepen's state (games/toepen/README.md#protocol); legal and
// rule on your turn to play, roster in the lobby.
const KEYS = ['code', 'phase', 'opts', 'you', 'host', 'players', 'turn', 'takeover', 'nextAt', 'winner', 'handNo',
  'dealer', 'voorhand', 'stake', 'toeper', 'armoedeToep', 'koning', 'size', 'wasRound', 'canRaise', 'mustStay', 'passCost', 'open', 'lay', 'laid', 'points',
  'status', 'armoede', 'washed', 'answered', 'claims', 'canClaim', 'claimant', 'asking', 'checks', 'stock', 'hand',
  'canToep', 'trick', 'lastTrick', 'tricks', 'rounds', 'courses', 'aiOnly'];
const OPTS = ['players', 'ai', 'tempo', 'seed', 'limit', 'was', 'armoede', 'koning', 'boer', 'lijntoep', 'bluf'];

const { values: o, positionals } = parseArgs({
  allowPositionals: true,
  options: {
    url: { type: 'string' }, players: { type: 'string' }, humans: { type: 'string' }, ai: { type: 'string' },
    limit: { type: 'string' }, tempo: { type: 'string' }, 'no-was': { type: 'boolean' }, 'no-armoede': { type: 'boolean' },
    'no-koning': { type: 'boolean' }, 'no-boer': { type: 'boolean' }, lijntoep: { type: 'boolean' }, 'no-bluf': { type: 'boolean' },
    verbose: { type: 'boolean' },
  },
});

const url = wsURL(o.url || positionals[0] || 'http://127.0.0.1:18096');
const suite = o.players || o.humans || o.url ? [{
  players: Number(o.players || 4), humans: Number(o.humans || 1), ai: o.ai || 'normaal', tempo: o.tempo || 'snel',
  limit: Number(o.limit || 10), was: !o['no-was'], armoede: !o['no-armoede'], koning: !o['no-koning'], boer: !o['no-boer'],
  lijntoep: !!o.lijntoep, bluf: !o['no-bluf'],
}] : [
  { players: 4, humans: 1, ai: 'normaal', tempo: 'snel', limit: 10, was: true, armoede: true, koning: true, boer: true, lijntoep: false, bluf: true },
  { players: 2, humans: 2, ai: 'normaal', tempo: 'snel', limit: 10, was: true, armoede: true, koning: true, boer: true, lijntoep: true, bluf: false },
  { players: 6, humans: 3, ai: 'makkelijk', tempo: 'snel', limit: 10, was: true, armoede: true, koning: true, boer: false, lijntoep: true, bluf: true },
  { players: 3, humans: 1, ai: 'sterk', tempo: 'snel', limit: 15, was: false, armoede: false, koning: false, boer: true, lijntoep: false, bluf: true },
  { players: 5, humans: 4, ai: 'normaal', tempo: 'snel', limit: 10, was: true, armoede: false, koning: true, boer: true, lijntoep: true, bluf: true },
];

// A witte or vuile was: four pictures, or three and a 7 (as rules.js).
const wasKind = hand => {
  const pics = hand.filter(c => 'JQKA'.includes(c[0])).length;
  return hand.length === 4 && (pics === 4 || pics === 3 && hand.some(c => c[0] === '7'));
};

// A simulated person at the table.
class Player extends Seat {
  wasIn = '';
  prev = null;
  onMessage(m) {
    if (m.t === 'joined') { this.seat = m.seat; this.code = m.code; return; }
    if (m.t === 'error') {
      // A refusal of a move that crossed a change of turn is harmless, as is
      // that of a ready that crossed the last summary moving on by itself
      // into game over (the table answers it as it does for klaverjas).
      const crossed = m.msg === 'Dat kan nu niet.' && this.readyIn === this.s?.handNo && this.s?.phase === 'gameOver';
      if (m.code !== 'niet-jouw-beurt' && !/Die vraag staat niet/.test(m.msg) && !crossed) this.fail(`error ${m.code}: ${m.msg}`);
      return;
    }
    if (m.t === 'chat' && m.msg.sys && SEED_LINE.test(m.msg.text)) this.seedNamed(m.msg.text);
    if (m.t !== 'update') return;
    const s = m.s;
    if (s.phase === 'gameOver' && this.overAt < 0) this.overAt = this.raws.length - 1;
    this.check(s);
    this.prev = this.s;
    this.s = s;
    this.answer(s);
    this.act(s);
  }
  check(s) {
    const keys = Object.keys(s).filter(k => !['legal', 'rule', 'roster'].includes(k)).sort();
    if (keys.join() !== [...KEYS].sort().join()) this.fail(`state keys ${keys.join()}`);
    if (Object.keys(s.opts).sort().join() !== [...OPTS].sort().join()) this.fail(`opts keys ${Object.keys(s.opts).join()}`);
    if (!PHASES.has(s.phase)) this.fail(`phase ${s.phase}`);
    if (s.hand.length > (s.koning ? s.phase === 'discard' ? 11 : 8 : 4)) this.fail(`hand of ${s.hand.length} in ${s.phase}`);
    if (s.lay && (s.phase !== 'discard' || s.turn !== s.you || s.hand.length - s.lay !== s.size)) this.fail(`lay ${s.lay} with ${s.hand.length} cards`);
    if (s.koning && s.phase === 'play' && s.handNo && this.koning !== s.handNo) this.koning = s.handNo, this.konings = (this.konings || 0) + 1;
    if (s.koning && !s.opts.koning) this.fail('a koningsspel without the rule');
    if (s.canRaise && s.phase !== 'toep') this.fail(`canRaise in ${s.phase}`);
    if (s.mustStay && !s.opts.lijntoep) this.fail('mustStay without anti-lijntoep');
    s.open.forEach((h, k) => {
      if (h.length && (!s.opts.bluf || s.status[k] !== 'in')) this.fail(`seat ${k} plays open: bluf ${s.opts.bluf}, ${s.status[k]}`);
      if (k === s.you && h.length && h.join() !== s.hand.join()) this.fail(`my open hand ${h} is not my hand ${s.hand}`);
    });
    if (s.phase === 'was' && s.canClaim && s.armoede[s.you] && !wasKind(s.hand)) this.fail('a bluff offered on armoede');
    // Who is on armoede leads the first trick, of more the first after the
    // dealer, else voorhand; armoede's question goes round from the left of
    // that player (games/toepen/README.md#rules-as-implemented).
    const n = s.status.length;
    const order = [...Array(n).keys()].map(k => (s.voorhand + k) % n).filter(k => s.status[k] === 'in');
    const lead = order.find(k => s.armoede[k]) ?? order[0];
    if (s.phase === 'play' && s.turn >= 0 && s.tricks === 0 && !s.trick?.cards?.length && s.turn !== lead) {
      this.fail(`the first trick: turn ${s.turn}, want ${lead} (voorhand ${s.voorhand}, armoede ${s.armoede})`);
    }
    if (s.phase === 'toep' && s.armoedeToep && s.toeper < 0) {
      const at = s.asking.map(k => (k - lead + n) % n);
      if (at.some((x, i) => x <= (at[i - 1] ?? 0) || s.armoede[s.asking[i]])) {
        this.fail(`armoede's question asks ${s.asking}, want from the left of ${lead} (armoede ${s.armoede})`);
      }
    }
    for (const c of s.legal || []) if (!s.hand.includes(c)) this.fail(`legal ${c} not in hand`);
    const p = this.prev;
    // Out of a round that goes on, your hand stays, unchanged, until it
    // ends: from a pass on (never with a card), and while out already (who
    // goes out with the last trick has just played its last card).
    const was = p?.status?.[s.you], now = s.status[s.you];
    if (p && p.handNo === s.handNo && IN_HAND.has(p.phase) && IN_HAND.has(s.phase) && now !== 'in' && (was !== 'in' || now === 'gepast') &&
      s.hand.join() !== p.hand.join()) {
      this.fail(`out of the round (${now}), the hand went from ${p.hand} to ${s.hand}`);
    }
    if (p && p.handNo === s.handNo && p.phase !== 'lobby') {
      // Points only go up within a round, but for the boer: one off for the
      // winner of the last trick.
      const boer = k => s.opts.boer && s.tricks === s.size && s.lastTrick?.winner === k;
      s.points.forEach((n, k) => { if (n < p.points[k] - (boer(k) ? 1 : 0)) this.fail(`points of ${k} went down: ${p.points[k]} → ${n}`); });
    }
    if (s.phase === 'gameOver') {
      const left = s.points.filter(n => n < s.opts.limit).length;
      if (left !== 1 || s.points[s.winner] >= s.opts.limit) this.fail(`game over with ${left} left, winner ${s.winner}`);
      this.checkCourses(s);
    } else if (s.courses.length) this.fail(`courses in phase ${s.phase}`);
  }
  // checkCourses: at game over a course per round, of what everyone saw
  // only (games/toepen/README.md#protocol): the cards of a vuile was only
  // when checked or shown, and a round won with the last trick ends with
  // that trick taken by its winner.
  checkCourses(s) {
    if (s.courses.length !== s.rounds.length) this.fail(`${s.courses.length} courses for ${s.rounds.length} rounds`);
    const seen = new Set(['claims', 'wasDone', 'armoede', 'discard', 'toep', 'answer', 'play', 'trick']);
    s.courses.forEach((course, k) => {
      const row = s.rounds[k];
      for (const ev of course) {
        if (!seen.has(ev.type)) this.fail(`round ${row.hand}: ${ev.type} in the course`);
        if (ev.type === 'wasDone' && ev.checker < 0 && !ev.shown && ev.cards.length) this.fail(`round ${row.hand}: the cards of a vuile was nobody saw`);
      }
      const last = course.filter(ev => ev.type === 'trick').at(-1);
      if (row.tricks && last?.winner !== row.winner) this.fail(`round ${row.hand} won by ${row.winner}, its last trick by ${last?.winner}`);
    });
  }
  // A random decision when the state awaits one of this player.
  act(s) {
    const me = s.you;
    const key = `${s.handNo}/${s.phase}/${s.turn}/${s.tricks}/${s.trick?.cards?.length}/${s.stake}/${s.claimant}/${s.wasRound}/${s.checks.length}/${s.asking.length}`;
    // Half the time ready, else the summary's own time moves on.
    if (s.phase === 'handEnd') {
      if (rng() < 0.5 && !s.players[me]?.ready) { this.readyIn = s.handNo; this.send({ t: 'ready' }); }
      return;
    }
    if (s.takeover && s.players[me]?.vote == null) { this.send({ t: 'vote', seat: s.takeover.seat, ai: true, left: s.takeover.left }); return; }
    if (s.phase === 'was') {
      const was = `${s.handNo}/${s.wasRound}`;
      if (!s.nextAt || s.status[me] !== 'in' || s.answered[me] || this.wasIn === was) return;
      this.wasIn = was;
      this.send({ t: 'was', play: s.canClaim && rng() < 0.15 });
      return;
    }
    if (s.turn !== me || key === this.acted) return;
    this.acted = key;
    if (s.phase === 'discard' && s.lay) {
      const hand = [...s.hand].sort(() => rng() - 0.5);
      this.send({ t: 'discard', cards: hand.slice(0, s.lay) });
      return;
    }
    if (s.phase === 'check') this.send({ t: 'check', play: rng() < 0.4 });
    else if (s.phase === 'toep' && s.canRaise && rng() < 0.12) this.send({ t: 'overtoep' });
    else if (s.phase === 'toep') this.send({ t: 'answer', play: s.mustStay || rng() < 0.75 });
    else if (s.phase === 'play' && s.canToep && rng() < 0.15) this.send({ t: 'toep' });
    else if (s.phase === 'play') this.send({ t: 'play', card: pick(s.legal) });
  }
}

async function play(cfg, n) {
  const rules = ['was', 'armoede', 'koning', 'boer', 'lijntoep', 'bluf'].filter(k => cfg[k]).join(', ');
  const game = `match ${n} (${cfg.humans} of ${cfg.players}, ai ${cfg.ai}, tot ${cfg.limit}${rules ? `, ${rules}` : ''})`;
  const errors = [];
  const t0 = Date.now();
  const opts = { players: cfg.players, ai: cfg.ai, tempo: cfg.tempo, limit: cfg.limit, was: cfg.was, armoede: cfg.armoede,
    koning: cfg.koning, boer: cfg.boer, lijntoep: cfg.lijntoep, bluf: cfg.bluf };
  const people = await seatTable(name => new Player(url, name, game, errors), cfg.humans, opts);
  const host = people[0];
  await untilOver(people, s => `${s.handNo}/${s.phase}/${s.turn}/${s.tricks}/${JSON.stringify(s.trick?.cards)}/${s.wasRound}/${s.checks.length}/${s.stake}`, STALL_MS);
  const s = host.s;
  for (const p of people) p.close();
  const secs = ((Date.now() - t0) / 1000).toFixed(1);
  if (errors.length) {
    console.log(`FAIL ${game}: ${errors.slice(0, 5).join('; ')}`);
    return false;
  }
  const koning = host.konings ? `, koningsspel` : '';
  console.log(`ok   ${game}: ${s.handNo} potjes${koning}, winner seat ${s.winner}, points ${s.points.join('/')}, seed ${host.seed}, ${secs} s`);
  return true;
}

// Score bijhouden (games/toepen/README.md#score-bijhouden): a host keeps a
// sheet at /api/score until one player is left, two watchers see every
// version of it, and their own changes are refused.
async function scoreSheet() {
  const errors = [];
  const sheetUrl = url.replace(/\/ws$/, '/api/score');
  const conn = () => {
    const ws = new WebSocket(sheetUrl);
    const c = { ws, got: [], waiters: [] };
    c.open = new Promise((ok, fail) => { ws.onopen = ok; ws.onerror = fail; });
    ws.onmessage = e => {
      const m = JSON.parse(e.data);
      c.got.push(m);
      c.waiters = c.waiters.filter(w => (w.pred(m) ? (w.ok(m), false) : true));
    };
    c.send = m => ws.send(JSON.stringify(m));
    c.until = (pred, what) => {
      const had = c.got.find(pred);
      if (had) return Promise.resolve(had);
      return new Promise((ok, fail) => {
        c.waiters.push({ pred, ok });
        setTimeout(() => fail(new Error(`no ${what}`)), 5000);
      });
    };
    return c;
  };
  const t0 = Date.now();
  const names = ['Jaap', 'Kees', 'Truus', 'Bram'];
  const host = conn();
  await host.open;
  host.send({ t: 'new', limit: 10, names });
  const made = await host.until(m => m.t === 'sheet', 'sheet');
  if (!made.host || !made.token || !/^[A-HJ-NP-Z]{4}$/.test(made.sheet.code)) errors.push(`new: ${JSON.stringify(made)}`);
  const code = made.sheet.code;
  const watchers = [conn(), conn()];
  for (const w of watchers) {
    await w.open;
    w.send({ t: 'open', code: code.toLowerCase() });
    const m = await w.until(x => x.t === 'sheet', 'sheet for a watcher');
    if (m.host || m.token) errors.push('a watcher became host');
  }
  watchers[0].send({ t: 'delete', i: 0 });
  await watchers[0].until(m => m.t === 'error', 'refusal for a watcher');
  // Rounds until one player is left: random winners, some go away.
  const pts = names.map(() => 0);
  let version = made.sheet.version;
  let rounds = 0;
  while (pts.filter(p => p < 10).length > 1 && rounds < 60) {
    const ins = pts.flatMap((p, k) => (p < 10 ? [k] : []));
    const winner = pick(ins);
    const stake = 1 + Math.floor(rng() * 3);
    const passed = names.map((_, k) => pts[k] < 10 && k !== winner && rng() < 0.3);
    const gains = names.map((_, k) => (pts[k] >= 10 || k === winner ? 0 : passed[k] ? Math.max(1, stake - 1) : stake));
    gains.forEach((g, k) => { pts[k] += g; });
    host.send({ t: 'round', winner, gains, passed, stake });
    version++;
    rounds++;
    for (const c of [host, ...watchers]) {
      const m = await c.until(x => x.t === 'sheet' && x.sheet.version === version, `version ${version}`).catch(e => { errors.push(e.message); return null; });
      const got = m && m.sheet.rounds.reduce((acc, r) => acc.map((p, k) => p + r.gains[k]), names.map(() => 0));
      if (m && got.join() !== pts.join()) errors.push(`points ${got} != ${pts}`);
    }
    if (errors.length) break;
  }
  if (pts.filter(p => p < 10).length !== 1) errors.push(`no winner after ${rounds} rounds: ${pts}`);
  // The host again, from a new connection, with its token.
  const again = conn();
  await again.open;
  again.send({ t: 'open', code, token: made.token });
  const back = await again.until(m => m.t === 'sheet', 'sheet for the host again');
  if (!back.host || back.sheet.rounds.length !== rounds) errors.push('the host came back without its sheet');
  for (const c of [host, again, ...watchers]) c.ws.close();
  const secs = ((Date.now() - t0) / 1000).toFixed(1);
  if (errors.length) {
    console.log(`FAIL score sheet: ${errors.slice(0, 5).join('; ')}`);
    return false;
  }
  console.log(`ok   score sheet ${code}: ${rounds} potjes, points ${pts.join('/')}, 2 watchers in step, ${secs} s`);
  return true;
}

let good = 0;
for (const [k, cfg] of suite.entries()) if (await play(cfg, k + 1)) good++;
// The standard suite only (one custom match leaves it out), and not on an
// app's engine (test/e2e/engine.mjs), which keeps no score sheets.
const custom = !!(o.players || o.humans || o.url);
const noSheet = custom || !!globalThis.e2eEngine;
const sheetOk = noSheet || await scoreSheet();
console.log(good === suite.length && sheetOk ? `all ${good} matches passed${noSheet ? '' : ', and the score sheet'}` : `${suite.length - good} of ${suite.length} matches FAILED${sheetOk ? '' : ', the score sheet FAILED'}`);
process.exit(good === suite.length && sheetOk ? 0 : 1);
