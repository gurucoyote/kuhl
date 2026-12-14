// node:test as a package uses it: plain tests, subtests, a suite with hooks,
// skip and todo, and one failing assertion so the exit code is exercised.
var assert = require("assert");
var nodeTest = require("node:test");
var test = nodeTest.test;
var describe = nodeTest.describe;
var it = nodeTest.it;
var before = nodeTest.before;
var after = nodeTest.after;

var order = [];

test("a plain test", function () {
  assert.equal(1 + 1, 2);
});

test("with a subtest", async function (t) {
  await t.test("inner step", function () {
    assert.ok(true);
  });
});

test("an async test", async function () {
  await new Promise(function (resolve) { setTimeout(resolve, 5); });
  assert.equal("abc".toUpperCase(), "ABC");
});

test.skip("skipped on purpose", function () {
  throw new Error("never runs");
});

test.todo("a wish");

test("failing", function () {
  assert.equal("a", "b", "the two must differ");
});

describe("a suite", function () {
  before(function () { order.push("before"); });
  after(function () { order.push("after"); });
  it("first", function () { order.push("first"); });
  it("second", function () { order.push("second"); });
});

test("hooks ran in order", function () {
  assert.deepEqual(order.slice(0, 1), ["before"]);
});
