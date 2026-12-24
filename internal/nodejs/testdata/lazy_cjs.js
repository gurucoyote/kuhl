"use strict";

// A CommonJS file that goja cannot parse as is (async function*); the loader
// downlevels it in memory and runs it, so no kpm transpile step is needed. The
// downlevel must not move line numbers in a stack trace, and its helpers
// (__await, __asyncGenerator, ...) stay inside the module.
const { numbers, boom } = require("./lazy_cjs/mod.cjs");

try {
  boom();
} catch (e) {
  const m = /mod\.cjs:(\d+)/.exec(e.stack);
  console.log("throw-line=" + (m && m[1]));
}
console.log("helpers-leaked=" + Object.keys(globalThis).filter((k) => /^__(await|asyncGenerator|knownSymbol|forAwait|async)$/.test(k)).join(","));

(async () => {
  const out = [];
  for await (const n of numbers()) out.push(n);
  console.log("numbers=" + out.join(","));
})();
