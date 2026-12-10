// node:stream/consumers - read a stream to its end and hand out the whole
// thing: text, json, buffer, arrayBuffer, bytes, blob. A node stream and a web
// ReadableStream are both accepted, the way node accepts both.
//
// Written here from node v24's observable behaviour.
"use strict";

function toBuffer(chunk) {
  if (Buffer.isBuffer(chunk)) return chunk;
  if (typeof chunk === "string") return Buffer.from(chunk, "utf8");
  if (chunk instanceof ArrayBuffer) return Buffer.from(new Uint8Array(chunk));
  if (ArrayBuffer.isView(chunk)) {
    return Buffer.from(chunk.buffer, chunk.byteOffset, chunk.byteLength);
  }
  return Buffer.from(String(chunk), "utf8");
}

function readNodeStream(stream) {
  return new Promise(function (resolve, reject) {
    var chunks = [];
    stream.on("data", function (chunk) {
      chunks.push(toBuffer(chunk));
    });
    stream.on("error", reject);
    stream.on("end", function () {
      resolve(Buffer.concat(chunks));
    });
    stream.on("close", function () {
      // A closed stream that never said "end" is still consumed; node answers
      // with what arrived instead of hanging.
      resolve(Buffer.concat(chunks));
    });
  });
}

function readAsyncIterable(stream) {
  var chunks = [];
  var iterator = stream[Symbol.asyncIterator]();
  function step() {
    return iterator.next().then(function (row) {
      if (row.done) return Buffer.concat(chunks);
      chunks.push(toBuffer(row.value));
      return step();
    });
  }
  return step();
}

function readWebStream(stream) {
  var reader;
  try {
    reader = stream.getReader();
  } catch (e) {
    // node raises a TypeError with code ERR_INVALID_STATE when the stream is
    // locked; the kuhl stream throws the same TypeError without the code.
    if (!e.code) {
      try {
        e.code = "ERR_INVALID_STATE";
      } catch (ignored) {
        // a frozen error keeps the plain TypeError
      }
    }
    throw e;
  }
  var chunks = [];
  function step() {
    return reader.read().then(function (row) {
      if (row.done) return Buffer.concat(chunks);
      chunks.push(toBuffer(row.value));
      return step();
    });
  }
  return step();
}

function collect(stream) {
  if (stream === null || stream === undefined) {
    return Promise.reject(new TypeError("stream/consumers: no stream given"));
  }
  if (typeof stream.getReader === "function") {
    return Promise.resolve().then(function () {
      return readWebStream(stream);
    });
  }
  if (typeof stream.on === "function") {
    return new Promise(function (resolve, reject) {
      readNodeStream(stream).then(resolve, reject);
    });
  }
  if (typeof stream[Symbol.asyncIterator] === "function") {
    return Promise.resolve().then(function () {
      return readAsyncIterable(stream);
    });
  }
  return Promise.reject(new TypeError("stream/consumers: not a readable stream"));
}

module.exports = {
  buffer: function (stream) {
    return collect(stream);
  },
  text: function (stream) {
    return collect(stream).then(function (buf) {
      return buf.toString("utf8");
    });
  },
  json: function (stream) {
    return collect(stream).then(function (buf) {
      return JSON.parse(buf.toString("utf8"));
    });
  },
  arrayBuffer: function (stream) {
    return collect(stream).then(function (buf) {
      return buf.buffer.slice(buf.byteOffset, buf.byteOffset + buf.byteLength);
    });
  },
  bytes: function (stream) {
    return collect(stream).then(function (buf) {
      return new Uint8Array(buf);
    });
  },
  blob: function (stream) {
    return collect(stream).then(function (buf) {
      return new Blob([buf]);
    });
  },
};
