// Readable in the modes node counts differently: objectMode counts chunks, not
// bytes; setEncoding decodes across chunk borders; a 'readable' listener pulls
// the stream with read() instead of letting it flow. Compared with node.
const { Readable } = require("stream");

function step(fns) {
  if (fns.length === 0) return;
  fns[0](function () { setTimeout(function () { step(fns.slice(1)); }, 5); });
}

step([
  // objectMode: one per chunk, so read-ahead stops at the mark and a read takes one.
  function (next) {
    let n = 0;
    const r = new Readable({ objectMode: true, highWaterMark: 5, read: function () { this.push({ n: n++ }); } });
    const first = r.push("abc");
    setTimeout(function () {
      console.log("objahead", r.readableLength, typeof r.read().n === "undefined" ? "str" : "obj", r.readableLength, "push", first);
      next();
    }, 5);
  },
  // A euro sign split over three pushes is one character, not three U+FFFD.
  function (next) {
    const r = new Readable({ read: function () {} });
    r.setEncoding("utf8");
    let got = "";
    r.on("data", function (c) { got += c + "|"; });
    r.on("end", function () { console.log("split", JSON.stringify(got), got.length); next(); });
    const euro = Buffer.from("\u20ac");
    r.push(euro.subarray(0, 1));
    r.push(euro.subarray(1, 2));
    r.push(Buffer.concat([euro.subarray(2), Buffer.from("x")]));
    r.push(null);
  },
  // setEncoding after the data is buffered turns that data into strings too.
  function (next) {
    const r = new Readable({ read: function () {} });
    r.push(Buffer.from("h\u00e9"));
    r.push(Buffer.from("llo"));
    r.setEncoding("utf8");
    const s = r.read();
    console.log("late", typeof s, JSON.stringify(s), r.readableLength);
    next();
  },
  // A 'readable' listener: not flowing, readable fires, read() drains. How
  // often it fires is node's internal business, so only "at least once" counts.
  function (next) {
    const items = ["a", "b", "c"];
    const r = new Readable({ read: function () { this.push(items.length ? items.shift() : null); } });
    const seen = [];
    let fired = 0;
    r.on("readable", function () {
      fired++;
      let c;
      while ((c = r.read()) !== null) seen.push(String(c));
    });
    console.log("flowing", r.readableFlowing);
    r.on("end", function () { console.log("readable", seen.join(""), fired > 0); next(); });
  },
  // objectMode with a 'readable' listener reads one object per read().
  function (next) {
    const r = Readable.from([1, 2, 3]);
    const seen = [];
    r.on("readable", function () {
      let c;
      while ((c = r.read()) !== null) seen.push(c);
    });
    r.on("end", function () { console.log("objreadable", seen.join(",")); next(); });
  },
  // for await after a read(): the chunk already taken is not handed out again.
  function (next) {
    const r = new Readable({ objectMode: true, read: function () {} });
    ["p", "q", "s"].forEach(function (x) { r.push(x); });
    r.push(null);
    const first = r.read();
    (async function () {
      const rest = [];
      for await (const x of r) rest.push(String(x));
      console.log("iterate", first, rest.join(","));
      next();
    })();
  },
]);
