// A UDP echo through dgram; the port goes to stdout for the test.
const dgram = require('dgram');

const sock = dgram.createSocket('udp4');
sock.on('message', function (msg, rinfo) {
  sock.send(Buffer.concat([Buffer.from('echo:'), msg]), rinfo.port, rinfo.address);
});
sock.bind(0, '127.0.0.1', function () {
  console.log('listening ' + sock.address().port);
});
