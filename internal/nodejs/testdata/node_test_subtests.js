// node:test: a failing subtest fails its parent; subtests count as tests.
var test = require("node:test").test;
var assert = require("assert");

test("parent", async function (t) {
  await t.test("good child", function () {});
  await t.test("bad child", function () { assert.fail("boom"); });
});
test("fine", async function (t) {
  await t.test("level 1", async function (t) {
    await t.test("level 2", function () {});
  });
});
