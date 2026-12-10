// A large request body streams: write() answers false above the high-water
// mark and 'drain' says when to go on. Without Content-Length the body goes
// chunked; with it, the server sees that length. The server (PORT) answers
// with what it received.
const http = require('http');
const port = Number(process.env.PORT);
const total = 8 << 20;
const chunk = Buffer.alloc(64 << 10, 120);

function upload(withLength, done) {
  const headers = withLength ? { 'content-length': total } : {};
  const req = http.request({ host: '127.0.0.1', port: port, method: 'POST', path: '/', headers: headers }, function (res) {
    let body = '';
    res.on('data', function (d) { body += d; });
    res.on('end', function () {
      console.log(withLength ? 'length:' : 'chunked:', body, 'waited for drain', drains > 0, 'once', pumps === drains + 1);
      done();
    });
  });
  let sent = 0, drains = 0, pumps = 0;
  function pump() {
    pumps++;
    while (sent < total) {
      sent += chunk.length;
      if (!req.write(chunk)) {
        drains++;
        req.once('drain', pump);
        return;
      }
    }
    req.end();
  }
  pump();
}
upload(false, function () { upload(true, function () {}); });
