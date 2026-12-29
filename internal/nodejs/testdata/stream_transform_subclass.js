// A Transform subclass brings its work as _transform and _flush, in both styles.
const { Transform, PassThrough } = require("stream");
const util = require("util");

function Counter() { Transform.call(this); this.n = 0; }
util.inherits(Counter, Transform);
Counter.prototype._transform = function (chunk, encoding, cb) { this.n += chunk.length; cb(null, chunk); };

class Upper extends Transform {
  _transform(chunk, encoding, cb) { cb(null, chunk.toString().toUpperCase()); }
  _flush(cb) { cb(null, "!"); }
}

const counter = new Counter();
let out = "";
counter.pipe(new PassThrough()).pipe(new Upper())
  .on("data", function (d) { out += d; })
  .on("end", function () { console.log(counter.n, out); });
counter.write("knoten ");
counter.end("salto");
