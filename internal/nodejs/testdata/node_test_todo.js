// node:test: todo tests report their result but never fail the run.
var t = require("node:test");

t.test("todo that throws", { todo: true }, function () { throw new Error("not yet"); });
t.test("todo that passes", { todo: "later" }, function () {});
t.test.todo("todo without body");
t.describe("suite", function () {
  t.it.todo("it.todo");
  t.it.skip("it.skip");
  t.it("runs", function (ctx) { ctx.todo("marked inside"); throw new Error("x"); });
});
