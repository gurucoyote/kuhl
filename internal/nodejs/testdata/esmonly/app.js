// A package that only ships ES modules must not look like a missing package:
// the fix is different (compile it, or use a CommonJS version), so the message
// says so and carries the code Node uses. A package with both entries keeps
// loading normally.
try {
  require("esm-only");
  console.log("ESM_ONLY_LOADED");
} catch (e) {
  console.log(e.code);
  console.log(e.message.indexOf("only offers ES modules") >= 0);
  console.log(e.message.indexOf("kpm build") >= 0);
}
console.log(require("dual").wert);
