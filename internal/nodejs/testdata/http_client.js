// The pieces an API test touches: status, headers, body, a POST with a JSON
// body, a redirect that is NOT followed (Node does not follow it either), and a
// connection error that carries a code.
const http = require('http');

const host = process.env.HOST;
const port = Number(process.env.PORT);

function fetch(path, method, body, headers, done) {
  const req = http.request(
    { hostname: host, port: port, path: path, method: method, headers: headers || {} },
    function (res) {
      let text = '';
      res.setEncoding('utf8');
      res.on('data', function (chunk) { text += chunk; });
      res.on('end', function () { done(res, text); });
    }
  );
  if (body) req.write(body);
  req.end();
}

fetch('/hello', 'GET', null, { accept: 'application/json' }, function (res, text) {
  console.log('hello', res.statusCode, res.headers['content-type'], text);
});

const payload = JSON.stringify({ name: 'ku hl' });
fetch('/echo', 'POST', payload, {
  'content-type': 'application/json',
  'content-length': Buffer.byteLength(payload)
}, function (res, text) {
  console.log('echo', res.statusCode, text);
});

fetch('/redir', 'GET', null, null, function (res, text) {
  console.log('redir', res.statusCode, res.headers.location, text.length);
});
