// process.getBuiltinModule: a core module without the file-relative require.
// Only core names answer; anything else is undefined. The script prints one
// line per question so the run can be compared with node line by line.
var fs = require("fs");
console.log("fs same:", process.getBuiltinModule("fs") === fs);
console.log("node: prefix:", process.getBuiltinModule("node:fs") === fs);
console.log("fs/promises:", typeof process.getBuiltinModule("fs/promises").readFile);
console.log("path:", process.getBuiltinModule("path") === require("path"));
console.log("unknown:", String(process.getBuiltinModule("url_module_that_does_not_exist")));
console.log("relative:", String(process.getBuiltinModule("./fs.js")));
try {
  process.getBuiltinModule();
} catch (e) {
  console.log("no argument:", e.name);
}
try {
  process.getBuiltinModule(1);
} catch (e) {
  console.log("number:", e.name, e.code);
}
// Some names exist only with the node: prefix; kuhl's own modules are not
// node builtins at all.
console.log("test bare:", String(process.getBuiltinModule("test")));
console.log("node:sqlite:", typeof process.getBuiltinModule("node:sqlite").DatabaseSync);
console.log("sqlite bare:", String(process.getBuiltinModule("sqlite")));
console.log("kuhl's own:", ["websocket", "chai", "browser", "form-data", "goutil", "eventloop"].map((n) => String(process.getBuiltinModule(n))).join(","));
for (const id of ["sqlite", "node:chai"]) {
  try {
    require(id);
    console.log("require " + id + ": loads");
  } catch (e) {
    console.log("require " + id + ":", e.code);
  }
}
