// crypto.generateKeyPair(Sync) and generateKey(Sync) against node: the shape a
// script sees (KeyObject or the encoding it asked for), a signature made with a
// freshly generated key, and the two async forms. Everything here must be equal
// in node; what kuhl refuses on purpose (a public exponent other than 65537,
// PSS saltLength 0) is checked in TestKeyGenRefusals (node_test.go), not here.
"use strict";
var crypto = require("crypto");

function show(name, f) {
  try {
    console.log(name, "ok", f());
  } catch (e) {
    console.log(name, "err", e.code || e.name);
  }
}

show("pair", function () {
  var p = crypto.generateKeyPairSync("rsa", { modulusLength: 2048 });
  return p.privateKey.type + "/" + p.publicKey.type + "/" + p.privateKey.asymmetricKeyType +
    "/" + p.privateKey.asymmetricKeyDetails.modulusLength +
    "/" + String(p.publicKey.asymmetricKeyDetails.publicExponent);
});

show("pem", function () {
  var p = crypto.generateKeyPairSync("rsa", {
    modulusLength: 2048,
    privateKeyEncoding: { type: "pkcs8", format: "pem" },
    publicKeyEncoding: { type: "spki", format: "pem" }
  });
  return typeof p.privateKey + "/" + p.privateKey.split("\n")[0] + "/" +
    typeof p.publicKey + "/" + p.publicKey.split("\n")[0] +
    // a PEM goes back through createPrivateKey like any other key
    "/" + crypto.createPrivateKey(p.privateKey).asymmetricKeyType;
});

show("der", function () {
  var p = crypto.generateKeyPairSync("rsa", {
    modulusLength: 2048,
    privateKeyEncoding: { type: "pkcs1", format: "der" },
    publicKeyEncoding: { type: "spki", format: "der" }
  });
  return Buffer.isBuffer(p.privateKey) + "/" + Buffer.isBuffer(p.publicKey) +
    "/" + (p.privateKey.length > 500) + "/" + (p.publicKey.length > 200);
});

show("one-encoding", function () {
  // One side encoded, the other still a KeyObject: node allows that.
  var p = crypto.generateKeyPairSync("rsa", { modulusLength: 2048, privateKeyEncoding: { type: "pkcs8", format: "der" } });
  return Buffer.isBuffer(p.privateKey) + "/" + p.publicKey.type;
});

show("ec", function () {
  var p = crypto.generateKeyPairSync("ec", { namedCurve: "prime256v1" });
  return p.privateKey.asymmetricKeyType + "/" + p.privateKey.asymmetricKeyDetails.namedCurve;
});

show("ec-sec1", function () {
  var p = crypto.generateKeyPairSync("ec", {
    namedCurve: "prime256v1",
    privateKeyEncoding: { type: "sec1", format: "pem" },
    publicKeyEncoding: { type: "spki", format: "pem" }
  });
  return p.privateKey.split("\n")[0];
});

show("ed25519", function () { return crypto.generateKeyPairSync("ed25519").privateKey.asymmetricKeyType; });
show("x25519", function () { return crypto.generateKeyPairSync("x25519").privateKey.asymmetricKeyType; });

show("sign-rsa", function () {
  var p = crypto.generateKeyPairSync("rsa", { modulusLength: 2048 });
  var sig = crypto.sign("sha256", Buffer.from("x"), p.privateKey);
  return crypto.verify("sha256", Buffer.from("x"), p.publicKey, sig) + "/" +
    crypto.verify("sha256", Buffer.from("y"), p.publicKey, sig);
});
show("sign-ec", function () {
  var p = crypto.generateKeyPairSync("ec", { namedCurve: "prime256v1" });
  return crypto.verify("sha256", Buffer.from("x"), p.publicKey, crypto.sign("sha256", Buffer.from("x"), p.privateKey));
});
show("sign-ed25519", function () {
  var p = crypto.generateKeyPairSync("ed25519");
  return crypto.verify(null, Buffer.from("x"), p.publicKey, crypto.sign(null, Buffer.from("x"), p.privateKey));
});

show("key-hmac", function () { return crypto.generateKeySync("hmac", { length: 256 }).symmetricKeySize; });
show("key-aes", function () { return crypto.generateKeySync("aes", { length: 192 }).symmetricKeySize; });

// Arguments node rejects; the codes are what a package branches on.
show("no-options", function () { return crypto.generateKeyPairSync("rsa").privateKey; });
show("aes-100", function () { return crypto.generateKeySync("aes", { length: 100 }); });
show("type-dsa", function () { return crypto.generateKeySync("dsa", {}); });
show("ec-no-curve", function () { return crypto.generateKeyPairSync("ec", {}); });
show("pkcs1-on-ec", function () {
  return crypto.generateKeyPairSync("ec", { namedCurve: "prime256v1", privateKeyEncoding: { type: "pkcs1", format: "pem" } });
});

// The async forms answer through a callback: (err, publicKey, privateKey) for a
// pair, (err, key) for a secret. Chained, because how two independent jobs
// finish relative to each other is node's thread pool, not the answer.
crypto.generateKeyPair("ed25519", function (err, pub, priv) {
  console.log("async-pair", err, pub.type, priv.type, priv.asymmetricKeyType);
  crypto.generateKeyPair("rsa", { modulusLength: 1024 }, function (err2, pub2, priv2) {
    console.log("async-rsa", err2, pub2.asymmetricKeyDetails.modulusLength, priv2.type);
    crypto.generateKey("hmac", { length: 128 }, function (err3, k) {
      console.log("async-key", err3, k.symmetricKeySize, k.type);
    });
  });
});

// RSA-PSS keys: node names the type rsa-pss, signs under both paddings, and
// writes the key under the id-RSASSA-PSS OID. kuhl writes the same wrapper with
// the default parameters, so node can read the file again.
show("pss-type", function () {
  var p = crypto.generateKeyPairSync("rsa-pss", { modulusLength: 2048 });
  return p.privateKey.asymmetricKeyType + "/" + p.publicKey.asymmetricKeyType +
    "/" + p.privateKey.asymmetricKeyDetails.modulusLength;
});
show("pss-sign", function () {
  var p = crypto.generateKeyPairSync("rsa-pss", { modulusLength: 2048 });
  var opts = { key: p.privateKey, padding: crypto.constants.RSA_PKCS1_PSS_PADDING, saltLength: 32 };
  var sig = crypto.sign("sha256", Buffer.from("x"), opts);
  var vopts = { key: p.publicKey, padding: crypto.constants.RSA_PKCS1_PSS_PADDING, saltLength: 32 };
  return sig.length + "/" + crypto.verify("sha256", Buffer.from("x"), vopts, sig);
});
show("pss-pkcs1", function () {
  var p = crypto.generateKeyPairSync("rsa-pss", { modulusLength: 2048 });
  var sig = crypto.sign("sha256", Buffer.from("x"), p.privateKey);
  return sig.length + "/" + crypto.verify("sha256", Buffer.from("x"), p.publicKey, sig);
});
show("pss-pem", function () {
  var p = crypto.generateKeyPairSync("rsa-pss", {
    modulusLength: 2048,
    privateKeyEncoding: { type: "pkcs8", format: "pem" },
    publicKeyEncoding: { type: "spki", format: "pem" }
  });
  return p.privateKey.split("\n")[0] + "/" +
    crypto.createPrivateKey(p.privateKey).asymmetricKeyType + "/" +
    crypto.createPublicKey(p.publicKey).asymmetricKeyType;
});
show("pss-jwk", function () { return crypto.generateKeyPairSync("rsa-pss", { modulusLength: 2048 }).publicKey.export({ format: "jwk" }); });

// An rsa-pss key signs PSS without being told: a verifier that insists on PSS
// accepts it, and PKCS#1 v1.5 is refused. A round trip alone would not see a
// v1.5 signature, so the verify names the padding.
show("pss-default", function () {
  var p = crypto.generateKeyPairSync("rsa-pss", { modulusLength: 2048 });
  var sig = crypto.sign("sha256", Buffer.from("x"), p.privateKey);
  return crypto.verify("sha256", Buffer.from("x"), { key: p.publicKey, padding: crypto.constants.RSA_PKCS1_PSS_PADDING }, sig);
});
show("pss-v15-refused", function () {
  var p = crypto.generateKeyPairSync("rsa-pss", { modulusLength: 2048 });
  return crypto.sign("sha256", Buffer.from("x"), { key: p.privateKey, padding: crypto.constants.RSA_PKCS1_PADDING });
});
show("pss-pkcs1-export", function () {
  return crypto.generateKeyPairSync("rsa-pss", { modulusLength: 2048 }).privateKey.export({ type: "pkcs1", format: "pem" });
});
show("ed25519-digest-refused", function () {
  return crypto.sign("sha256", Buffer.from("x"), crypto.generateKeyPairSync("ed25519").privateKey);
});
show("dsa-encoding-bogus", function () {
  var k = crypto.generateKeyPairSync("ec", { namedCurve: "P-256" }).privateKey;
  return crypto.sign("sha256", Buffer.from("x"), { key: k, dsaEncoding: "bogus" });
});
show("pem-with-type", function () {
  var pem = crypto.generateKeyPairSync("rsa", { modulusLength: 2048 }).privateKey.export({ type: "pkcs8", format: "pem" });
  return crypto.createPrivateKey({ key: pem, format: "pem", type: "pkcs8" }).asymmetricKeyType;
});
show("hmac-length-0", function () { return crypto.generateKeySync("hmac", { length: 0 }); });
// A bad encoding throws before the callback form goes off the loop.
show("async-bad-encoding", function () {
  crypto.generateKeyPair("ec", { namedCurve: "P-256", privateKeyEncoding: { type: "pkcs8", format: "pem", cipher: "aes-256-cbc" } }, function () {
    console.log("callback must not run");
  });
});

// JWK both ways: export from a KeyObject, then read it back through
// createPrivateKey/createPublicKey and sign with it.
show("jwk-rsa", function () {
  var p = crypto.generateKeyPairSync("rsa", { modulusLength: 2048 });
  var priv = p.privateKey.export({ format: "jwk" });
  var pub = p.publicKey.export({ format: "jwk" });
  var back = crypto.createPrivateKey({ key: priv, format: "jwk" });
  var sig = crypto.sign("sha256", Buffer.from("x"), back);
  return Object.keys(priv).sort().join(",") + "/" + Object.keys(pub).sort().join(",") +
    "/" + back.asymmetricKeyType + "/" +
    crypto.verify("sha256", Buffer.from("x"), crypto.createPublicKey({ key: pub, format: "jwk" }), sig);
});
show("jwk-ec", function () {
  var p = crypto.generateKeyPairSync("ec", { namedCurve: "P-256" });
  var jwk = p.privateKey.export({ format: "jwk" });
  var back = crypto.createPrivateKey({ key: jwk, format: "jwk" });
  return jwk.crv + "/" + back.asymmetricKeyDetails.namedCurve + "/" +
    crypto.verify("sha256", Buffer.from("x"), p.publicKey, crypto.sign("sha256", Buffer.from("x"), back));
});
show("jwk-ed25519", function () {
  var p = crypto.generateKeyPairSync("ed25519");
  var jwk = p.privateKey.export({ format: "jwk" });
  var back = crypto.createPrivateKey({ key: jwk, format: "jwk" });
  return jwk.crv + "/" + back.asymmetricKeyType + "/" +
    crypto.verify(null, Buffer.from("x"), p.publicKey, crypto.sign(null, Buffer.from("x"), back));
});
