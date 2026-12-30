// Readable.from(Buffer) is one chunk of bytes, not one chunk per byte. Node's
// fetch polyfill builds a response body with Readable.from(Buffer).
"use strict";

var Readable = require("stream").Readable;

function collect(s) {
  return new Promise(function (resolve) {
    var out = [];
    s.on("data", function (c) { out.push(c); });
    s.on("end", function () { resolve(out); });
  });
}

(async function () {
  var fromBuf = await collect(Readable.from(Buffer.from("hello")));
  console.log("buf", fromBuf.length, Buffer.isBuffer(fromBuf[0]), String(fromBuf[0]));
  var fromStr = await collect(Readable.from("hello"));
  console.log("str", fromStr.length, typeof fromStr[0], fromStr[0]);
  var fromArr = await collect(Readable.from([1, 2, 3]));
  console.log("arr", fromArr.length, fromArr.join("-"));
})();
