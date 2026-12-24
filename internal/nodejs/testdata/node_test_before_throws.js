// node:test: a throwing before hook cancels the suite's tests.
var t = require("node:test");

t.describe("broken setup", function () {
  t.before(function () { throw new Error("setup failed"); });
  t.it("one", function () {});
  t.it("two", function () {});
});
t.test("after the suite", function () {});
