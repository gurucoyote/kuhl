// for await over kuhl's streams, compared line by line with node: plain
// chunks, object mode, an error in the middle, and leaving the loop early.
"use strict";
var stream = require("stream");

(async function () {
  var r = stream.Readable.from(["a", "b"]);
  console.log("iterator", typeof r[Symbol.asyncIterator]);
  var seen = [];
  for await (var chunk of r) seen.push(String(chunk));
  console.log("from", seen.join(","));

  var objs = stream.Readable.from([{ n: 1 }, { n: 2 }], { objectMode: true });
  var sum = 0;
  for await (var o of objs) sum += o.n;
  console.log("objects", sum);

  var bad = new stream.Readable({ objectMode: true, read: function () {} });
  bad.push("x");
  setTimeout(function () { bad.emit("error", new Error("kaputt")); }, 5);
  var got = [];
  try {
    for await (var v of bad) got.push(v);
    console.log("error", "no throw " + got.length);
  } catch (e) {
    console.log("error", e.message + " after " + got.length);
  }

  var endless = new stream.Readable({ objectMode: true, read: function () {} });
  for (var i = 0; i < 5; i++) endless.push(i);
  var first = [];
  for await (var x of endless) {
    first.push(x);
    if (first.length === 2) break;
  }
  console.log("early", first.join(",") + " destroyed " + endless.destroyed);

  var pass = new stream.PassThrough();
  pass.end("durch");
  var pieces = [];
  for await (var p of pass) pieces.push(String(p));
  console.log("passthrough", pieces.join(","));

  var empty = stream.Readable.from([]);
  var count = 0;
  for await (var nothing of empty) count++;
  console.log("empty", count);
})();
