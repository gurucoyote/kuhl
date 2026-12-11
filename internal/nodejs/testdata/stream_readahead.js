// Read-ahead: node keeps calling _read while the buffer is below
// highWaterMark, so a read() that took part of the buffer finds the rest
// already there. kuhl used to refill only when the buffer was completely
// empty (readableLength 0 against node's 40, and one _read against five).
// Also the numbers packages read: the default marks, and read(0), which answers
// null in node and never a zero-length buffer.
const { Readable, Writable, PassThrough } = require("stream");

let asked = 0;
const r = new Readable({
  highWaterMark: 40,
  read: function () { asked++; this.push(Buffer.alloc(10, 97)); }
});

setTimeout(function () {
  const first = r.read(10);
  console.log("read", first && first.length, "len", r.readableLength, "asked", asked,
    "hwm", r.readableHighWaterMark);
  setTimeout(function () {
    console.log("later len", r.readableLength, "asked", asked);
    console.log("defaults",
      new Readable({ read: function () {} }).readableHighWaterMark,
      new Readable({ objectMode: true, read: function () {} }).readableHighWaterMark,
      new Writable({ write: function (c, e, cb) { cb(); } }).writableHighWaterMark);
    const pt = new PassThrough();
    console.log("passthrough", pt.readableHighWaterMark, pt.writableHighWaterMark);
    console.log("read0", String(r.read(0)));

    // An asynchronous source is asked once per push, not once per round: an
    // extra ask skipped an item of Readable.from.
    const items = [];
    const f = Readable.from(["x", "y", "z"]);
    f.on("data", function (c) { items.push(String(c)); });
    f.on("end", function () {
      console.log("from", items.join(""));
      process.exit(0);
    });
  }, 40);
}, 30);
