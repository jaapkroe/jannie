#!/usr/bin/env node
// Plays a game's e2e simulator against its engine: the server built for
// js/wasm as in an app (docs/app.md#the-engine), run in this process, with
// Node's WebSocket replaced by the app's EngineSocket (platform/web/js/
// mobile.js) over the engine's connect. DIR is an app bundle
// (scripts/app-bundle); the simulator's flags follow its path, and with
// none it plays its standard suite. No dependencies.
//   node test/e2e/engine.mjs build/app/klaverjas/www test/e2e/sim.mjs [flags]
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

const [dir, sim, ...flags] = process.argv.slice(2);
if (!dir || !sim) {
  console.error('usage: engine.mjs BUNDLE SIM [the simulator\'s flags]');
  process.exit(2);
}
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
const { EngineSocket } = await import('../../platform/web/js/mobile.js');
globalThis.WebSocket = class extends EngineSocket {
  constructor() { super((recv, closed) => engine.connect(recv, closed)); }
};
console.log(`engine ${engine.version}`);
// The simulator reads its flags from process.argv; a URL alone plays its
// standard suite, and the engine's socket ignores it.
process.argv = [process.argv[0], sim, ...(flags.length ? flags : ['http://engine'])];
await import(pathToFileURL(path.resolve(sim)));
