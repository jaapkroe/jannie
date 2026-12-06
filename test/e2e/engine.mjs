#!/usr/bin/env node
// Plays a game's e2e simulator against its engine, as in an app: the
// server built for js/wasm (docs/app.md#the-engine), run in this process,
// or with --native PROGRAM its native engine (docs/app.md#the-native-engine),
// run as a process of its own over its input and output, as the Android
// shell runs it. Node's WebSocket is replaced by the app's EngineSocket
// (platform/web/js/mobile.js) over the engine's connections. DIR is an app
// bundle (scripts/app-bundle); the simulator's flags follow its path, and
// with none it plays its standard suite. No dependencies.
//   node test/e2e/engine.mjs build/app/klaverjas/www test/e2e/sim.mjs [flags]
//   node test/e2e/engine.mjs --native build/engine/G/x86_64/libengine.so build/app/G/www SIM
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import readline from 'node:readline';
import { pathToFileURL } from 'node:url';

const argv = process.argv.slice(2);
const nativeFlag = argv[0] === '--native';
const native = nativeFlag ? argv.splice(0, 2)[1] : '';
const [dir, sim, ...flags] = argv;
if (!dir || !sim || (nativeFlag && !native)) {
  console.error('usage: engine.mjs [--native PROGRAM] BUNDLE SIM [the simulator\'s flags]');
  process.exit(2);
}

// connect(recv, closed) of the engine, as EngineSocket takes it.
let connect;
if (native) {
  // The worker's messages, one JSON object a line. The engine ends with
  // its input, so with this process.
  const engine = spawn(path.resolve(native), ['-engine', '-fast'], { stdio: ['pipe', 'pipe', 'inherit'] });
  engine.on('exit', code => {
    console.error(`the native engine ended (${code})`);
    process.exit(1);
  });
  const conns = new Map(); // id -> {recv, closed, opened}
  const write = m => engine.stdin.write(JSON.stringify(m) + '\n');
  readline.createInterface({ input: engine.stdout }).on('line', line => {
    const { op, id, data } = JSON.parse(line);
    const c = conns.get(id);
    if (!c) return;
    if (op === 'open') {
      if (!data) conns.delete(id);
      c.opened(data ? { send: text => write({ op: 'send', id, data: text }), close: () => write({ op: 'close', id }) } : null);
    } else if (op === 'msg') c.recv(data);
    else if (op === 'close') {
      conns.delete(id);
      c.closed();
    }
  });
  let next = 1;
  connect = (recv, closed) => new Promise(opened => {
    const id = next++;
    conns.set(id, { recv, closed, opened });
    write({ op: 'open', id });
  });
  console.log(`native engine ${native}`);
} else {
  await import(pathToFileURL(path.resolve(dir, 'wasm_exec.js')));
  const go = new globalThis.Go();
  go.argv = ['engine', '-fast'];
  const { instance } = await WebAssembly.instantiate(fs.readFileSync(path.join(dir, 'engine.wasm')), go.importObject);
  go.run(instance);
  const { engine } = globalThis;
  if (!engine?.connect) {
    console.error(`${dir}/engine.wasm set no globalThis.engine`);
    process.exit(1);
  }
  connect = (recv, closed) => engine.connect(recv, closed);
  console.log(`engine ${engine.version}`);
}
const { EngineSocket } = await import('../../platform/web/js/mobile.js');
globalThis.WebSocket = class extends EngineSocket {
  constructor() { super(connect); }
};
// The simulator reads its flags from process.argv; a URL alone plays its
// standard suite, and the engine's socket ignores it. e2eEngine tells it
// that it plays an app's engine, which has the game's table alone (toepen's
// score sheets are the server's, in the app too).
globalThis.e2eEngine = true;
process.argv = [process.argv[0], sim, ...(flags.length ? flags : ['http://engine'])];
await import(pathToFileURL(path.resolve(sim)));
