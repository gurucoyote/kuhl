"use strict";

async function* numbers() {
  yield 1;
  yield 2;
}

function boom() {
  throw new Error("line 9");
}

module.exports = { numbers, boom };
if (module.exports) return; // a CommonJS file may return at top level
module.exports = null;
