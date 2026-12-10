// Ein WebSocket-Echo-Server auf der npm-Bibliothek ws, unter kuhl. ws baut
// seine 101 selbst über das upgrade-Ereignis von http.createServer; danach
// gehört die Verbindung dem Skript. Gegenprobe mit examples/ws-client.js,
// der auch unter kuhl läuft, und mit demselben Client unter node.
//
//   npm install ws        # ws liegt nicht bei
//   kuhl examples/ws-server.js
//   kuhl examples/ws-client.js <port>
//
// Erwartet beim Client: got hello, dann got echo:hi.
const WebSocket = require('ws');

const wss = new WebSocket.Server({ port: 0, host: '127.0.0.1' }, function () {
  console.log('listening ' + wss.address().port);
});
wss.on('connection', function (ws) {
  ws.send('hello');
  ws.on('message', function (m) {
    ws.send('echo:' + m);
  });
});
