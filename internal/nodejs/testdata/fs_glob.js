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
// Dotfiles, a hidden directory and a non-ASCII name: * and ** pass them by.
fs.mkdirSync(path.join(base, ".hid"));
fs.writeFileSync(path.join(base, ".hid", "h.js"), "x");
fs.writeFileSync(path.join(base, ".dot.txt"), "x");
fs.writeFileSync(path.join(base, "\u00fc1.txt"), "x");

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
show("prefix:", fs.globSync("sub/*.txt", { cwd: base }));
show("prefixdeep:", fs.globSync("sub/**/*.js", { cwd: base }));
show("parent:", fs.globSync("../globtest/*.js", { cwd: base }));
show("normalized:", fs.globSync("./sub/../*.js", { cwd: base }));
show("dotstar:", fs.globSync(".d*", { cwd: base }));
show("dotdir:", fs.globSync(".hid/*", { cwd: base }));
show("dotafterglobstar:", fs.globSync("**/.d*", { cwd: base }));
show("unicode:", fs.globSync("\u00fc*.txt", { cwd: base }));
show("slash:", fs.globSync("sub/", { cwd: base }));
show("dirsonly:", fs.globSync("*/", { cwd: base }));
show("exarray:", fs.globSync("**", { cwd: base, exclude: ["sub", "*.txt"] }));
show("exdir:", fs.globSync("**", { cwd: base, exclude: function (p) { return p === path.join("sub", "deep"); } }));
show("exdirent:", fs.globSync("**/*.js", { cwd: base, withFileTypes: true, exclude: function (d) {
  return typeof d === "object" && d.name === "deep";
} }).map(function (d) { return d.name; }));
show("parentpath:", fs.globSync("**/*.js", { cwd: base, withFileTypes: true }).map(function (d) {
  return path.relative(base, d.parentPath) + "|" + (d.path === d.parentPath) + "|" + d.name;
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
