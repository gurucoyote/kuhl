// http2: the shape, not the protocol. A real HTTP/2 connection needs a socket,
// and Playwright only touches this module when it uses a proxy over HTTP/2.
"use strict";

var EventEmitter = require("events").EventEmitter;

function notAvailable(what) {
  return new Error("http2." + what + " is not available in kuhl: no HTTP/2 stack");
}

function ClientHttp2Session() {
  EventEmitter.call(this);
  this.destroyed = false;
}
ClientHttp2Session.prototype = Object.create(EventEmitter.prototype);
ClientHttp2Session.prototype.constructor = ClientHttp2Session;
ClientHttp2Session.prototype.request = function () {
  throw notAvailable("ClientHttp2Session.request");
};
ClientHttp2Session.prototype.close = function () {
  return this;
};
ClientHttp2Session.prototype.destroy = function () {
  this.destroyed = true;
  return this;
};

function connect(authority, options, listener) {
  if (typeof options === "function") listener = options;
  if (typeof listener === "function") {
    process.nextTick(function () {
      listener(notAvailable("connect"));
    });
    return new ClientHttp2Session();
  }
  throw notAvailable("connect");
}

module.exports = {
  constants: {
    NGHTTP2_CANCEL: 8,
    NGHTTP2_NO_ERROR: 0,
    NGHTTP2_PROTOCOL_ERROR: 1,
    NGHTTP2_REFUSED_STREAM: 7,
  },
  connect: connect,
  createServer: function () {
    throw notAvailable("createServer");
  },
  createSecureServer: function () {
    throw notAvailable("createSecureServer");
  },
  ClientHttp2Session: ClientHttp2Session,
  Http2Session: ClientHttp2Session,
  sensitiveHeaders: Symbol("sensitiveHeaders"),
};
