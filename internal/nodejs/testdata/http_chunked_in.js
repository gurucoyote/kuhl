// A chunked request keeps its transfer-encoding header (body parsers decide
// from it whether there is a body), and getHeaders() keeps an array header as
// an array.
const http = require('http');
const net = require('net');

const srv = http.createServer(function (req, res) {
  let body = '';
  req.on('data', function (d) { body += d; });
  req.on('end', function () {
    console.log('te', req.headers['transfer-encoding'], 'cl', req.headers['content-length'], 'body', body);
    res.setHeader('x-list', ['a', 'b']);
    res.setHeader('x-one', 'c');
    const h = res.getHeaders();
    console.log('list', JSON.stringify(h['x-list']), 'one', JSON.stringify(h['x-one']));
    res.end('ok');
    srv.close();
  });
});
srv.listen(0, '127.0.0.1', function () {
  const c = net.connect(srv.address().port, '127.0.0.1', function () {
    c.write('POST / HTTP/1.1\r\nHost: x\r\nConnection: close\r\nTransfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n0\r\n\r\n');
  });
  c.on('data', function () {});
  c.on('end', function () { c.end(); });
});
