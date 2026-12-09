// The 'upgrade' event: the script writes the 101 itself and then owns the
// socket. The port goes to stdout for the test.
const http = require('http');

const server = http.createServer(function (req, res) {
  res.end('plain');
});

server.on('upgrade', function (req, socket, head) {
  socket.write('HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n');
  if (head && head.length) socket.write('head:' + head.toString());
  socket.on('data', function (d) {
    socket.write('up:' + d.toString());
  });
});

server.listen(0, '127.0.0.1', function () {
  console.log('listening ' + server.address().port);
});
