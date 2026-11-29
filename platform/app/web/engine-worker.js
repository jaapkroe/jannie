// The app's engine (docs/app.md#the-engine): the game's server, built for
// js/wasm, in this worker. The page (js/mobile.js) opens connections to it
// with {op, id, data} messages: open, send and close; it answers open
// (data: whether it opened), msg and close. A ?fast in the worker's address
// runs the engine at test pace (-fast).
importScripts('wasm_exec.js');

const go = new Go();
go.argv = ['engine', ...(location.search.includes('fast') ? ['-fast'] : [])];
const ready = fetch('engine.wasm')
  .then(r => r.arrayBuffer())
  .then(b => WebAssembly.instantiate(b, go.importObject))
  .then(({ instance }) => {
    go.run(instance);
    return globalThis.engine;
  });

const conns = new Map(); // id -> the engine's {send, close}

function handle(engine, { op, id, data }) {
  if (op === 'open') {
    const h = engine.connect(text => postMessage({ op: 'msg', id, data: text }), () => {
      conns.delete(id);
      postMessage({ op: 'close', id });
    });
    if (h) conns.set(id, h);
    postMessage({ op: 'open', id, data: !!h });
  } else if (op === 'send') conns.get(id)?.send(data);
  else if (op === 'close') conns.get(id)?.close();
}

// In order: every message waits for the same engine.
onmessage = ({ data }) => {
  ready.then(engine => handle(engine, data), () => {
    if (data.op === 'open') postMessage({ op: 'open', id: data.id, data: false });
  });
};
