// Der Client zu ws-server.js: verbindet auf den übergebenen Port, schickt nach
// "hello" ein "hi" und beendet sich, sobald der Echo zurück ist.
//
//   kuhl examples/ws-client.js <port>
const WebSocket = require('ws');

const ws = new WebSocket('ws://127.0.0.1:' + process.argv[2]);
ws.on('message', function (m) {
  console.log('got ' + m);
  if (String(m) === 'hello') {
    ws.send('hi');
  } else {
    ws.close();
    process.exit(0);
  }
});
ws.on('error', function (e) {
  console.log('err ' + e.message);
  process.exit(1);
});
setTimeout(function () {
  console.log('timeout');
  process.exit(2);
}, 5000);
