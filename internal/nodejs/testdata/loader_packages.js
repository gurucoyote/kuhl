// How a package answers require() and import(): the order its manifest gives
// the conditions, patterns, closed subpaths, "imports" and its own name.
const fs = require('fs'), path = require('path'), os = require('os');
const { pathToFileURL } = require('url');
const root = fs.mkdtempSync(path.join(os.tmpdir(), 'kuhl-pkg-'));
const put = (name, body) => {
  const file = path.join(root, name);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, typeof body === 'string' ? body : JSON.stringify(body));
};
const cond = 'node_modules/cond/', self = 'node_modules/self/';
put(cond + 'package.json', {
  name: 'cond',
  exports: {
    '.': { node: './node.js', import: './esm.mjs', require: './cjs.js' },
    './order': { default: './cjs.js', import: './esm.mjs' },
    './nested': { browser: './no.js', node: { deno: './no.js' }, default: './cjs.js' },
    './sync': { 'module-sync': './esm.mjs', default: './cjs.js' },
    './list': ['not-a-path', './cjs.js'],
    './f/*': './files/*.js',
    './f/in/*': './files/deep/*.js',
    './f/*.js': './files/*.js',
    './f/secret/*': null,
    './closed': { node: null, default: './cjs.js' },
  },
});
put(cond + 'node.js', 'module.exports = "node";');
put(cond + 'cjs.js', 'module.exports = "cjs";');
put(cond + 'esm.mjs', 'export default "esm";');
put(cond + 'files/a.js', 'module.exports = "files/a";');
put(cond + 'files/in/a.js', 'module.exports = "files/in/a";');
put(cond + 'files/deep/a.js', 'module.exports = "files/deep/a";');
put(cond + 'files/secret/a.js', 'module.exports = "secret";');
put(self + 'package.json', {
  name: 'self',
  exports: { '.': './index.js', './part': './lib/part.js' },
  imports: {
    '#dep': { import: './lib/dep.mjs', default: './lib/dep.js' },
    '#lib/*': './lib/*.js',
    '#cond': 'cond/order',
    '#fs': 'fs',
    '#url': 'node:fs',
    '#out': '../cond/cjs.js',
  },
});
put(self + 'lib/part.js', 'module.exports = "part";');
put(self + 'lib/dep.js', 'module.exports = "dep";');
put(self + 'lib/dep.mjs', 'export default "dep.mjs";');
put(self + 'index.js', `exports.ask = (id) => require(id); exports.imp = (id) => import(id);
exports.where = (id) => require.resolve(id);`);
put(self + 'static.mjs', 'import a from "#dep"; import b from "self/part"; import { readFileSync } from "#fs"; export default a + b + typeof readFileSync + typeof await 1;');
put('main.js', 'exports.ask = (id) => require(id); exports.imp = (id) => import(id);');

const main = require(path.join(root, 'main.js')), inside = require(path.join(root, self + 'index.js'));
const show = (v) => (typeof v === 'object' && v && v.default !== undefined ? v.default : v);
const text = (v) => (typeof v === 'object' ? 'object' : v);
(async () => {
  const ask = async (label, from, id) => {
    let r, i;
    try { r = text(show(from.ask(id))); } catch (e) { r = e.code; }
    try { i = text(show(await from.imp(id))); } catch (e) { i = e.code; }
    console.log(label, id, 'require:', r, 'import:', i);
  };
  for (const sub of ['', '/order', '/nested', '/sync', '/list', '/f/a', '/f/a.js', '/f/in/a', '/f/secret/a', '/closed', '/missing']) {
    await ask('main', main, 'cond' + sub);
  }
  for (const id of ['#dep', '#lib/part', '#cond', '#url', '#none', '#', 'self/part', 'self/lib/part.js']) await ask('self', inside, id);
  // require() of a core module through "imports" fails in node 22 itself.
  console.log(typeof (await inside.imp('#fs')).readFileSync);
  await ask('main', main, '#dep');
  console.log((await main.imp(pathToFileURL(path.join(root, self, 'static.mjs')).href)).default);
  console.log(path.relative(root, inside.where('#dep')).split(path.sep).join('/'));
  fs.rmSync(root, { recursive: true });
})();
