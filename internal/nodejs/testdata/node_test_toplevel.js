// node:test: it() and hooks outside any describe belong to the file's root.
var t = require("node:test");
var assert = require("assert");
var order = [];

t.before(function () { order.push("before"); });
t.beforeEach(function () { order.push("beforeEach"); });
t.afterEach(function () { order.push("afterEach"); });
t.after(function () { order.push("after"); });

t.it("a bare it", function () { order.push("it"); });
t.test("checks the order", function () {
  assert.deepStrictEqual(order, ["before", "beforeEach", "it", "afterEach", "beforeEach"]);
});
