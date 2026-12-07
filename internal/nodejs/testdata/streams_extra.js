const fs = require("fs");
const stream = require("stream");

// A missing file is not a throw from createReadStream: the stream comes back
// and reports the error as an event, so a listener can be attached.
var threw = false;
var reader = null;
try {
  reader = fs.createReadStream("/nonexistent-kuhl-" + process.pid);
} catch (e) {
  threw = true;
}
console.log("createReadStream threw synchronously:", threw);
if (reader) {
  reader.on("error", function (e) {
    console.log("readStream error event:", e.code);
  });
}

// flush() runs after the last chunk and its output belongs to the stream.
var out = [];
var t = new stream.Transform({
  transform: function (chunk, enc, cb) { cb(null, chunk); },
  flush: function (cb) { this.push("|tail"); cb(); }
});
t.on("data", function (d) { out.push(d.toString()); });
t.on("end", function () { console.log("transform output:", out.join("")); });
t.write("a");
t.end("b");
