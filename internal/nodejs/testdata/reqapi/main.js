// require.resolve, require.cache, require.main, a shebang in a required file
// and a broken .json; every line must match node.
const path = require('path');
const rel = (p) => path.relative(__dirname, p);
console.log('main', require.main === module, rel(require.main.filename));
console.log('shebang', require('./tool'));
try {
  require('./bad.json');
} catch (e) {
  console.log('bad json', e.name, e.code, rel(e.message.slice(0, e.message.indexOf(': '))));
}
console.log('resolve', rel(require.resolve('./tool')), require.resolve('fs'), require.resolve('node:path'));
console.log('resolve paths', rel(require.resolve('./tool', { paths: [__dirname] })));
try {
  require.resolve('./nope');
} catch (e) {
  console.log('resolve missing', e.code);
}
console.log('not executed', typeof globalThis.runs);
const first = require('./counter');
console.log('counter', JSON.stringify(first), require('./counter') === first);
const key = require.resolve('./counter');
console.log('cached', key in require.cache, require.cache[key].exports === first);
console.log('keys', JSON.stringify(Object.keys(require.cache).map(rel).sort()));
delete require.cache[key];
console.log('after delete', key in require.cache, require('./counter').runs);
