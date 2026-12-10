// A peer that writes and then closes: the reader must see all data before
// 'end', and bytesRead counts every byte, not the last chunk.
const net = require('net');

const srv = net.createServer(function (c) {
  c.write('a');
  setTimeout(function () { c.end('bcd'); }, 50);
});
srv.listen(0, '127.0.0.1', function () {
  const sock = net.connect(srv.address().port, '127.0.0.1');
  let got = '';
  sock.on('data', function (d) { got += d.toString(); });
  sock.on('end', function () {
    console.log('end after ' + JSON.stringify(got) + ' bytesRead ' + sock.bytesRead);
    sock.end();
    srv.close();
  });
});
