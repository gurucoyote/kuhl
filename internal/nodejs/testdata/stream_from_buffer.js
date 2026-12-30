// Readable.from(Buffer) is one chunk, not one per byte; strings stay strings.
var Readable = require("stream").Readable;
function collect(s) {
  return new Promise(function (resolve) {
    var out = [];
    s.on("data", function (c) { out.push(c); });
    s.on("end", function () { resolve(out); });
  });
}
(async function () {
  var b = await collect(Readable.from(Buffer.from("hello")));
  console.log("buf", b.length, Buffer.isBuffer(b[0]), String(b[0]));
  var s = await collect(Readable.from("hello"));
  console.log("str", s.length, typeof s[0], s[0]);
  var a = await collect(Readable.from([1, 2, 3]));
  console.log("arr", a.length, a.join("-"));
})();
