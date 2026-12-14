// Buffer.prototype.slice comes from Uint8Array and builds the result through
// the species constructor, which goja_nodejs does not implement for a numeric
// length: every Buffer#slice threw "Calling the Buffer constructor with numeric
// argument is not implemented yet". Node's slice returns a view on the same
// memory, which is exactly what subarray does, so aliasing it restores the
// behaviour scripts rely on.
(function () {
  if (typeof Buffer !== 'function' || !Buffer.prototype) return;

  var proto = Buffer.prototype;
  proto.slice = function slice(start, end) {
    return this.subarray(start, end);
  };

  // The static helpers are missing in goja_nodejs; packages call them for
  // comparing and joining buffers (csv-parse hit Buffer.compare on load).
  if (typeof Buffer.compare !== 'function') {
    Buffer.compare = function compare(a, b) {
      if (!a || !b || typeof a.length !== 'number' || typeof b.length !== 'number') {
        throw new TypeError('The "buf1" and "buf2" arguments must be Buffers or Uint8Arrays');
      }
      var n = Math.min(a.length, b.length);
      for (var i = 0; i < n; i++) {
        if (a[i] !== b[i]) return a[i] < b[i] ? -1 : 1;
      }
      if (a.length === b.length) return 0;
      return a.length < b.length ? -1 : 1;
    };
  }

  if (typeof Buffer.concat !== 'function') {
    Buffer.concat = function concat(list, totalLength) {
      var total = totalLength;
      if (total === undefined) {
        total = 0;
        for (var i = 0; i < list.length; i++) total += list[i].length;
      }
      var out = Buffer.alloc(total);
      var at = 0;
      for (var j = 0; j < list.length && at < total; j++) {
        var chunk = list[j];
        var take = Math.min(chunk.length, total - at);
        out.set(chunk.subarray(0, take), at);
        at += take;
      }
      return out;
    };
  }

  if (typeof Buffer.isBuffer !== 'function') {
    Buffer.isBuffer = function isBuffer(v) {
      return v instanceof Uint8Array;
    };
  }

  // goja_nodejs has no unsafe allocator. Zero-filled memory is the safe
  // superset, so aliasing alloc keeps packages working without pretending to
  // be faster.
  if (typeof Buffer.allocUnsafe !== 'function') {
    Buffer.allocUnsafe = function allocUnsafe(size) {
      return Buffer.alloc(size);
    };
    Buffer.allocUnsafeSlow = Buffer.allocUnsafe;
  }
  // goja_nodejs knows the codec names utf8, hex, base64 and "base64Url"
  // (sic), case-sensitively, and falls back to utf8 for any other name in
  // Buffer.from. Node accepts any case, the aliases binary/ucs2, and throws
  // ERR_UNKNOWN_ENCODING otherwise. normEnc is that table; latin1 and ascii are
  // done here, utf16le by the patch in buffer_encoding.go, the rest by goja.
  function normEnc(enc) {
    switch (String(enc).toLowerCase()) {
      case 'utf8': case 'utf-8': return 'utf8';
      case 'hex': return 'hex';
      case 'base64': return 'base64';
      case 'base64url': return 'base64url';
      case 'latin1': case 'binary': return 'latin1';
      case 'ascii': return 'ascii';
      case 'ucs2': case 'ucs-2': case 'utf16le': case 'utf-16le': return 'utf16le';
    }
    var err = new TypeError('Unknown encoding: ' + enc);
    err.code = 'ERR_UNKNOWN_ENCODING';
    throw err;
  }
  function outOfRange(name, max, v) {
    var err = new RangeError('The value of "' + name + '" is out of range. It must be >= 0 && <= ' + max + '. Received ' + v);
    err.code = 'ERR_OUT_OF_RANGE';
    return err;
  }

  Buffer.isEncoding = function isEncoding(enc) {
    if (typeof enc !== 'string' || enc === '') return false;
    try { normEnc(enc); return true; } catch (e) { return false; }
  };

  var origToString = proto.toString;
  proto.toString = function toString(encoding, start, end) {
    if (encoding === undefined) return origToString.call(this, undefined, start, end);
    var enc = normEnc(encoding);
    if (enc === 'base64url') {
      // goja's Base64Url codec drops the padding the way Node does.
      return origToString.call(this, 'base64Url', start, end);
    }
    if (enc !== 'latin1' && enc !== 'ascii' && enc !== 'utf16le') {
      return origToString.call(this, enc, start, end);
    }
    var s = start === undefined ? 0 : Math.max(0, start | 0);
    var e = end === undefined ? this.length : Math.min(this.length, end | 0);
    if (e <= s) return '';
    var part = this.subarray(s, e);
    if (enc === 'utf16le') return origToString.call(part, 'utf16le');
    var mask = enc === 'ascii' ? 0x7f : 0xff;
    var out = '';
    for (var i = 0; i < part.length; i++) out += String.fromCharCode(part[i] & mask);
    return out;
  };

  proto.toJSON = function toJSON() {
    return { type: 'Buffer', data: Array.prototype.slice.call(this) };
  };

  var origFrom = Buffer.from;
  Buffer.from = function from(value, encoding, length) {
    if (typeof value === 'string') {
      // Node: a missing or non-string encoding is utf8, an unknown name throws.
      var enc = typeof encoding === 'string' && encoding !== '' ? normEnc(encoding) : 'utf8';
      if (enc === 'latin1' || enc === 'ascii') {
        var buf = Buffer.alloc(value.length);
        for (var i = 0; i < value.length; i++) buf[i] = value.charCodeAt(i) & 0xff;
        return buf;
      }
      // goja's base64 decoder reads both alphabets.
      return origFrom.call(Buffer, value, enc === 'base64url' ? 'base64' : enc);
    }
    // The shape toJSON produces, which Node accepts back.
    if (value && typeof value === 'object' && value.type === 'Buffer' && Array.isArray(value.data)) {
      return origFrom.call(Buffer, value.data);
    }
    return origFrom.call(Buffer, value, encoding, length);
  };

  Buffer.byteLength = function byteLength(value, encoding) {
    if (typeof value === 'string') {
      // Unlike from, an unknown encoding counts as utf8 here (Node does so too).
      return Buffer.from(value, Buffer.isEncoding(encoding) ? encoding : 'utf8').length;
    }
    return value.byteLength;
  };

  // write(string[, offset[, length]][, encoding]). A multi-byte character that
  // does not fit is left out whole, as in Node.
  proto.write = function write(string, offset, length, encoding) {
    if (typeof offset === 'string') {
      encoding = offset;
      offset = 0;
      length = undefined;
    } else if (typeof length === 'string') {
      encoding = length;
      length = undefined;
    }
    offset = offset === undefined ? 0 : Number(offset);
    if (!(offset >= 0 && offset <= this.length)) throw outOfRange('offset', this.length, offset);
    var room = this.length - offset;
    length = length === undefined || Number(length) > room ? room : Math.max(0, Number(length));
    var enc = encoding === undefined ? 'utf8' : normEnc(encoding);
    var bytes = Buffer.from(String(string), enc);
    var n = Math.min(length, bytes.length);
    if (n < bytes.length) {
      if (enc === 'utf8') while (n > 0 && (bytes[n] & 0xc0) === 0x80) n--;
      if (enc === 'utf16le') n -= n % 2;
    }
    this.set(bytes.subarray(0, n), offset);
    return n;
  };

  // fill(value[, offset[, end]][, encoding]): Uint8Array#fill takes only a
  // number, so a string fill or a range with a string was silently zero.
  proto.fill = function fill(value, offset, end, encoding) {
    if (typeof offset === 'string') {
      encoding = offset;
      offset = undefined;
      end = undefined;
    } else if (typeof end === 'string') {
      encoding = end;
      end = undefined;
    }
    offset = offset === undefined ? 0 : Number(offset);
    end = end === undefined ? this.length : Number(end);
    if (!(offset >= 0 && offset <= this.length)) throw outOfRange('offset', this.length, offset);
    if (!(end >= 0 && end <= this.length)) throw outOfRange('end', this.length, end);
    if (end <= offset) return this;
    var bytes;
    if (typeof value === 'string') {
      bytes = Buffer.from(value, encoding === undefined ? 'utf8' : normEnc(encoding));
    } else if (value && typeof value === 'object' && typeof value.length === 'number') {
      bytes = value;
    } else {
      bytes = [Number(value) & 0xff];
    }
    if (bytes.length === 0) bytes = [0];
    for (var i = offset, j = 0; i < end; i++) {
      this[i] = bytes[j];
      j = j + 1 === bytes.length ? 0 : j + 1;
    }
    return this;
  };

  var origAlloc = Buffer.alloc;
  Buffer.alloc = function alloc(size, fillValue, encoding) {
    var buf = origAlloc.call(Buffer, size);
    if (fillValue !== undefined && fillValue !== 0 && buf.length > 0) buf.fill(fillValue, encoding);
    return buf;
  };
})();

// readUInt64LE and compare: yauzl reads the zip64 fields with the first and a
// library that sorts buffers uses the second. goja_nodejs has neither.
(function () {
  if (typeof Buffer !== 'function' || !Buffer.prototype) return;
  var proto = Buffer.prototype;
  if (typeof proto.readUInt64LE !== 'function') {
    proto.readUInt64LE = function readUInt64LE(offset) {
      offset = offset >>> 0;
      var lo = proto.readUInt32LE.call(this, offset);
      var hi = proto.readUInt32LE.call(this, offset + 4);
      // Beyond 2^53 the value is not exact as a number; that is where a zip
      // archive stops being readable by this method, and node has the same limit.
      return hi * 4294967296 + lo;
    };
  }
  if (typeof proto.readBigUInt64LE !== 'function') {
    proto.readBigUInt64LE = function readBigUInt64LE(offset) {
      return BigInt(proto.readUInt64LE.call(this, offset));
    };
  }
  if (typeof proto.compare !== 'function') {
    proto.compare = function compare(target) {
      return Buffer.compare(this, target);
    };
  }
})();

// Buffer#copy: goja_nodejs has no copy at all, and yauzl copies every extra field
// of a zip entry with it. Without it the first entry with an extra field (the
// extended timestamp of "chrome-linux/") simply never arrived - no error, no
// entry, just a zip reader waiting.
(function () {
  if (typeof Buffer !== 'function' || !Buffer.prototype) return;
  var proto = Buffer.prototype;
  if (typeof proto.copy === 'function') return;
  proto.copy = function copy(target, targetStart, sourceStart, sourceEnd) {
    if (!target || typeof target.length !== 'number') {
      throw new TypeError('The "target" argument must be a Buffer or Uint8Array');
    }
    targetStart = targetStart === undefined ? 0 : (targetStart >>> 0);
    sourceStart = sourceStart === undefined ? 0 : (sourceStart >>> 0);
    sourceEnd = sourceEnd === undefined ? this.length : (sourceEnd >>> 0);
    if (sourceStart > this.length) sourceStart = this.length;
    if (sourceEnd > this.length) sourceEnd = this.length;
    var count = Math.min(sourceEnd - sourceStart, target.length - targetStart);
    if (count <= 0) return 0;
    for (var i = 0; i < count; i++) {
      target[targetStart + i] = this[sourceStart + i];
    }
    return count;
  };
})();

// The global WebSocket (node 22+). It is answered by a module, but only when a
// script touches the name: loading it always would pay for a client most runs
// never use. The getter needs the file-relative require, which exists by the
// time any script asks.
(function () {
  if (typeof globalThis.WebSocket === 'function') return;
  Object.defineProperty(globalThis, 'WebSocket', {
    configurable: true,
    enumerable: false,
    get: function () { return globalThis.require('websocket'); }
  });
})();
