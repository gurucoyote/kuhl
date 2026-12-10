// Lookups against the machine's own resolver; the lines must match node.
const dns = require('dns');

function show(label, fn) {
  fn(function (err, a, b) {
    if (err) {
      console.log(label + ' err ' + err.code);
      return;
    }
    if (Array.isArray(a)) {
      console.log(label + ' ' + a.map(function (x) { return x.address + '/' + x.family; }).sort().join(','));
    } else {
      console.log(label + ' ' + a + '/' + b);
    }
  });
}

show('all', function (cb) { dns.lookup('localhost', { all: true }, cb); });
show('one', function (cb) { dns.lookup('localhost', cb); });
show('v4', function (cb) { dns.lookup('localhost', { family: 4 }, cb); });
show('num', function (cb) { dns.lookup('127.0.0.1', cb); });
show('bad', function (cb) { dns.lookup('no-such-host.invalid', cb); });
console.log('servers ' + (dns.getServers().length > 0 ? 'yes' : 'none'));
show('svc', function (cb) { dns.lookupService('127.0.0.1', 80, cb); });
var before = dns.getServers();
dns.setServers(['127.0.0.1:5353']);
console.log('set ' + dns.getServers().join(','));
dns.setServers(before);

dns.promises.lookup('localhost', { all: true }).then(function (list) {
  console.log('promise ' + list.map(function (x) { return x.address + '/' + x.family; }).sort().join(','));
});
