// zlib: the classes, not the compression.
//
// A bundled library loads zlib and inherits from Inflate and Deflate (pngjs does
// exactly that), and Playwright's websocket bundle checks the classes. kuhl has
// no compression in the runtime - a script that really compresses gets a clear
// error instead of bytes that are silently wrong.
"use strict";

var stream = require("stream");
var EventEmitter = require("events").EventEmitter;

function notAvailable(what) {
  return new Error(what + " is not available in kuhl: no zlib in the runtime");
}

function Transform() {
  EventEmitter.call(this);
  this.writable = true;
  this.readable = true;
}
Transform.prototype = Object.create(EventEmitter.prototype);
Transform.prototype.constructor = Transform;

function Inflate(options) {
  Transform.call(this);
  this._options = options || {};
}
Inflate.prototype = Object.create(Transform.prototype);
Inflate.prototype.constructor = Inflate;
Inflate.prototype._processChunk = function () {
  throw notAvailable("zlib.Inflate");
};
Inflate.prototype.write = function () {
  throw notAvailable("zlib.Inflate.write");
};
Inflate.prototype.end = function () {
  throw notAvailable("zlib.Inflate.end");
};

function Deflate(options) {
  Transform.call(this);
  this._options = options || {};
}
Deflate.prototype = Object.create(Transform.prototype);
Deflate.prototype.constructor = Deflate;
Deflate.prototype._processChunk = function () {
  throw notAvailable("zlib.Deflate");
};
Deflate.prototype.write = function () {
  throw notAvailable("zlib.Deflate.write");
};
Deflate.prototype.end = function () {
  throw notAvailable("zlib.Deflate.end");
};

function make(name) {
  function C(options) {
    Transform.call(this);
    this._options = options || {};
  }
  C.prototype = Object.create(Transform.prototype);
  C.prototype.constructor = C;
  C.prototype.write = function () {
    throw notAvailable("zlib." + name);
  };
  C.prototype.end = function () {
    throw notAvailable("zlib." + name);
  };
  return C;
}

var Gzip = make("Gzip");
var Gunzip = make("Gunzip");
var DeflateRaw = make("DeflateRaw");
var InflateRaw = make("InflateRaw");
var Unzip = make("Unzip");
var BrotliCompress = make("BrotliCompress");
var BrotliDecompress = make("BrotliDecompress");

module.exports = {
  Inflate: Inflate,
  Deflate: Deflate,
  Gzip: Gzip,
  Gunzip: Gunzip,
  DeflateRaw: DeflateRaw,
  InflateRaw: InflateRaw,
  Unzip: Unzip,
  BrotliCompress: BrotliCompress,
  BrotliDecompress: BrotliDecompress,
  createInflate: function (o) {
    return new Inflate(o);
  },
  createDeflate: function (o) {
    return new Deflate(o);
  },
  createGunzip: function (o) {
    return new Gunzip(o);
  },
  createGzip: function (o) {
    return new Gzip(o);
  },
  constants: {
    Z_NO_FLUSH: 0,
    Z_FINISH: 4,
    Z_SYNC_FLUSH: 2,
    Z_DEFAULT_COMPRESSION: -1,
    Z_DEFAULT_STRATEGY: 0,
    Z_BEST_SPEED: 1,
    Z_BEST_COMPRESSION: 9,
  },
  _stream: stream,
};
