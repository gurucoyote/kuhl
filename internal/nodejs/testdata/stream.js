// Streams: the shapes packages use, printed in a fixed order so this script
// can run under kuhl and under real node and be compared line by line.
var stream = require("stream");
var fs = require("fs");

function log() {
  console.log(Array.prototype.join.call(arguments, " "));
}

log("classes", typeof stream.Readable, typeof stream.Writable,
  typeof stream.Duplex, typeof stream.Transform, typeof stream.PassThrough,
  typeof stream.pipeline, typeof stream.finished, typeof stream.Stream);

// PassThrough the way fast-glob builds it: instance _write, writes before a
// consumer is attached, end called from inside _write.
function fastGlobLike() {
  return new Promise(function (resolve) {
    var pt = new stream.PassThrough({ objectMode: true });
    var seen = [];
    pt._write = function (index, enc, done) {
      pt.push(index * 2);
      if (index === 2) pt.end();
      done();
    };
    pt.on("data", function (v) { seen.push(v); });
    pt.on("end", function () { resolve(seen.join(",")); });
    pt.write(1);
    pt.write(2);
  });
}

// Readable -> Transform -> Writable, driven by pipe.
function transformChain() {
  return new Promise(function (resolve) {
    var upper = new stream.Transform({
      transform: function (chunk, enc, cb) { cb(null, String(chunk).toUpperCase()); }
    });
    var out = [];
    var sink = new stream.Writable({
      objectMode: true,
      write: function (chunk, enc, cb) { out.push(String(chunk)); cb(); }
    });
    sink.on("finish", function () { resolve(out.join("|")); });
    stream.Readable.from(["a", "b", "c"]).pipe(upper).pipe(sink);
  });
}

// pause inside the data handler, resume later: nothing may be lost.
function pauseResume() {
  return new Promise(function (resolve) {
    var parts = [];
    var src = stream.Readable.from(["one", "two", "three"]);
    src.on("data", function (chunk) {
      parts.push(chunk);
      if (parts.length === 1) {
        src.pause();
        setTimeout(function () { src.resume(); }, 1);
      }
    });
    src.on("end", function () { resolve(parts.join("+")); });
  });
}

// pipeline closes the whole chain and reports one result.
function runPipeline() {
  return new Promise(function (resolve) {
    var upper = new stream.Transform({
      transform: function (chunk, enc, cb) { cb(null, String(chunk).toUpperCase()); }
    });
    var out = [];
    stream.pipeline(
      stream.Readable.from(["x", "y"]),
      upper,
      new stream.Writable({ objectMode: true, write: function (c, e, cb) { out.push(String(c)); cb(); } }),
      function (err) { resolve(err ? "err" : out.join("")); }
    );
  });
}

function fsStreams() {
  return new Promise(function (resolve) {
    var big = Buffer.alloc(200000, 97); // 200000 bytes of "a"
    fs.writeFileSync("stream-big.bin", big);

    var chunks = 0;
    var bytes = 0;
    var rs = fs.createReadStream("stream-big.bin", { highWaterMark: 65536 });
    rs.on("data", function (c) { chunks++; bytes += c.length; });
    rs.on("end", function () {
      var ws = fs.createWriteStream("stream-out.txt");
      ws.write("ab");
      ws.end("cd");
      ws.on("finish", function () {
        var back = fs.readFileSync("stream-out.txt", "utf8");
        fs.unlinkSync("stream-big.bin");
        fs.unlinkSync("stream-out.txt");
        resolve(chunks + " chunks, " + bytes + " bytes, back " + back);
      });
    });
  });
}

function finishedHelper() {
  return new Promise(function (resolve) {
    var src = stream.Readable.from(["z"]);
    src.resume();
    stream.finished(src, function (err) { resolve(err ? "err" : "finished"); });
  });
}

fastGlobLike().then(function (v) {
  log("passthrough", v);
  return transformChain();
}).then(function (v) {
  log("transform", v);
  return pauseResume();
}).then(function (v) {
  log("pause-resume", v);
  return runPipeline();
}).then(function (v) {
  log("pipeline", v);
  return fsStreams();
}).then(function (v) {
  log("fs", v);
  return finishedHelper();
}).then(function (v) {
  log(v);
}).catch(function (err) {
  console.log("failed", err.message);
  process.exit(1);
});
