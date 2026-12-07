const os = require("os");

console.log(typeof os.platform, os.platform());
console.log(typeof os.arch, os.arch().length > 0);
console.log(typeof os.type, os.type().length > 0);
console.log(os.endianness());
console.log(process.platform === os.platform(), process.platform);
console.log(os.EOL.length, os.devNull.length > 0);
console.log(os.homedir().length > 0, os.tmpdir().length > 0);
console.log(os.cpus().length > 0, os.totalmem() > 0, os.freemem() > 0);
console.log(os.userInfo().username.length > 0);
