// structuredClone and MessageChannel with a stream in the transfer list: the
// clone is a new stream, the original ends up locked, and the bytes arrive.
// Errors are compared by name only; node's texts are not part of the contract.
"use strict";

(async function () {
  console.log("types", typeof structuredClone, typeof MessageChannel, typeof MessagePort);

  var plain = structuredClone({ a: 1, arr: [1, 2], when: new Date(0), m: new Map([["k", "v"]]) });
  console.log("plain", plain.a, plain.arr.join(","), plain.when.getTime(), plain.m.get("k"));

  var buf = new Uint8Array([1, 2, 3]);
  var moved = structuredClone(buf.buffer, { transfer: [buf.buffer] });
  console.log("ab-transfer", moved.byteLength, buf.buffer.byteLength);

  try {
    structuredClone(new ReadableStream({ start: function (c) { c.close(); } }));
    console.log("no-transfer allowed");
  } catch (e) {
    console.log("no-transfer", e.name);
  }

  var src = new ReadableStream({ start: function (c) { c.enqueue("y"); c.close(); } });
  var copy = structuredClone(src, { transfer: [src] });
  console.log("clone", copy === src, src.locked, Object.prototype.toString.call(copy));
  var first = await copy.getReader().read();
  console.log("clone-read", first.value);

  var ch = new MessageChannel();
  var delivered = new Promise(function (resolve) {
    ch.port2.onmessage = function (ev) {
      ev.data.stream.getReader().read().then(function (v) {
        resolve("port " + v.value + " locked=" + ev.data.orig);
      });
    };
  });
  var sent = new ReadableStream({ start: function (c) { c.enqueue("z"); c.close(); } });
  ch.port1.postMessage({ stream: sent, orig: sent.locked }, [sent]);
  console.log("after-post", sent.locked);
  console.log(await delivered);
  ch.port1.close();
  ch.port2.close();
})();
