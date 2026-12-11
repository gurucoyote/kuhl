// Writes an encrypted PKCS#8 key, or reads one: the cross test
// (TestEncryptedPEMCrossRuntime) lets kuhl write and real node read, and the
// other way round, so both directions are proven and not just each runtime
// against itself.
const crypto = require("crypto");
const fs = require("fs");
const mode = process.argv[2];
const file = process.argv[3];

if (mode === "write") {
  const pair = crypto.generateKeyPairSync("rsa", { modulusLength: 2048 });
  const pem = pair.privateKey.export({ type: "pkcs8", format: "pem", cipher: "aes-256-cbc", passphrase: "geheim" });
  fs.writeFileSync(file, pem);
  fs.writeFileSync(file + ".pub", pair.publicKey.export({ type: "spki", format: "pem" }));
  console.log("written", pem.split("\n")[0]);
} else {
  const key = crypto.createPrivateKey({ key: fs.readFileSync(file), passphrase: "geheim" });
  const sig = crypto.sign("sha256", Buffer.from("knoten"), key);
  const pub = crypto.createPublicKey(fs.readFileSync(file + ".pub"));
  console.log("read", key.asymmetricKeyType, key.asymmetricKeyDetails.modulusLength,
    crypto.verify("sha256", Buffer.from("knoten"), pub, sig));
}
