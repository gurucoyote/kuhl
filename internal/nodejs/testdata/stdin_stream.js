// process.stdin as a stream: data/end with an encoding, and readline lines.
// TestProcessStdin pipes "a\nb\n" in and compares with node.
const mode = process.argv[2];
if (mode === 'data') {
  let s = '';
  process.stdin.setEncoding('utf8');
  process.stdin.on('data', (d) => { s += d; });
  process.stdin.on('end', () => console.log('got', JSON.stringify(s)));
} else if (mode === 'readline') {
  const rl = require('readline').createInterface({ input: process.stdin });
  rl.on('line', (l) => console.log('line', l));
  rl.on('close', () => console.log('closed'));
} else if (mode === 'pause') {
  // A paused stdin holds the pipe back instead of dropping or hoarding it.
  let got = 0, first = true;
  process.stdin.on('data', (c) => {
    got += c.length;
    if (first) {
      first = false;
      process.stdin.pause();
      setTimeout(() => {
        console.log('bounded', process.stdin.readableLength <= 1 << 20);
        process.stdin.resume();
      }, 100);
    }
  });
  process.stdin.on('end', () => console.log('total', got));
} else {
  // Touching stdin without reading must not wait for it.
  console.log('fd', process.stdin.fd, typeof process.stdin.on);
}
