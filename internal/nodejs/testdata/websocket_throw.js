// A message handler that throws: node reports the error as uncaught and ends
// the run with 1, but the frames that arrived in the same chunk are still
// delivered first, and the listener after the throwing one still runs.
var http = require("http");
var crypto = require("crypto");

function text(s) {
  return Buffer.concat([Buffer.from([0x81, s.length]), Buffer.from(s)]);
}

var server = http.createServer();
server.on("upgrade", function (req, socket) {
  socket.on("error", function () {});
  var accept = crypto.createHash("sha1")
    .update(req.headers["sec-websocket-key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")
    .digest("base64");
  socket.write(
    "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
    "Sec-WebSocket-Accept: " + accept + "\r\n\r\n"
  );
  socket.write(Buffer.concat([text("one"), text("two")]));
});

server.listen(0, "127.0.0.1", function () {
  var ws = new WebSocket("ws://127.0.0.1:" + server.address().port + "/");
  ws.onmessage = function (e) {
    console.log("handler", e.data);
    if (e.data === "one") throw new Error("boom in handler");
  };
  ws.addEventListener("message", function (e) { console.log("listener", e.data); });
});
