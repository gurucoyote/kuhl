// dgram: UDP sockets through Go (globalThis.__kuhlDgram).
//
// createSocket(type[, callback]) binds nothing until bind() is called; a
// message arrives as (Buffer, {address, family, port, size}) on 'message', the
// port after bind on 'listening'. send() before bind binds a port implicitly,
// as in node.
"use strict";

var EventEmitter = require("events").EventEmitter;

var bridge = typeof __kuhlDgram !== "undefined" ? __kuhlDgram : null;

function inherit(ctor, base) {
  ctor.prototype = Object.create(base.prototype);
  ctor.prototype.constructor = ctor;
  Object.setPrototypeOf(ctor, base);
  return ctor;
}

function Socket(type, callback) {
  EventEmitter.call(this);
  this.type = type || "udp4";
  this._handle = null;
  if (typeof callback === "function") this.on("message", callback);
  if (!bridge) throw new Error("dgram.createSocket is not available in kuhl: no udp layer");
  var self = this;
  this._handle = bridge.create(
    function (msg, rinfo) {
      self.emit("message", msg, rinfo);
    },
    function () {
      self.emit("listening");
    },
    function (err) {
      self.emit("error", err);
    },
    function () {
      self.emit("close");
    },
  );
}
inherit(Socket, EventEmitter);

Socket.prototype.bind = function () {
  var args = Array.prototype.slice.call(arguments);
  var callback = null;
  if (typeof args[args.length - 1] === "function") callback = args.pop();
  var port = 0;
  var address = "";
  if (args[0] && typeof args[0] === "object") {
    port = args[0].port || 0;
    address = args[0].address || "";
    if (typeof args[1] === "function") callback = args[1];
  } else if (typeof args[0] === "number") {
    port = args[0];
    if (typeof args[1] === "string") address = args[1];
  }
  this._handle.bind(port, address, callback || null);
  return this;
};

// connect stores the peer: UDP has no connection, so the socket simply
// remembers where a send without a port goes. The kernel-level filtering node
// gets from connect() is not reproduced.
Socket.prototype.connect = function (port, address, callback) {
  if (typeof address === "function") {
    callback = address;
    address = "";
  }
  this._peer = { port: Number(port), address: address || "" };
  var self = this;
  process.nextTick(function () {
    self.emit("connect");
    if (typeof callback === "function") callback(null, self);
  });
  return this;
};

Socket.prototype.disconnect = function () {
  this._peer = null;
  return this;
};

Socket.prototype.send = function () {
  var args = Array.prototype.slice.call(arguments);
  // node: send(msg, port[, address][, callback]) or send(msg[, offset, length][, port][, address][, callback])
  var msg = args.shift();
  var callback = null;
  if (typeof args[args.length - 1] === "function") callback = args.pop();
  while (args.length > 2) args.shift();
  var port = typeof args[0] === "number" ? args[0] : 0;
  var address = typeof args[1] === "string" ? args[1] : "";
  if (!port && this._peer) {
    port = this._peer.port;
    address = address || this._peer.address;
  }
  this._handle.send(msg, port, address, callback);
  return this;
};

Socket.prototype.close = function (callback) {
  if (callback) this.once("close", callback);
  this._handle.close();
  return this;
};

Socket.prototype.address = function () {
  return this._handle.address();
};

Socket.prototype.setBroadcast = function (flag) {
  this._handle.setBroadcast(flag);
  return this;
};
Socket.prototype.setTTL = function () {
  return this;
};
Socket.prototype.setMulticastTTL = function () {
  return this;
};
Socket.prototype.ref = function () {
  return this;
};
Socket.prototype.unref = function () {
  return this;
};

function createSocket(type, callback) {
  return new Socket(type, callback);
}

module.exports = {
  Socket: Socket,
  createSocket: createSocket,
};
