// node:stream/web, run under node and under kuhl, output compared: identity
// with the globals, ReadableStream.from, tee, pipeThrough with the text
// streams, and a gzip roundtrip (the compressed bytes themselves are not
// compared, a compressor may choose them).
"use strict";
var web = require("stream/web");
var consume = require("stream/consumers");

function same(name) {
  return (web[name] === globalThis[name]) ? "same" : "different";
}

(async function () {
  console.log("names", Object.keys(web).sort().join(","));
  ["ReadableStream", "WritableStream", "TransformStream", "TextEncoderStream",
    "TextDecoderStream", "CompressionStream", "DecompressionStream",
    "CountQueuingStrategy", "ByteLengthQueuingStrategy"].forEach(function (name) {
    console.log(name, same(name));
  });

  var fromArray = ReadableStream.from(["a", "b", "c"]);
  console.log("from", await consume.text(fromArray));

  var pair = ReadableStream.from(["x", "y"]).tee();
  var left = await consume.text(pair[0]);
  var right = await consume.text(pair[1]);
  console.log("tee", left, right);

  var decoded = ReadableStream.from(["zwei ", "teile"])
    .pipeThrough(new TextEncoderStream())
    .pipeThrough(new TextDecoderStream());
  console.log("text-streams", await consume.text(decoded));

  var compressed = ReadableStream.from(["hallo ", "welt"])
    .pipeThrough(new TextEncoderStream())
    .pipeThrough(new CompressionStream("gzip"));
  var packed = await consume.buffer(compressed);
  console.log("gzip-magic", packed[0] === 0x1f && packed[1] === 0x8b);
  var unpacked = await consume.text(
    ReadableStream.from([new Uint8Array(packed)]).pipeThrough(new DecompressionStream("gzip"))
  );
  console.log("gzip-roundtrip", unpacked);

  var count = new CountQueuingStrategy({ highWaterMark: 3 });
  var bytes = new ByteLengthQueuingStrategy({ highWaterMark: 1024 });
  console.log("strategies", count.highWaterMark, count.size(), bytes.highWaterMark, bytes.size(new Uint8Array(7)));
})();
