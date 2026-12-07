const assert = require("assert");

// The thrown value is an AssertionError, which is also an Error.
try {
  assert.strictEqual(1, 2);
} catch (e) {
  console.log("strictEqual:", e instanceof assert.AssertionError, e instanceof Error, e.code);
}

// A matcher narrows which exception counts as expected.
function check(label, fn) {
  try {
    fn();
    console.log(label + ": no error");
  } catch (e) {
    console.log(label + ": " + (e.code || e.name));
  }
}

check("throws class match", () => assert.throws(() => { throw new TypeError("x"); }, TypeError));
check("throws class miss", () => assert.throws(() => { throw new Error("x"); }, TypeError));
check("throws regexp match", () => assert.throws(() => { throw new Error("needle"); }, /needle/));
check("throws regexp miss", () => assert.throws(() => { throw new Error("x"); }, /needle/));

// utf16le is a byte-level encoding: an odd trailing byte is dropped, and
// bytes that are not a whole code unit still decode.
console.log("utf16 odd:", Buffer.from([0x61, 0x00, 0x62]).toString("utf16le"));
console.log("utf16 encode:", Buffer.from("hi", "utf16le").toString("hex"));
console.log("utf16 umlaut:", Buffer.from("ä", "utf16le").toString("hex"), Buffer.from([0xe4, 0x00, 0xc3, 0xa4]).toString("utf16le"));
