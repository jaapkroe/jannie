// The app's own part of the shell (docs/app.md#the-page-in-the-app):
// main.js imports it only inside an app, whose native shell sets
// globalThis.KJ_APP before the page's scripts run. A game against bots
// that starts at once (Snel spelen, Oefenen, a lesson, Spelen tegen de AI
// in Nieuw spel) plays on the engine, in a worker or natively through the
// shell; a table with other people plays on the server. An app from
// a store has a free tier (plan.js, imported only then), unless the game's
// app is free (KJ_APP.free, docs/app.md#a-free-app); the tier's checks
// main.js asks here (and plan.js sets app.online); without one they allow
// everything.
let plan = null;
export const allow = () => !plan || plan.allow();
// Whether this device cannot run the engine: one failed before any game
// opened on it, and the page stops trying.
export const engineBroken = () => broken;
export const fixOpts = opts => (plan ? plan.fixOpts(opts) : opts);
export const seen = (prev, next) => plan?.seen(prev, next);

const CONNECTING = 0;
const OPEN = 1;
const CLOSING = 2;
const CLOSED = 3;

// EngineSocket has what main.js and the e2e simulator use of a WebSocket,
// over a connection to the engine. connect(recv, closed) opens one and
// gives (or promises) {send(text), close()}, or null when it could not;
// recv(text) gets each message, and closed() is called once it ends.
export class EngineSocket {
  static CONNECTING = CONNECTING;
  static OPEN = OPEN;
  static CLOSING = CLOSING;
  static CLOSED = CLOSED;

  constructor(connect) {
    this.readyState = CONNECTING;
    this.onopen = this.onmessage = this.onclose = this.onerror = null;
    this.handle = null;
    this.early = []; // messages that came before the open was told
    let h;
    try {
      h = connect(text => this.recv(text), () => this.ended(1000));
    } catch {
      h = null;
    }
    Promise.resolve(h).then(h => this.opened(h), () => this.ended(1006));
  }

  opened(h) {
    if (!h) return this.ended(1006);
    if (this.readyState !== CONNECTING) {
      try { h.close(); } catch { /* already closed */ }
      return;
    }
    this.handle = h;
    this.readyState = OPEN;
    this.onopen?.({ type: 'open' });
    const early = this.early;
    this.early = null;
    for (const text of early) this.recv(text);
  }

  recv(text) {
    if (this.early) this.early.push(text);
    else if (this.readyState === OPEN) this.onmessage?.({ type: 'message', data: text });
  }

  ended(code) {
    if (this.readyState === CLOSED) return;
    this.readyState = CLOSED;
    this.handle = null;
    this.onclose?.({ type: 'close', code, reason: '', wasClean: code === 1000 });
  }

  send(text) {
    if (this.readyState !== OPEN) throw new Error('EngineSocket is not open');
    this.handle.send(String(text));
  }

  close() {
    if (this.readyState >= CLOSING) return;
    const h = this.handle;
    this.readyState = CLOSING;
    if (h) h.close();
    else this.ended(1000); // still connecting: opened() closes it when it comes
  }
}

// The engine, started with the first game on it and again after it failed
// or stopped: the game's server in a worker as WebAssembly, or, when the
// shell runs it natively (hello's engine, docs/app.md#the-native-engine),
// through the shell. Both speak the worker's messages {op, id, data}: boot
// and open, send and close to it; open (data: whether it opened), msg and
// close from it, and stopped when it failed or ended. One that fails
// before any game opened on it (a device that cannot run it) is not
// started again: each try would fetch or start it anew.
let engine = null; // a promise of the running one: {post(m), end()}
let current = null; // the running one, once it runs
let broken = false; // an engine failed before any game opened on any: this device runs none
let worked = false; // a game opened on an engine of this page: the device can run it
let nextId = 1;
const conns = new Map(); // id -> {recv, closed, opened}

function failAll() {
  const all = [...conns.values()];
  conns.clear();
  for (const c of all) {
    c.opened(null);
    c.closed();
  }
}

// An engine e ({post(m), end()}) as the page uses it, now running: e gets
// fromEngine, which takes its messages, and fail, which ends it.
function running(e) {
  current = e;
  const fail = () => {
    if (!worked) broken = true;
    if (current === e) current = engine = null;
    e.end();
    failAll();
  };
  e.fail = fail;
  e.fromEngine = ({ op, id, data }) => {
    if (op === 'stopped') return fail();
    const c = conns.get(id);
    if (!c) return;
    if (op === 'open') {
      if (data) worked = true;
      else conns.delete(id);
      c.opened(data ? {
        send: text => e.post({ op: 'send', id, data: text }),
        close: () => e.post({ op: 'close', id }),
      } : null);
    } else if (op === 'msg') c.recv(data);
    else if (op === 'close') {
      conns.delete(id);
      c.closed();
    }
  };
  return e;
}

// The worker: the page fetches Go's wasm_exec.js, the worker's script and
// the engine itself, and starts the worker from a blob of the two scripts,
// so the worker loads nothing (an app's custom scheme need not serve a
// worker).
function startWorker() {
  const get = f => fetch(new URL('../' + f, import.meta.url)).then(r => {
    if (!r.ok) throw new Error(`${f}: ${r.status}`);
    return r;
  });
  return Promise.all([
    get('wasm_exec.js').then(r => r.text()),
    get('engine-worker.js').then(r => r.text()),
    get('engine.wasm').then(r => r.arrayBuffer()),
  ]).then(([go, own, wasm]) => {
    const url = URL.createObjectURL(new Blob([go, '\n', own], { type: 'text/javascript' }));
    const w = new Worker(url);
    const e = {
      post: m => w.postMessage(m),
      end: () => {
        w.terminate();
        URL.revokeObjectURL(url);
      },
    };
    running(e);
    w.onmessage = ({ data }) => e.fromEngine(data);
    w.onerror = () => e.fail();
    w.postMessage({ op: 'boot', wasm, fast: !!globalThis.KJ_APP?.fast }, [wasm]);
    return e;
  });
}

// The native engine: the shell starts it anew at boot and passes the
// messages on, each as {op: 'engine', m} both ways; end stops it.
let native = null; // the running native engine, for the shell's messages
function startNative() {
  const e = {
    post: m => post({ op: 'engine', m }),
    end: () => {
      if (native === e) native = null;
      post({ op: 'engine', m: { op: 'end' } });
    },
  };
  native = running(e);
  e.post({ op: 'boot', fast: !!globalThis.KJ_APP?.fast });
  return Promise.resolve(e);
}

function engineConnect(recv, closed) {
  if (broken) return null;
  if (!engine) {
    // A shell that did not answer hello in time is asked again: its answer
    // says which engine it has.
    engine = (bridge && !hello.platform ? ask({ op: 'hello' }) : Promise.resolve(hello))
      .then(h => (h.engine ? startNative() : startWorker()));
    const mine = engine;
    mine.catch(() => {
      if (engine === mine) engine = null;
      if (!worked) broken = true;
      failAll();
    });
  }
  const id = nextId++;
  return new Promise(opened => {
    conns.set(id, { recv, closed, opened });
    engine.then(e => e.post({ op: 'open', id }), () => {});
  });
}

// The native shell's side: KJNative, a web message listener the Android
// shell gives the app's origin alone (docs/app.md#android), or the iOS
// shell's message handler kj (docs/app.md#ios).
const android = globalThis.KJNative;
const ios = globalThis.webkit?.messageHandlers?.kj;
const bridge = android || ios;
function post(m) {
  try {
    if (android) android.postMessage(JSON.stringify(m));
    else ios?.postMessage(m)?.catch?.(() => {});
  } catch { /* no shell */ }
}

// A file's bytes as base64, for a message to the shell.
const base64 = f => new Promise((done, fail) => {
  const r = new FileReader();
  r.onload = () => done(String(r.result).split(',')[1] || '');
  r.onerror = fail;
  r.readAsDataURL(f);
});

// Asks the shell: a promise of its answer, {} without one within ms. On
// Android the answer comes back as a message with the question's id; on
// iOS as the promise of postMessage.
let nextAsk = 1;
const asked = new Map(); // id -> resolve
if (android) {
  android.onmessage = e => {
    let m;
    try { m = JSON.parse(e.data); } catch { return; }
    if (m?.op === 'engine') return native?.fromEngine(m.m || {});
    asked.get(m?.id)?.(m);
    asked.delete(m?.id);
  };
}
function ask(m, ms = 5000) {
  return new Promise(done => {
    const timer = setTimeout(() => done({}), ms);
    const answer = r => { clearTimeout(timer); done(r && typeof r === 'object' ? r : {}); };
    try {
      if (ios) ios.postMessage(m).then(answer, () => answer({}));
      else if (android) {
        const id = nextAsk++;
        asked.set(id, answer);
        android.postMessage(JSON.stringify({ ...m, id }));
      } else answer({});
    } catch {
      answer({});
    }
  });
}

// The free tier, by the shell's store (hello): Google Play or the App
// Store asked through the shell, a test store in a build with none to ask
// (or KJ_APP.store 'test', a browser check), none for F-Droid and none in
// a free game's app (KJ_APP.free), whatever its store.
const STORE_NAMES = { play: 'Google Play', appstore: 'de App Store', test: 'de testwinkel' };
const hello = bridge ? await ask({ op: 'hello' }, 1500) : {};
{
  const which = globalThis.KJ_APP?.store || (hello.test ? 'test' : hello.store);
  if (which in STORE_NAMES && !globalThis.KJ_APP?.free) {
    plan = await import('./plan.js');
    if (which === 'test') plan.init(plan.testShop(), STORE_NAMES.test);
    else {
      plan.init({
        test: false,
        plan: () => ask({ op: 'plan' }),
        buy: () => ask({ op: 'buy' }, 600000),
        restore: () => ask({ op: 'restore' }, 60000),
      }, STORE_NAMES[which], which === 'appstore');
    }
  }
}
// Whether the page has chat: not on a platform the game's app leaves it
// out on (KJ_APP.noChat, from APP_NO_CHAT; docs/app.md#chat-in-the-app).
// The platform is the shell's bridge, known without waiting for hello, or
// KJ_APP.platform in a browser check.
const platform = globalThis.KJ_APP?.platform || (ios ? 'ios' : android ? 'android' : '');
export const chat = !(globalThis.KJ_APP?.noChat || []).includes(platform);
if (bridge) {
  // A webview without Web Share: the shell's share sheet instead. Android's
  // shell also takes a PNG (Deel uitslag), as base64.
  if (!navigator.share) {
    navigator.share = async ({ title = '', text = '', url = '', files = [] } = {}) =>
      post({ op: 'share', text: text || title, url, png: files[0] && android ? await base64(files[0]) : '' });
    if (android) navigator.canShare = ({ files = [] } = {}) => files.length <= 1 && files.every(f => f.type === 'image/png');
  }
  // The screen stays on at a table (main.js sets in-room on the body).
  let awake = false;
  new MutationObserver(() => {
    const on = document.body.classList.contains('in-room');
    if (on !== awake) post({ op: 'awake', on: (awake = on) });
  }).observe(document.body, { attributes: true, attributeFilter: ['class'] });
}

// The socket for a game on the engine ('engine') or the server ('server'),
// which hears the app's build (KJ_APP.build) and turns away one too old
// for it (docs/server.md#apps-and-versions).
export function socket(where) {
  if (where === 'engine') return new EngineSocket(engineConnect);
  const { server, build } = globalThis.KJ_APP;
  return new WebSocket(server.replace(/^http/, 'ws') + '/ws' + (Number.isInteger(build) ? `?app=${build}` : ''));
}
