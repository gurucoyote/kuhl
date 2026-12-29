// request.destroy() at every stage, and the redirect playwright's downloader
// follows: it destroys the first request inside its own response callback.
const http = require('http');
const seen = [];
const server = http.createServer((req, res) => {
  seen.push(req.url);
  if (req.url === '/redirect') { res.writeHead(302, { location: '/target' }); res.end('moved'); return; }
  if (req.url === '/target') { res.end('arrived'); return; }
  if (req.url === '/endless') { res.write('x'.repeat(1 << 20)); return; }
  // /silent never answers
});
const step = (name, start) => new Promise((resolve) => {
  start((...what) => { console.log(name, ...what); resolve(); });
});
server.listen(0, '127.0.0.1', async () => {
  const base = 'http://127.0.0.1:' + server.address().port;
  await step('redirect', (done) => {
    const first = http.request(base + '/redirect', (res) => {
      first.destroy();
      http.get(base + res.headers.location, (res2) => {
        let body = '';
        res2.on('data', (d) => { body += d; }).on('end', () => done(res.statusCode, body));
      });
    });
    first.on('error', (e) => done('request error', e.message));
    first.end();
  });
  await step('before end', (done) => {
    const r = http.request(base + '/never');
    r.on('error', (e) => done(e.code, e.message));
    r.destroy();
    r.destroy();
  });
  await step('waiting', (done) => {
    const r = http.get(base + '/silent');
    r.on('error', (e) => done(e.message));
    setTimeout(() => r.destroy(new Error('my reason')), 50);
  });
  await step('body', (done) => {
    const r = http.get(base + '/endless', (res) => {
      let ended = false;
      res.on('data', () => r.destroy());
      res.on('end', () => { ended = true; });
      res.on('error', () => {});
      res.on('close', () => done('ended', ended));
    });
    r.on('error', (e) => done('request error', e.message));
  });
  console.log(seen.join(' '));
  process.exit(0);
});
