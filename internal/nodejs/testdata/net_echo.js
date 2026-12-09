// A TCP echo through net.createServer; the port goes to stdout for the test.
const net = require('net');

const server = net.createServer(function (sock) {
  sock.setEncoding('utf8');
  sock.on('data', function (d) {
    sock.write('echo:' + d);
  });
  sock.on('end', function () {
    sock.end();
  });
});

server.listen(0, '127.0.0.1', function () {
  console.log('listening ' + server.address().port);
});
