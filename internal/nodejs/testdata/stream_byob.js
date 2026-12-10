// Byte sources and the BYOB reader: a view is filled from the source, the
// input buffer ends up detached, and byobRequest.respond hands the bytes back
// the other way round. Errors are compared by name and code, not by message.
"use strict";

function report(label, promise) {
  return promise.then(
    function (v) {
      var out = label + " done=" + v.done;
      if (v.value) out += " len=" + v.value.length + " buf=" + v.value.buffer.byteLength;
      console.log(out);
    },
    function (e) {
      console.log(label + " err " + e.name + "/" + e.code);
    }
  );
}

(async function () {
  var sent = 0;
  var rs = new ReadableStream({
    type: "bytes",
    pull: function (c) {
      sent++;
      if (sent > 1) {
        c.close();
        return;
      }
      c.enqueue(new Uint8Array([1, 2, 3, 4]));
    },
  });
  var r = rs.getReader({ mode: "byob" });
  console.log("tag", Object.prototype.toString.call(r));
  var view = new Uint8Array(8);
  var v1 = await r.read(view);
  console.log("enqueue", v1.value.length, v1.value.buffer.byteLength, v1.value.join(","));
  console.log("detached", view.byteLength);

  // a second read takes the rest of the queue first, then the close
  var rs2 = new ReadableStream({
    type: "bytes",
    start: function (c) { c.enqueue(new Uint8Array([5, 6, 7])); },
    pull: function (c) { c.close(); },
  });
  var r2 = rs2.getReader({ mode: "byob" });
  var a = await r2.read(new Uint8Array(2));
  var b = await r2.read(new Uint8Array(4));
  console.log("split", a.value.join(","), a.value.buffer.byteLength, b.value.join(","), b.value.buffer.byteLength);

  // the source writes into the request itself
  var rs3 = new ReadableStream({
    type: "bytes",
    pull: function (c) {
      var req = c.byobRequest;
      req.view[0] = 9;
      req.view[1] = 8;
      req.respond(2);
    },
  });
  var r3 = rs3.getReader({ mode: "byob" });
  var v3 = await r3.read(new Uint8Array(4));
  console.log("respond", v3.done, v3.value.length, v3.value.join(","));

  // a detached view is refused
  var rs4 = new ReadableStream({ type: "bytes", pull: function (c) { c.enqueue(new Uint8Array([1])); } });
  var r4 = rs4.getReader({ mode: "byob" });
  var holder = new Uint8Array(4);
  var deadView = holder;
  holder.buffer.transfer();
  await report("detached-view", r4.read(deadView));

  // byob asks on a non-byte stream
  var plain = new ReadableStream({ start: function (c) { c.close(); } });
  try {
    plain.getReader({ mode: "byob" });
    console.log("plain-byob allowed");
  } catch (e) {
    console.log("plain-byob", e.name);
  }
})();
