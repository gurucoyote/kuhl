// A server through http.createServer: routes, a POST body, a header and a 404.
// The port goes to stdout so a test can talk to it; nothing else is printed.
const http = require('http');

const server = http.createServer(function (req, res) {
  let body = '';
  req.on('data', function (chunk) {
    body += chunk.toString();
  });
  req.on('end', function () {
    if (req.url === '/hello') {
      res.setHeader('content-type', 'text/plain');
      res.end('hello');
      return;
    }
    if (req.url === '/echo') {
      res.setHeader('content-type', 'application/json');
      res.end(JSON.stringify({ method: req.method, body: body, url: req.url }));
      return;
    }
    if (req.url === '/status') {
      res.statusCode = 201;
      res.setHeader('x-made', 'yes');
      res.end('made');
      return;
    }
    res.statusCode = 404;
    res.end('nope');
  });
});

server.listen(0, '127.0.0.1', function () {
  console.log('listening ' + server.address().port);
});
