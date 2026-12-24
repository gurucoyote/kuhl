// The global WebSocket against a strict test server: masking, control frames,
// fragmentation, 64-bit lengths, the closing handshake, argument checks and
// protocol violations. Scenarios run one after the other and the server only
// reports through the client, so the output is the same on every run and the
// same as node's.
var http = require("http");
var crypto = require("crypto");

var GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11";

// frame builds an unmasked server frame; first is the whole first byte.
function frame(first, payload) {
  payload = Buffer.from(payload || "");
  var head;
  if (payload.length < 126) {
    head = Buffer.from([first, payload.length]);
  } else if (payload.length < 65536) {
    head = Buffer.from([first, 126, 0, 0]);
    head.writeUInt16BE(payload.length, 2);
  } else {
    head = Buffer.from([first, 127, 0, 0, 0, 0, 0, 0, 0, 0]);
    head.writeUInt32BE(payload.length, 6);
  }
  return Buffer.concat([head, payload]);
}

function closePayload(code, reason) {
  var b = Buffer.alloc(2);
  b.writeUInt16BE(code, 0);
  return Buffer.concat([b, Buffer.from(reason || "")]);
}

// readFrames parses client frames. A client frame without the mask bit breaks
// the protocol: the server reports it and drops the connection.
function readFrames(socket, onFrame) {
  var buf = Buffer.alloc(0);
  socket.on("data", function (chunk) {
    buf = Buffer.concat([buf, chunk]);
    for (;;) {
      if (buf.length < 2) return;
      var fin = (buf[0] & 0x80) !== 0;
      var opcode = buf[0] & 0x0f;
      var len = buf[1] & 0x7f;
      var at = 2;
      if (len === 126) {
        if (buf.length < 4) return;
        len = buf.readUInt16BE(2);
        at = 4;
      } else if (len === 127) {
        if (buf.length < 10) return;
        len = buf.readUInt32BE(2) * 4294967296 + buf.readUInt32BE(6);
        at = 10;
      }
      if (!(buf[1] & 0x80)) {
        socket.unmasked = true;
        socket.destroy();
        return;
      }
      var mask = buf.slice(at, at + 4);
      at += 4;
      if (buf.length < at + len) return;
      var payload = Buffer.from(buf.slice(at, at + len));
      for (var i = 0; i < payload.length; i++) payload[i] ^= mask[i & 3];
      buf = buf.slice(at + len);
      onFrame({ fin: fin, opcode: opcode, payload: payload });
    }
  });
}

// Each scenario's server half, keyed by path. stats collects what the client
// prints once the server side of the connection has closed.
var stats = {};
var behaviours = {
  "/ctrl": function (socket) {
    socket.write(frame(0x89, "p1"));
    readFrames(socket, function (f) {
      if (f.opcode === 0xa) {
        stats.pongs.push(f.payload.toString());
        if (f.payload.toString() === "p1") {
          // a fragmented message with a ping between its parts
          socket.write(frame(0x01, "frag"));
          socket.write(frame(0x89, "p2"));
        } else {
          socket.write(frame(0x80, "ment"));
          var big = Buffer.alloc(70000);
          for (var i = 0; i < big.length; i++) big[i] = i & 0xff;
          socket.write(frame(0x82, big));
        }
      } else if (f.opcode === 0x2) {
        stats.binary = f.payload.length + " bytes, fin " + f.fin + ", last " + f.payload[69999];
        socket.write(frame(0x88, closePayload(4000, "bye")));
      } else if (f.opcode === 0x8) {
        stats.closeReply = f.payload.length;
        socket.end();
      }
    });
  },
  "/close-default": function (socket) {
    readFrames(socket, function (f) {
      if (f.opcode !== 0x8) return;
      stats.closes.push(f.payload.length);
      if (stats.closes.length === 1) {
        socket.write(frame(0x88));
        setTimeout(function () { socket.end(); }, 20);
      }
    });
  },
  "/close-validate": function (socket) {
    readFrames(socket, function (f) {
      if (f.opcode === 0x1) stats.texts.push(f.payload.toString());
      if (f.opcode !== 0x8) return;
      stats.closes.push(f.payload.readUInt16BE(0) + "/" + (f.payload.length - 2));
      socket.write(frame(0x88, f.payload));
      socket.end();
    });
  },
  "/blob": function (socket) {
    socket.write(Buffer.concat([frame(0x81, "one"), frame(0x82, "bin"),
      frame(0x88, closePayload(1000, ""))]));
    readFrames(socket, function (f) { if (f.opcode === 0x8) socket.end(); });
  },
  "/bad-ctrl-len": function (socket) { socket.write(frame(0x89, Buffer.alloc(126))); },
  "/bad-ctrl-fin": function (socket) { socket.write(frame(0x09, "x")); },
  "/bad-rsv": function (socket) { socket.write(frame(0xc1, "x")); },
  "/bad-opcode": function (socket) { socket.write(frame(0x83, "x")); },
  "/bad-utf8": function (socket) { socket.write(frame(0x81, Buffer.from([0x61, 0xff, 0x62]))); },
  "/bad-interleave": function (socket) { socket.write(Buffer.concat([frame(0x01, "a"), frame(0x81, "b")])); },
  "/bad-cont": function (socket) { socket.write(frame(0x80, "x")); },
};

var sockets = [];
var server = http.createServer(function (req, res) {
  res.statusCode = 404;
  res.end("not a websocket request");
});

server.on("upgrade", function (req, socket) {
  sockets.push(socket);
  socket.on("error", function () {});
  var path = req.url.split("?")[0];
  var accept = crypto.createHash("sha1")
    .update(req.headers["sec-websocket-key"] + GUID)
    .digest("base64");
  var extra = "";
  var sub = req.url.split("answer=")[1];
  if (sub) extra = "Sec-WebSocket-Protocol: " + sub + "\r\n";
  socket.write(
    "HTTP/1.1 101 Switching Protocols\r\n" +
    "Upgrade: websocket\r\n" +
    "Connection: Upgrade\r\n" +
    "Sec-WebSocket-Accept: " + accept + "\r\n" + extra + "\r\n"
  );
  var serverClosed = new Promise(function (resolve) { socket.on("close", resolve); });
  socket.serverClosed = serverClosed;
  pending.forEach(function (p) { if (p.path === path) p.socket(socket); });
  (behaviours[path] || readFrames.bind(null, socket, function (f) {
    if (f.opcode === 0x8) { socket.write(frame(0x88, f.payload)); socket.end(); }
  }))(socket);
});

var base;
var pending = [];

function errName(fn) {
  try { fn(); return "no error"; } catch (e) { return e.name; }
}

// scenario connects to path, lets setup drive the client, and resolves once
// the client has closed and, when the server saw the connection, the server
// side has closed too.
function scenario(name, path, protocols, setup) {
  return new Promise(function (resolve) {
    var socketSeen = null;
    var entry = { path: path.split("?")[0], socket: function (s) { socketSeen = s; } };
    pending.push(entry);
    var ws = protocols === undefined ? new WebSocket(base + path) : new WebSocket(base + path, protocols);
    var log = function () {
      console.log.apply(console, [name + ":"].concat(Array.prototype.slice.call(arguments)));
    };
    ws.onerror = function (e) { log("error event, readyState", ws.readyState); };
    setup(ws, log);
    var userClose = ws.onclose;
    ws.onclose = function (e) {
      log("close", e.code, JSON.stringify(e.reason), "wasClean", e.wasClean, "readyState", ws.readyState);
      var after = userClose ? userClose(e) : null;
      pending.splice(pending.indexOf(entry), 1);
      // After a protocol violation node's client leaves the TCP connection to
      // the server; the server drops it after a while.
      var drop;
      var wait = socketSeen ? Promise.race([socketSeen.serverClosed, new Promise(function (r) {
        drop = setTimeout(function () { socketSeen.destroy(); r(); }, 300);
      })]) : Promise.resolve();
      Promise.all([wait, after]).then(function () {
        clearTimeout(drop);
        if (socketSeen && socketSeen.unmasked) log("server: UNMASKED client frame");
        setTimeout(resolve, 10);
      });
    };
  });
}

server.listen(0, "127.0.0.1", function () {
  base = "ws://127.0.0.1:" + server.address().port;

  console.log("url ftp:", errName(function () { new WebSocket("ftp://127.0.0.1/"); }));
  console.log("url fragment:", errName(function () { new WebSocket("ws://127.0.0.1/#x"); }));
  console.log("url invalid:", errName(function () { new WebSocket("not a url"); }));

  scenario("ctrl", "/ctrl", undefined, function (ws, log) {
    log("binaryType", ws.binaryType, "bufferedAmount", ws.bufferedAmount);
    stats.pongs = [];
    ws.onopen = function () { ws.binaryType = "arraybuffer"; };
    ws.onmessage = function (e) {
      if (typeof e.data === "string") { log("text", e.data); return; }
      var view = new Uint8Array(e.data);
      log("binary", Object.prototype.toString.call(e.data), e.data.byteLength, view[69999]);
      ws.send(e.data);
    };
    ws.onclose = function () {
      log("server saw pongs", stats.pongs.join(","), "binary", stats.binary);
    };
  }).then(function () {
    return scenario("close-default", "/close-default", undefined, function (ws, log) {
      stats.closes = [];
      log("send before open:", errName(function () { ws.send("x"); }));
      ws.onopen = function () {
        ws.close();
        ws.close();
        ws.close(1000);
        log("after close: readyState", ws.readyState);
      };
    });
  }).then(function () {
    log2("close-default: server saw close frames", JSON.stringify(stats.closes));
    return scenario("close-validate", "/close-validate", undefined, function (ws, log) {
      stats.closes = [];
      stats.texts = [];
      ws.onopen = function () {
        log("close(1001):", errName(function () { ws.close(1001); }));
        log("close(5000):", errName(function () { ws.close(5000); }));
        log("long reason:", errName(function () { ws.close(1000, "\u00e9".repeat(62)); }));
        log("ok close:", errName(function () { ws.close(3000, "x".repeat(123)); }));
        log("send while closing:", errName(function () { ws.send("late"); }), "bufferedAmount", ws.bufferedAmount);
      };
    });
  }).then(function () {
    log2("close-validate: server saw", JSON.stringify(stats.closes), "texts", JSON.stringify(stats.texts));
    // node 22 fires error twice and no close event here (undici), the spec
    // asks for error and close 1006: only what both agree on is printed.
    return new Promise(function (resolve) {
      // an http: URL stands for ws:
      var ws = new WebSocket("http" + base.slice(2) + "/connecting");
      console.log("connecting: url", ws.url === base + "/connecting");
      var opened = false;
      ws.onopen = function () { opened = true; };
      ws.onerror = function () {};
      ws.close();
      console.log("connecting: readyState after close", ws.readyState);
      setTimeout(function () {
        console.log("connecting: opened", opened, "readyState", ws.readyState === 1 ? "OPEN" : "not open");
        resolve();
      }, 200);
    });
  }).then(function () {
    return scenario("blob", "/blob", undefined, function (ws, log) {
      var blob = Promise.resolve();
      ws.onmessage = function (e) {
        if (typeof e.data !== "string") {
          log("binary is Blob", e.data instanceof Blob, "size", e.data.size);
          blob = e.data.text();
          return;
        }
        log("message", e.data);
      };
      ws.onclose = function () { return blob.then(function (t) { log("blob text", t); }); };
    });
  }).then(function () {
    return scenario("proto", "/proto?answer=b", ["a", "b"], function (ws, log) {
      ws.onopen = function () { log("protocol", ws.protocol); ws.close(); };
    });
  }).then(function () {
    // A failed handshake: node 22.24 sets readyState to CLOSED and fires error
    // (the close event is checked in websocket_spec.js, not printed here).
    return new Promise(function (resolve) {
      var ws = new WebSocket(base + "/proto?answer=c", ["a", "b"]);
      ws.onopen = function () { console.log("proto-bad: open (must not happen)"); };
      ws.onerror = function () { console.log("proto-bad: error event, readyState", ws.readyState); };
      setTimeout(function () {
        console.log("proto-bad: protocol", JSON.stringify(ws.protocol), "open", ws.readyState === 1);
        resolve();
      }, 200);
    });
  }).then(function () {
    var bad = ["/bad-ctrl-len", "/bad-ctrl-fin", "/bad-rsv", "/bad-opcode", "/bad-utf8",
      "/bad-interleave", "/bad-cont"];
    return bad.reduce(function (p, path) {
      return p.then(function () {
        return scenario(path.slice(1), path, undefined, function (ws, log) {
          ws.onmessage = function (e) { log("message (must not happen)", e.data); };
        });
      });
    }, Promise.resolve());
  }).then(function () {
    sockets.forEach(function (s) { s.destroy(); });
    server.close();
  });
});

function log2() { console.log.apply(console, arguments); }
