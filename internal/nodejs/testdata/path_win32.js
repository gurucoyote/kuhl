// node:path/win32, run under node and under kuhl, output compared. Node
// answers win32 paths on every platform, so this is a real reference.
"use strict";
var p = require("path");
var w = p.win32;
var w2 = require("path/win32");

function show(label, fn, args) {
  var r;
  try {
    r = fn.apply(null, args);
  } catch (e) {
    r = "ERR " + e.name + ": " + e.message;
  }
  console.log(label + "(" + args.map(function (a) { return JSON.stringify(a); }).join(", ") + ") => " + JSON.stringify(r));
}

console.log("identity", w === w2, w.posix === p.posix, p.posix.win32 === w);
console.log("sep", JSON.stringify(w.sep), JSON.stringify(w.delimiter));

var strings = ["", ".", "..", "a", "a/b", "a\\b", "a/b/../c", "./a", "a/./b/", "C:", "C:.", "C:..",
  "C:/", "C:/x/../y", "C:\\x\\y\\..\\..\\z", "//x", "\\\\server\\share", "\\\\server\\share\\a\\..\\b",
  "\\\\server\\share\\", "a//b", "\\\\?\\C:\\x", "C:\\..\\..", "a.b.c", ".bashrc", "a.", "x/y.z/.."];

["normalize", "dirname", "basename", "extname", "toNamespacedPath", "isAbsolute"].forEach(function (name) {
  strings.forEach(function (s) {
    show(name, w[name], [s]);
  });
});

["parse"].forEach(function (name) {
  strings.forEach(function (s) {
    var r = w[name](s);
    console.log("parse(" + JSON.stringify(s) + ") => " + JSON.stringify(r));
  });
});

["a", "b", "C:", "C:\\", "\\\\srv\\sh", "", "/x", "..", "x\\y"].forEach(function (a) {
  ["a", "b", "..", "C:x", "\\y", ""].forEach(function (b) {
    show("join", w.join, [a, b]);
  });
});

// resolve depends on the working directory, which is the same for both runs:
// drive-relative paths, an earlier absolute argument, an incomplete UNC root.
[["C:foo"], ["C:"], ["C:.."], ["D:foo"], ["C:\\a", "C:b"], ["\\\\srv\\share\\a", "C:b"], ["\\\\srv"],
  ["\\\\srv\\sh"], ["/a"], ["//x"], [], ["."], [""], ["a", "..", ".."], ["C:\\a", "D:", "b"]].forEach(function (args) {
  show("resolve", w.resolve, args);
});

[["C:\\a\\b", "C:\\a\\c\\d"], ["C:\\a", "C:\\a"], ["/a", "/b"], ["a", "b"], ["C:\\a", "D:\\b"]].forEach(function (pair) {
  show("relative", w.relative, pair);
});

[
  { root: "C:\\", dir: "C:\\d", base: "f.txt" },
  { root: "C:\\", name: "f", ext: ".txt" },
  { dir: "C:\\d" },
  { dir: "C:\\d\\" },
  { root: "\\\\", base: "x" },
  { name: "a", ext: "b" },
  {},
].forEach(function (o) {
  console.log("format(" + JSON.stringify(o) + ") => " + JSON.stringify(w.format(o)));
});

console.log("basename-suffix", JSON.stringify(w.basename("C:\\x\\y.txt", ".txt")));
