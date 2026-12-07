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

  if (typeof Buffer.byteLength !== 'function') {
    Buffer.byteLength = function byteLength(value, encoding) {
      if (typeof value === 'string') return Buffer.from(value, encoding).length;
      return value.length;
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
  // goja_nodejs knows utf8, hex, base64, base64url and ucs2, but not the
  // latin1 aliases. jws reads and writes JWT segments with "binary", which is
  // exactly one byte per character, so the aliases are filled in here.
  if (typeof Buffer.prototype.toString === 'function') {
    var origToString = Buffer.prototype.toString;
    Buffer.prototype.toString = function toString(encoding, start, end) {
      var enc = String(encoding || 'utf8').toLowerCase();
      if (enc === 'binary' || enc === 'latin1' || enc === 'ascii') {
        var s = start === undefined ? 0 : start;
        var e = end === undefined ? this.length : end;
        var out = '';
        for (var i = s; i < e && i < this.length; i++) out += String.fromCharCode(this[i]);
        return out;
      }
      return origToString.call(this, encoding, start, end);
    };
  }

  var origFrom = Buffer.from;
  Buffer.from = function from(value, encoding, length) {
    var enc = typeof encoding === 'string' ? encoding.toLowerCase() : '';
    if (typeof value === 'string' && (enc === 'binary' || enc === 'latin1' || enc === 'ascii')) {
      var buf = Buffer.alloc(value.length);
      for (var i = 0; i < value.length; i++) buf[i] = value.charCodeAt(i) & 0xff;
      return buf;
    }
    return origFrom.call(Buffer, value, encoding, length);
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
