// net: a real TCP server on Go's net package, behind globalThis.__kuhlNet.
//
// The classes keep node's shape; a socket without a Go handle (one built with
// `new net.Socket()`) still names the limit when connect() is called. Listening
// and the accepted connections are real: bytes arrive as Buffer chunks, write
// and end reach the peer, and pause stops the reader on the Go side.
"use strict";

var EventEmitter = require("events").EventEmitter;

var bridge = typeof __kuhlNet !== "undefined" ? __kuhlNet : null;

function inherit(ctor, base) {
  ctor.prototype = Object.create(base.prototype);
  ctor.prototype.constructor = ctor;
  Object.setPrototypeOf(ctor, base);
  return ctor;
}

function Socket(handle) {
  EventEmitter.call(this);
  this.connecting = false;
  this.destroyed = false;
  this.readable = true;
  this.writable = true;
  this.encrypted = false;
  this.bytesRead = 0;
  this.bytesWritten = 0;
  this._encoding = null;
  if (handle) attach(this, handle);
}
inherit(Socket, EventEmitter);

// attach ties a JS socket to the Go connection and makes setEncoding work by
// converting each chunk before the script's listeners see it.
function attach(sock, handle) {
  sock._handle = handle;
  sock.remoteAddress = handle.remoteAddress;
  sock.remotePort = handle.remotePort;
  sock.remoteFamily = handle.remoteFamily;
  sock.localAddress = handle.localAddress;
  sock.localPort = handle.localPort;
  var raw = sock.emit;
  sock.emit = function (name, value) {
    if (name === "data" && value && sock._encoding) {
      value = value.toString(sock._encoding);
    }
    if (name === "data" || name === "end") {
      sock.bytesRead = handle.bytesRead;
    }
    return raw.call(this, name, value);
  };
  sock.on("end", function () {
    sock.readable = false;
  });
  sock.on("close", function () {
    sock.destroyed = true;
    sock.readable = false;
    sock.writable = false;
  });
  if (sock._paused) handle.pause();
  handle.bind(sock);
}

function noHandle(what) {
  throw new Error(what + " is not available in kuhl: no socket layer");
}

// connect dials through the bridge. Writes made before the connection is up are
// queued, which is what node does (socket.write('x'); socket.connect(...) works).
Socket.prototype.connect = function () {
  var args = Array.prototype.slice.call(arguments);
  var options = {};
  var callback = null;
  if (typeof args[args.length - 1] === "function") callback = args.pop();
  if (args[0] && typeof args[0] === "object") {
    options = args[0];
  } else {
    options = { port: args[0] };
    if (typeof args[1] === "string") options.host = args[1];
  }
  return this._dial(Number(options.port), options.host || "127.0.0.1", null, callback);
};

Socket.prototype._dial = function (port, host, tlsOptions, callback) {
  if (!bridge) noHandle("net.Socket.connect");
  var self = this;
  this.connecting = true;
  this._pending = this._pending || [];
  bridge.connect(port, host, tlsOptions || null, function (err, handle) {
    if (err) {
      self.connecting = false;
      self.emit("error", err);
      return;
    }
    attach(self, handle);
    self.connecting = false;
    self.emit("connect");
    self.emit("ready");
    var queue = self._pending || [];
    self._pending = [];
    for (var i = 0; i < queue.length; i++) {
      if (queue[i].end) self._handle.end();
      else self._handle.write(queue[i].chunk);
    }
    if (typeof callback === "function") callback();
  });
  return this;
};
Socket.prototype.write = function (chunk, encoding, callback) {
  if (!this._handle) {
    if (!this.connecting) noHandle("net.Socket.write");
    this._pending = this._pending || [];
    this._pending.push({ chunk: Buffer.from(chunk) });
    if (typeof encoding === "function") callback = encoding;
    if (typeof callback === "function") callback();
    return true;
  }
  var ok = this._handle.write(chunk);
  if (typeof encoding === "function") callback = encoding;
  if (typeof callback === "function") callback();
  return ok;
};
Socket.prototype.end = function (chunk, encoding, callback) {
  if (typeof chunk === "function") {
    callback = chunk;
    chunk = null;
  }
  if (chunk) this.write(chunk, encoding);
  if (!this._handle && this.connecting) {
    this._pending = this._pending || [];
    this._pending.push({ end: true });
  } else if (this._handle) {
    this._handle.end();
  }
  if (typeof callback === "function") callback();
  return this;
};
Socket.prototype.destroy = function () {
  this.destroyed = true;
  if (this._handle) this._handle.destroy();
  return this;
};
Socket.prototype.destroySoon = function () {
  return this.destroy();
};
Socket.prototype.pause = function () {
  // Remembered for a socket still connecting: attach applies it.
  this._paused = true;
  if (this._handle) this._handle.pause();
  return this;
};
Socket.prototype.resume = function () {
  this._paused = false;
  if (this._handle) this._handle.resume();
  return this;
};
Socket.prototype.setEncoding = function (encoding) {
  this._encoding = encoding;
  return this;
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
Socket.prototype.address = function () {
  return { address: this.localAddress, family: this.remoteFamily, port: this.localPort };
};
Socket.prototype.ref = function () {
  return this;
};
Socket.prototype.unref = function () {
  return this;
};

function Server(listener) {
  EventEmitter.call(this);
  if (typeof listener === "function") this._listener = listener;
}
inherit(Server, EventEmitter);
Server.prototype.listen = function () {
  if (!bridge) {
    throw new Error("net.Server.listen is not available in kuhl: kuhl starts no sockets");
  }
  var args = Array.prototype.slice.call(arguments);
  var callback = null;
  if (typeof args[args.length - 1] === "function") callback = args.pop();
  var port = 0;
  var host = "";
  if (args[0] && typeof args[0] === "object") {
    port = args[0].port || 0;
    host = args[0].host || "";
  } else if (typeof args[0] === "number") {
    port = args[0];
    if (typeof args[1] === "string") host = args[1];
  } else if (typeof args[0] === "string") {
    throw new Error("net.Server.listen: only tcp ports are supported, not " + args[0]);
  }
  var self = this;
  this._handle = bridge.listen(
    port,
    host,
    this._tls || null,
    function (handle) {
      var sock = self._tls ? new TLSSocket(handle) : new Socket(handle);
      if (self._listener) self._listener(sock);
      self.emit("connection", sock);
    },
    function () {
      self.listening = true;
      if (callback) callback();
      self.emit("listening");
    },
  );
  return this;
};
Server.prototype.close = function (callback) {
  if (this._handle) this._handle.close();
  this.listening = false;
  if (typeof callback === "function") callback();
  this.emit("close");
  return this;
};
Server.prototype.address = function () {
  return this._handle ? this._handle.address() : {};
};
Server.prototype.ref = function () {
  return this;
};
Server.prototype.unref = function () {
  return this;
};

// A TLS connection is the same socket with encrypted set; the handshake itself
// runs in Go.
function TLSSocket(handle) {
  Socket.call(this, handle);
  this.encrypted = true;
}
inherit(TLSSocket, Socket);
TLSSocket.prototype.getPeerCertificate = function () {
  return {};
};
TLSSocket.prototype.getProtocol = function () {
  return null;
};

// createConnection and connect take the same argument shapes as connect(), so
// the arguments are passed through unchanged (net.connect(port, host, cb)).
function createConnection() {
  var s = new Socket();
  s.connect.apply(s, arguments);
  return s;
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
  TLSSocket: TLSSocket,
  createConnection: createConnection,
  connect: createConnection,
  createServer: function (options, listener) {
    if (typeof options === "function") {
      listener = options;
      options = {};
    }
    return new Server(listener);
  },
  isIP: isIP,
  isIPv4: isIPv4,
  isIPv6: isIPv6,
  _normalizeArgs: function (args) {
    return [{}, args];
  },
  getDefaultAutoSelectFamily: function () {
    return false;
  },
  setDefaultAutoSelectFamily: function () {},
  getDefaultAutoSelectFamilyAttemptTimeout: function () {
    return 250;
  },
  setDefaultAutoSelectFamilyAttemptTimeout: function () {},
};
