// A refused connection must arrive as an 'error' event carrying a code, exactly
// as in Node. Kept out of http_client.js: Node emits it asynchronously, so the
// line order there would differ between the two runtimes.
const http = require('http');

const req = http.request(
  { hostname: process.env.HOST, port: Number(process.env.REFUSED_PORT), path: '/' },
  function () { console.log('unexpected response'); }
);
req.on('error', function (e) { console.log('refused', e.code); });
req.end();
