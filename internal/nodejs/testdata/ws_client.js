// The client for ws_server.js; prints what it gets and exits 0 after the echo.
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
