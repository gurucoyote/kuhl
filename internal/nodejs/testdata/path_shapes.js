const path = require("path");

// format() with partial objects: every field is optional in Node.
console.log(JSON.stringify(path.format({})));
console.log(path.format({ dir: "/a", base: "b" }));
console.log(path.format({ name: "x", ext: ".js" }));
console.log(path.format({ root: "/", name: "x", ext: ".js" }));
console.log(path.format({ dir: "/a", name: "x" }));

// path.posix is POSIX on every host, also when the OS thinks in backslashes.
console.log(path.posix.relative("/a/b", "/a/c"));
console.log(path.posix.relative("/a/b", "/a/b/c/d"));
console.log(path.posix.relative("/a/b/", "/a/b"));
console.log(path.posix.join("a", "b", "..", "c"));
console.log(path.posix.isAbsolute("/a"), path.posix.isAbsolute("a\\b"));
