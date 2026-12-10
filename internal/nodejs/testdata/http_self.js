// A server and two requests in one process. A synchronous client would block
// the loop the server runs on and this script would never print anything.
const http = require('http');

const server = http.createServer(function (req, res) {
  res.writeHead(200, { 'content-type': 'text/plain' });
  res.end('ok ' + req.url);
});

server.listen(0, '127.0.0.1', function () {
  const port = server.address().port;
  const lines = [];
  let done = 0;
  ['/a', '/b'].forEach(function (path) {
    http.get({ host: '127.0.0.1', port: port, path: path }, function (res) {
      let body = '';
      res.on('data', function (c) { body += c; });
      res.on('end', function () {
        lines.push(path + ' ' + res.statusCode + ' ' + body);
        done += 1;
        if (done === 2) {
          lines.sort();
          console.log(lines.join('\n'));
          server.close();
        }
      });
    }).on('error', function (e) {
      console.log('error ' + e.message);
      server.close();
    });
  });
});
