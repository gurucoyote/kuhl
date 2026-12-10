// Buffer encodings and the methods that take one; every line must match node.
const t = (name, f) => {
  try {
    console.log(name, JSON.stringify(f()));
  } catch (e) {
    console.log(name, 'throws', e.code, e.name);
  }
};
t('base64url out', () => Buffer.from([0xfb, 0xff]).toString('base64url'));
t('base64url in', () => Buffer.from('-_-_', 'base64url').toString('hex'));
t('case', () => [Buffer.from('ff', 'HEX').toString('HEX'), Buffer.from('é', 'UTF-8').toString('Utf8')]);
t('binary', () => [Buffer.from([0xe9, 0xff]).toString('binary'), Buffer.from('é', 'binary').toString('hex')]);
t('ascii strips the high bit', () => Buffer.from([0xe9, 0x41, 0xc1]).toString('ascii', 1));
t('latin1 range', () => Buffer.from('abc').toString('latin1', 1, 2));
t('utf16le range', () => Buffer.from('abc', 'utf16le').toString('utf16le', 2, 4));
t('from unknown', () => Buffer.from('a', 'foo'));
t('toString unknown', () => Buffer.from('a').toString('foo'));
t('from non-string encoding', () => [Buffer.from('a', null).toString('hex'), Buffer.from('a', '').toString('hex')]);
t('isEncoding', () => ['UTF-8', 'Latin1', 'BASE64URL', 'binary', 'utf-16le', 'ucs-2', 'foo', '', 1].map((e) => Buffer.isEncoding(e)));
t('byteLength', () => [Buffer.byteLength('_-8', 'base64url'), Buffer.byteLength('abc', 'foo'), Buffer.byteLength('ff', 'HEX')]);
t('toJSON', () => Buffer.from('ab').toJSON());
t('stringify', () => JSON.stringify({ b: Buffer.from('a') }));
t('from json shape', () => Buffer.from({ type: 'Buffer', data: [1, 2] }).toString('hex'));
t('roundtrip', () => Buffer.from(JSON.parse(JSON.stringify(Buffer.from('hi')))).toString());
t('fill range', () => Buffer.alloc(5).fill('a', 1, 3).toString('hex'));
t('fill number range', () => Buffer.alloc(4).fill(1, 1, 3).toString('hex'));
t('fill encoding second', () => Buffer.alloc(3).fill('6162', 'hex').toString());
t('fill encoding third', () => Buffer.alloc(3).fill('6162', 1, 'hex').toString('hex'));
t('fill buffer', () => Buffer.alloc(5).fill(Buffer.from('ab'), 1).toString('hex'));
t('fill misc', () => [Buffer.alloc(2, 1).fill('').toString('hex'), Buffer.alloc(2).fill(true).toString('hex'), Buffer.alloc(2).fill(257).toString('hex')]);
t('fill unknown', () => Buffer.alloc(2).fill('a', 'foo'));
t('fill out of range', () => Buffer.alloc(3).fill(1, 0, 5));
t('alloc HEX', () => Buffer.alloc(3, 'ab', 'HEX').toString('hex'));
t('lastIndexOf', () => [Buffer.from('abcb').lastIndexOf('b'), Buffer.from('abcb').lastIndexOf(98), Buffer.from('abcb').lastIndexOf('b', 2)]);
t('lastIndexOf offsets', () => [Buffer.from('abcb').lastIndexOf('b', -2), Buffer.from('abcb').lastIndexOf('b', -10), Buffer.from('abcb').lastIndexOf('cb', 2), Buffer.from('abcb').lastIndexOf('')]);
t('lastIndexOf encoding', () => [Buffer.from('abcb').lastIndexOf('62', 'hex'), Buffer.from('abcb').indexOf('63', 'hex')]);
t('write encoding second', () => { const b = Buffer.alloc(5); return [b.write('aGVsbG8', 'base64'), b.toString()]; });
t('write offset encoding', () => { const b = Buffer.alloc(4); return [b.write('ff', 1, 'hex'), b.toString('hex')]; });
t('write offset length encoding', () => { const b = Buffer.alloc(4); return [b.write('abcd', 1, 2, 'latin1'), b.toString('hex')]; });
t('write no partial char', () => { const b = Buffer.alloc(4); return [b.write('€€'), b.toString('hex')]; });
t('write utf16le odd room', () => { const b = Buffer.alloc(3); return [b.write('ab', 'utf16le'), b.toString('hex')]; });
t('write unknown', () => Buffer.alloc(2).write('a', 'foo'));
t('write offset out of range', () => Buffer.alloc(3).write('a', 5));
console.log(Buffer.from('ab'), Buffer.alloc(0));
console.log(Buffer.alloc(52));
