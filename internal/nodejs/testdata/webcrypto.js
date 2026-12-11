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

  // AES-CBC with the PKCS#7 padding WebCrypto adds.
  const cbcKey = await subtle.importKey('raw', Buffer.from('00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff', 'hex'), { name: 'AES-CBC' }, true, ['encrypt', 'decrypt']);
  const cbcIv = Buffer.from('0f0e0d0c0b0a09080706050403020100', 'hex');
  const cbc = await subtle.encrypt({ name: 'AES-CBC', iv: cbcIv }, cbcKey, Buffer.from('blockweise'));
  console.log('aes-cbc', hex(cbc));
  console.log('aes-cbc open', Buffer.from(await subtle.decrypt({ name: 'AES-CBC', iv: cbcIv }, cbcKey, cbc)).toString());
  try {
    await subtle.decrypt({ name: 'AES-CBC', iv: cbcIv }, cbcKey, cbc.slice(0, 16));
    console.log('aes-cbc short', 'opened');
  } catch (e) {
    console.log('aes-cbc short', 'rejected');
  }

  // ECDH: both sides must arrive at the same secret.
  const alice = await subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, true, ['deriveBits', 'deriveKey']);
  const bob = await subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, true, ['deriveBits', 'deriveKey']);
  const aliceView = await subtle.deriveBits({ name: 'ECDH', public: bob.publicKey }, alice.privateKey, 256);
  const bobView = await subtle.deriveBits({ name: 'ECDH', public: alice.publicKey }, bob.privateKey, 256);
  console.log('ecdh agree', hex(aliceView) === hex(bobView), aliceView.byteLength);
  const bobRaw = await subtle.exportKey('raw', bob.publicKey);
  const bobImported = await subtle.importKey('raw', bobRaw, { name: 'ECDH', namedCurve: 'P-256' }, true, []);
  const again2 = await subtle.deriveBits({ name: 'ECDH', public: bobImported }, alice.privateKey, 128);
  console.log('ecdh raw import', hex(again2) === hex(aliceView).slice(0, 32));
  const derived = await subtle.deriveKey({ name: 'ECDH', public: bob.publicKey }, alice.privateKey, { name: 'AES-GCM', length: 256 }, true, ['encrypt', 'decrypt']);
  const dct = await subtle.encrypt({ name: 'AES-GCM', iv }, derived, Buffer.from('abgeleitet'));
  const derived2 = await subtle.deriveKey({ name: 'ECDH', public: alice.publicKey }, bob.privateKey, { name: 'AES-GCM', length: 256 }, true, ['encrypt', 'decrypt']);
  console.log('ecdh deriveKey', Buffer.from(await subtle.decrypt({ name: 'AES-GCM', iv }, derived2, dct)).toString());

  // wrapKey and unwrapKey around RSA-OAEP.
  const rsaPair = await subtle.generateKey({ name: 'RSA-OAEP', modulusLength: 2048, publicExponent: new Uint8Array([1, 0, 1]), hash: 'SHA-256' }, true, ['encrypt', 'decrypt', 'wrapKey', 'unwrapKey']);
  const rsaJwk = await subtle.exportKey('jwk', rsaPair.privateKey);
  console.log('rsa key', rsaJwk.kty, rsaJwk.n.length > 300, typeof rsaJwk.d);
  const cbcJwk = await subtle.exportKey('jwk', cbcKey);
  const wrapped = await subtle.wrapKey('raw', cbcKey, rsaPair.publicKey, { name: 'RSA-OAEP' });
  const unwrapped = await subtle.unwrapKey('raw', wrapped, rsaPair.privateKey, { name: 'RSA-OAEP' }, { name: 'AES-CBC' }, true, ['encrypt', 'decrypt']);
  const cbcAgain = await subtle.encrypt({ name: 'AES-CBC', iv: cbcIv }, unwrapped, Buffer.from('blockweise'));
  console.log('wrapKey roundtrip', hex(cbcAgain) === hex(cbc));
  const wrappedJwk = await subtle.wrapKey('jwk', cbcKey, rsaPair.publicKey, { name: 'RSA-OAEP' });
  const unwrappedJwk = await subtle.unwrapKey('jwk', wrappedJwk, rsaPair.privateKey, { name: 'RSA-OAEP' }, { name: 'AES-CBC' }, true, ['encrypt', 'decrypt']);
  const cbcJwkAgain = await subtle.encrypt({ name: 'AES-CBC', iv: cbcIv }, unwrappedJwk, Buffer.from('blockweise'));
  console.log('wrapKey jwk roundtrip', hex(cbcJwkAgain) === hex(cbc), cbcJwk.kty);

  // The small gaps the README listed: SHA-3, AES-CTR, AES-KW, RSA-PSS,
  // Ed25519 and the larger curves.
  for (const alg of ['SHA3-256', 'SHA3-384', 'SHA3-512']) {
    console.log('digest', alg, hex(await subtle.digest(alg, Buffer.from('kuhl'))));
  }
  const ctrKey = await subtle.importKey('raw', Buffer.from('00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff', 'hex'), { name: 'AES-CTR' }, true, ['encrypt', 'decrypt']);
  const ctrIv = Buffer.from('0f0e0d0c0b0a09080706050403020100', 'hex');
  const ctr = await subtle.encrypt({ name: 'AES-CTR', counter: ctrIv, length: 64 }, ctrKey, Buffer.from('stromweise'));
  console.log('aes-ctr', hex(ctr));
  console.log('aes-ctr open', Buffer.from(await subtle.decrypt({ name: 'AES-CTR', counter: ctrIv, length: 64 }, ctrKey, ctr)).toString());

  const kek = await subtle.importKey('raw', Buffer.from('000102030405060708090a0b0c0d0e0f', 'hex'), 'AES-KW', true, ['wrapKey', 'unwrapKey']);
  const wrappedWithKw = await subtle.wrapKey('raw', cbcKey, kek, { name: 'AES-KW' });
  console.log('aes-kw', hex(wrappedWithKw));
  const backAgain = await subtle.unwrapKey('raw', wrappedWithKw, kek, { name: 'AES-KW' }, { name: 'AES-CBC' }, true, ['encrypt']);
  console.log('aes-kw unwind', hex(await subtle.encrypt({ name: 'AES-CBC', iv: cbcIv }, backAgain, Buffer.from('blockweise'))) === hex(cbc));

  const pssPair = await subtle.generateKey({ name: 'RSA-PSS', modulusLength: 2048, publicExponent: new Uint8Array([1, 0, 1]), hash: 'SHA-256' }, true, ['sign', 'verify']);
  const pssSig = await subtle.sign({ name: 'RSA-PSS', saltLength: 32 }, pssPair.privateKey, Buffer.from('pss'));
  console.log('rsa-pss', pssSig.byteLength, await subtle.verify({ name: 'RSA-PSS', saltLength: 32 }, pssPair.publicKey, pssSig, Buffer.from('pss')), await subtle.verify({ name: 'RSA-PSS', saltLength: 32 }, pssPair.publicKey, pssSig, Buffer.from('anders')));

  const edPair = await subtle.generateKey({ name: 'Ed25519' }, true, ['sign', 'verify']);
  const edSig = await subtle.sign({ name: 'Ed25519' }, edPair.privateKey, Buffer.from('ed'));
  console.log('ed25519', edSig.byteLength, await subtle.verify({ name: 'Ed25519' }, edPair.publicKey, edSig, Buffer.from('ed')));
  const edRaw = await subtle.exportKey('raw', edPair.publicKey);
  const edImported = await subtle.importKey('raw', edRaw, { name: 'Ed25519' }, true, ['verify']);
  console.log('ed25519 raw', edRaw.byteLength, await subtle.verify({ name: 'Ed25519' }, edImported, edSig, Buffer.from('ed')));
  const edJwk = await subtle.exportKey('jwk', edPair.privateKey);
  const edBack = await subtle.importKey('jwk', edJwk, { name: 'Ed25519' }, true, ['sign']);
  console.log('ed25519 jwk', edJwk.kty, edJwk.crv, await subtle.verify({ name: 'Ed25519' }, edImported, await subtle.sign({ name: 'Ed25519' }, edBack, Buffer.from('zwei')), Buffer.from('zwei')));

  for (const curve of ['P-384', 'P-521']) {
    const pair2 = await subtle.generateKey({ name: 'ECDSA', namedCurve: curve }, true, ['sign', 'verify']);
    const sig3 = await subtle.sign({ name: 'ECDSA', hash: curve === 'P-384' ? 'SHA-384' : 'SHA-512' }, pair2.privateKey, Buffer.from('kurve'));
    const check = await subtle.verify({ name: 'ECDSA', hash: curve === 'P-384' ? 'SHA-384' : 'SHA-512' }, pair2.publicKey, sig3, Buffer.from('kurve'));
    const pubRaw = await subtle.exportKey('raw', pair2.publicKey);
    const pubBack = await subtle.importKey('raw', pubRaw, { name: 'ECDSA', namedCurve: curve }, true, ['verify']);
    const check2 = await subtle.verify({ name: 'ECDSA', hash: curve === 'P-384' ? 'SHA-384' : 'SHA-512' }, pubBack, sig3, Buffer.from('kurve'));
    const jwk2 = await subtle.exportKey('jwk', pair2.privateKey);
    console.log('curve', curve, sig3.byteLength, check, check2, pubRaw.byteLength, jwk2.crv);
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
