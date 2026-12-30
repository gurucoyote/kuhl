// A child process is an EventEmitter and its pipes are streams.
const cp = require('child_process');
const { once, EventEmitter } = require('events');
const { PassThrough, Readable, Writable } = require('stream');
const { promisify } = require('util');

const self = process.execPath;
const js = (code, options) => cp.spawn(self, ['-e', code], options);
const show = async (label, f) => {
  try { console.log(label, await f()); } catch (e) { console.log(label, e.name, e.code, e.killed, e.stdout); }
};
if (process.argv[2] === 'child') process.on('message', (m) => process.send({ got: m }));
else (async () => {
  await show('classes', () => {
    const c = js('1');
    return [c instanceof cp.ChildProcess, c instanceof EventEmitter, c.stdout instanceof Readable, c.stdin instanceof Writable,
      c.stdio[1] === c.stdout, c.stdio.length, c.exitCode, c.signalCode, c.killed, c.unref(), c.stdout.unref() === c.stdout].join();
  });
  await show('all output before close', () => new Promise((done) => {
    let got = 0;
    const c = js('process.stdout.write("x".repeat(300000))');
    c.stdout.on('data', (d) => { got += d.length; });
    c.on('close', () => done(got));
  }));
  await show('pipe', async () => {
    const through = js('console.log("piped")').stdout.pipe(new PassThrough());
    through.setEncoding('utf8');
    return JSON.stringify((await once(through, 'data'))[0]);
  });
  await show('for await', async () => {
    let text = '';
    for await (const chunk of js('console.log("é")').stdout.setEncoding('utf8')) text += chunk;
    return JSON.stringify(text);
  });
  await show('stdin', () => new Promise((done) => {
    let text = '';
    const c = js('process.stdin.on("data", (d) => process.stdout.write(d))');
    c.stdout.on('data', (d) => { text += d; });
    c.on('close', () => done(text));
    c.stdin.write('a', () => c.stdin.end('b'));
  }));
  await show('removed listener', () => new Promise((done) => {
    let calls = 0;
    const c = js('1'), count = () => { calls++; };
    c.on('exit', count).removeListener('exit', count).on('close', () => done(calls));
  }));
  await show('unread output', async () => (await once(js('console.log(1)'), 'close')).join());
  await show('events', () => new Promise((done) => {
    const seen = [], c = js('process.exit(3)');
    for (const name of ['close', 'exit', 'spawn']) c.on(name, (...a) => { seen.push(name + a); if (name === 'close') done(seen.join(' ')); });
  }));
  await show('no such program', () => new Promise((done) => {
    const c = cp.spawn('kuhl-no-such-program', ['x']);
    c.on('error', (e) => done([e.code, e.syscall, e.path, e.spawnargs, c.pid].join()));
  }));
  await show('promisified', async () => JSON.stringify(await promisify(cp.execFile)(self, ['-e', 'console.log(1); console.error(2)'])));
  await show('promisified failure', () => promisify(cp.execFile)(self, ['-e', 'console.log(1); process.exit(4)']));
  await show('maxBuffer', () => promisify(cp.execFile)(self, ['-e', 'console.log("x".repeat(5000))'], { maxBuffer: 10 }));
  await show('sync input', () => cp.execFileSync(self, ['-e', 'process.stdin.pipe(process.stdout)'], { input: 'in', encoding: 'utf8' }));
  await show('sync failure', () => {
    try { cp.execFileSync(self, ['-e', 'console.log(7); process.exit(5)'], { stdio: 'pipe' }); } catch (e) { return [e.status, e.signal, String(e.stdout).trim(), e.output.length].join(); }
  });
  if (process.platform !== 'win32') {
    await show('kill', async () => {
      const c = js('setTimeout(() => {}, 9000)');
      setTimeout(() => c.kill(), 50);
      return [await once(c, 'exit'), c.exitCode, c.signalCode, c.killed, c.kill()].join();
    });
    await show('timeout', () => new Promise((done) => cp.execFile(self, ['-e', 'setTimeout(() => {}, 9000)'], { timeout: 100 }, (e) => done([e.killed, e.signal, e.code].join()))));
  }
  await show('fork', () => new Promise((done) => {
    const seen = [], c = cp.fork(__filename, ['child'], { silent: true });
    c.on('message', (m) => { seen.push(JSON.stringify(m)); c.disconnect(); });
    c.on('disconnect', () => seen.push('disconnected ' + c.connected));
    c.on('exit', (code) => done(seen.join() + ' ' + code));
    c.send({ a: 1 });
  }));
})();
