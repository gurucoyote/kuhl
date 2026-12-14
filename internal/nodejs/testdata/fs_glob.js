// fs.glob, fs.globSync and fs.promises.glob: one line per question, sorted so
// the answer can be compared with node's. The tree is rebuilt under WORKDIR.
var fs = require("fs");
var path = require("path");

var base = path.join(process.env.WORKDIR, "globtest");
fs.rmSync(base, { recursive: true, force: true });
fs.mkdirSync(path.join(base, "sub", "deep"), { recursive: true });
["a.txt", "b.txt", "c.js"].forEach(function (f) {
  fs.writeFileSync(path.join(base, f), "x");
});
fs.writeFileSync(path.join(base, "sub", "d.txt"), "x");
fs.writeFileSync(path.join(base, "sub", "deep", "e.js"), "x");

function show(label, list) {
  console.log(label, list.slice().sort().join(","));
}

show("star:", fs.globSync("*.js", { cwd: base }));
show("deep:", fs.globSync("**/*.js", { cwd: base }));
show("question:", fs.globSync("?.txt", { cwd: base }));
show("class:", fs.globSync("[ab].txt", { cwd: base }));
show("brace:", fs.globSync("{a,b}.txt", { cwd: base }));
show("exclude:", fs.globSync("**", { cwd: base, exclude: function (p) { return p.indexOf("sub") >= 0; } }));
show("types:", fs.globSync("s*", { cwd: base, withFileTypes: true }).map(function (d) {
  return (d.isDirectory() ? "d:" : "f:") + d.name;
}));
console.log("absolute:", fs.globSync(path.join(base, "*.txt")).length);

(function () {
  var got = [];
  var iter = fs.promises.glob("**/*.txt", { cwd: base });
  function step() {
    return iter.next().then(function (r) {
      if (r.done) { show("promises:", got); return; }
      got.push(r.value);
      return step();
    });
  }
  return step();
})().catch(function (e) {
  console.log("promises error:", e.code || e.message);
});
