// Entry point: routing, connection handling and the update queue that
// animates every server event before rendering the new state.
import { sound } from './sound.js';
import { app, h, store, toast, vibrate, watchKeyboard, isMyTurn, turnOpens, DEFAULT_NAME, prefs, rulesRead, rulesURL, siteURL } from './util.js';
import * as game from './game.js';
import * as panels from './panels.js';
import * as home from './home.js';

// The game of this site (its game.js, docs/frontend.md#the-game-module): its
// table and what differs per game. The shell reaches the game only here.
const { table } = game;
// Inside an app (its shell sets KJ_APP): the app's part, which plays a game
// against bots on the engine in a worker (docs/app.md#the-page-in-the-app).
const mobile = globalThis.KJ_APP ? await import('./mobile.js') : null;
const ROUTE = /^\/([A-Za-z]{4})\/?$/;
// Moves the server answers at once; silence after one means a dead socket.
// A vote is only sent when it changes the answer, so an update follows it too.
const ACKED = game.ACKED;
const ACK_MS = 4000;
const START_HOLD_MS = 2500; // quick play: how long the lobby may stay hidden

let inRoom = false;   // joined a room (rejoin on reconnect)
let joining = false;  // create/join sent, waiting for "joined"
let welcome = false;  // "joined" came: the chat log next is the join's
let starting = false; // created with start: the deal follows the lobby at once
let queue = [];
let busy = false;
let lastSeq = -1;
let joinTimer = 0;
let ackTimer = 0;
let startTimer = 0;
let leaveLater = null; // {code, token, name}: a leave that could not go out yet
let callLoad = null;   // call.js on its way
let callState = null;  // the latest state received, for call.js once it is there
let roomGen = 0;       // bumped by enterRoom: an update still animating belongs to a room left

// ---------- websocket ----------

// The connection to /ws: reconnect with backoff, keepalive and an outbox
// for messages sent while (re)connecting.
const PING_MS = 20000;   // client keepalive
const OUTBOX_MAX = 8;    // messages kept while (re)connecting

function createNet({ onMessage, onOpen, onClose, onVersion }) {
  let where = 'server'; // in an app, 'engine' while a game against bots plays on the engine
  // In an app nothing connects before the first message: a game against
  // bots needs no server.
  let idle = !!mobile;
  let ws = null;
  let delay = 500;
  let timer = 0;
  let lastRx = 0;
  let outbox = [];

  const url = () => (location.protocol === 'https:' ? 'wss://' : 'ws://') + location.host + '/ws';
  const open = (at = where) => (mobile ? mobile.socket(at) : new WebSocket(url()));
  const isOpen = () => ws?.readyState === WebSocket.OPEN;

  function connect() {
    clearTimeout(timer);
    timer = 0;
    if (idle) return;
    if (ws && (ws.readyState === WebSocket.CONNECTING || ws.readyState === WebSocket.OPEN)) return;
    let sock;
    try {
      sock = open();
    } catch {
      schedule();
      return;
    }
    ws = sock;
    sock.onopen = () => {
      if (ws !== sock) return;
      delay = 500;
      lastRx = Date.now();
      // Its pong names the server, before the answer to a rejoin.
      raw({ t: 'ping' });
      onOpen();
      const queued = outbox;
      outbox = [];
      for (const m of queued) raw(m);
    };
    sock.onmessage = e => {
      if (ws !== sock) return;
      lastRx = Date.now();
      let m;
      try { m = JSON.parse(e.data); } catch { return; }
      if (m?.t === 'pong') onVersion(m.v, where);
      else if (m) onMessage(m);
    };
    sock.onclose = () => {
      if (ws !== sock) return;
      ws = null;
      onClose();
      schedule();
    };
    sock.onerror = () => {}; // a close event always follows
  }

  function schedule(ms = delay) {
    if (timer) return;
    timer = setTimeout(connect, ms);
    delay = Math.min(delay * 2, 5000);
  }

  function raw(m) {
    try { ws.send(JSON.stringify(m)); return true; } catch { return false; }
  }

  // Sends now when open; otherwise keeps it for the next connection. The
  // outbox stays small: together with the rejoin it is sent in one burst,
  // and the server allows 20 messages per second. A full one drops its
  // oldest message but a block or report, whose answer the page waits for
  // (panels.pending).
  function send(m) {
    if (isOpen()) return raw(m);
    idle = false;
    outbox.push(m);
    if (outbox.length > OUTBOX_MAX) {
      const k = outbox.findIndex(x => x.t !== 'block' && x.t !== 'report');
      outbox.splice(Math.max(k, 0), 1);
    }
    connect();
    return false;
  }

  // Drops queued messages (e.g. after leaving a room).
  function flushOutbox() { outbox = []; }

  // In an app: connects no more until the next message (an engine this
  // device cannot run, a server that did not answer a join); a connection
  // still open is closed, so nothing arrives after going home.
  function rest() {
    idle = true;
    clearTimeout(timer);
    timer = 0;
    const old = ws;
    ws = null;
    if (old) {
      old.onclose = null;
      try { old.close(); } catch { /* already closed */ }
    }
  }

  // Sends `msgs` over a short-lived connection of its own, beside the main
  // one (e.g. a leave for a room this page has already left). done(true)
  // once they went out, done(false) when no connection could be made.
  function oneShot(msgs, done) {
    let sock;
    try {
      sock = open('server');
    } catch {
      done(false);
      return;
    }
    let sent = false;
    let timer = 0;
    const finish = () => {
      clearTimeout(timer);
      try { sock.close(); } catch { /* already closed */ }
    };
    timer = setTimeout(finish, 8000);
    sock.onopen = () => {
      try {
        for (const m of msgs) sock.send(JSON.stringify(m));
        sent = true;
      } catch {
        finish();
      }
    };
    // The first answer shows the server has read them; the close follows them out.
    sock.onmessage = () => { clearTimeout(timer); timer = setTimeout(finish, 300); };
    sock.onerror = () => {};
    sock.onclose = () => {
      clearTimeout(timer);
      done(sent);
    };
  }

  // Forces a fresh connection (stale socket or server restart).
  function reconnect(ms = 0) {
    const old = ws;
    ws = null;
    if (old) {
      old.onclose = null;
      try { old.close(); } catch { /* already closed */ }
      onClose();
    }
    clearTimeout(timer);
    timer = 0;
    schedule(ms);
  }

  // Dead socket: a ping of ours got no answer by the next tick. Measured
  // from the ping, not the wall clock: a background tab's timers may fire
  // only once a minute (Chrome's intensive wake-up throttling), and that
  // alone must not look like a dead connection.
  let pingAt = 0;
  setInterval(() => {
    if (!isOpen()) return;
    const now = Date.now();
    if (pingAt && lastRx < pingAt && now - pingAt > PING_MS / 2) {
      pingAt = 0;
      reconnect();
      return;
    }
    pingAt = now;
    raw({ t: 'ping' });
  }, PING_MS);

  const wake = () => {
    if (document.visibilityState !== 'visible') return;
    if (!isOpen()) {
      delay = 500;
      connect();
    } else if (Date.now() - lastRx > PING_MS) {
      // After a phone sleep the socket may be dead without a close event.
      const mark = Date.now();
      raw({ t: 'ping' });
      setTimeout(() => { if (lastRx < mark && isOpen()) reconnect(); }, 3000);
    }
  };
  document.addEventListener('visibilitychange', wake);
  addEventListener('online', wake);
  addEventListener('pageshow', wake);

  // In an app: moves the connection to the engine or to the server; a room
  // on the other one is left behind.
  function use(at) {
    app.engine = at === 'engine';
    if (at === where) return;
    where = at;
    if (ws) reconnect();
  }

  return { connect, send, reconnect, isOpen, flushOutbox, oneShot, use, rest, where: () => where, raw: m => isOpen() && raw(m) };
}

// The server's version, from the first pong this page got. A pong with
// another one means a new server has taken over (a deploy, or going back
// to an older one): the room went with the old server, and this page's
// code may not fit the new one. So the page loads anew, with the site's
// code as it is now, and the room in its address answers as at any reload.
// Until the page goes, it reads nothing more: the answer to the rejoin sent
// with the ping would take the room out of the address and drop its seat
// token, and the page loaded anew could no longer say the game is gone.
// In an app the engine has a version of its own (where).
const versions = {};
let reloading = false;
function onVersion(v, where) {
  if (typeof v !== 'string' || !v) return;
  if (!versions[where]) versions[where] = v;
  else if (v !== versions[where] && !reloading) {
    reloading = true;
    location.reload();
  }
}

const net = createNet({ onMessage, onOpen, onClose, onVersion });
app.send = send;
app.leave = leave;
app.create = create;
app.join = join;

function screen(name) {
  if (document.body.dataset.screen !== name) {
    document.body.dataset.screen = name;
    document.body.classList.toggle('in-room', name === 'lobby' || name === 'game');
    if (name === 'game') requestAnimationFrame(() => table.relayout());
    panels.syncHistory();
  }
  panels.syncSide(); // the column beside the table: with every update, so a new room gets its own
}

// Sends a message. A move that gets no answer within ACK_MS was written
// to a dead socket (a phone that slept, a switch from wifi to 4G): the
// reconnect and its resync then give the table back.
function send(m) {
  // In an app's free tier a new game starts only while today's is not
  // played; a refused one frees its button, as a refusal of the server does.
  if ((m.t === 'rematch' || m.t === 'start') && mobile && !mobile.allow()) {
    game.onError?.();
    if (app.s?.phase === 'lobby') {
      home.resetLobby();
      home.renderLobby(app.s);
    }
    return false;
  }
  const sent = net.send(m);
  if (sent && ACKED.has(m.t)) {
    clearTimeout(ackTimer);
    ackTimer = setTimeout(() => {
      ackTimer = 0;
      if (net.isOpen()) net.reconnect();
    }, ACK_MS);
  }
  return sent;
}

// ---------- actions ----------

// name: given for a game with bots only (Snel spelen, Oefenen), which
// needs none typed; otherwise the home screen asks for it, the first time
// with the rules of the table (home.withName), and this runs again with it.
function create({ opts = {}, training = false, start = false, name = '' }) {
  // In an app a table with friends needs the server, which offline cannot
  // be reached, and in the free tier today's game: both before the
  // question for a name.
  if (mobile && !start) {
    if (navigator.onLine === false) {
      toast('Geen internet: met vrienden spelen kan nu niet.', { sub: 'Spelen tegen de AI kan wel.', kind: 'warn', ms: 6000 });
      return;
    }
    if (!app.online()) return;
  }
  if (!name) {
    home.withName(n => create({ opts, training, start, name: n }));
    return;
  }
  // A game whose Instellingen has the tempo opens its tables at that tempo.
  if (game.tempo) opts = { ...opts, tempo: prefs.tempo };
  if (mobile) {
    if (start && !mobile.allow()) return;
    opts = mobile.fixOpts(opts);
  }
  // A game that starts at once has only bots: in an app it plays on the engine.
  net.use(mobile && start ? 'engine' : 'server');
  enterRoom('');
  setStarting(start);
  startJoining();
  net.send({ t: 'create', name, opts, training, start, key: deviceKey() });
}

function join(code) {
  code = code.toUpperCase();
  // In an app, the last game on the engine (after a reload it is gone with
  // the old worker, and the engine says so); any other code is the server's.
  const engine = !!mobile && store.get('engine', '') === code;
  if (!engine && !app.online(code)) {
    // Refused at start-up (a room's address reopened): home, at its address.
    if (!app.code && location.pathname !== '/') history.replaceState(history.state, '', '/');
    return;
  }
  // In an app without a network a table on the server cannot be reached:
  // the home screen stays free for a game against the AI.
  if (mobile && !engine && navigator.onLine === false) {
    if (!app.code && location.pathname !== '/') history.replaceState(history.state, '', '/');
    toast(`Geen internet: tafel ${code} is niet geopend.`, { sub: 'Spelen tegen de AI kan wel.', kind: 'warn', ms: 6000 });
    return;
  }
  const name = store.get('name', '') || DEFAULT_NAME;
  if (leaveLater?.code === code) leaveLater = null; // back to that seat after all
  net.use(engine ? 'engine' : 'server');
  if (code !== app.code) enterRoom(code);
  setStarting(false);
  startJoining();
  const token = store.get('token.' + code, '');
  net.send({ t: 'join', code, name, key: deviceKey(), ...(token ? { token } : {}) });
}

// The device's key (kj.device: 16 random bytes in hex), made at the first
// create or join and sent with every one, never in the address of /ws,
// which proxies log: the server keeps a block by it, so a block holds when
// the person blocked comes back under another name (docs/server.md#blocking).
function deviceKey() {
  let key = store.get('device', '');
  if (!/^[0-9a-f]{32}$/.test(key)) {
    key = [...crypto.getRandomValues(new Uint8Array(16))].map(b => b.toString(16).padStart(2, '0')).join('');
    store.set('device', key);
  }
  return key;
}

// Waits for "joined"; gives the buttons back when the server stays silent.
function startJoining() {
  joining = true;
  home.setBusy(true);
  clearTimeout(joinTimer);
  joinTimer = setTimeout(() => {
    if (!joining || inRoom) return;
    joining = false;
    net.flushOutbox();
    home.setBusy(false);
    // In an app a table on the server waits for a network: home, without
    // connecting again and again.
    if (mobile && net.where() === 'server') {
      net.rest();
      goHome();
    }
    sound.play('error');
    toast('Geen verbinding met de server', { sub: 'Controleer je internet en probeer het nog eens.', kind: 'error', ms: 4500 });
  }, 12000);
}

function leave() {
  const code = app.code;
  if (net.where() === 'engine') store.del('engine'); // its code is no longer a game of this page
  if (code && net.isOpen()) {
    net.send({ t: 'leave' });
    store.del('token.' + code);
  } else if (code && net.where() === 'server') {
    // Offline: a leave in the outbox would be dropped with the room, and a
    // later connection has no room to leave. It goes out over a connection
    // of its own once the network is back, rejoining with the seat token
    // first; only then is the token deleted.
    const token = store.get('token.' + code, '');
    if (token) {
      leaveLater = { code, token, name: store.get('name', '') || DEFAULT_NAME };
      sendLeaveLater();
    }
  }
  goHome();
}

function sendLeaveLater() {
  const job = leaveLater;
  if (!job || job.busy) return;
  job.busy = true;
  net.oneShot([{ t: 'join', code: job.code, name: job.name, token: job.token, key: deviceKey() }, { t: 'leave' }], sent => {
    job.busy = false;
    if (!sent || leaveLater !== job) return;
    leaveLater = null;
    store.del('token.' + job.code);
  });
}

// Clears all per-room state before entering a (new) room.
function enterRoom(code) {
  roomGen++;
  app.code = code;
  app.s = null;
  inRoom = false;
  clearTimeout(ackTimer);
  queue = [];
  lastSeq = -1;
  table.resetRoom();
  home.resetLobby();
  panels.closeAll();
  panels.chatReset();
  app.call?.leave();
  callState = null;
}

function goHome() {
  enterRoom('');
  setStarting(false);
  joining = false;
  net.flushOutbox();
  history.replaceState(history.state, '', '/');
  titleCue();
  banner(false);
  screen('home');
  home.show();
}

// ---------- connection ----------

function onOpen() {
  banner(false);
  sendLeaveLater(); // the network is back
  if (inRoom && app.code) {
    joining = true;
    const token = store.get('token.' + app.code, '');
    net.raw({ t: 'join', code: app.code, name: store.get('name', '') || DEFAULT_NAME, key: deviceKey(), ...(token ? { token } : {}) });
    // Requests that went out over the old connection, before the queued
    // ones go out over this one.
    panels.onReconnect();
    game.onReconnect?.();
  }
}

function onClose() {
  // In an app on a device that cannot run the engine, a game against bots
  // cannot start: no connecting again and again, and from a game, home,
  // saying so.
  if (mobile?.engineBroken() && net.where() === 'engine') {
    net.rest();
    if (!inRoom && !joining) return;
    store.del('engine');
    sound.play('error');
    goHome();
    toast('Spelen tegen de AI lukt niet op dit toestel.', { kind: 'error', ms: 7000 });
    return;
  }
  if (inRoom || joining) banner(true);
}

let bannerTimer = 0;
function banner(on) {
  const el = document.getElementById('net-banner');
  clearTimeout(bannerTimer);
  if (on) bannerTimer = setTimeout(() => { el.hidden = false; }, 400);
  else el.hidden = true;
}

function onMessage(m) {
  if (reloading) return;
  if (m.t === 'update' || m.t === 'error') {
    clearTimeout(ackTimer); // the socket is alive
    ackTimer = 0;
  }
  switch (m.t) {
    case 'joined': onJoined(m); break;
    case 'update': if (inRoom) { toCall(m.s); enqueue(m); } break;
    case 'chat': if (inRoom) queueChat(m); break;
    case 'chatlog':
      // The one after joined is the join's; any other answers a block or
      // report of ours (panels.answered), and replaces the lines in turn.
      if (welcome) welcome = false;
      else m.answer = panels.answered();
      if (inRoom) enqueue(m);
      break;
    case 'refused': if (inRoom) onRefused(m.name); break;
    case 'error': onError(m); break;
    case 'saved': panels.onSaved(m); break;
    case 'reported': panels.onReported(); break;
    case 'rtc': if (inRoom) app.call?.onRTC(m); break;
    default:
      // The game's own messages: at once, or after the animations before them.
      if (!inRoom) break;
      if (game.queued?.[m.t]) enqueue(m);
      else game.messages?.[m.t]?.(m);
      break;
  }
}

function onJoined(m) {
  welcome = true;
  const code = String(m.code || '').toUpperCase();
  if (code !== app.code) enterRoom(code);
  // A rejoin: what the table still shows as sent or in flight may never
  // have arrived. The resync that follows is the whole truth. A call goes
  // on from the new connection.
  else {
    enqueue({ t: 'rejoin' });
    app.call?.joined();
  }
  inRoom = true;
  joining = false;
  clearTimeout(joinTimer);
  if (!starting) home.setBusy(false);
  if (m.token) store.set('token.' + code, m.token);
  if (net.where() === 'engine') store.set('engine', code);
  if (location.pathname !== '/' + code) history.replaceState(history.state, '', '/' + code);
  titleCue();
}

function onError(m) {
  const msg = m.msg || 'Er ging iets mis';
  switch (m.code) {
    case 'onbekend':
    case 'vol':
    case 'gestart':
      // The room is gone, cannot be joined, or our seat moved to another
      // window; only a failed join makes the stored seat token useless.
      if (m.code === 'onbekend' || joining || !inRoom) {
        const code = app.code;
        if (joining && code) store.del('token.' + code);
        sound.play('error');
        goHome();
        // A full table may get a free seat: trying again is one tap on Meedoen.
        if (m.code !== 'onbekend' && code) home.setCode(code);
        // In an app a game on the engine ends with the app: the engine that
        // answers after a reload is a new one (docs/app.md#the-page-in-the-app).
        const gone = m.code === 'onbekend' && net.where() === 'engine';
        if (gone) store.del('engine');
        const text = gone ? 'Dit spel is gestopt omdat de app was afgesloten.' : msg;
        toast(text, { kind: 'error', ms: m.code === 'onbekend' ? 4000 : 7000 });
        return;
      }
      break;
    case 'herstart':
      toast(msg, { ms: 4000 });
      banner(true);
      net.reconnect(1500);
      return;
    case 'te-veel-spellen':
    case 'limiet':
      joining = false;
      home.setBusy(false);
      break;
    case 'naam': {
      // A name the server refuses (docs/server.md#limits): back to the name
      // field, a join's code kept for one tap on Meedoen.
      const code = app.code;
      sound.play('error');
      goHome();
      if (code) home.setCode(code);
      home.askName(msg);
      return;
    }
    case 'app-oud':
    case 'geweerd':
      // An app older than the server still speaks with
      // (docs/server.md#apps-and-versions), or a device or address the ban
      // file names (docs/server.md#the-ban-file): home, where an app's
      // games on the engine still play, and no connection until the next
      // message, so the page does not knock again and again. A ban says
      // the server's words where they stay, with the way to ask about it.
      net.rest();
      home.setBusy(false);
      sound.play('error');
      goHome();
      if (m.code === 'geweerd') banned(msg);
      else toast(msg, { kind: 'error', ms: 7000 });
      return;
    default:
      break;
  }
  if (joining && !inRoom) {
    joining = false;
    home.setBusy(false);
  }
  if (table.staleVote(m)) return; // the question closed as we answered: no mistake
  sound.play('error');
  toast(msg, { kind: 'error' });
  // The game frees what it waits for (klaverjas: a rematch, a hand to look
  // back at, a question to the AI, which then shows Opnieuw).
  game.onError?.();
  panels.onError(m);
  // A refused lobby change: show the options as the server has them again.
  if (app.s?.phase === 'lobby') {
    home.resetLobby();
    home.renderLobby(app.s);
  }
}

// The server's words to a banned device, and where to ask whether they
// are right (docs/frontend.md#connection): the site's support page (meta
// help), at the site's address also in an app, else its rules of the
// table, which every site has.
function banned(msg) {
  const help = document.querySelector('meta[name="help"]')?.content;
  const link = help ? h('a', { href: siteURL() + help, target: '_blank', rel: 'noopener noreferrer', text: 'Kijk op de supportpagina' })
    : h('a', { href: rulesURL(), target: '_blank', rel: 'noopener noreferrer', text: 'Kijk bij de tafelregels' });
  panels.openModal({ id: 'banned', title: 'Geweerd', cls: 'm-info', body: [h('p', { text: msg }), h('p', {}, 'Klopt dat niet? ', link, '.')] });
}

// Someone was turned away from this full table: the host hears who, and
// how to make room for them.
function onRefused(name) {
  const s = app.s;
  if (!s || s.host !== s.you || s.training) return;
  const n = s.players.length;
  const humans = s.players.filter(p => p && !p.bot && !p.left).length;
  const more = humans >= n && n < game.maxPlayers ? `zet Spelers op ${n + 1}` : '';
  let sub = '';
  if (s.phase === 'lobby') {
    if (s.players.some(p => p?.bot)) sub = 'Haal een AI-speler weg om een plaats vrij te maken.';
    else if (more) sub = `Wil je er nog iemand bij? Zet Spelers op ${n + 1}.`;
  } else if (s.phase === 'gameOver') {
    sub = `Tik op “Spelers of regels wijzigen”${more ? ' en ' + more : ''} om een plaats vrij te maken.`;
  }
  sound.play('join');
  toast(`${name || 'Iemand'} wil meedoen, maar de tafel is vol`, { sub, ms: 7000 });
}

// ---------- the call ----------

// Every state goes to the call as it arrives, ahead of the animations: who
// is in the call decides the connections. call.js loads once someone else
// sits at the table, in a browser that can call (also one that offers a
// page no microphone or camera: it listens).
function toCall(s) {
  if (!s) return;
  callState = s;
  if (app.call) {
    app.call.state(s);
    return;
  }
  const others = s.players.some((p, seat) => seat !== s.you && p && !p.bot && p.connected);
  if (callLoad || !others || !window.RTCPeerConnection) return;
  callLoad = import('./call.js').then(m => {
    app.call = m;
    if (callState && inRoom) m.state(callState);
    table.renderCall();
    home.renderCall();
  }).catch(() => { callLoad = null; });
}

// ---------- update queue ----------

function enqueue(m) {
  queue.push(m);
  pump();
}

// A chat line waits its turn behind the table's animations, so a bubble
// comes with the move it is about; one we typed shows at once (a bot line
// at our seat, after a takeover, still waits). Ours still waits behind a
// queued chat log (a rejoin), which was sent before it and replaces the
// lines shown, and behind a line of ours queued there, to keep the order.
function queueChat(m) {
  const ours = x => x.t === 'chat' && x.msg && x.msg.seat === app.s?.you && !x.msg.sys && !x.msg.bot;
  if (ours(m) && !queue.some(x => x.t === 'chatlog' || ours(x))) onChat(m.msg);
  else enqueue(m);
}

async function pump() {
  if (busy) return;
  busy = true;
  try {
    while (queue.length) {
      const m = queue.shift();
      const waiting = queue.filter(x => x.t === 'update').length;
      app.backlog = waiting > 4;
      app.ff = document.hidden || app.backlog;
      app.hurry = waiting >= 2;
      try {
        if (m.t === 'update') await applyUpdate(m);
        else if (m.t === 'chat') onChat(m.msg);
        else if (m.t === 'chatlog') panels.chatSet(m.msgs, m.answer);
        else if (game.queued?.[m.t]) game.queued[m.t](m);
        else if (m.t === 'rejoin') table.resync();
      } catch (e) {
        console.error(e);
      }
    }
  } finally {
    app.ff = false;
    app.backlog = false;
    app.hurry = false;
    busy = false;
  }
}

async function applyUpdate(u) {
  const next = u.s;
  if (!next || !inRoom) return;
  if (u.ev && typeof u.seq === 'number' && u.seq <= lastSeq) return; // duplicate
  if (typeof u.seq === 'number') lastSeq = u.seq;
  let prev = app.s;
  if (prev && prev.code !== next.code) prev = null;
  const ev = u.ev || null;

  if (!prev || prev.you !== next.you) {
    app.s = next;
    panels.chatRefresh();
  }

  if (next.phase === 'lobby') {
    app.s = next;
    panels.chatState(next);
    // Quick play and training start at once: the deal is on its way, so
    // the lobby would only flash by.
    if (starting) { holdLobby(); return; }
    screen('lobby');
    home.renderLobby(next, !!prev && prev.phase !== 'lobby');
    game.sync?.(next, ev);
    if (ev && prev) await table.animate(ev, prev, next);
    return;
  }

  if (starting) {
    setStarting(false);
    home.setBusy(false);
  }
  // An app's free tier counts a match as it starts: as the update comes,
  // before its animation, which the player may leave.
  mobile?.seen(prev, next);
  screen('game');
  const gen = roomGen;
  if (ev && prev) await table.animate(ev, prev, next);
  if (gen !== roomGen) return; // left the table, or went to another, while it animated
  app.s = next;
  panels.chatState(next);
  table.settle(next, ev);
  table.render(next);
  game.sync?.(next, ev);
  table.welcomeBack(prev, next);
  turnCue(prev, next);
}

// Quick play and training (create with start) go from home straight to
// the table; the room's code changes on "joined", this flag stays.
function setStarting(on) {
  starting = on;
  clearTimeout(startTimer);
}

// Shows the lobby after all when the deal does not follow.
function holdLobby() {
  clearTimeout(startTimer);
  startTimer = setTimeout(() => {
    if (!starting || app.s?.phase !== 'lobby') return;
    starting = false;
    home.setBusy(false);
    screen('lobby');
    home.renderLobby(app.s);
    game.sync?.(app.s, null);
  }, START_HOLD_MS);
}

// Sound and buzz when a turn opens (turnOpens in util.js, which asks
// game.myTurn when the game has one), or when the table is asked whether an
// AI may play for someone who is gone (that asks for attention as much),
// also in a background tab; only a long backlog (a rejoin catching up) is
// history rather than news.
function turnCue(prev, next) {
  const q = next.takeover;
  const asked = !!q && !(prev?.takeover?.seat === q.seat && prev.takeover.left === q.left);
  if ((turnOpens(game, prev, next) || asked) && !app.backlog) {
    sound.play('turn');
    vibrate(15);
  }
  titleCue();
}

// The tab title says when it is your turn while you look elsewhere, and
// while the table waits for your answer to the takeover question.
function titleCue() {
  const s = app.s;
  const mine = inRoom && s && isMyTurn(game, s);
  const asked = inRoom && !!s?.takeover && s.players[s.you]?.vote == null;
  const base = inRoom && app.code ? `${game.name} · ${app.code}` : game.name;
  let want = base;
  if (document.hidden && mine) want = `● Jouw beurt · ${game.name}`;
  else if (document.hidden && asked) want = `● Vraag aan tafel · ${game.name}`;
  if (document.title !== want) document.title = want;
}

function onChat(msg) {
  if (!msg) return;
  panels.chatAdd(msg, true);
  // Juf Jannie's lessons and explanations show in the coach bubble already.
  if (app.s && msg.seat >= 0 && !msg.sys && !msg.coach && panels.chatShown(msg)) table.bubble(app.s, msg.seat, msg.text);
}

// ---------- boot ----------

function boot() {
  watchKeyboard(); // before the table listens to resizes: it reads the result
  panels.useGame(game); // before anything builds the game's tools
  panels.applyPrefs();
  table.init();
  home.init(game);
  panels.initChat();

  const unlock = () => { sound.unlock(); };
  addEventListener('pointerdown', unlock, { once: true, capture: true });
  addEventListener('keydown', unlock, { once: true, capture: true });
  document.addEventListener('visibilitychange', titleCue);
  addEventListener('online', sendLeaveLater);

  const r = location.pathname.match(ROUTE);
  screen('home');
  if (r) {
    const code = r[1].toUpperCase();
    // A seat token is a seat of ours: a reload in Snel spelen or Oefenen,
    // which may be played without a name, goes back to it. Without one the
    // invite asks for the name, and the first time for the rules of the
    // table with it.
    if (store.get('token.' + code, '') || (store.get('name', '') && rulesRead())) join(code);
    else {
      home.show();
      home.showInvite(code);
    }
  } else {
    if (location.pathname !== '/') history.replaceState(history.state, '', '/');
    home.show();
    // A game may answer links of its own (game.home.route; toepen: ?score=).
    game.home.route?.(new URLSearchParams(location.search));
  }
  net.connect();
  document.getElementById('boot')?.remove();
  document.getElementById('boot-slow')?.remove();
}

boot();
