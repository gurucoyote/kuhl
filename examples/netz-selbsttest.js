// Selbsttest aller Netzschichten, die kuhl mitbringt: http, h2c, net, dgram,
// dns. Alles über Loopback, ohne Browser und ohne npm-Pakete. Jede Zeile
// nennt den Schritt; am Ende steht SELFTEST OK oder der Fehler.
//
//   kuhl examples/netz-selbsttest.js
//
// Server und Clients laufen im selben Prozess. Das geht erst, seit der
// http-Client den Antwortkopf nicht mehr auf dem Loop abwartet (0.3.0); vorher
// konnte ein Server im selben Prozess nie antworten.
const http = require('http');
const http2 = require('http2');
const net = require('net');
const dgram = require('dgram');
const dns = require('dns');

function step(name, fn) {
  console.log('-- ' + name + ' start');
  return new Promise(function (resolve, reject) {
    fn(function (err, text) {
      if (err) reject(new Error(name + ': ' + err.message));
      else {
        console.log(name + ': ' + text);
        resolve();
      }
    });
  });
}

const handler = function (req, res) {
  res.writeHead(200, { 'content-type': 'text/plain' });
  res.end('hello ' + req.url);
};

function httpStep(cb) {
  const srv = http.createServer(handler);
  srv.listen(0, '127.0.0.1', function () {
    const port = srv.address().port;
    http.get({ host: '127.0.0.1', port: port, path: '/netz' }, function (res) {
      let body = '';
      res.on('data', function (c) { body += c; });
      res.on('end', function () {
        srv.close();
        cb(null, res.statusCode + ' ' + body);
      });
    }).on('error', function (e) {
      srv.close();
      cb(e);
    });
  });
  srv.on('error', cb);
}

function h2Step(cb) {
  const srv = http2.createServer(handler);
  srv.listen(0, '127.0.0.1', function () {
    const port = srv.address().port;
    const session = http2.connect('http://127.0.0.1:' + port);
    session.on('error', function (e) { srv.close(); cb(e); });
    const req = session.request({ ':path': '/netz', ':method': 'GET' });
    let status = 0;
    let body = '';
    req.on('response', function (h) { status = h[':status']; });
    req.on('data', function (c) { body += c; });
    req.on('end', function () {
      session.close();
      srv.close();
      cb(null, status + ' ' + body);
    });
    req.on('error', function (e) { session.close(); srv.close(); cb(e); });
    req.end();
  });
  srv.on('error', cb);
}

function netStep(cb) {
  const srv = net.createServer(function (sock) {
    sock.on('data', function (d) { sock.write('echo:' + d); });
  });
  srv.listen(0, '127.0.0.1', function () {
    const port = srv.address().port;
    const sock = net.connect(port, '127.0.0.1', function () { sock.write('ping'); });
    sock.on('data', function (d) {
      sock.end();
      srv.close();
      cb(null, String(d));
    });
    sock.on('error', cb);
  });
  srv.on('error', cb);
}

function dgramStep(cb) {
  const echo = dgram.createSocket('udp4');
  echo.on('message', function (msg, rinfo) {
    echo.send(Buffer.concat([Buffer.from('echo:'), msg]), rinfo.port, rinfo.address);
  });
  echo.bind(0, '127.0.0.1', function () {
    const client = dgram.createSocket('udp4');
    client.on('message', function (msg) {
      client.close();
      echo.close();
      cb(null, String(msg));
    });
    client.bind(0, '127.0.0.1', function () {
      client.send('ping', echo.address().port, '127.0.0.1');
    });
  });
  echo.on('error', cb);
}

// Eine wörtliche Adresse geht durch den Resolver, ohne Anfrage: der Test
// braucht also weder /etc/hosts noch einen DNS-Server im Netz.
function dnsStep(cb) {
  dns.lookup('127.0.0.1', { all: true }, function (err, list) {
    if (err) return cb(err);
    cb(null, list.map(function (a) { return a.address + '/' + a.family; }).sort().join(','));
  });
}

(async function () {
  console.log('selftest start, kuhl ' + process.version);
  try {
    await step('http', httpStep);
    await step('h2', h2Step);
    await step('net', netStep);
    await step('dgram', dgramStep);
    await step('dns', dnsStep);
    console.log('SELFTEST OK');
    process.exit(0);
  } catch (e) {
    console.log('SELFTEST FAILED: ' + e.message);
    process.exit(1);
  }
})();
