'use strict';

// The global WebSocket, a client like node's. It is built on the http upgrade
// path this runtime already speaks (the npm ws library uses the same one), so
// no dependency and no second socket layer: handshake through http.request,
// frames encoded and decoded here.
//
// Binary messages arrive as Blob or ArrayBuffer, after binaryType, like node.
// Event objects are plain objects, not MessageEvent/CloseEvent instances.

var http = require('http');
var crypto = require('crypto');

var GUID = '258EAFA5-E914-47DA-95CA-C5AB0DC85B11';
var CONNECTING = 0, OPEN = 1, CLOSING = 2, CLOSED = 3;

// domError stands in for DOMException, which this runtime does not have yet:
// same name and code, so a check on e.name works as in node.
var DOM_CODES = { InvalidStateError: 11, SyntaxError: 12, InvalidAccessError: 15 };
function domError(message, name) {
  if (typeof DOMException === 'function') return new DOMException(message, name);
  var e = new Error(message);
  e.name = name;
  e.code = DOM_CODES[name];
  return e;
}

// validUtf8: the decoder replaces bad sequences with U+FFFD, so a payload that
// does not survive the round trip was not valid UTF-8.
function validUtf8(buf) {
  return Buffer.from(buf.toString('utf8'), 'utf8').equals(buf);
}

function toBuffer(data) {
  if (Buffer.isBuffer(data)) return data;
  if (data instanceof ArrayBuffer) return Buffer.from(data);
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
  var parsed;
  try {
    parsed = new URL(String(url));
  } catch (e) {
    throw domError('Invalid URL: ' + url, 'SyntaxError');
  }
  if (parsed.protocol === 'http:') parsed.protocol = 'ws:';
  else if (parsed.protocol === 'https:') parsed.protocol = 'wss:';
  if (parsed.protocol !== 'ws:' && parsed.protocol !== 'wss:') {
    throw domError('Unsupported protocol: ' + parsed.protocol, 'SyntaxError');
  }
  // String(url) too: this URL drops an empty fragment ("ws://h/#") from href.
  if (parsed.hash || String(url).indexOf('#') >= 0) throw domError('Got fragment', 'SyntaxError');
  this.url = parsed.href;
  this.readyState = CONNECTING;
  this.protocol = '';
  this._binaryType = 'blob';
  this.onopen = null;
  this.onmessage = null;
  this.onclose = null;
  this.onerror = null;
  this._listeners = {};
  this._buffer = Buffer.alloc(0);
  this._fragments = null;
  this._fragmentOp = 0;
  this._closeSent = false;
  this._opened = false;

  var secure = parsed.protocol === 'wss:';
  var lib = secure ? require('https') : http;
  var key = crypto.randomBytes(16).toString('base64');
  var wanted = [];
  if (Array.isArray(protocols)) wanted = protocols.map(String);
  else if (typeof protocols === 'string' && protocols) wanted = [protocols];
  wanted.forEach(function (p, i) {
    if (wanted.indexOf(p) !== i) throw domError('Duplicate protocol: ' + p, 'SyntaxError');
  });

  var headers = {
    Connection: 'Upgrade',
    Upgrade: 'websocket',
    'Sec-WebSocket-Key': key,
    'Sec-WebSocket-Version': '13'
  };
  if (wanted.length) headers['Sec-WebSocket-Protocol'] = wanted.join(', ');

  var pathName = (parsed.pathname || '/') + (parsed.search || '');
  var req = lib.request({
    host: parsed.hostname.charAt(0) === '[' ? parsed.hostname.slice(1, -1) : parsed.hostname,
    port: parsed.port || (secure ? 443 : 80),
    path: pathName,
    headers: headers,
    agent: false
  });

  var socket = null;
  req.on('upgrade', function (res, sock, head) {
    if (self.readyState !== CONNECTING) {
      sock.destroy();
      return;
    }
    var accept = crypto.createHash('sha1').update(key + GUID).digest('base64');
    if (res.headers['sec-websocket-accept'] !== accept) {
      sock.destroy();
      self._fail(new Error('Invalid Sec-WebSocket-Accept header'));
      return;
    }
    var chosen = res.headers['sec-websocket-protocol'] || '';
    if (chosen && wanted.indexOf(chosen) < 0) {
      sock.destroy();
      self._fail(new Error('Server sent a subprotocol that was not requested: ' + chosen));
      return;
    }
    socket = sock;
    self.protocol = chosen;
    self._opened = true;
    self.readyState = OPEN;
    sock.on('data', function (chunk) { self._receive(chunk); });
    sock.on('close', function () { self._closed(1006, '', false); });
    sock.on('error', function (err) { self._fail(err); });
    // open first: frames that came with the 101 are messages after it
    self._emit('open', {});
    if (head && head.length) self._receive(head);
  });
  req.on('response', function (res) {
    req.abort();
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

Object.defineProperty(WebSocket.prototype, 'binaryType', {
  get: function () { return this._binaryType; },
  // the spec ignores values other than these two
  set: function (v) { if (v === 'blob' || v === 'arraybuffer') this._binaryType = v; },
  configurable: true
});

// shortcut: frames go to the socket at once and are not counted, so this is
// always 0 (node 22 reports 0 as well, also after a send while closing).
Object.defineProperty(WebSocket.prototype, 'bufferedAmount', {
  get: function () { return 0; },
  configurable: true
});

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

// reportListenerError: node rethrows a listener's error on the next tick, so
// it ends the run after the current frames. A timer does the same here; a
// nextTick throw would surface as an unhandled rejection in this runtime.
function reportListenerError(e) {
  setTimeout(function () { throw e; }, 0);
}

// _emit calls the handler and the listeners. A listener that throws is
// reported as uncaught, as node's EventTarget does, so the other listeners and
// the frames still in the buffer are not lost.
WebSocket.prototype._emit = function (type, extra) {
  var event = { type: type, target: this, currentTarget: this };
  for (var k in extra) event[k] = extra[k];
  var list = (this._listeners[type] || []).slice();
  var handler = this['on' + type];
  if (typeof handler === 'function') list.unshift(handler);
  for (var i = 0; i < list.length; i++) {
    try {
      list[i].call(this, event);
    } catch (e) {
      reportListenerError(e);
    }
  }
};

WebSocket.prototype.send = function (data) {
  if (this.readyState === CONNECTING) {
    throw domError('Sent before connected.', 'InvalidStateError');
  }
  // after close() the spec drops the data without an error
  if (this.readyState !== OPEN) return;
  var isText = typeof data === 'string';
  this._socket().write(encodeFrame(isText ? 1 : 2, toBuffer(data)));
};

WebSocket.prototype.close = function (code, reason) {
  if (code !== undefined) {
    code = Number(code);
    if (code !== 1000 && !(code >= 3000 && code <= 4999)) {
      throw domError('invalid code', 'InvalidAccessError');
    }
  }
  reason = reason === undefined ? '' : String(reason);
  var reasonBytes = Buffer.from(reason, 'utf8');
  if (reasonBytes.length > 123) {
    throw domError('Reason must be less than 123 bytes; received ' + reasonBytes.length, 'SyntaxError');
  }
  if (this.readyState === CLOSING || this.readyState === CLOSED) return;
  if (this.readyState === CONNECTING) {
    // The spec fails the connection: no open, then error and close 1006.
    var self = this;
    this.readyState = CLOSING;
    this._req.abort(); // abort: this runtime's ClientRequest has no destroy()
    process.nextTick(function () {
      self._fail(new Error('WebSocket was closed before the connection was established'));
    });
    return;
  }
  this.readyState = CLOSING;
  var payload = Buffer.alloc(0);
  if (code !== undefined) {
    payload = Buffer.alloc(2);
    payload.writeUInt16BE(code, 0);
    payload = Buffer.concat([payload, reasonBytes]);
  }
  this._closeSent = true;
  this._socket().write(encodeFrame(8, payload));
};

// _fail reports a failed connection or a broken stream. Before the socket was
// open node 22.24 sets readyState to CLOSED before the error event, then fires
// close 1006; after open the error still sees OPEN, and close follows.
WebSocket.prototype._fail = function (err) {
  if (this.readyState === CLOSED) return;
  var beforeOpen = !this._opened;
  if (beforeOpen) this.readyState = CLOSED;
  this._emit('error', { error: err, message: err && err.message });
  if (beforeOpen) {
    this._emit('close', { code: 1006, reason: '', wasClean: false });
    return;
  }
  this._closed(1006, '', false);
};

// _protocolError ends the connection after a frame the RFC forbids: close
// frame 1002 to the server, then error and close 1006 to the script.
WebSocket.prototype._protocolError = function (message) {
  this._buffer = Buffer.alloc(0);
  var sock = this._socket();
  if (sock) {
    if (!this._closeSent) {
      this._closeSent = true;
      var payload = Buffer.alloc(2);
      payload.writeUInt16BE(1002, 0);
      sock.write(encodeFrame(8, payload));
    }
    sock.end();
  }
  this._fail(new Error(message));
};

// wasClean is true when the closing handshake ran, whatever the code.
WebSocket.prototype._closed = function (code, reason, wasClean) {
  if (this.readyState === CLOSED) return;
  this.readyState = CLOSED;
  this._emit('close', { code: code, reason: reason, wasClean: wasClean });
};

// _receive parses as many frames as the buffer holds. A message split over
// continuation frames is assembled first: node delivers one message event.
// No extension is negotiated, so RSV bits and unknown opcodes are errors.
WebSocket.prototype._receive = function (chunk) {
  this._buffer = Buffer.concat([this._buffer, chunk]);
  while (this.readyState === OPEN || this.readyState === CLOSING) {
    var buf = this._buffer;
    if (buf.length < 2) return;
    var fin = (buf[0] & 0x80) !== 0;
    var opcode = buf[0] & 0x0f;
    var masked = (buf[1] & 0x80) !== 0;
    var len = buf[1] & 0x7f;
    var control = (opcode & 0x8) !== 0;
    if (buf[0] & 0x70) return this._protocolError('RSV bits must be clear');
    if ((opcode > 0x2 && opcode < 0x8) || opcode > 0xa) {
      return this._protocolError('Unknown opcode ' + opcode);
    }
    if (control && (!fin || len > 125)) {
      return this._protocolError('A control frame must not be fragmented or longer than 125 bytes');
    }
    // A server must not mask; refusing here is what the RFC asks for.
    if (masked) return this._protocolError('A server frame must not be masked');
    var at = 2;
    if (len === 126) {
      if (buf.length < 4) return;
      len = buf.readUInt16BE(2);
      at = 4;
    } else if (len === 127) {
      if (buf.length < 10) return;
      var high = buf.readUInt32BE(2);
      if (high > 0x1fffff) return this._protocolError('Frame length above 2^53');
      len = high * 4294967296 + buf.readUInt32BE(6);
      at = 10;
    }
    if (buf.length < at + len) return;
    var payload = buf.slice(at, at + len);
    this._buffer = buf.slice(at + len);
    if (opcode === 0x8) {
      if (payload.length === 1) return this._protocolError('Close frame with a one-byte payload');
      var code = payload.length >= 2 ? payload.readUInt16BE(0) : 1005;
      var rest = payload.slice(2);
      if (!validUtf8(rest)) return this._protocolError('Close reason is not valid UTF-8');
      var sock = this._socket();
      if (!this._closeSent) {
        this._closeSent = true;
        sock.write(encodeFrame(8, payload.slice(0, 2)));
      }
      sock.end();
      this._closed(code, rest.toString('utf8'), true);
      return;
    }
    if (opcode === 0x9) {
      if (!this._closeSent) this._socket().write(encodeFrame(10, payload));
      continue;
    }
    if (opcode === 0xa) continue;
    if (opcode === 0x0) {
      if (!this._fragments) return this._protocolError('Continuation frame without a message');
      this._fragments.push(payload);
    } else {
      if (this._fragments) return this._protocolError('New message inside a fragmented one');
      this._fragments = [payload];
      this._fragmentOp = opcode;
    }
    if (!fin) continue;
    var whole = this._fragments.length === 1 ? this._fragments[0] : Buffer.concat(this._fragments);
    var op = this._fragmentOp;
    this._fragments = null;
    if (op === 0x1 && !validUtf8(whole)) return this._protocolError('Text message is not valid UTF-8');
    this._deliver(op, whole);
  }
};

WebSocket.prototype._deliver = function (opcode, payload) {
  var data;
  if (opcode === 0x1) data = payload.toString('utf8');
  else if (this._binaryType === 'arraybuffer') {
    data = payload.buffer.slice(payload.byteOffset, payload.byteOffset + payload.length);
  } else data = new Blob([payload]);
  this._emit('message', { data: data });
};

module.exports = WebSocket;
