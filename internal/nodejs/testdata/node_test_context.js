// node:test: the test context - plan, assert, after, beforeEach/afterEach,
// signal, and the timeout option.
var test = require("node:test").test;
var assert = require("assert");

test("plan met", function (t) {
  t.plan(2);
  t.assert.ok(true);
  t.assert.strictEqual(1, 1);
});
test("plan missed", function (t) {
  t.plan(3);
  t.assert.ok(true);
});
test("plan counts subtests", async function (t) {
  t.plan(2);
  t.assert.equal(2, 2);
  await t.test("sub", function () {});
});
test("context hooks", async function (t) {
  var log = [];
  t.beforeEach(function () { log.push("be"); });
  t.afterEach(function () { log.push("ae"); });
  t.after(function () { log.push("after"); });
  await t.test("s1", function () { log.push("s1"); });
  await t.test("s2", function () { log.push("s2"); });
  assert.deepStrictEqual(log, ["be", "s1", "ae", "be", "s2", "ae"]);
});
test("signal", function (t) {
  assert.ok(t.signal instanceof AbortSignal);
  assert.strictEqual(t.signal.aborted, false);
});
// The timer keeps the loop alive (node's own timeout timer does not); the
// signal aborts on timeout and clears it, so the run ends right away.
test("too slow", { timeout: 50 }, function (t) {
  return new Promise(function () {
    var h = setTimeout(function () {}, 5000);
    t.signal.addEventListener("abort", function () { clearTimeout(h); });
  });
});
test("after timeout", function () {});
