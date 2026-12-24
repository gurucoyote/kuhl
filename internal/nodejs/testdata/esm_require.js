// require() of ES modules, the way Node 22+ allows it: .mjs, a package with
// "type": "module", named and default exports, and the refusal for top-level
// await.
"use strict";
var path = require("path");
var here = __dirname;

var basic = require(path.join(here, "esm/basic.mjs"));
console.log("mjs", typeof basic, basic.named, typeof basic.default, basic.__esModule);
console.log("greet", basic.default("welt"));
console.log("bump", basic.bump(), basic.bump(), basic.counter);

var pkg = require(path.join(here, "esm/pkg"));
console.log("pkg", pkg.kind, pkg.default.tag, pkg.__esModule);
console.log("keys", Object.keys(pkg).join(","));

try {
  require(path.join(here, "esm/tla.mjs"));
  console.log("tla", "loads");
} catch (e) {
  console.log("tla", e.name, /top-level await/.test(e.message));
}

// import() as an expression: node answers a promise that resolves to the module
// namespace. Its default is the module's default export (not the namespace
// again), there is no __esModule marker, and "export let" stays live through
// it. Specifiers stay relative: node refuses a Windows path with backslashes.
// The two imports are chained, not started together: how quickly a rejection
// and a module evaluation settle relative to each other is node's scheduling,
// not the answer, and kuhl resolves the successful one in the same tick.
import("./esm/basic.mjs").then(function (ns) {
  console.log("import keys", Object.keys(ns).join(","));
  console.log("import default", typeof ns.default, ns.default("mond"), "counter", ns.counter);
  ns.bump();
  console.log("import live", ns.counter);
  return import("./esm/nope.mjs");
}, function (e) {
  console.log("import failed", e.code);
}).then(function () {
  console.log("import missing", "resolved");
}, function (e) {
  console.log("import missing", e.code);
}).then(function () {
  // CommonJS keeps its __esModule marker under import(), and a namespace
  // lists its keys sorted; default is module.exports itself.
  return import("./esm/babel.cjs");
}).then(function (ns) {
  console.log("import cjs keys", Object.keys(ns).join(","), ns.__esModule, ns.default.default);
});
