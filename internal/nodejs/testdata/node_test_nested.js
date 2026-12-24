// node:test: a nested describe runs in place, inside the outer suite's hooks.
var t = require("node:test");
var assert = require("assert");
var describe = t.describe, it = t.it;
var order = [];

describe("outer", function () {
  t.before(function () { order.push("before"); });
  t.beforeEach(function () { order.push("beforeEach"); });
  t.afterEach(function () { order.push("afterEach"); });
  t.after(function () { order.push("after"); });
  it("a", function () { order.push("a"); });
  describe("inner", function () {
    it("b", function () { order.push("b"); });
  });
  it("c", function () { order.push("c"); });
});

t.test("order", function () {
  assert.deepStrictEqual(order, ["before", "beforeEach", "a", "afterEach",
    "beforeEach", "b", "afterEach", "beforeEach", "c", "afterEach", "after"]);
});
