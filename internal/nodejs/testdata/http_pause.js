// pause() on a client response stops data until resume(), and pipe() waits for
// 'drain' when the destination answers write() with false, so a slow consumer
// does not collect the whole body in memory.
const http = require('http');
const { Writable } = require('stream');

// The server runs outside (PORT): a body the client does not read would block
// a server in this process, which is a separate gap (socket writes on the loop).
const port = Number(process.env.PORT);
http.get({ host: '127.0.0.1', port: port, path: '/pause' }, function (res) {
  let total = 0, whilePaused = 0, paused = false, pauses = 0;
  res.on('data', function (d) {
    if (paused) whilePaused++;
    total += d.length;
    if (pauses < 3) {
      pauses++;
      paused = true;
      res.pause();
      setTimeout(function () { paused = false; res.resume(); }, 20);
    }
  });
  res.on('end', function () {
    console.log('pause: total', total, 'data while paused', whilePaused);
    pipeTest(port);
  });
});

function pipeTest(port) {
  let maxLen = 0, given = 0, got = 0;
  const w = new Writable({
    highWaterMark: 16384,
    write(chunk, enc, cb) {
      setTimeout(function () { got += chunk.length; cb(); }, 1);
    },
  });
  // What the pipe handed over but the destination has not finished yet.
  const write = w.write;
  w.write = function (chunk) {
    given += chunk.length;
    maxLen = Math.max(maxLen, given - got);
    return write.apply(this, arguments);
  };
  w.on('finish', function () {
    console.log('pipe: got', got, 'bounded', maxLen <= 256 * 1024);
  });
  http.get({ host: '127.0.0.1', port: port, path: '/pipe' }, function (res) { res.pipe(w); });
}
