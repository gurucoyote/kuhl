// A TLS client through tls.connect; the certificate is the test's own, so
// verification is off. PORT comes from the environment.
const tls = require('tls');

const sock = tls.connect(
  { port: Number(process.env.PORT), host: '127.0.0.1', rejectUnauthorized: false },
  function () {
    sock.write('ping');
  },
);
sock.on('data', function (d) {
  console.log('got ' + d.toString());
  sock.end();
  process.exit(0);
});
sock.on('error', function (e) {
  console.log('err ' + e.message);
  process.exit(1);
});
setTimeout(function () {
  console.log('timeout');
  process.exit(2);
}, 5000);
