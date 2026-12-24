// Where node 22 (undici) parts from the WHATWG spec, kuhl follows the spec, so
// this script is not compared with node: close() while connecting and a
// rejected handshake fire error and close 1006 (node fires no close), and a
// 64-bit frame length above 2^53 is refused (node waits for the payload).
var http = require("http");
var crypto = require("crypto");

var server = http.createServer();
server.on("upgrade", function (req, socket) {
  socket.on("error", function () {});
  var accept = crypto.createHash("sha1")
    .update(req.headers["sec-websocket-key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")
    .digest("base64");
  var extra = req.url === "/proto" ? "Sec-WebSocket-Protocol: c\r\n" : "";
  socket.write(
    "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
    "Sec-WebSocket-Accept: " + accept + "\r\n" + extra + "\r\n"
  );
  if (req.url === "/huge") socket.write(Buffer.from([0x82, 127, 0, 0x20, 0, 0, 0, 0, 0, 1]));
});

function run(name, path, protocols, after) {
  return new Promise(function (resolve) {
    var ws = new WebSocket("ws://127.0.0.1:" + server.address().port + path, protocols);
    ws.onopen = function () { console.log(name + ": open"); };
    ws.onerror = function () { console.log(name + ": error, readyState", ws.readyState); };
    ws.onclose = function (e) {
      console.log(name + ": close", e.code, "wasClean", e.wasClean, "readyState", ws.readyState);
      resolve();
    };
    if (after) after(ws);
  });
}

server.listen(0, "127.0.0.1", function () {
  run("connecting", "/plain", undefined, function (ws) { ws.close(); })
    .then(function () { return run("proto", "/proto", ["a", "b"]); })
    .then(function () { return run("huge", "/huge"); })
    .then(function () { server.close(); });
});
