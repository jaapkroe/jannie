// The app's own part of the shell (docs/app.md#the-page-in-the-app):
// main.js imports it only inside an app, whose native shell sets
// globalThis.KJ_APP before the page's scripts run. A game against bots
// that starts at once (Snel spelen, Oefenen, a lesson) plays on the engine
// in a worker; a table with other people plays on the server. An app from
// a store has a free tier (plan.js, imported only then), whose checks
// main.js asks here (and plan.js sets app.online); without one they allow
// everything.
let plan = null;
export const allow = () => !plan || plan.allow();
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

// The worker that runs the engine, started with the first game on it and
// again after it failed or the engine stopped. The page fetches Go's
// wasm_exec.js, the worker's script and the engine itself, and starts the
// worker from a blob of the two scripts, so the worker loads nothing (an
// app's custom scheme need not serve a worker). One that fails before any
// game opened on it (a WebView that cannot run the engine) is not started
// again: each try would fetch the engine anew. Its messages are {op, id,
// data}: boot (the engine's bytes) and open, send and close to it; open
// (data: whether it opened), msg and close from it.
let worker = null; // a promise of it
let broken = false; // a worker failed before any game opened on it: this device runs no engine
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

function startWorker() {
  const get = f => fetch(new URL('../' + f, import.meta.url)).then(r => {
    if (!r.ok) throw new Error(`${f}: ${r.status}`);
    return r;
  });
  const mine = Promise.all([
    get('wasm_exec.js').then(r => r.text()),
    get('engine-worker.js').then(r => r.text()),
    get('engine.wasm').then(r => r.arrayBuffer()),
  ]).then(([go, own, wasm]) => {
    const url = URL.createObjectURL(new Blob([go, '\n', own], { type: 'text/javascript' }));
    const w = new Worker(url);
    let used = false;
    const fail = () => {
      if (!used) broken = true;
      if (worker === mine) worker = null;
      w.terminate();
      URL.revokeObjectURL(url);
      failAll();
    };
    w.onmessage = ({ data: { op, id, data } }) => {
      if (op === 'stopped') return fail();
      const c = conns.get(id);
      if (!c) return;
      if (op === 'open') {
        if (data) used = true;
        else conns.delete(id);
        c.opened(data ? {
          send: text => w.postMessage({ op: 'send', id, data: text }),
          close: () => w.postMessage({ op: 'close', id }),
        } : null);
      } else if (op === 'msg') c.recv(data);
      else if (op === 'close') {
        conns.delete(id);
        c.closed();
      }
    };
    w.onerror = fail;
    w.postMessage({ op: 'boot', wasm, fast: !!globalThis.KJ_APP?.fast }, [wasm]);
    return w;
  });
  return mine;
}

function workerConnect(recv, closed) {
  if (broken) return null;
  worker ??= startWorker();
  const id = nextId++;
  return new Promise(opened => {
    conns.set(id, { recv, closed, opened });
    worker.then(w => w.postMessage({ op: 'open', id }), () => {
      worker = null;
      broken = true;
      failAll();
    });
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
// (or KJ_APP.store 'test', a browser check), none for F-Droid.
const STORE_NAMES = { play: 'Google Play', appstore: 'de App Store', test: 'de testwinkel' };
{
  const hello = bridge ? await ask({ op: 'hello' }, 1500) : {};
  const which = globalThis.KJ_APP?.store || (hello.test ? 'test' : hello.store);
  if (which in STORE_NAMES) plan = await import('./plan.js');
  if (which === 'test') plan.init(plan.testShop(), STORE_NAMES.test);
  else if (plan) {
    plan.init({
      test: false,
      plan: () => ask({ op: 'plan' }),
      buy: () => ask({ op: 'buy' }, 600000),
      restore: () => ask({ op: 'restore' }, 60000),
    }, STORE_NAMES[which], which === 'appstore');
  }
}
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

// The socket for a game on the engine ('engine') or the server ('server').
export function socket(where) {
  if (where === 'engine') return new EngineSocket(workerConnect);
  return new WebSocket(globalThis.KJ_APP.server.replace(/^http/, 'ws') + '/ws');
}
