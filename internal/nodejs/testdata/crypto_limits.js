const crypto = require("crypto");

// Node caps the size of a random buffer; an unchecked value can exhaust memory.
try {
  crypto.randomBytes(2 ** 32);
  console.log("huge: no error");
} catch (e) {
  console.log("huge:" + e.code);
}
console.log("small:" + crypto.randomBytes(4).length);
