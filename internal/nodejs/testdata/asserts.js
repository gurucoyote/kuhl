const assert = require("assert");

assert(true);
assert.strictEqual(1 + 1, 2);
assert.equal("1", 1);
assert.deepEqual({ a: [1, { b: 2 }] }, { a: [1, { b: 2 }] });
console.log("passed");

try {
  assert.strictEqual(1, "1");
  console.log("no throw");
} catch (e) {
  console.log(e.name, e.code, e.operator);
}

assert.throws(function () { throw new Error("inner"); });
let noticed = false;
try {
  assert.throws(function () {});
} catch (e) {
  noticed = true;
}
console.log("notice:" + noticed);
assert.doesNotThrow(function () {});
console.log("done");
