// 300 echo round trips on one connection. Each chunk used to build its Buffer
// in the read goroutine, outside the runtime; under load that corrupted goja
// and ended in "slice bounds out of range".
const net = require('net');

const srv = net.createServer(function (s) {
  s.on('data', function (d) { s.write('echo:' + d); });
  s.on('error', function () {});
});

srv.listen(0, '127.0.0.1', function () {
  const port = srv.address().port;
  const c = net.connect(port, '127.0.0.1', function () {
    let sent = 0;
    c.on('data', function () {
      if (sent >= 300) {
        console.log('done ' + sent);
        c.end();
        srv.close();
        return;
      }
      sent += 1;
      c.write('ping' + sent);
    });
    sent = 1;
    c.write('ping1');
  });
  c.on('error', function (e) { console.log('err ' + e.message); srv.close(); });
});
