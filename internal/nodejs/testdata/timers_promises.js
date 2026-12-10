// node:timers/promises, run under node and under kuhl, output compared. The
// abort cases print name and code only; what matters is that the timer is
// cleared and the loop ends.
"use strict";
var tp = require("timers/promises");

(async function () {
  console.log("names", Object.keys(tp).sort().join(","));
  console.log("timeout", await tp.setTimeout(5, "v"));
  console.log("immediate", await tp.setImmediate("i"));

  var ac = new AbortController();
  setTimeout(function () { ac.abort(); }, 5);
  try {
    await tp.setTimeout(50, "x", { signal: ac.signal });
    console.log("abort", "no-throw");
  } catch (e) {
    console.log("abort", e.name, e.code);
  }

  var rounds = 0;
  for await (const value of tp.setInterval(2, "t")) {
    void value;
    rounds++;
    if (rounds === 3) break;
  }
  console.log("interval", rounds);

  var ac2 = new AbortController();
  setTimeout(function () { ac2.abort(); }, 5);
  var seen = 0;
  try {
    for await (const value of tp.setInterval(2, "u", { signal: ac2.signal })) {
      void value;
      seen++;
    }
    console.log("iter-abort", "no-throw");
  } catch (e) {
    console.log("iter-abort", e.name, seen > 0);
  }

  console.log("wait", await tp.scheduler.wait(2));
  console.log("yield", await tp.scheduler.yield());
})();
