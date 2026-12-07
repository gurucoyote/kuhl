const crypto = require("crypto");

const h = crypto.createHash("sha256");
h.update("abc");
const raw = h.digest();
console.log(Buffer.isBuffer(raw), raw.length, raw.toString("hex"));
console.log(crypto.createHash("sha256").update("abc").digest("hex"));

const m = crypto.createHmac("sha256", "key");
m.update("abc");
const mac = m.digest();
console.log(Buffer.isBuffer(mac), mac.length, mac.toString("hex"));
console.log(crypto.createHmac("sha256", "key").update("abc").digest("base64"));

function codeOf(fn) {
  try {
    fn();
    return "no error";
  } catch (e) {
    return e.code || e.name;
  }
}
console.log(codeOf(() => {
  const x = crypto.createHash("sha256");
  x.digest();
  x.update("b");
}));
console.log(codeOf(() => {
  const x = crypto.createHmac("sha256", "k");
  x.update("a");
  x.digest();
  x.update("b");
}));
