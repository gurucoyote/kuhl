// A peer that does not read must not stop the process: socket and response
// writes queue, write() answers false, 'drain' follows, and other work goes on.
const net = require('net');
const http = require('http');

const size = 8 << 20;
const big = Buffer.alloc(size, 120);

function netCase(done) {
  let ok, drained = false, timerRan = false, got = 0;
  const srv = net.createServer(function (c) {
    ok = c.write(big);
    c.on('drain', function () { drained = true; c.end(); });
    setTimeout(function () { timerRan = true; client.resume(); }, 50);
  });
  let client;
  srv.listen(0, '127.0.0.1', function () {
    client = net.connect(srv.address().port, '127.0.0.1');
    client.pause();
    client.on('data', function (d) { got += d.length; });
    client.on('end', function () {
      console.log('net: write returned', ok, 'timer ran', timerRan, 'drain', drained, 'got', got);
      client.end();
      srv.close();
      done();
    });
  });
}

function httpCase() {
  const srv = http.createServer(function (req, res) {
    if (req.url === '/big') res.end(big);
    else res.end('small');
  });
  srv.listen(0, '127.0.0.1', function () {
    const port = srv.address().port;
    http.get({ host: '127.0.0.1', port: port, path: '/big' }, function (big) {
      big.pause();
      let got = 0;
      big.on('data', function (d) { got += d.length; });
      big.on('end', function () {
        console.log('http: big', got);
        srv.close();
      });
      http.get({ host: '127.0.0.1', port: port, path: '/small' }, function (small) {
        let body = '';
        small.on('data', function (d) { body += d; });
        small.on('end', function () {
          console.log('http: while big waits', body);
          big.resume();
        });
      });
    });
  });
}

netCase(httpCase);
