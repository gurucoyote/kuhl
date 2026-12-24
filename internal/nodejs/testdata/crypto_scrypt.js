// scrypt over Go's PBKDF2: the RFC 7914 vector, node's defaults, the option
// aliases and the errors node raises for bad parameters.
const crypto = require("crypto");
const out = [];
function codeOf(fn) {
  try { fn(); return "no error"; } catch (e) { return e.name + " " + e.code; }
}
out.push("rfc " + crypto.scryptSync("password", "NaCl", 64, { N: 1024, r: 8, p: 16 }).toString("hex"));
out.push("defaults " + crypto.scryptSync("pw", "salt", 16).toString("hex"));
out.push("aliases " + crypto.scryptSync(Buffer.from("pw"), "salt", 8, { cost: 1024, blockSize: 4, parallelization: 2 }).toString("hex"));
out.push("empty " + crypto.scryptSync("pw", "salt", 0).length);
out.push("not pow2 " + codeOf(() => crypto.scryptSync("pw", "salt", 16, { N: 1000 })));
out.push("N 1 " + codeOf(() => crypto.scryptSync("pw", "salt", 16, { N: 1 })));
out.push("maxmem " + codeOf(() => crypto.scryptSync("pw", "salt", 16, { N: 32768 })));
out.push("N vs r " + codeOf(() => crypto.scryptSync("pw", "salt", 8, { N: 65536, r: 1 })));
out.push("both names " + codeOf(() => crypto.scryptSync("pw", "salt", 16, { N: 16, cost: 16 })));
out.push("keylen " + codeOf(() => crypto.scryptSync("pw", "salt", -1)));
out.push("no callback " + codeOf(() => crypto.scrypt("pw", "salt", 16)));
crypto.scrypt("pw", "salt", 16, { N: 1024 }, (err, key) => {
  out.push("async " + err + " " + key.toString("hex"));
  console.log(out.join("|"));
});
out.push("sync first");
