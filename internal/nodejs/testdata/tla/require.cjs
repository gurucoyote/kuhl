// require() refuses the graph before any of it runs, import() waits for it.
for (const f of ["./transitive.mjs", "./fast.mjs"]) {
  try { require(f); } catch (e) { console.log(e.code); }
}
import("./transitive.mjs").then(() => {
  try { require("./transitive.mjs"); } catch (e) { console.log(e.code); }
  // Vite 2 hides its import() like this.
  return new Function("f", "return import(f)")(require("url").pathToFileURL(__dirname + "/fast.mjs").href);
}).then((ns) => console.log(ns.fast));
