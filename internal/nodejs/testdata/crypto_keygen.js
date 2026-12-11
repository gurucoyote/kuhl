// crypto.generateKeyPair(Sync) and generateKey(Sync) against node: the shape a
// script sees (KeyObject or the encoding it asked for), a signature made with a
// freshly generated key, and the two async forms. Everything here must be equal
// in node; what kuhl refuses on purpose (encrypted private keys, a public
// exponent other than 65537) is checked in keygen_test.go, not here.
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
