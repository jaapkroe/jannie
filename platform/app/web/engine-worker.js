// The app's engine (docs/app.md#the-engine): the game's server, built for
// js/wasm, in this worker. The page (js/mobile.js) starts it from a blob of
// Go's wasm_exec.js and this script, and sends {op, id, data} messages:
// boot first, with the engine's bytes, then open, send and close. It answers
// open (data: whether it opened), msg and close, and stopped when the engine
// failed or ended, after which the page starts a new worker.
const go = new Go();
const conns = new Map(); // id -> the engine's {send, close}
let ready = null;

function boot({ wasm, fast }) {
  go.argv = ['engine', ...(fast ? ['-fast'] : [])];
  ready = WebAssembly.instantiate(wasm, go.importObject).then(({ instance }) => {
    // Running, main has set globalThis.engine and waits; it never returns.
    go.run(instance).then(() => postMessage({ op: 'stopped' }));
    if (!globalThis.engine?.connect) throw new Error('the engine did not start');
    return globalThis.engine;
  });
  ready.catch(() => postMessage({ op: 'stopped' }));
}

function handle(engine, { op, id, data }) {
  if (op === 'open') {
    let h = null;
    try {
      h = engine.connect(text => postMessage({ op: 'msg', id, data: text }), () => {
        conns.delete(id);
        postMessage({ op: 'close', id });
      });
    } catch {
      h = null;
    }
    if (h) conns.set(id, h);
    postMessage({ op: 'open', id, data: !!h });
  } else if (op === 'send') conns.get(id)?.send(data);
  else if (op === 'close') conns.get(id)?.close();
}

// In order: every message waits for the same engine.
onmessage = ({ data }) => {
  if (data.op === 'boot') return boot(data);
  ready.then(engine => handle(engine, data), () => {
    if (data.op === 'open') postMessage({ op: 'open', id: data.id, data: false });
  });
};
