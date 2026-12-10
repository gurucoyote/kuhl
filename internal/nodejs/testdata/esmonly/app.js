// require() of an ES module follows Node's rules: a package that only lists
// "import" in its exports stays closed (ERR_PACKAGE_PATH_NOT_EXPORTED), while a
// package that points at an ES module through "exports": "./index.js" or
// "default" loads, because the loader rewrites it to CommonJS. A package with
// both entries keeps taking the CommonJS one.
try {
  require("esm-only");
  console.log("esm-only loaded");
} catch (e) {
  console.log("esm-only", e.code);
}
var str = require("esm-string");
console.log("esm-string", str.wert, str.__esModule, Object.keys(str).join(","));
console.log("dual", require("dual").wert);
