// node:assert/strict and node:sys, run under node and under kuhl, output
// compared. Only observable answers are printed: identity, error code,
// operator and whether a call threw.
"use strict";
var assert = require("assert");
var strict = require("assert/strict");
var sys = require("sys");
var util = require("util");

function outcome(fn) {
  try {
    fn();
    return "pass";
  } catch (e) {
    return (e.code || e.name) + "/" + e.operator;
  }
}

console.log("identity", strict === assert.strict, typeof strict);
console.log("props", strict.equal === assert.strictEqual, strict.deepEqual === assert.deepStrictEqual,
  strict.notEqual === assert.notStrictEqual, strict.notDeepEqual === assert.notDeepStrictEqual);
console.log("strict.strict", strict.strict === strict);
console.log("sys", sys === util, typeof sys.format, typeof sys.inspect);

console.log("loose-deep", outcome(function () { assert.deepEqual({ a: 1 }, { a: "1" }); }));
console.log("strict-deep", outcome(function () { assert.deepEqual({ a: 1 }, { a: "1" }); }));
console.log("assert-deep", outcome(function () { assert.deepStrictEqual({ a: 1 }, { a: "1" }); }));
console.log("assert-deep-same", outcome(function () { assert.deepStrictEqual({ a: 1 }, { a: 1 }); }));
console.log("nested", outcome(function () { assert.deepEqual([1, [2, 3]], ["1", ["2", 3]]); }));
console.log("nested-strict", outcome(function () { assert.deepStrictEqual([1, [2, 3]], ["1", ["2", 3]]); }));
console.log("nan", outcome(function () { assert.deepStrictEqual(NaN, NaN); }),
  outcome(function () { assert.deepEqual(NaN, NaN); }));
console.log("equal", outcome(function () { assert.equal(1, "1"); }),
  outcome(function () { assert.strictEqual(1, "1"); }));
console.log("ok", outcome(function () { assert.strict(0); }), outcome(function () { strict(1); }));
console.log("throws", outcome(function () { assert.throws(function () { throw new TypeError("x"); }, TypeError); }));
console.log("throws-miss", outcome(function () { assert.throws(function () {}, TypeError); }));
console.log("fail", outcome(function () { assert.fail("boom"); }));
console.log("ifError", outcome(function () { assert.ifError(new Error("e")); }),
  outcome(function () { assert.ifError(null); }));
