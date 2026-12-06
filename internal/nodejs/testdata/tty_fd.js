// Regression for the descriptor bug: isatty(1) used to wrap the real stdout in
// an os.File whose finalizer closed it, so after a garbage collection every
// later write vanished while the script kept running. Run with GOGC=1 to make
// the collection happen inside the test.
const tty = require("tty");

console.log("start", tty.isatty(1));

for (let i = 0; i < 200; i++) {
  tty.isatty(1);
  tty.isatty(2);
  tty.isatty(0);
}

const junk = [];
for (let i = 0; i < 50000; i++) {
  junk.push({ i: i, s: "value-" + i });
}

console.log("after", junk.length, tty.isatty(1));
