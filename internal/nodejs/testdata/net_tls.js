// A TLS echo through tls.createServer; the certificate paths come from the
// environment, the port goes to stdout for the test.
const tls = require('tls');
const fs = require('fs');

const options = {
  key: fs.readFileSync(process.env.TLS_KEY),
  cert: fs.readFileSync(process.env.TLS_CRT),
};

const server = tls.createServer(options, function (sock) {
  sock.on('data', function (d) {
    sock.write(Buffer.concat([Buffer.from('tls:'), d]));
  });
  sock.on('end', function () {
    sock.end();
  });
});

server.listen(0, '127.0.0.1', function () {
  console.log('listening ' + server.address().port);
});
