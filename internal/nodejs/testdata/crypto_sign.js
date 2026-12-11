// Signatures over Go: RSA (PKCS#1 v1.5 is deterministic, so node and kuhl
// print the same bytes), RSA-PSS, ECDSA in DER and IEEE P1363, Ed25519, and
// the KeyObject details jsonwebtoken checks before it signs.
const crypto = require("crypto");
const { privatePem, publicPem } = require("./rsa_test_key");
const k = require("./sign_test_keys");
const out = [];

function codeOf(fn) {
  try { fn(); return "no error"; } catch (e) { return e.code || e.message; }
}

// RS256 the way jwa does it: createSign("RSA-SHA256"), base64 out.
const rs = crypto.createSign("RSA-SHA256").update("head.").update("body").sign(privatePem, "base64");
out.push("rs256 " + rs.slice(0, 16) + " " + rs.length);
out.push("rs256 verify " + crypto.createVerify("RSA-SHA256").update("head.body").verify(publicPem, rs, "base64"));
out.push("rs256 tampered " + crypto.createVerify("sha256").update("head.bodY").verify(publicPem, rs, "base64"));
out.push("one-shot same " + (crypto.sign("sha256", Buffer.from("head.body"), privatePem).toString("base64") === rs));

// PSS is randomised: only the round trip can be compared.
const pssKey = { key: privatePem, padding: crypto.constants.RSA_PKCS1_PSS_PADDING, saltLength: crypto.constants.RSA_PSS_SALTLEN_DIGEST };
const pss = crypto.sign("sha256", Buffer.from("x"), pssKey);
out.push("pss " + pss.length + " " + crypto.verify("sha256", Buffer.from("x"), { key: publicPem, padding: 6, saltLength: 32 }, pss));
out.push("pss as pkcs1 " + crypto.verify("sha256", Buffer.from("x"), publicPem, pss));

// ES256: jwa signs with "RSA-SHA256" also for EC keys; DER by default.
for (const name of ["ec", "ec8"]) {
  const der = crypto.createSign("RSA-SHA256").update("m").sign(k[name]);
  out.push(name + " der " + (der[0] === 0x30) + " " + crypto.createVerify("SHA256").update("m").verify(k.ecpub, der));
}
const p1363 = crypto.sign("sha256", Buffer.from("m"), { key: k.ec, dsaEncoding: "ieee-p1363" });
out.push("p1363 " + p1363.length + " " + crypto.verify("sha256", Buffer.from("m"), { key: k.ecpub, dsaEncoding: "ieee-p1363" }, p1363));

// Ed25519 takes no digest and is deterministic.
const ed = crypto.sign(null, Buffer.from("m"), k.ed);
out.push("ed25519 " + ed.toString("hex").slice(0, 16) + " " + crypto.verify(undefined, Buffer.from("m"), k.edpub, ed));

// KeyObjects, as jsonwebtoken builds them.
const rsaPriv = crypto.createPrivateKey(privatePem);
const ecPriv = crypto.createPrivateKey(k.ec);
const edPub = crypto.createPublicKey(k.edpub);
out.push("types " + [rsaPriv, ecPriv, edPub].map((x) => x.type + "/" + x.asymmetricKeyType).join(" "));
out.push("details " + rsaPriv.asymmetricKeyDetails.modulusLength + " " + ecPriv.asymmetricKeyDetails.namedCurve);
const derived = crypto.createPublicKey(rsaPriv);
out.push("derived " + derived.type + " " + crypto.createVerify("sha256").update("head.body").verify(derived, rs, "base64"));
out.push("keyobject sign " + (crypto.createSign("sha256").update("head.body").sign(rsaPriv, "base64") === rs));
crypto.sign("sha256", Buffer.from("head.body"), rsaPriv, (err, sig) => {
  out.push("callback " + err + " " + (sig.toString("base64") === rs));
  out.push("bad digest " + codeOf(() => crypto.createSign("nope")));
  out.push("public to sign " + codeOf(() => crypto.createSign("sha256").update("x").sign(publicPem)));
  out.push("private from public " + codeOf(() => crypto.createPrivateKey(publicPem)));
  console.log(out.join("|"));
});
