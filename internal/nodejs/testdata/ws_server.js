// A ws echo server on the real ws library: the handshake runs through the http
// server's 'upgrade' event, the frames through the socket.
const WebSocket = require('ws');

const wss = new WebSocket.Server({ port: 0 }, function () {
  console.log('listening ' + wss.address().port);
});
wss.on('connection', function (ws) {
  ws.send('hello');
  ws.on('message', function (m) {
    ws.send('echo:' + m);
  });
});
