// node:util/types, run under node and under kuhl, output compared. One line
// per predicate and a fixed list of probe values, so a difference shows which
// predicate and which probe disagreed.
"use strict";
var t = require("util/types");
var util = require("util");

function args() {
  return arguments;
}

var gen = (function () {
  function* g() {
    yield 1;
  }
  return g();
})();

var promises = [Promise.resolve(1)];

var probes = [
  ["undefined", undefined],
  ["null", null],
  ["object", {}],
  ["array", [1]],
  ["function", function () {}],
  ["async", async function () {}],
  ["generator-function", function* () {}],
  ["generator-object", gen],
  ["map", new Map()],
  ["map-iterator", new Map().entries()],
  ["set", new Set()],
  ["set-iterator", new Set().values()],
  ["weakmap", new WeakMap()],
  ["weakset", new WeakSet()],
  ["date", new Date()],
  ["regexp", /x/],
  ["error", new Error("x")],
  ["typeerror", new TypeError("x")],
  ["promise", promises[0]],
  ["buffer", new ArrayBuffer(1)],
  ["uint8", new Uint8Array(1)],
  ["uint8clamped", new Uint8ClampedArray(1)],
  ["int8", new Int8Array(1)],
  ["uint16", new Uint16Array(1)],
  ["int16", new Int16Array(1)],
  ["uint32", new Uint32Array(1)],
  ["int32", new Int32Array(1)],
  ["float32", new Float32Array(1)],
  ["float64", new Float64Array(1)],
  ["bigint64", new BigInt64Array(8)],
  ["biguint64", new BigUint64Array(8)],
  ["dataview", new DataView(new ArrayBuffer(1))],
  ["boolean-object", new Boolean(true)],
  ["number-object", new Number(1)],
  ["string-object", new String("s")],
  ["symbol-object", Object(Symbol("s"))],
  ["arguments", args(1, 2)],
  ["primitive-string", "s"],
  ["primitive-number", 1],
];

console.log("same-object", util.types === t);
console.log("names", Object.keys(t).sort().join(","));

Object.keys(t).sort().forEach(function (name) {
  var answer = probes.map(function (p) {
    var r;
    try {
      r = t[name](p[1]);
    } catch (e) {
      return "E";
    }
    return r ? "1" : "0";
  }).join("");
  console.log(name, answer);
});
