// net: the shape a bundled library loads, not a socket layer.
//
// kuhl has no sockets of its own, and Playwright does not need them to start a
// browser: the traffic runs over the child's pipes 3 and 4. What it needs is a
// net.Socket it can inherit from and a class it can check with instanceof. So the
// classes are real classes with the real method names, and every method that
// would open a connection throws with a text that names the limit.
"use strict";

var EventEmitter = require("events").EventEmitter;

function inherit(ctor, base) {
  ctor.prototype = Object.create(base.prototype);
  ctor.prototype.constructor = ctor;
  Object.setPrototypeOf(ctor, base);
  return ctor;
}

function Socket(options) {
  EventEmitter.call(this);
  this._options = options || {};
  this.connecting = false;
  this.destroyed = false;
  this.readable = true;
  this.writable = true;
  this.remoteAddress = undefined;
  this.remotePort = undefined;
  this.localAddress = undefined;
  this.localPort = undefined;
  this.bytesRead = 0;
  this.bytesWritten = 0;
}
inherit(Socket, EventEmitter);

Socket.prototype.connect = function () {
  throw new Error("net.Socket.connect is not available in kuhl: no socket layer");
};
Socket.prototype.setTimeout = function () {
  return this;
};
Socket.prototype.setNoDelay = function () {
  return this;
};
Socket.prototype.setKeepAlive = function () {
  return this;
};
Socket.prototype.setEncoding = function () {
  return this;
};
Socket.prototype.address = function () {
  return {};
};
Socket.prototype.ref = function () {
  return this;
};
Socket.prototype.unref = function () {
  return this;
};
Socket.prototype.pause = function () {
  return this;
};
Socket.prototype.resume = function () {
  return this;
};
Socket.prototype.write = function () {
  throw new Error("net.Socket.write is not available in kuhl: no socket layer");
};
Socket.prototype.end = function () {
  return this;
};
Socket.prototype.destroy = function () {
  this.destroyed = true;
  return this;
};
Socket.prototype.destroySoon = function () {
  return this.destroy();
};

function Server() {
  EventEmitter.call(this);
}
inherit(Server, EventEmitter);
Server.prototype.listen = function () {
  throw new Error("net.Server.listen is not available in kuhl: kuhl starts no server sockets");
};
Server.prototype.close = function () {
  return this;
};
Server.prototype.address = function () {
  return {};
};

function createConnection(options) {
  var s = new Socket(options);
  return s.connect(options);
}

function isIP(value) {
  if (typeof value !== "string") return 0;
  if (/^(\d{1,3}\.){3}\d{1,3}$/.test(value)) return 4;
  if (value.indexOf(":") >= 0 && /^[0-9a-fA-F:]+$/.test(value)) return 6;
  return 0;
}

function isIPv4(value) {
  return isIP(value) === 4;
}

function isIPv6(value) {
  return isIP(value) === 6;
}

module.exports = {
  Socket: Socket,
  Stream: Socket,
  Server: Server,
  createConnection: createConnection,
  connect: createConnection,
  createServer: function () {
    return new Server();
  },
  isIP: isIP,
  isIPv4: isIPv4,
  isIPv6: isIPv6,
  _normalizeArgs: function (args) {
    return [{}, args];
  },
  // The auto-selection settings Node 20 added. They are read, not acted on:
  // kuhl opens no connection of its own, so there is nothing to select between.
  // A reader that asks still gets the values Node reports by default.
  getDefaultAutoSelectFamily: function () {
    return false;
  },
  setDefaultAutoSelectFamily: function () {},
  getDefaultAutoSelectFamilyAttemptTimeout: function () {
    return 250;
  },
  setDefaultAutoSelectFamilyAttemptTimeout: function () {},
};
