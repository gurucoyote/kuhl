// Hash and HMAC input/output encodings, algorithm names, and the key
// derivations kuhl builds from Go's standard library; every line must match node.
const c = require('crypto');
const t = (name, f) => {
  try {
    console.log(name, JSON.stringify(f()));
  } catch (e) {
    console.log(name, 'throws', e.code);
  }
};
t('update hex', () => c.createHash('sha1').update('ff', 'hex').digest('hex'));
t('update base64', () => c.createHash('sha1').update('/w==', 'base64').digest('hex'));
t('update latin1', () => c.createHash('sha1').update('é', 'latin1').digest('hex'));
t('update unknown is utf8', () => c.createHash('sha1').update('a', 'foo').digest('hex'));
t('update buffer ignores encoding', () => c.createHash('sha1').update(Buffer.from('a'), 'hex').digest('hex'));
t('hmac update hex', () => c.createHmac('sha256', 'k').update('ff', 'hex').digest('hex'));
t('digest base64url', () => c.createHash('sha256').update('a').digest('base64url'));
t('hmac digest base64url', () => c.createHmac('sha256', 'k').update('a').digest('base64url'));
t('digest latin1', () => c.createHash('md5').update('a').digest('latin1').length);
t('digest unknown is a Buffer', () => Buffer.isBuffer(c.createHash('sha1').update('a').digest('foo')));
t('upper case', () => [c.createHash('SHA256').update('a').digest('hex').slice(0, 8), c.createHmac('SHA1', 'k').update('a').digest('hex').slice(0, 8)]);
for (const alg of ['sha224', 'sha384', 'sha512-224', 'sha512-256']) {
  t(alg, () => c.createHash(alg).update('a').digest('hex'));
}
t('hmac unknown', () => c.createHmac('nope', 'k'));
t('getHashes', () => ['md5', 'sha1', 'sha256', 'sha384', 'sha512', 'sha512-256'].every((h) => c.getHashes().includes(h)));
t('pbkdf2Sync', () => c.pbkdf2Sync('p', 's', 1, 8, 'sha256').toString('hex'));
t('pbkdf2Sync sha512', () => c.pbkdf2Sync(Buffer.from('p'), 's', 1000, 16, 'sha512').toString('hex'));
t('pbkdf2Sync unknown', () => c.pbkdf2Sync('p', 's', 1, 8, 'nope'));
t('hkdfSync', () => Buffer.from(c.hkdfSync('sha256', 'k', 's', 'i', 8)).toString('hex'));
t('hkdfSync type', () => c.hkdfSync('sha256', 'k', 's', 'i', 8) instanceof ArrayBuffer);
t('randomInt', () => { for (let i = 0; i < 200; i++) { const r = c.randomInt(3, 6); if (r < 3 || r >= 6) return r; } return 'in range'; });
t('randomInt one arg', () => { const r = c.randomInt(2); return r === 0 || r === 1; });
t('randomInt empty range', () => c.randomInt(5, 5));
// Chained: node runs pbkdf2 and hkdf on its thread pool, so only the order
// within one chain is fixed.
c.pbkdf2('p', 's', 1, 8, 'sha256', (err, key) => {
  console.log('pbkdf2 cb', err, key.toString('hex'));
  c.hkdf('sha256', 'k', 's', 'i', 4, (err2, k2) => {
    console.log('hkdf cb', err2, Buffer.from(k2).toString('hex'));
    c.randomInt(10, (err3, n) => console.log('randomInt cb', err3, n >= 0 && n < 10));
  });
});
console.log('sync first');
