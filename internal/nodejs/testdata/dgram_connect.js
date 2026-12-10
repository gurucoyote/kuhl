// A connected dgram socket: connect, then send without a port.
const dgram = require('dgram');

const sock = dgram.createSocket('udp4');
sock.connect(Number(process.env.PORT), '127.0.0.1', function () {
  sock.send('ping');
});
sock.on('message', function (msg) {
  console.log('got ' + msg);
  sock.close();
});
