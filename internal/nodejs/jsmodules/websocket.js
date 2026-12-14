'use strict';

// The global WebSocket, a client like node's. It is built on the http upgrade
// path this runtime already speaks (the npm ws library uses the same one), so
// no dependency and no second socket layer: handshake through http.request,
// frames encoded and decoded here.
//
// Deviations from node, both documented in the README: binary messages arrive
// as Buffer (node hands out a Blob) and a fragmented message is assembled
// before it is delivered.

var http = require('http');
var crypto = require('crypto');

var GUID = '258EAFA5-E914-47DA-95CA-C5AB0DC85B11';
var CONNECTING = 0, OPEN = 1, CLOSING = 2, CLOSED = 3;

function toBuffer(data) {
  if (Buffer.isBuffer(data)) return data;
  if (typeof data === 'string') return Buffer.from(data, 'utf8');
  if (data && data.buffer instanceof ArrayBuffer) {
    return Buffer.from(new Uint8Array(data.buffer, data.byteOffset || 0, data.byteLength));
  }
  if (data && typeof data.length === 'number') return Buffer.from(data);
  return Buffer.from(String(data), 'utf8');
}

function encodeFrame(opcode, payload) {
  var len = payload.length;
  var head;
  if (len < 126) {
    head = Buffer.alloc(6);
    head[1] = 0x80 | len;
  } else if (len < 65536) {
    head = Buffer.alloc(8);
    head[1] = 0x80 | 126;
    head.writeUInt16BE(len, 2);
  } else {
    head = Buffer.alloc(14);
    head[1] = 0x80 | 127;
    head.writeUInt32BE(0, 2);
    head.writeUInt32BE(len, 6);
  }
  head[0] = 0x80 | opcode;
  var mask = crypto.randomBytes(4);
  mask.copy(head, head.length - 4);
  var body = Buffer.alloc(len);
  for (var i = 0; i < len; i++) {
    body[i] = payload[i] ^ mask[i & 3];
  }
  return Buffer.concat([head, body]);
}

function WebSocket(url, protocols) {
  if (!(this instanceof WebSocket)) {
    throw new TypeError("Class constructor WebSocket cannot be invoked without 'new'");
  }
  var self = this;
  this.url = String(url);
  this.readyState = CONNECTING;
  this.protocol = '';
  this.binaryType = 'arraybuffer';
  this.onopen = null;
  this.onmessage = null;
  this.onclose = null;
  this.onerror = null;
  this._listeners = {};
  this._buffer = Buffer.alloc(0);
  this._fragments = null;
  this._fragmentOp = 0;
  this._closeSent = false;

  var parsed;
  try {
    parsed = new URL(this.url);
  } catch (e) {
    throw new TypeError("Invalid URL: " + this.url);
  }
  var secure = parsed.protocol === 'wss:' || parsed.protocol === 'https:';
  var lib = secure ? require('https') : http;
  var key = crypto.randomBytes(16).toString('base64');
  var wanted = [];
  if (Array.isArray(protocols)) wanted = protocols.map(String);
  else if (typeof protocols === 'string' && protocols) wanted = [protocols];

  var headers = {
    Connection: 'Upgrade',
    Upgrade: 'websocket',
    'Sec-WebSocket-Key': key,
    'Sec-WebSocket-Version': '13'
  };
  if (wanted.length) headers['Sec-WebSocket-Protocol'] = wanted.join(', ');

  var pathName = (parsed.pathname || '/') + (parsed.search || '');
  var req = lib.request({
    host: parsed.hostname,
    port: parsed.port || (secure ? 443 : 80),
    path: pathName,
    headers: headers,
    agent: false
  });

  var socket = null;
  req.on('upgrade', function (res, sock, head) {
    var accept = crypto.createHash('sha1').update(key + GUID).digest('base64');
    if (res.headers['sec-websocket-accept'] !== accept) {
      sock.destroy();
      self._fail(new Error('Invalid Sec-WebSocket-Accept header'));
      return;
    }
    socket = sock;
    self.protocol = res.headers['sec-websocket-protocol'] || '';
    self.readyState = OPEN;
    sock.on('data', function (chunk) { self._receive(chunk); });
    sock.on('close', function () { self._closed(1006, ''); });
    sock.on('error', function (err) { self._fail(err); });
    if (head && head.length) self._receive(head);
    self._emit('open', {});
  });
  req.on('response', function (res) {
    req.destroy();
    self._fail(new Error('Unexpected server response: ' + res.statusCode));
  });
  req.on('error', function (err) {
    self._fail(err);
  });
  req.end();
  this._req = req;
  this._socket = function () { return socket; };
}

WebSocket.CONNECTING = CONNECTING;
WebSocket.OPEN = OPEN;
WebSocket.CLOSING = CLOSING;
WebSocket.CLOSED = CLOSED;
WebSocket.prototype.CONNECTING = CONNECTING;
WebSocket.prototype.OPEN = OPEN;
WebSocket.prototype.CLOSING = CLOSING;
WebSocket.prototype.CLOSED = CLOSED;

WebSocket.prototype.addEventListener = function (type, fn) {
  if (typeof fn !== 'function') return;
  (this._listeners[type] = this._listeners[type] || []).push(fn);
};

WebSocket.prototype.removeEventListener = function (type, fn) {
  var list = this._listeners[type];
  if (!list) return;
  var at = list.indexOf(fn);
  if (at >= 0) list.splice(at, 1);
};

WebSocket.prototype._emit = function (type, extra) {
  var event = { type: type, target: this, currentTarget: this };
  for (var k in extra) event[k] = extra[k];
  var handler = this['on' + type];
  if (typeof handler === 'function') {
    try { handler.call(this, event); } catch (e) { throw e; }
  }
  var list = this._listeners[type] || [];
  for (var i = 0; i < list.length; i++) {
    list[i].call(this, event);
  }
};

WebSocket.prototype.send = function (data) {
  if (this.readyState !== OPEN) {
    throw new Error('WebSocket is not open: readyState ' + this.readyState);
  }
  var isText = typeof data === 'string';
  this._socket().write(encodeFrame(isText ? 1 : 2, toBuffer(data)));
};

WebSocket.prototype.close = function (code, reason) {
  if (this.readyState === CLOSED) return;
  this.readyState = CLOSING;
  if (this._socket()) {
    var payload = Buffer.alloc(2 + Buffer.byteLength(reason || ''));
    payload.writeUInt16BE(code === undefined ? 1000 : code, 0);
    if (reason) payload.write(String(reason), 2);
    this._closeSent = true;
    this._socket().write(encodeFrame(8, payload));
  }
};

WebSocket.prototype._fail = function (err) {
  if (this.readyState === CLOSED) return;
  this._emit('error', { error: err, message: err && err.message });
  this._closed(1006, '');
};

WebSocket.prototype._closed = function (code, reason) {
  if (this.readyState === CLOSED) return;
  this.readyState = CLOSED;
  this._emit('close', { code: code, reason: reason, wasClean: code === 1000 });
};

// _receive parses as many frames as the buffer holds. A message split over
// continuation frames is assembled first: node delivers one message event.
WebSocket.prototype._receive = function (chunk) {
  this._buffer = Buffer.concat([this._buffer, chunk]);
  for (;;) {
    var buf = this._buffer;
    if (buf.length < 2) return;
    var fin = (buf[0] & 0x80) !== 0;
    var opcode = buf[0] & 0x0f;
    var masked = (buf[1] & 0x80) !== 0;
    var len = buf[1] & 0x7f;
    var at = 2;
    if (len === 126) {
      if (buf.length < 4) return;
      len = buf.readUInt16BE(2);
      at = 4;
    } else if (len === 127) {
      if (buf.length < 10) return;
      len = buf.readUInt32BE(6);
      at = 10;
    }
    if (masked) at += 4;
    if (buf.length < at + len) return;
    var payload = buf.slice(at, at + len);
    if (masked) {
      // A server must not mask; refusing here is what the RFC asks for.
      this._buffer = Buffer.alloc(0);
      this._fail(new Error('A server frame must not be masked'));
      return;
    }
    this._buffer = buf.slice(at + len);
    if (opcode === 0x8) {
      var code = payload.length >= 2 ? payload.readUInt16BE(0) : 1005;
      var reason = payload.length > 2 ? payload.slice(2).toString('utf8') : '';
      if (this._socket() && !this._closeSent) {
        this._closeSent = true;
        this._socket().write(encodeFrame(8, payload.length >= 2 ? payload.slice(0, 2) : Buffer.alloc(0)));
      }
      if (this._socket()) this._socket().end();
      this._closed(code, reason);
      return;
    }
    if (opcode === 0x9) {
      if (this._socket()) this._socket().write(encodeFrame(10, payload));
      continue;
    }
    if (opcode === 0xa) continue;
    if (opcode === 0x1 || opcode === 0x2) {
      if (!fin) {
        this._fragments = [payload];
        this._fragmentOp = opcode;
        continue;
      }
      this._deliver(opcode, payload);
      continue;
    }
    if (opcode === 0x0) {
      if (!this._fragments) continue;
      this._fragments.push(payload);
      if (fin) {
        var whole = Buffer.concat(this._fragments);
        var op = this._fragmentOp;
        this._fragments = null;
        this._deliver(op, whole);
      }
      continue;
    }
  }
};

WebSocket.prototype._deliver = function (opcode, payload) {
  var data = opcode === 0x1 ? payload.toString('utf8') : payload;
  this._emit('message', { data: data });
};

module.exports = WebSocket;
