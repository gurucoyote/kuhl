// One POST over http2; prints status and body.
const http2 = require('http2');

const scheme = process.env.H2_KEY ? 'https' : 'http';
const session = http2.connect(scheme + '://127.0.0.1:' + process.env.PORT, { rejectUnauthorized: false });
session.on('error', function (e) { console.log('session error ' + e.message); process.exit(1); });

const req = session.request({ ':path': '/hello?x=1', ':method': 'POST', 'content-type': 'text/plain' });
let body = '';
req.on('response', function (h) { console.log('status ' + h[':status']); });
req.on('data', function (c) { body += c; });
req.on('end', function () { console.log('body ' + body); session.close(); });
req.end('ping');
