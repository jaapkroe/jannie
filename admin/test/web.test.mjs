// The admin page's sources (admin/web): no HTML parsed from text and no
// style attribute anywhere (names, feedback and User-Agents are typed by
// players; the CSP allows no inline style), nothing from another origin,
// and a search sent only in a POST's body. Milliseconds.
//   node --test admin/test/web.test.mjs
import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const WEB = path.join(path.dirname(fileURLToPath(import.meta.url)), '..', 'web');
const FILES = fs.readdirSync(WEB, { recursive: true }).map(f => path.join(WEB, f)).filter(f => fs.statSync(f).isFile());
const text = f => fs.readFileSync(f, 'utf8');

test('the page has its files', () => {
  const names = FILES.map(f => path.relative(WEB, f).split(path.sep).join('/'));
  for (const f of ['index.html', 'favicon.svg', 'css/admin.css', 'js/main.js', 'js/fmt.js', 'js/ui.js', 'js/art.js', 'js/charts.js',
    'js/screens/start.js', 'js/screens/stats.js', 'js/screens/klassement.js', 'js/screens/matches.js', 'js/screens/match.js',
    'js/screens/feedback.js', 'js/screens/meldingen.js']) assert.ok(names.includes(f), f);
});

test('no HTML from text, no style attribute', () => {
  for (const f of FILES.filter(f => /\.(js|html|svg)$/.test(f))) {
    for (const bad of ['innerHTML', 'outerHTML', 'insertAdjacentHTML', 'document.write', "setAttribute('style'", 'style=', '<style']) {
      assert.ok(!text(f).includes(bad), `${path.relative(WEB, f)}: ${bad}`);
    }
  }
});

test('nothing from another origin, no inline script', () => {
  for (const f of FILES.filter(f => /\.(js|html|css)$/.test(f))) {
    assert.ok(!/(?:src|href)=["']?(?:https?:)?\/\//.test(text(f)), path.relative(WEB, f));
    assert.ok(!/@import|url\(\s*["']?(?:https?:)?\/\//.test(text(f)), path.relative(WEB, f));
  }
  assert.ok(!/<script(?![^>]*\bsrc=)/.test(text(path.join(WEB, 'index.html'))));
});

test('a search goes in a POST body, never in a URL\'s query', () => {
  // The code without its comments, which show a fragment as an example.
  const src = FILES.filter(f => f.endsWith('.js')).map(text).join('\n').replace(/^\s*\/\/.*$/gm, '');
  assert.ok(/api\('\/api\/search', \{/.test(src));
  assert.ok(!/[?&](?:q|name|naam|ip)=/.test(src));
  for (const m of src.matchAll(/query\(([^)]*)\)/g)) assert.ok(!/\bq\b/.test(m[1]), m[0]);
});
