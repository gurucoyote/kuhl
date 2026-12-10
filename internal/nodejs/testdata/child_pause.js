// A paused child stdout stops reading: the child blocks on the full pipe and
// cannot exit, instead of this process buffering all it writes.
const { spawn } = require('child_process');

const size = 8 << 20;
const c = spawn(process.execPath, ['-e', 'process.stdout.write(Buffer.alloc(' + size + '))']);
let exited = false, got = 0;
c.on('exit', function () { exited = true; });
c.stdout.pause();
setTimeout(function () {
  console.log('exited while paused', exited);
  c.stdout.on('data', function (d) { got += d.length; });
  c.stdout.resume();
}, 1000);
c.on('close', function () { console.log('got', got); });
