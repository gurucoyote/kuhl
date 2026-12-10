// An http2 server: TLS with the certificate from the environment (secure mode)
// or cleartext h2c; the handler echoes method, path, protocol and body.
const http2 = require('http2');
const fs = require('fs');

function handler(req, res) {
  let body = '';
  req.on('data', function (c) { body += c; });
  req.on('end', function () {
    res.writeHead(200, { 'content-type': 'application/json' });
    res.end(JSON.stringify({ method: req.method, url: req.url, body: body, proto: req.httpVersion }));
  });
}

let server;
if (process.env.H2_KEY) {
  server = http2.createSecureServer({
    key: fs.readFileSync(process.env.H2_KEY),
    cert: fs.readFileSync(process.env.H2_CERT),
    allowHTTP1: true,
  }, handler);
} else {
  server = http2.createServer(handler);
}
server.listen(0, '127.0.0.1', function () {
  console.log('listening ' + server.address().port);
});
