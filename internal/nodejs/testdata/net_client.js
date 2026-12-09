// A TCP client through net.connect; PORT comes from the environment and the
// answer goes to stdout, so the test can compare kuhl with node.
const net = require('net');

const sock = net.connect(Number(process.env.PORT), '127.0.0.1', function () {
  sock.write('ping');
});
sock.on('data', function (d) {
  console.log('got ' + d.toString());
  sock.end();
  process.exit(0);
});
sock.on('error', function (e) {
  console.log('err ' + e.message);
  process.exit(1);
});
setTimeout(function () {
  console.log('timeout');
  process.exit(2);
}, 5000);
