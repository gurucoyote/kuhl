// perf_hooks hands out the same performance object as the global.
const { performance } = require("perf_hooks");
const a = performance.now();
const b = require("node:perf_hooks").performance.now();
console.log(performance === globalThis.performance, typeof a, b >= a, typeof performance.timeOrigin);
