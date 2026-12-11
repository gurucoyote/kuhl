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
} else {
  // Touching stdin without reading must not wait for it.
  console.log('fd', process.stdin.fd, typeof process.stdin.on);
}
