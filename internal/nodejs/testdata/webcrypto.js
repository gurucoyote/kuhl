// crypto.webcrypto: the calls lib0 (and with it yjs) makes. Everything except
// the ECDSA signature is deterministic, so node and kuhl must print the same
// bytes.
const { webcrypto } = require('crypto');
const subtle = webcrypto.subtle;
const hex = (b) => Buffer.from(b).toString('hex');

async function main() {
  console.log('global crypto', typeof crypto, typeof crypto.subtle, typeof crypto.getRandomValues);
  console.log('uuid', /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(crypto.randomUUID()));

  for (const alg of ['SHA-1', 'SHA-256', 'SHA-384', 'SHA-512']) {
    console.log('digest', alg, hex(await subtle.digest(alg, Buffer.from('kuhl'))));
  }

  const hmacKey = await subtle.importKey('raw', Buffer.from('secret'), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign', 'verify']);
  const mac = await subtle.sign({ name: 'HMAC' }, hmacKey, Buffer.from('nachricht'));
  console.log('hmac', hex(mac));
  console.log('hmac verify', await subtle.verify({ name: 'HMAC' }, hmacKey, mac, Buffer.from('nachricht')));
  console.log('hmac verify wrong', await subtle.verify({ name: 'HMAC' }, hmacKey, mac, Buffer.from('anders')));

  const aesKey = await subtle.importKey('raw', Buffer.from('0123456789abcdef0123456789abcdef', 'hex'), 'AES-GCM', false, ['encrypt', 'decrypt']);
  const iv = Buffer.from('000000000000000000000000', 'hex');
  const ct = await subtle.encrypt({ name: 'AES-GCM', iv }, aesKey, Buffer.from('geheim'));
  console.log('aes-gcm', hex(ct));
  const pt = await subtle.decrypt({ name: 'AES-GCM', iv }, aesKey, ct);
  console.log('aes-gcm open', Buffer.from(pt).toString());

  const pw = await subtle.importKey('raw', Buffer.from('passwort'), 'PBKDF2', false, ['deriveBits']);
  const bits = await subtle.deriveBits({ name: 'PBKDF2', salt: Buffer.from('salz'), iterations: 1000, hash: 'SHA-256' }, pw, 256);
  console.log('pbkdf2', hex(bits));

  const ikm = await subtle.importKey('raw', Buffer.from('0123456789abcdef'), 'HKDF', false, ['deriveBits']);
  const out = await subtle.deriveBits({ name: 'HKDF', hash: 'SHA-256', salt: Buffer.from('salz'), info: Buffer.from('info') }, ikm, 256);
  console.log('hkdf', hex(out));

  const pair = await subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign', 'verify']);
  const sig = await subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, pair.privateKey, Buffer.from('daten'));
  console.log('ecdsa sig length', sig.byteLength);
  console.log('ecdsa verify', await subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, pair.publicKey, sig, Buffer.from('daten')));
  const jwk = await subtle.exportKey('jwk', pair.privateKey);
  console.log('jwk fields', jwk.kty, jwk.crv, typeof jwk.x, typeof jwk.d);
  const again = await subtle.importKey('jwk', jwk, { name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign']);
  const sig2 = await subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, again, Buffer.from('zwei'));
  console.log('jwk roundtrip verify', await subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, pair.publicKey, sig2, Buffer.from('zwei')));
  const rawPub = await subtle.exportKey('raw', pair.publicKey);
  console.log('raw pub length', rawPub.byteLength);
  const imported = await subtle.importKey('raw', rawPub, { name: 'ECDSA', namedCurve: 'P-256' }, true, ['verify']);
  console.log('raw pub verify', await subtle.verify({ name: 'ECDSA', hash: 'SHA-256' }, imported, sig, Buffer.from('daten')));

  const aesPair = await subtle.generateKey({ name: 'AES-GCM', length: 256 }, true, ['encrypt', 'decrypt']);
  const ct2 = await subtle.encrypt({ name: 'AES-GCM', iv }, aesPair, Buffer.from('x'));
  console.log('generated aes', Buffer.from(await subtle.decrypt({ name: 'AES-GCM', iv }, aesPair, ct2)).toString());

  try {
    await subtle.decrypt({ name: 'AES-GCM', iv }, aesKey, ct.slice(0, ct.byteLength - 1));
    console.log('tampered', 'opened');
  } catch (e) {
    console.log('tampered', 'rejected');
  }

  // The package that started this: yjs loads through lib0/crypto.
  try {
    const Y = require('yjs');
    const doc = new Y.Doc();
    doc.getText('t').insert(0, 'hallo');
    console.log('yjs', doc.getText('t').toString(), typeof Y.encodeStateAsUpdate);
  } catch (e) {
    console.log('yjs failed', e.message);
  }
}

main().catch((e) => { console.log('FAILED', e && e.message); process.exit(1); });
