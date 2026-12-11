// readFileSync over stdin: as a descriptor (0) and as the device path.
const mode = process.argv[2] || 'fd';
const fs = require('fs');
const b = mode === 'fd' ? fs.readFileSync(0) : fs.readFileSync('/dev/stdin');
console.log(mode, JSON.stringify(b.toString()), Buffer.isBuffer(b));
