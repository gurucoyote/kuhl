// WebAssembly exported globals: es-module-lexer (bundled in Vite 2) reads
// exports.__heap_base.value. A module exports one immutable and one mutable
// i32 global.
"use strict";

var bytes = Buffer.from(
  "AGFzbQEAAAAGCwJ/AEEqC38BQQcLBxkCC19faGVhcF9iYXNlAwAHY291bnRlcgMB",
  "base64"
);
var inst = new WebAssembly.Instance(new WebAssembly.Module(bytes));
var ex = inst.exports;
console.log(Object.keys(ex).sort().join(","));
console.log(typeof ex.__heap_base, ex.__heap_base.value, ex.counter.value);
ex.counter.value = 9;
console.log("after set", ex.counter.value);
