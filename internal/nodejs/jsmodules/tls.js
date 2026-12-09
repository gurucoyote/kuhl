// tls: the names a bundle loads. A real handshake belongs to a real socket, and
// kuhl has none; the classes exist so instanceof and inheritance work, and every
// method that would connect says so.
"use strict";

var net = require("net");
var EventEmitter = require("events").EventEmitter;

// A TLSSocket is a net.Socket with encrypted set: the same write/end/events and
// the same _dial for tls.connect.
function TLSSocket(options) {
  net.Socket.call(this);
  this._options = options || {};
  this.encrypted = true;
  this.authorized = false;
  this.authorizationError = null;
  this.servername = (options && options.servername) || "";
}
TLSSocket.prototype = Object.create(net.Socket.prototype);
TLSSocket.prototype.constructor = TLSSocket;
Object.setPrototypeOf(TLSSocket, net.Socket);
TLSSocket.prototype.connect = function (options, callback) {
  options = options || {};
  return this._dial(
    Number(options.port),
    options.host || "127.0.0.1",
    {
      rejectUnauthorized: options.rejectUnauthorized !== false,
      servername: options.servername || options.host || "localhost",
    },
    callback,
  );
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
  connect: function (options, callback) {
    if (typeof options === "function") {
      callback = options;
      options = {};
    }
    options = options || {};
    var sock = new TLSSocket();
    sock.encrypted = true;
    sock._dial(
      Number(options.port),
      options.host || "127.0.0.1",
      {
        rejectUnauthorized: options.rejectUnauthorized !== false,
        servername: options.servername || options.host || "localhost",
      },
      callback,
    );
    return sock;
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
