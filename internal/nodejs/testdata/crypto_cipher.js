const crypto = require("crypto");
const { privatePem, publicPem } = require("./rsa_test_key");

function codeOf(fn) {
  try {
    fn();
    return "no error";
  } catch (e) {
    return e.code || e.message;
  }
}

// AES-256-GCM with a fixed key and IV: the bytes are deterministic, so node and kuhl must agree.
const key = Buffer.alloc(32, 7);
const iv = Buffer.alloc(12, 3);
const c = crypto.createCipheriv("aes-256-gcm", key, iv);
c.setAAD(Buffer.from("header"));
const head = c.update("hello ", "utf8");
const rest = c.update(Buffer.from("knot"));
const fin = c.final();
const tag = c.getAuthTag();
console.log("gcm", head.toString("hex"), rest.toString("hex"), fin.length, tag.toString("hex"));

const d = crypto.createDecipheriv("aes-256-gcm", key, iv);
d.setAAD(Buffer.from("header"));
d.setAuthTag(tag);
const ct = Buffer.concat([head, rest]);
console.log("plain", Buffer.concat([d.update(ct), d.final()]).toString("utf8"));

// The envelope of the QCS API: base64(IV || ciphertext || TAG), decrypted with update + final.
const env = Buffer.concat([iv, ct, tag]).toString("base64");
const raw = Buffer.from(env, "base64");
const d2 = crypto.createDecipheriv("aes-256-gcm", key, raw.subarray(0, 12));
d2.setAAD(Buffer.from("header"));
d2.setAuthTag(raw.subarray(raw.length - 16));
console.log("envelope", d2.update(raw.subarray(12, raw.length - 16), undefined, "utf8") + d2.final("utf8"));

const bad = crypto.createDecipheriv("aes-256-gcm", key, iv);
bad.setAuthTag(Buffer.alloc(16));
bad.update(ct);
console.log("tampered", codeOf(() => bad.final()));
// The tag rides at the end of the ciphertext, but nobody called setAuthTag.
const sealed = Buffer.concat([ct, tag]);
const untagged = crypto.createDecipheriv("aes-256-gcm", key, iv);
untagged.setAAD(Buffer.from("header"));
untagged.update(sealed);
console.log("no tag", codeOf(() => untagged.final()));
console.log("aes-128-gcm", crypto.createCipheriv("aes-128-gcm", Buffer.alloc(16, 1), iv).update("x").toString("hex"));
console.log("key length", codeOf(() => crypto.createCipheriv("aes-256-gcm", Buffer.alloc(5), iv)));
console.log("unknown", codeOf(() => crypto.createCipheriv("rot13", key, iv)));

// RSA pads randomly, so only the round trip and the length are comparable.
const msg = Buffer.from('{"user":"knoten"}', "utf8");
const pkcs1 = crypto.publicEncrypt({ key: publicPem, padding: crypto.constants.RSA_PKCS1_PADDING }, msg);
console.log("pkcs1", pkcs1.length,
  crypto.privateDecrypt({ key: privatePem, padding: crypto.constants.RSA_PKCS1_PADDING }, pkcs1).toString("utf8"));
const oaep = crypto.publicEncrypt(publicPem, msg);
console.log("oaep default", oaep.length, crypto.privateDecrypt(privatePem, oaep).toString("utf8"));
const fromPriv = crypto.publicEncrypt(privatePem, msg);
console.log("public part of a private key", crypto.privateDecrypt(privatePem, fromPriv).toString("utf8"));
const sha256 = crypto.publicEncrypt({ key: publicPem, oaepHash: "sha256" }, msg);
console.log("oaep sha256", crypto.privateDecrypt({ key: privatePem, oaepHash: "sha256" }, sha256).toString("utf8"));
console.log("constants", crypto.constants.RSA_PKCS1_PADDING, crypto.constants.RSA_PKCS1_OAEP_PADDING);
