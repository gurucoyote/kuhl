// Encrypted private keys: cipher and passphrase in privateKeyEncoding, and
// createPrivateKey({key: pem, passphrase}) on the way back.
//
// kuhl writes PBES2 itself (pbes2.go) with the parameters node uses; the reader
// takes PBKDF2 with SHA-1/256/512 and AES-128/192/256-CBC plus 3DES. What the
// script prints are the headers, the key types, the codes of the refusals - no
// key material, so two runs stay comparable.
const crypto = require("crypto");
const codeOf = (fn) => { try { fn(); return "no error"; } catch (e) { return e.code || e.message; } };
const header = (pem) => Buffer.isBuffer(pem) ? "buffer " + (pem.length % 16 === 0) : pem.split("\n")[0];

const out = [];
const log = (...a) => out.push(a.join(" "));

for (const [kind, opts] of [["rsa", { modulusLength: 2048 }], ["ec", { namedCurve: "prime256v1" }], ["ed25519", {}]]) {
  const pair = crypto.generateKeyPairSync(kind, {
    ...opts,
    privateKeyEncoding: { type: "pkcs8", format: "pem", cipher: "aes-256-cbc", passphrase: "geheim" },
    publicKeyEncoding: { type: "spki", format: "pem" }
  });
  const opened = crypto.createPrivateKey({ key: pair.privateKey, passphrase: "geheim" });
  log(kind, header(pair.privateKey), opened.asymmetricKeyType + "/" + opened.type);
}

// The public half stays plain, and a KeyObject exports encrypted on demand.
const rsa = crypto.generateKeyPairSync("rsa", { modulusLength: 2048 });
const plainPem = rsa.privateKey.export({ type: "pkcs8", format: "pem" });
const sealed = rsa.privateKey.export({ type: "pkcs8", format: "pem", cipher: "aes-128-cbc", passphrase: "pw" });
log("export pem", header(plainPem), header(sealed));
log("export reopen", crypto.createPrivateKey({ key: sealed, passphrase: "pw" }).asymmetricKeyType);

const sealedDer = rsa.privateKey.export({ type: "pkcs8", format: "der", cipher: "aes-256-cbc", passphrase: "pw" });
log("export der", Buffer.isBuffer(sealedDer), crypto.createPrivateKey({ key: sealedDer, format: "der", type: "pkcs8", passphrase: "pw" }).asymmetricKeyType);

// 3DES is the other cipher node takes for PKCS#8.
const des = rsa.privateKey.export({ type: "pkcs8", format: "pem", cipher: "des-ede3-cbc", passphrase: "pw" });
log("des", header(des), crypto.createPrivateKey({ key: des, passphrase: "pw" }).asymmetricKeyType);

// Signing works through the encrypted key like through a plain one.
const signature = crypto.sign("sha256", Buffer.from("knoten"), crypto.createPrivateKey({ key: sealed, passphrase: "pw" }));
log("sign", signature.length, crypto.verify("sha256", Buffer.from("knoten"), rsa.publicKey, signature));

// Refusals.
log("wrong pass", codeOf(() => crypto.createPrivateKey({ key: sealed, passphrase: "falsch" })));
log("no pass", codeOf(() => crypto.createPrivateKey({ key: sealed })));
log("cipher no pass", codeOf(() => rsa.privateKey.export({ type: "pkcs8", format: "pem", cipher: "aes-256-cbc" })));
log("pass no cipher", codeOf(() => rsa.privateKey.export({ type: "pkcs8", format: "pem", passphrase: "pw" })));
log("unknown cipher", codeOf(() => rsa.privateKey.export({ type: "pkcs8", format: "pem", cipher: "aes-999-cbc", passphrase: "pw" })));
log("pkcs1 keeps plain", header(rsa.privateKey.export({ type: "pkcs1", format: "pem", cipher: "aes-256-cbc", passphrase: "pw" })));
log("pass on plain", crypto.createPrivateKey({ key: plainPem, passphrase: "egal" }).asymmetricKeyType);

console.log(out.join("\n"));
