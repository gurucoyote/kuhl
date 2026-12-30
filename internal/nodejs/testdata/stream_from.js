// Readable.from pulls lazily from every kind of iterable.
const { Readable } = require('stream');
const run = async (label, f) => {
  try { console.log(label, await f()); } catch (e) { console.log(label, e.name, e.code, e.message.slice(0, 80)); }
};
const all = async (r) => {
  const out = [];
  for await (const x of r) out.push(x);
  return JSON.stringify(out);
};
let made = 0, closed = 0;
function* endless() { try { for (;;) yield ++made; } finally { closed++; } }
async function* later() { yield 1; await null; yield 2; }
(async () => {
  await run('endless', async () => {
    const got = [];
    for await (const x of Readable.from(endless())) if (got.push(x) === 3) break;
    return got.join() + ' made few ' + (made < 10) + ' closed ' + closed;
  });
  await run('destroyed', () => new Promise((done) => {
    const r = Readable.from(endless());
    r.once('data', () => r.destroy());
    r.on('close', () => done('closed ' + closed));
  }));
  await run('string', () => all(Readable.from('abc')));
  await run('empty string', () => all(Readable.from('')));
  await run('bytes', () => all(Readable.from(new Uint8Array([1, 2]))));
  await run('set', () => all(Readable.from(new Set([1, 2]))));
  await run('empty', () => all(Readable.from([])));
  await run('promises', () => all(Readable.from([Promise.resolve(1), 2])));
  await run('async', () => all(Readable.from(later())));
  await run('stream', () => all(Readable.from(Readable.from(['a', 'b']))));
  await run('options', () => [Readable.from(['a']).readableHighWaterMark, Readable.from(['a'], { objectMode: false, highWaterMark: 9 }).readableHighWaterMark].join());
  await run('encoding', () => all(Readable.from([Buffer.from('é')], { objectMode: false, encoding: 'utf8' })));
  await run('throws', () => all(Readable.from((function* () { yield 1; throw new Error('boom'); })())));
  await run('rejects', () => all(Readable.from([Promise.reject(new Error('no'))])));
  await run('null item', () => all(Readable.from([1, null])));
  for (const bad of [5, undefined, null]) await run('bad', () => Readable.from(bad));
  await run('big', async () => {
    let n = 0;
    for await (const x of Readable.from(Array.from({ length: 20000 }, (_, i) => i))) n += x;
    return n;
  });
})();
