"use strict";

// A CommonJS file that goja cannot parse as is (async function*); the loader
// downlevels it in memory and runs it, so no kpm transpile step is needed.
const { numbers } = require("./lazy_cjs/mod.cjs");

(async () => {
  const out = [];
  for await (const n of numbers()) out.push(n);
  console.log("numbers=" + out.join(","));
})();
