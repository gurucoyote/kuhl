// tls: the names a bundle loads. A real handshake belongs to a real socket, and
// kuhl has none; the classes exist so instanceof and inheritance work, and every
// method that would connect says so.
"use strict";

var net = require("net");
var EventEmitter = require("events").EventEmitter;

function TLSSocket(socket, options) {
  EventEmitter.call(this);
  this._socket = socket;
  this._options = options || {};
  this.encrypted = true;
  this.authorized = false;
  this.authorizationError = null;
  this.servername = (options && options.servername) || "";
}
TLSSocket.prototype = Object.create(EventEmitter.prototype);
TLSSocket.prototype.constructor = TLSSocket;
TLSSocket.prototype.connect = function () {
  throw new Error("tls.TLSSocket.connect is not available in kuhl: no socket layer");
};
TLSSocket.prototype.getPeerCertificate = function () {
  return {};
};
TLSSocket.prototype.getProtocol = function () {
  return null;
};
TLSSocket.prototype.setServername = function () {
  return this;
};
TLSSocket.prototype.destroy = function () {
  return this;
};
TLSSocket.prototype.end = function () {
  return this;
};

function checkServerIdentity(host, cert) {
  return undefined;
}

module.exports = {
  TLSSocket: TLSSocket,
  connect: function () {
    throw new Error("tls.connect is not available in kuhl: no socket layer");
  },
  createServer: function (options, listener) {
    // The TCP server is a net.Server; the TLS part runs in Go, so the options
    // (key, cert) travel through and the accepted sockets are TLSSockets.
    if (typeof options === "function") {
      listener = options;
      options = {};
    }
    if (!options || !options.key || !options.cert) {
      throw new Error("tls.createServer needs key and cert");
    }
    var server = net.createServer(listener);
    server._tls = options;
    return server;
  },
  checkServerIdentity: checkServerIdentity,
  DEFAULT_MIN_VERSION: "TLSv1.2",
  DEFAULT_MAX_VERSION: "TLSv1.3",
  // An empty store is honest: kuhl does not verify certificates because it does
  // not do TLS itself.
  rootCertificates: [],
  getCiphers: function () {
    return [];
  },
  _net: net,
};
