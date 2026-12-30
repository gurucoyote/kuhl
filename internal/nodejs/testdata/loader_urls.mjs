// An import takes a URL: escapes are decoded once, a query makes an instance of
// its own, and import.meta belongs to the module.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { createRequire } from 'node:module';
import { fileURLToPath, pathToFileURL } from 'node:url';

const root = fs.mkdtempSync(path.join(os.tmpdir(), 'kuhl url-'));
const put = (name, body) => fs.writeFileSync(path.join(root, name), body);
put('has space.mjs', 'export default "space";');
put('per%20cent.mjs', 'export default "percent";');
put('has#hash.mjs', 'export default "hash"; export const url = import.meta.url;');
put('count.mjs', 'export const n = (globalThis.count = (globalThis.count || 0) + 1); export const url = import.meta.url;');
put('count.cjs', 'module.exports = { n: (globalThis.cjs = (globalThis.cjs || 0) + 1) };');
put('meta.mjs', 'import.meta.kept = 1; export const read = () => import.meta.kept; export const meta = import.meta; export const same = import.meta === meta;');
put('static.mjs', 'import { n as a } from "./count.mjs?s=/x"; import { n as b } from "./count.mjs?s=/x"; import c from "./has%20space.mjs"; export default [a === b, c].join();');
put('use.mjs', 'export const imp = (s) => import(s); export const resolve = (s) => import.meta.resolve(s);');
put('sub.txt', 'text');

const base = pathToFileURL(root + '/');
const { imp, resolve } = await import(new URL('use.mjs', base));
const show = async (label, f) => {
  try { console.log(label, await f()); } catch (e) { console.log(label, e.name, e.code); }
};
await show('space', async () => (await imp('./has%20space.mjs')).default);
await show('percent', async () => (await imp('./per%2520cent.mjs')).default);
await show('hash', async () => { const m = await imp('./has%23hash.mjs'); return m.default + ' ' + m.url.split('/').pop(); });
await show('url object', async () => (await imp(new URL('per%2520cent.mjs', base))).default);
await show('query', async () => {
  const a = await imp('./count.mjs?1'), b = await imp('./count.mjs?2'), c = await imp('./count.mjs?1'), d = await imp('./count.mjs#x/y');
  return [a.n, b.n, c.n, d.n, a === c, a.url.split('/').pop()].join();
});
await show('query of cjs', async () => [(await imp('./count.cjs?1')).default.n, (await imp('./count.cjs?2')).default.n].join());
await show('static', async () => (await imp('./static.mjs')).default);
await show('meta', async () => {
  const m = await imp('./meta.mjs');
  return [m.read(), m.same, Object.getPrototypeOf(m.meta), typeof m.meta.url, path.basename(m.meta.filename), m.meta.dirname === root].join();
});
await show('resolve', () => ['./none.mjs?q', 'fs', 'node:path', '../x'].map((s) => resolve(s).replace(base.href, '')).slice(0, 3).join());
await show('resolve missing', () => resolve('no-such-package'));
for (const spec of ['file:///a%2Fb.mjs', 'http://127.0.0.1/x.mjs', './none.mjs']) await show(spec, () => imp(spec));

for (const p of ['/a b/#?%x/é', '/a/b/', "/[x]{y}^`~!$&'()*+,;=:@"]) console.log(new URL(pathToFileURL(p)).pathname.replace(/^\/[A-Za-z]:/, ''));
for (const u of ['http://a/', 'file:///a%2Fb', 'nix']) await show(u, () => fileURLToPath(u));
console.log(fs.readFileSync(new URL('sub.txt', base), 'utf8'), fileURLToPath(new URL('sub.txt', base)) === path.join(root, 'sub.txt'));
console.log(fs.realpathSync(createRequire(new URL('use.mjs', base)).resolve('./count.cjs')) === path.join(fs.realpathSync(root), 'count.cjs'));
fs.rmSync(root, { recursive: true });
