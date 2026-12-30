'use strict';

// A stream implementation that covers what packages actually use: Readable,
// Writable, Duplex, Transform and PassThrough, pipe with pause/resume, and
// the old-style destinations jws builds by hand. There is no real
// asynchrony in this runtime: data is produced synchronously and the events
// are delivered on process.nextTick, which is the same shape the http module
// already has.

var EventEmitter = require('events');
var StringDecoder = require('string_decoder').StringDecoder;

function noop() {}

function toBuffer(chunk, encoding) {
  if (Buffer.isBuffer(chunk)) return chunk;
  if (typeof chunk === 'string') return Buffer.from(chunk, encoding || 'utf8');
  if (chunk instanceof Uint8Array) return Buffer.from(chunk);
  if (chunk instanceof ArrayBuffer) return Buffer.from(new Uint8Array(chunk));
  throw new TypeError(
    'The "chunk" argument must be of type string or an instance of Buffer or Uint8Array'
  );
}

// ---------------------------------------------------------------- Stream base

function Stream(options) {
  if (!(this instanceof Stream)) return new Stream(options);
  EventEmitter.call(this);
  this._streamOptions = options || {};
}

function inherit(ctor, superCtor) {
  ctor.super_ = superCtor;
  ctor.prototype = Object.create(superCtor.prototype, {
    constructor: { value: ctor, writable: true, configurable: true }
  });
}

inherit(Stream, EventEmitter);

Stream.prototype.pipe = function pipe(dest, options) {
  return pipe(this, dest, options);
};

// ---------------------------------------------------------------- Readable

// node's own default mark: 64 KiB, but 16 KiB on Windows (node picks the
// smaller value there), so kuhl asks the same question it does.
var DEFAULT_HWM = process.platform === 'win32' ? 16 * 1024 : 64 * 1024;

function initReadable(self, options) {
  options = options || {};
  self._readableState = {
    objectMode: !!options.objectMode,
    highWaterMark: options.highWaterMark !== undefined
      ? options.highWaterMark
      : (options.objectMode ? 16 : DEFAULT_HWM),
    encoding: options.encoding || null,
    // With an encoding the buffer holds strings and the decoder keeps the
    // bytes of a character split across chunks.
    decoder: options.encoding ? new StringDecoder(options.encoding) : null,
    readableListening: false,
    emittedReadable: false,
    buffer: [],
    head: 0, // buffer[head] is the next chunk: shift() is O(n) in goja
    length: 0,
    flowing: null,
    ended: false,
    endEmitted: false,
    reading: false,
    moreScheduled: false,
    flowScheduled: false,
    pipes: [],
    destroyed: false
  };
  self.readable = true;
  self.destroyed = false;
  if (typeof options.read === 'function') self._read = options.read;
  if (typeof options.destroy === 'function') self._destroy = options.destroy;
}

function Readable(options) {
  if (!(this instanceof Readable)) return new Readable(options);
  EventEmitter.call(this);
  initReadable(this, options);
}
inherit(Readable, Stream);

// A stream that has ended but still holds buffered chunks must flow when a
// reader arrives; checking only !ended left those chunks unread forever.
function shouldFlow(state) {
  return state && (!state.ended || (state.buffer && state.buffer.length > 0));
}

// chunkLen is what a chunk adds to readableLength: one per chunk in
// objectMode, bytes or characters otherwise.
function chunkLen(state, chunk) {
  return state.objectMode ? 1 : chunk.length;
}

// listenerAdded starts what a new listener asks for: 'data' makes the stream
// flow, 'readable' stops it flowing and pulls it with read() instead.
// shortcut: removing the last 'readable' listener does not resume the stream,
// as node does; add it when a package relies on it.
function listenerAdded(self, name) {
  var state = self._readableState;
  if (name === 'data' && shouldFlow(state)) {
    self.resume();
  } else if (name === 'readable' && state && !state.endEmitted) {
    state.readableListening = true;
    state.flowing = false;
    state.emittedReadable = false;
    if (bufLen(state) > 0) {
      emitReadable(self);
    } else if (!state.reading) {
      process.nextTick(function () { self.read(0); });
    }
  }
}

Readable.prototype.on = function on(name, fn) {
  EventEmitter.prototype.on.call(this, name, fn);
  listenerAdded(this, name);
  return this;
};
Readable.prototype.addListener = Readable.prototype.on;

Readable.prototype.once = function once(name, fn) {
  EventEmitter.prototype.once.call(this, name, fn);
  listenerAdded(this, name);
  return this;
};

// emitReadable tells a 'readable' listener on the next tick that data (or the
// end) is there; one event per tick, however many chunks arrived.
function emitReadable(self) {
  var state = self._readableState;
  if (state.emittedReadable || state.destroyed) return;
  state.emittedReadable = true;
  process.nextTick(function () {
    state.emittedReadable = false;
    if (!state.destroyed && !state.endEmitted && (bufLen(state) > 0 || state.ended)) {
      self.emit('readable');
    }
  });
}

Readable.prototype.push = function push(chunk, encoding) {
  var state = this._readableState;
  if (state.ended && chunk !== null) {
    throw new Error('stream.push() after EOF');
  }
  if (chunk === null) {
    var tail = state.decoder ? state.decoder.end() : '';
    if (tail) {
      state.buffer.push(tail);
      state.length += tail.length;
    }
    state.ended = true;
    if (state.readableListening) emitReadable(this);
    if (state.flowing) scheduleFlow(this);
    maybeEnd(this);
    return false;
  }
  if (state.destroyed) return false;

  if (state.objectMode && typeof chunk === 'string' && encoding) {
    chunk = toBuffer(chunk, encoding);
  } else if (!state.objectMode) {
    chunk = toBuffer(chunk, encoding);
    if (state.decoder) chunk = state.decoder.write(chunk);
  }

  // A decoder that holds back a partial character answers '': nothing to buffer.
  if (state.objectMode || chunk.length > 0) {
    state.buffer.push(chunk);
    state.length += chunkLen(state, chunk);
  }
  // push answers the outstanding _read, so the flag is cleared here; whatever
  // is still missing below highWaterMark is asked for again.
  state.reading = false;

  if (state.flowing) {
    scheduleFlow(this);
  } else if (state.readableListening && bufLen(state) > 0) {
    emitReadable(this);
  }
  if (state.length < state.highWaterMark) maybeReadMore(this);
  return state.length < state.highWaterMark && !state.ended;
};

Readable.prototype.unshift = function unshift(chunk) {
  var state = this._readableState;
  if (chunk === null) return;
  if (!state.objectMode) {
    chunk = toBuffer(chunk);
    if (state.decoder) chunk = chunk.toString(state.encoding);
  }
  if (state.head > 0) state.buffer[--state.head] = chunk;
  else state.buffer.unshift(chunk);
  state.length += chunkLen(state, chunk);
  if (state.flowing) scheduleFlow(this);
};

// bufLen and bufShift read the buffer from its head. The consumed front is
// dropped once it is the larger half, so the array does not grow forever.
function bufLen(state) {
  return state.buffer.length - state.head;
}

function bufShift(state) {
  var chunk = state.buffer[state.head];
  state.buffer[state.head++] = undefined;
  if (state.head === state.buffer.length) {
    state.buffer = [];
    state.head = 0;
  } else if (state.head > 1024 && state.head * 2 > state.buffer.length) {
    state.buffer = state.buffer.slice(state.head);
    state.head = 0;
  }
  return chunk;
}

function maybeEnd(self) {
  var state = self._readableState;
  if (!state.ended || state.endEmitted || bufLen(state) > 0) return;
  state.endEmitted = true;
  self.readable = false;
  process.nextTick(function () {
    self.emit('end');
    self.emit('close');
  });
}

function scheduleFlow(self) {
  var state = self._readableState;
  if (state.flowScheduled) return;
  state.flowScheduled = true;
  process.nextTick(function () {
    state.flowScheduled = false;
    flow(self);
  });
}

// maybeReadMore reads ahead: node keeps calling _read while the buffer is below
// highWaterMark, so a read() that took 10 of 40 bytes asks for more at once and
// the next read finds data instead of waiting for a _read round trip. Without
// it the buffer only refilled when it was completely empty (readableLength 0
// against node's 40). The call is deferred, like node's, so a _read that pushes
// synchronously cannot recurse.
function maybeReadMore(self) {
  var state = self._readableState;
  if (state.moreScheduled || state.destroyed || state.ended) return;
  if (typeof self._read !== 'function') return;
  state.moreScheduled = true;
  process.nextTick(function () {
    state.moreScheduled = false;
    readMore(self);
  });
}

// callRead asks the source for data once. The reading flag stays set until a
// push answers, so an asynchronous source (Readable.from schedules on
// nextTick) is asked once, not once per round: without that the second ask ran
// before the first push and skipped an item.
function callRead(self, n) {
  var state = self._readableState;
  if (state.reading || state.ended || state.destroyed || typeof self._read !== 'function') return false;
  state.reading = true;
  self._read(n);
  return true;
}

function readMore(self) {
  var state = self._readableState;
  // Synchronous sources answer inside _read (push clears the flag), so this
  // keeps going until the buffer reaches highWaterMark; an asynchronous one
  // leaves reading set and is asked again when its push arrives.
  while (!state.reading && !state.ended && !state.destroyed &&
      state.length < state.highWaterMark) {
    if (!callRead(self, state.highWaterMark)) break;
    if (state.length >= state.highWaterMark) break;
  }
}

function flow(self) {
  var state = self._readableState;
  while (state.flowing && bufLen(state) > 0) {
    var chunk = bufShift(state);
    state.length -= chunkLen(state, chunk);
    self.emit('data', chunk);
  }
  if (state.ended) {
    maybeEnd(self);
    return;
  }
  if (bufLen(state) === 0 && callRead(self, state.highWaterMark)) {
    if (state.length === 0 && !state.ended && !state.reading) {
      self.emit('readable');
    }
  }
}

Readable.prototype.read = function read(n) {
  var state = this._readableState;
  if (n === 0) {
    // node's read(0) asks for data and hands back null, it never returns a
    // zero-length buffer.
    if (bufLen(state) === 0) callRead(this, state.highWaterMark);
    return null;
  }
  if (bufLen(state) === 0 && state.ended) {
    maybeEnd(this);
    return null;
  }
  // As node: ask the source first when this read would leave the buffer below
  // the mark, so a synchronous source refills before the chunk is taken.
  var taking = state.objectMode ? 1 : (n === undefined || n === null ? state.length : n);
  if (state.length === 0 || state.length - taking < state.highWaterMark) {
    callRead(this, state.highWaterMark);
  }
  if (bufLen(state) === 0) return null;
  if (state.objectMode) {
    var item = bufShift(state);
    state.length -= 1;
    if (state.length < state.highWaterMark) maybeReadMore(this);
    return item;
  }
  if (n === undefined || n === null || n >= state.length) {
    return this.readAll(true);
  }
  if (state.decoder) {
    var str = '';
    while (bufLen(state) > 0 && str.length < n) {
      var part = state.buffer[state.head];
      var want = n - str.length;
      str += part.slice(0, want);
      if (want >= part.length) bufShift(state);
      else state.buffer[state.head] = part.slice(want);
    }
    state.length -= str.length;
    if (state.length < state.highWaterMark) maybeReadMore(this);
    return str;
  }
  var out = Buffer.alloc(n);
  var at = 0;
  while (bufLen(state) > 0 && at < n) {
    var chunk = state.buffer[state.head];
    var take = Math.min(chunk.length, n - at);
    chunk.copy ? chunk.copy(out, at, 0, take) : out.set(chunk.subarray(0, take), at);
    at += take;
    if (take === chunk.length) {
      bufShift(state);
    } else {
      state.buffer[state.head] = chunk.subarray(take);
    }
    if (at >= n) break;
  }
  state.length -= n;
  if (state.length < state.highWaterMark) maybeReadMore(this);
  return out;
};

Readable.prototype.readAll = function readAll(asBuffer) {
  var state = this._readableState;
  var parts = state.head > 0 ? state.buffer.slice(state.head) : state.buffer;
  state.buffer = [];
  state.head = 0;
  state.length = 0;
  if (state.objectMode || parts.length === 1) return parts[0];
  if (state.decoder) return parts.join('');
  var total = 0, i;
  for (i = 0; i < parts.length; i++) total += parts[i].length;
  var out = Buffer.alloc(total), at = 0;
  for (i = 0; i < parts.length; i++) {
    out.set(parts[i], at);
    at += parts[i].length;
  }
  return out;
};

Readable.prototype.pause = function pause() {
  this._readableState.flowing = false;
  return this;
};

Readable.prototype.resume = function resume() {
  var state = this._readableState;
  if (state.destroyed) return this;
  state.flowing = true;
  scheduleFlow(this);
  return this;
};

Readable.prototype.isPaused = function isPaused() {
  return this._readableState.flowing === false;
};

// setEncoding decodes from now on and turns what is buffered into a string too.
Readable.prototype.setEncoding = function setEncoding(encoding) {
  var state = this._readableState;
  var decoder = new StringDecoder(encoding);
  state.encoding = decoder.encoding;
  state.decoder = decoder;
  if (!state.objectMode && bufLen(state) > 0) {
    var text = decoder.write(Buffer.concat(state.buffer.slice(state.head)));
    state.buffer = text ? [text] : [];
    state.head = 0;
    state.length = text.length;
  }
  return this;
};

Readable.prototype.unpipe = function unpipe(dest) {
  var state = this._readableState;
  if (state.pipes.length === 0) return this;
  if (dest === undefined) {
    var all = state.pipes.slice();
    for (var i = 0; i < all.length; i++) this.unpipe(all[i]);
    this.pause();
    return this;
  }
  var at = state.pipes.indexOf(dest);
  if (at >= 0) state.pipes.splice(at, 1);
  if (typeof dest.emit === 'function') dest.emit('unpipe', this);
  return this;
};

Readable.prototype.pipe = function pipeTo(dest, options) {
  return pipe(this, dest, options);
};

Readable.prototype.destroy = function destroy(err) {
  var self = this;
  if (this.destroyed) return this;
  this.destroyed = true;
  if (this._readableState) {
    this._readableState.destroyed = true;
    this._readableState.flowing = false;
  }
  this.readable = false;
  function done(e) {
    process.nextTick(function () {
      if (e) self.emit('error', e);
      self.emit('close');
    });
  }
  if (typeof this._destroy === 'function') {
    var handled = false;
    this._destroy(err, function (e) {
      if (handled) return;
      handled = true;
      done(e);
    });
  } else {
    done(err);
  }
  return this;
};

// ------------------------------------------------- async iteration
// for await over a Readable: node's shape is an iterator that waits on the
// stream's events. Leaving the loop early destroys the stream, an error
// rejects the pending next(), and end resolves it as done.
function asyncIterator() {
  var stream = this;
  var queue = [];
  var pending = null;
  var ended = false;
  var failure = null;
  var finished = false;

  // A stream that was filled and ended before the loop started has already
  // emitted its events; take what it buffered, otherwise the first next()
  // waits for an end that has been and gone.
  var state = stream._readableState;
  if (state) {
    if (state.buffer && bufLen(state) > 0) {
      queue = state.buffer.slice(state.head);
      state.buffer = [];
      state.head = 0;
      state.length = 0;
    }
    if (state.ended) ended = true;
  }

  function deliver() {
    if (!pending || finished) return;
    var p = pending;
    if (queue.length) {
      pending = null;
      p.resolve({ value: queue.shift(), done: false });
      return;
    }
    if (failure) {
      pending = null;
      p.reject(failure);
      return;
    }
    if (ended) {
      pending = null;
      p.resolve({ value: undefined, done: true });
    }
  }

  stream.on('data', function (chunk) {
    if (finished) return;
    queue.push(chunk);
    deliver();
  });
  stream.on('end', function () { ended = true; deliver(); });
  stream.on('error', function (err) { failure = err; deliver(); });

  var iterator = {
    next: function () {
      return new Promise(function (resolve, reject) {
        pending = { resolve: resolve, reject: reject };
        deliver();
      });
    },
    return: function (value) {
      finished = true;
      if (pending) {
        var p = pending;
        pending = null;
        p.resolve({ value: undefined, done: true });
      }
      if (typeof stream.destroy === 'function') stream.destroy();
      return Promise.resolve({ value: value, done: true });
    },
    throw: function (err) {
      finished = true;
      if (typeof stream.destroy === 'function') stream.destroy(err);
      return Promise.reject(err);
    },
  };
  iterator[Symbol.asyncIterator] = function () { return this; };
  return iterator;
}

Readable.prototype[Symbol.asyncIterator] = asyncIterator;

// ---------------------------------------------------------------- pipe

function pipe(source, dest, options) {
  var state = source._readableState;
  var end = !options || options.end !== false;
  var onData = function (chunk) {
    if (dest.writable === false) return;
    var ok = dest.write(chunk);
    if (ok === false && typeof dest.once === 'function') {
      source.pause();
      dest.once('drain', function () {
        source.resume();
      });
    }
  };
  var cleaned = false;
  function cleanup() {
    if (cleaned) return;
    cleaned = true;
    source.removeListener('data', onData);
    source.removeListener('end', onEnd);
    source.removeListener('error', onError);
    if (typeof dest.removeListener === 'function') {
      dest.removeListener('unpipe', onUnpipe);
    }
    if (typeof dest.emit === 'function') dest.emit('unpipe', source);
  }
  function onEnd() {
    cleanup();
    if (end && typeof dest.end === 'function') dest.end();
  }
  function onError(err) {
    cleanup();
    if (typeof dest.emit === 'function') dest.emit('error', err);
  }
  function onUnpipe(target) {
    if (target === source) cleanup();
  }

  state.pipes.push(dest);
  source.on('data', onData);
  source.on('end', onEnd);
  source.on('error', onError);
  if (typeof dest.on === 'function') dest.on('unpipe', onUnpipe);
  if (typeof dest.emit === 'function') dest.emit('pipe', source);
  source.resume();
  return dest;
}

// ---------------------------------------------------------------- Writable

function initWritable(self, options) {
  options = options || {};
  self._writableState = {
    objectMode: !!options.objectMode,
    highWaterMark: options.highWaterMark !== undefined
      ? options.highWaterMark
      : (options.objectMode ? 16 : DEFAULT_HWM),
    length: 0,
    ended: false,
    finished: false,
    needDrain: false,
    destroyed: false
  };
  self.writable = true;
  if (typeof options.write === 'function') self._write = options.write;
  if (typeof options.destroy === 'function') self._destroy = options.destroy;
  if (typeof options.final === 'function') self._final = options.final;
}

function Writable(options) {
  if (!(this instanceof Writable)) return new Writable(options);
  EventEmitter.call(this);
  initWritable(this, options);
}
inherit(Writable, Stream);

Writable.prototype.write = function write(chunk, encoding, cb) {
  var self = this;
  var state = this._writableState;
  if (typeof encoding === 'function') {
    cb = encoding;
    encoding = undefined;
  }
  if (state.ended) {
    var err = new Error('write after end');
    err.code = 'ERR_STREAM_WRITE_AFTER_END';
    if (cb) process.nextTick(function () { cb(err); });
    process.nextTick(function () { self.emit('error', err); });
    return false;
  }
  if (state.destroyed) return false;

  if (typeof chunk === 'string') {
    if (!state.objectMode || encoding) chunk = toBuffer(chunk, encoding);
  } else if (!state.objectMode && !Buffer.isBuffer(chunk)) {
    chunk = toBuffer(chunk, encoding);
  }

  var size = chunk && chunk.length !== undefined ? chunk.length : 0;
  state.length += size;

  function done(e) {
    state.length -= size;
    if (e) {
      if (cb) cb(e);
      self.emit('error', e);
      return;
    }
    if (cb) cb();
    if (state.needDrain && state.length < state.highWaterMark) {
      state.needDrain = false;
      self.emit('drain');
    }
    checkFinish(self);
  }

  if (typeof this._write === 'function') {
    try {
      this._write(chunk, encoding, done);
    } catch (e) {
      done(e);
    }
  } else {
    done();
  }

  var ok = state.length < state.highWaterMark;
  if (!ok) state.needDrain = true;
  return ok;
};

Writable.prototype.end = function end(chunk, encoding, cb) {
  if (typeof chunk === 'function') {
    cb = chunk;
    chunk = null;
    encoding = undefined;
  } else if (typeof encoding === 'function') {
    cb = encoding;
    encoding = undefined;
  }
  if (chunk !== null && chunk !== undefined) this.write(chunk, encoding);
  this._writableState.ended = true;
  if (cb) this.once('finish', cb);
  checkFinish(this);
  return this;
};

Writable.prototype.cork = noop;
Writable.prototype.uncork = noop;
Writable.prototype.setDefaultEncoding = function (enc) { return this; };

Writable.prototype.destroy = Readable.prototype.destroy;

function checkFinish(self) {
  var state = self._writableState;
  if (!state || !state.ended || state.finished || state.length > 0) return;
  state.finished = true;
  self.writable = false;
  process.nextTick(function () {
    var finalFn = self._final;
    function finish() {
      self.emit('finish');
      self.emit('close');
    }
    if (typeof finalFn === 'function') {
      finalFn.call(self, function (err) {
        if (err) self.emit('error', err);
        finish();
      });
    } else {
      finish();
    }
  });
}

// ---------------------------------------------------------------- Duplex

function Duplex(options) {
  if (!(this instanceof Duplex)) return new Duplex(options);
  EventEmitter.call(this);
  initReadable(this, options);
  initWritable(this, options);
}
inherit(Duplex, Stream);

// A Duplex answers to the readable and the writable side at once; copying the
// methods keeps both prototypes plain and free of mixin bookkeeping.
(function () {
  var sources = [Readable.prototype, Writable.prototype];
  for (var s = 0; s < sources.length; s++) {
    for (var key in sources[s]) {
      if (!Object.prototype.hasOwnProperty.call(sources[s], key)) continue;
      if (key === 'constructor' || key === 'on' || key === 'addListener' ||
          key === 'once' || key === 'pipe' || key === 'destroy') continue;
      Duplex.prototype[key] = sources[s][key];
    }
  }
  Duplex.prototype.on = Readable.prototype.on;
  Duplex.prototype[Symbol.asyncIterator] = Readable.prototype[Symbol.asyncIterator];
  Duplex.prototype.addListener = Readable.prototype.on;
  Duplex.prototype.once = Readable.prototype.once;
  Duplex.prototype.pipe = Readable.prototype.pipe;
  Duplex.prototype.destroy = Readable.prototype.destroy;
  // for-in does not carry symbol keys, so the iterator is copied by hand.
  Duplex.prototype[Symbol.asyncIterator] = asyncIterator;
})();

// ---------------------------------------------------------------- Transform

function Transform(options) {
  if (!(this instanceof Transform)) return new Transform(options);
  Duplex.call(this, options);
  options = options || {};
  if (typeof options.transform === 'function') this._transform = options.transform;
  if (typeof options.flush === 'function') this._flush = options.flush;
}
inherit(Transform, Duplex);

Transform.prototype._transform = function () {
  var err = new Error('The _transform() method is not implemented');
  err.code = 'ERR_METHOD_NOT_IMPLEMENTED';
  throw err;
};

Transform.prototype._write = function (chunk, encoding, cb) {
  var self = this;
  this._transform(chunk, encoding, function (err, data) {
    if (err) {
      cb(err);
      return;
    }
    if (data !== null && data !== undefined) self.push(data);
    cb();
  });
};

Transform.prototype._read = function () {};

// flush() belongs to the end of the stream: its output is pushed after the
// last chunk and only then does the readable side end. It has to run from
// _final, because end() can be called while a transform is still running.
Transform.prototype._final = function (cb) {
  var self = this;
  function done(err, data) {
    if (err) return cb(err);
    if (data !== null && data !== undefined) self.push(data);
    self.push(null);
    cb();
  }
  if (typeof this._flush === "function") this._flush(done);
  else done();
};

// ---------------------------------------------------------------- PassThrough

function PassThrough(options) {
  if (!(this instanceof PassThrough)) return new PassThrough(options);
  Transform.call(this, options);
}
inherit(PassThrough, Transform);

PassThrough.prototype._transform = function (chunk, encoding, cb) { cb(null, chunk); };

// ---------------------------------------------------------------- fs streams

function createReadStream(path, options) {
  if (typeof options === 'string') options = { encoding: options };
  options = options || {};
  var hwm = options.highWaterMark || 64 * 1024;
  var fs = require('fs');
  // Node answers a missing file with an "error" event on the returned stream,
  // not with a throw: callers attach the listener after the call.
  var fd = null;
  var readErr = null;
  try {
    fd = fs.openSync(path, options.flags || 'r');
  } catch (e) {
    readErr = e;
  }
  if (readErr) {
    var failed = new Readable({ read: function () {} });
    failed.path = path;
    // Node reports the open failure after the current tick's work, not
    // between it; a timer keeps that order for listeners attached right after.
    setTimeout(function () { failed.emit("error", readErr); }, 0);
    return failed;
  }
  // The file is read a chunk at a time from pos up to end (exclusive), so a
  // range of a big file costs the range, not the file.
  var pos = options.start || 0;
  var end = options.end === undefined ? Infinity : options.end + 1;

  function closeFd() {
    if (fd === null) return;
    try { fs.closeSync(fd); } catch (e) { /* already gone */ }
    fd = null;
  }

  var stream = new Readable({
    highWaterMark: hwm,
    encoding: options.encoding || null,
    read: function () { pump(); },
    destroy: function (err, cb) { closeFd(); cb(err); }
  });
  stream.path = path;

  function pump() {
    if (fd === null) return;
    var want = Math.min(hwm, end - pos);
    var chunk = Buffer.alloc(want);
    var n;
    try {
      n = want > 0 ? fs.readSync(fd, chunk, 0, want, pos) : 0;
    } catch (e) {
      stream.destroy(e);
      return;
    }
    if (n === 0) {
      closeFd();
      stream.push(null);
      return;
    }
    pos += n;
    var ok = stream.push(n < want ? chunk.subarray(0, n) : chunk);
    if (ok) process.nextTick(pump); // else read() calls pump once the buffer drains
  }

  process.nextTick(pump);
  return stream;
}

// createWriteStream keeps one descriptor open and writes each chunk to it. The
// earlier shape wrote the first chunk with writeFileSync and every later one with
// appendFileSync: that reopens the file per chunk, which for a 169 MB archive is
// thousands of open/write/close cycles. close() closes the descriptor, because a
// downloader asks for exactly that before it trusts the file.
function createWriteStream(path, options) {
  options = options || {};
  var fs = require('fs');
  var fd = null;
  var closed = false;
  var endedByFinish = false;

  function ensureOpen() {
    if (fd === null) {
      fd = fs.openSync(path, options.flags || 'w', options.mode);
    }
    return fd;
  }

  var stream = new Writable({
    highWaterMark: options.highWaterMark,
    write: function (chunk, encoding, cb) {
      try {
        var enc = typeof encoding === 'string' ? encoding : (options.encoding || undefined);
        fs.writeSync(ensureOpen(), chunk, 0, chunk.length, null, enc);
        cb();
      } catch (e) {
        cb(e);
      }
    }
  });

  stream.path = path;
  stream.fd = null;
  stream.bytesWritten = 0;
  stream.close = function (cb) {
    if (closed) {
      if (typeof cb === 'function') process.nextTick(cb);
      return;
    }
    closed = true;
    try {
      if (fd !== null) { fs.closeSync(fd); fd = null; }
    } catch (e) {
      if (typeof cb === 'function') { process.nextTick(function () { cb(e); }); }
      return;
    }
    if (typeof cb === 'function') process.nextTick(cb);
    // After end() the writable emits close itself; emitting again here made every
    // download report its close twice.
    if (!endedByFinish) { stream.emit('close'); }
  };
  stream.destroy = function () { try { stream.close(); } catch (e) { /* already gone */ } };
  stream.on('finish', function () { endedByFinish = true; stream.close(); });
  return stream;
}

// ---------------------------------------------------------------- helpers

function pipeline() {
  var args = Array.prototype.slice.call(arguments);
  var cb = typeof args[args.length - 1] === 'function' ? args.pop() : null;
  var streams = args.length === 1 && Array.isArray(args[0]) ? args[0] : args;
  var done = false;

  function finish(err) {
    if (done) return;
    done = true;
    if (cb) {
      process.nextTick(function () { cb(err || null); });
    } else if (err) {
      process.nextTick(function () { throw err; });
    }
  }

  for (var i = 0; i < streams.length; i++) {
    streams[i].on('error', finish);
  }
  for (var j = 0; j < streams.length - 1; j++) {
    streams[j].pipe(streams[j + 1]);
  }
  var last = streams[streams.length - 1];
  if (last) {
    if (last._readableState && !last._writableState) last.once('end', function () { finish(null); });
    else last.once('finish', function () { finish(null); });
  }
  return last;
}

function finished(stream, cb) {
  var done = false;
  function finish(err) {
    if (done) return;
    done = true;
    if (cb) process.nextTick(function () { cb(err || null); });
  }
  stream.once('error', finish);
  stream.once('close', function () { finish(null); });
  if (!stream._writableState) stream.once('end', function () { finish(null); });
  if (!stream._readableState) {
    stream.once('finish', function () { finish(null); });
  }
  return function () {
    stream.removeListener('error', finish);
  };
}

// Readable.from pulls one item at a time, so an endless generator works, and
// destroying the stream ends the iterator. A string or a Buffer is one chunk.
Readable.from = function from(iterable, options) {
  var whole = typeof iterable === 'string' || Buffer.isBuffer(iterable);
  var source = whole ? [iterable] : iterable;
  var open = source === null || source === undefined ? null : source[Symbol.asyncIterator] || source[Symbol.iterator];
  if (typeof open !== 'function') {
    var err = new TypeError('The "iterable" argument must be an instance of Iterable. Received ' +
      (iterable === null || iterable === undefined ? iterable : 'type ' + typeof iterable + ' (' + String(iterable) + ')'));
    err.code = 'ERR_INVALID_ARG_TYPE';
    throw err;
  }
  var iterator = open.call(source);
  var isAsync = !!source[Symbol.asyncIterator];
  var reading = false;
  var over = false;

  async function next(self) {
    try {
      for (;;) {
        var step = isAsync ? await iterator.next() : iterator.next();
        if (step.done) {
          over = true;
          self.push(null);
          return;
        }
        var value = step.value;
        if (value && typeof value.then === 'function') value = await value;
        if (value === null) {
          var err = new TypeError('May not write null values to stream');
          err.code = 'ERR_STREAM_NULL_VALUES';
          throw err;
        }
        if (self.destroyed) return;
        if (!self.push(value)) {
          reading = false;
          return;
        }
      }
    } catch (e) {
      self.destroy(e);
    }
  }

  async function close(error) {
    if (over) return;
    over = true;
    if (error && typeof iterator.throw === 'function') {
      var step = await iterator.throw(error);
      await step.value;
      if (step.done) return;
    }
    if (typeof iterator.return === 'function') await (await iterator.return()).value;
  }

  return new Readable(Object.assign({ objectMode: true, highWaterMark: 1 }, options, {
    read: function () {
      if (reading || over) return;
      reading = true;
      next(this);
    },
    destroy: function (error, cb) {
      close(error).then(function () { cb(error); }, function (e) { cb(e || error); });
    }
  }));
};

// Properties packages read to decide how to drive a stream.
Object.defineProperty(Readable.prototype, 'readableEnded', {
  get: function () { return this._readableState ? this._readableState.endEmitted : false; },
  configurable: true
});
Object.defineProperty(Readable.prototype, 'readableLength', {
  get: function () { return this._readableState ? this._readableState.length : 0; },
  configurable: true
});
Object.defineProperty(Readable.prototype, 'readableHighWaterMark', {
  get: function () { return this._readableState ? this._readableState.highWaterMark : 0; },
  configurable: true
});
Object.defineProperty(Writable.prototype, 'writableHighWaterMark', {
  get: function () { return this._writableState ? this._writableState.highWaterMark : 0; },
  configurable: true
});
Object.defineProperty(Readable.prototype, 'readableFlowing', {
  get: function () { return this._readableState ? this._readableState.flowing : null; },
  configurable: true
});
Object.defineProperty(Writable.prototype, 'writableEnded', {
  get: function () { return this._writableState ? this._writableState.ended : false; },
  configurable: true
});
Object.defineProperty(Writable.prototype, 'writableFinished', {
  get: function () { return this._writableState ? this._writableState.finished : false; },
  configurable: true
});
Object.defineProperty(Duplex.prototype, 'writableEnded', {
  get: function () { return this._writableState ? this._writableState.ended : false; },
  configurable: true
});
Object.defineProperty(Duplex.prototype, 'writableFinished', {
  get: function () { return this._writableState ? this._writableState.finished : false; },
  configurable: true
});
Object.defineProperty(Duplex.prototype, 'readableHighWaterMark', {
  get: function () { return this._readableState ? this._readableState.highWaterMark : 0; },
  configurable: true
});
Object.defineProperty(Duplex.prototype, 'writableHighWaterMark', {
  get: function () { return this._writableState ? this._writableState.highWaterMark : 0; },
  configurable: true
});

module.exports = Stream;
Stream.Stream = Stream;
Stream.Readable = Readable;
Stream.Writable = Writable;
Stream.Duplex = Duplex;
Stream.Transform = Transform;
Stream.PassThrough = PassThrough;
Stream.pipeline = pipeline;
Stream.finished = finished;
Stream.createReadStream = createReadStream;
Stream.createWriteStream = createWriteStream;
