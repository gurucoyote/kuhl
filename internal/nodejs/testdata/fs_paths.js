// What fs takes for a path, and what it refuses before asking the system.
const fs = require('fs'), path = require('path'), os = require('os'), { pathToFileURL } = require('url');
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'kuhl fs-'));
const file = path.join(dir, 'a b.txt');
const show = (label, f) => {
  try { console.log(label, f()); } catch (e) { console.log(label, e.name, e.code, e.message); }
};
fs.writeFileSync(pathToFileURL(file), 'text');
show('url', () => fs.readFileSync(pathToFileURL(file), 'utf8'));
show('buffer', () => fs.readFileSync(Buffer.from(file), 'utf8'));
show('bytes', () => fs.existsSync(new Uint8Array(Buffer.from(file))));
for (const bad of [undefined, null, 5.5, true, {}, [], () => 1, 10n]) show('stat', () => fs.statSync(bad));
show('mkdir', () => fs.mkdirSync(5));
show('rename', () => fs.renameSync(file));
show('exists', () => [fs.existsSync(), fs.existsSync({}), fs.existsSync(5)].join());
show('null byte', () => fs.readFileSync('a\0b'));
show('scheme', () => fs.readFileSync(new URL('http://a/b')));
show('escaped slash', () => fs.readFileSync(new URL('file:///a%2Fb')));
const fd = fs.openSync(file, 'w+');
fs.writeFileSync(fd, 'through the descriptor\n');
fs.closeSync(fd);
const again = fs.openSync(file, 'r');
show('descriptor', () => fs.readFileSync(again, 'utf8').trim());
fs.closeSync(again);
fs.writeFileSync(1, 'to stdout\n');
fs.promises.readFile(undefined).catch((e) => console.log('promise', e.name, e.code)).then(() => fs.rmSync(dir, { recursive: true }));
