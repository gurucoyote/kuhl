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
