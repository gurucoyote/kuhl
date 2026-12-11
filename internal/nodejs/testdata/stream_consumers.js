// node:stream/consumers, run under node and under kuhl, output compared. Each
// consumer is fed a node stream and a web ReadableStream; bytes go out as hex
// so a difference in encoding shows.
"use strict";
var c = require("stream/consumers");
var Readable = require("stream").Readable;

function nodeStream(parts) {
  return Readable.from(parts);
}

function webStream(parts) {
  return new ReadableStream({
    start: function (controller) {
      parts.forEach(function (p) {
        controller.enqueue(typeof p === "string" ? new TextEncoder().encode(p) : p);
      });
      controller.close();
    },
  });
}

function report(label, promise) {
  return promise.then(
    function (value) {
      console.log(label, JSON.stringify(value));
      return null;
    },
    function (err) {
      console.log(label, "err", err.code || err.name);
      return null;
    }
  );
}

(async function () {
  // Node 22's names only: kuhl also has bytes (node 24), which
  // stream_consumers_bytes.js checks without a node to compare with.
  console.log("names", Object.keys(c).filter(function (n) { return n !== "bytes"; }).sort().join(","));

  await report("node-text", c.text(nodeStream(["a", "b"])));
  await report("web-text", c.text(webStream(["a", "b"])));

  await report("node-buffer", c.buffer(nodeStream([Buffer.from("xy")])).then(function (b) {
    return Buffer.isBuffer(b) + ":" + b.toString("hex");
  }));
  await report("web-buffer", c.buffer(webStream([new Uint8Array([0x78, 0x79])])).then(function (b) {
    return Buffer.isBuffer(b) + ":" + b.toString("hex");
  }));

  await report("node-json", c.json(nodeStream(['{"a":', "1}"])));
  await report("web-json", c.json(webStream(['{"a":', "1}"])));
  await report("node-json-bad", c.json(nodeStream(["nope"])));

  await report("node-arraybuffer", c.arrayBuffer(nodeStream(["ab"])).then(function (b) {
    return b.byteLength;
  }));

  await report("node-blob", c.blob(nodeStream(["hello"])).then(function (b) {
    return b.size + ":" + JSON.stringify(b.type);
  }));
  await report("web-blob", c.blob(webStream(["hello"])).then(function (b) {
    return b.text().then(function (text) {
      return b.size + ":" + text;
    });
  }));

  var locked = webStream(["x"]);
  var reader = locked.getReader();
  await report("locked", c.text(locked));
  reader.cancel();

  var failing = new ReadableStream({
    start: function (controller) {
      controller.error(new Error("kaputt"));
    },
  });
  await report("web-error", c.text(failing));
})();
