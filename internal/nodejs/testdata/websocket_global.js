// The global WebSocket against a server this script builds itself: the
// handshake and one frame in each direction, printed line by line so the run
// can be compared with node's.
var http = require("http");
var crypto = require("crypto");

var GUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11";

function encodeText(text) {
  var payload = Buffer.from(text, "utf8");
  var head;
  if (payload.length < 126) {
    head = Buffer.alloc(2);
    head[1] = payload.length;
  } else {
    head = Buffer.alloc(4);
    head[1] = 126;
    head.writeUInt16BE(payload.length, 2);
  }
  head[0] = 0x81;
  return Buffer.concat([head, payload]);
}

// readFrames parses client frames, which must be masked, and calls onMessage
// per text frame.
function readFrames(socket, onMessage) {
  var buf = Buffer.alloc(0);
  socket.on("data", function (chunk) {
    buf = Buffer.concat([buf, chunk]);
    for (;;) {
      if (buf.length < 2) return;
      var opcode = buf[0] & 0x0f;
      var len = buf[1] & 0x7f;
      var at = 2;
      if (len === 126) {
        if (buf.length < 4) return;
        len = buf.readUInt16BE(2);
        at = 4;
      }
      if (!(buf[1] & 0x80)) {
        // RFC 6455 5.1: a client must mask every frame.
        console.log("server: unmasked client frame");
        socket.destroy();
        return;
      }
      var mask = buf.slice(at, at + 4);
      at += 4;
      if (buf.length < at + len) return;
      var payload = Buffer.from(buf.slice(at, at + len));
      for (var i = 0; i < payload.length; i++) payload[i] ^= mask[i & 3];
      buf = buf.slice(at + len);
      if (opcode === 1) onMessage(payload.toString("utf8"));
      if (opcode === 8) {
        // Answer the close with a close frame, then end: a bare end() makes a
        // client report an error instead of a clean close.
        var frame = Buffer.concat([Buffer.from([0x88, payload.length]), payload]);
        socket.write(frame);
        socket.end();
      }
    }
  });
}

var server = http.createServer(function (req, res) {
  res.statusCode = 404;
  res.end("not a websocket request");
});

server.on("upgrade", function (req, socket) {
  var accept = crypto.createHash("sha1")
    .update(req.headers["sec-websocket-key"] + GUID)
    .digest("base64");
  socket.write(
    "HTTP/1.1 101 Switching Protocols\r\n" +
    "Upgrade: websocket\r\n" +
    "Connection: Upgrade\r\n" +
    "Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
  );
  socket.write(encodeText("hallo vom server"));
  readFrames(socket, function (text) {
    socket.write(encodeText("echo:" + text));
  });
});

server.listen(0, "127.0.0.1", function () {
  var url = "ws://127.0.0.1:" + server.address().port + "/chat";
  var ws = new WebSocket(url);
  var seen = 0;
  ws.onopen = function () {
    console.log("open, readyState", ws.readyState, "url ok", ws.url === url);
    ws.send("von der anderen seite");
  };
  ws.onmessage = function (event) {
    console.log("message:", event.data, typeof event.data);
    seen++;
    if (seen === 2) ws.close(1000, "fertig");
  };
  ws.onclose = function (event) {
    console.log("close:", event.code, event.reason);
    server.close();
  };
  ws.onerror = function (event) {
    console.log("error:", event.message);
  };
});
