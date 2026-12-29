// A Date written with utimes comes back equal: playwright's directory lock
// compares the two, and one millisecond less means "someone else took it".
const fs = require('fs'), os = require('os'), path = require('path');
const file = path.join(fs.mkdtempSync(path.join(os.tmpdir(), 'mtime-')), 'f');
fs.writeFileSync(file, '');
let wrong = 0;
for (let ms = 1798559055000; ms < 1798559056000; ms++) {
  fs.utimesSync(file, new Date(ms), new Date(ms));
  if (fs.statSync(file).mtime.getTime() !== ms) wrong++;
}
fs.rmSync(path.dirname(file), { recursive: true });
console.log('wrong', wrong);
console.log(require('util').formatWithOptions({ colors: false }, '%s=%d', 'a', 1));
