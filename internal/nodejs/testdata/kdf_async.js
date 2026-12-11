// The callback forms of scrypt, pbkdf2 and hkdf derive off the event loop:
// timers keep firing meanwhile, the keys match the sync forms.
const crypto = require("crypto");
let ticks = 0;
const iv = setInterval(() => ticks++, 1);
crypto.scrypt("pw", "salt", 16, { N: 1 << 16, maxmem: 256 << 20 }, (err, key) => {
  const busy = ticks;
  console.log("scrypt", err, key.toString("hex") === crypto.scryptSync("pw", "salt", 16, { N: 1 << 16, maxmem: 256 << 20 }).toString("hex"), "loop ran", busy > 3);
  crypto.pbkdf2("pw", "salt", 1000, 32, "sha256", (err, key) => {
    console.log("pbkdf2", err, key.toString("hex"));
    crypto.hkdf("sha256", "ikm", "salt", "info", 16, (err, key) => {
      clearInterval(iv);
      console.log("hkdf", err, Buffer.from(key).toString("hex"), key instanceof ArrayBuffer);
      try { crypto.hkdf("sha256", "ikm", "salt", "info", 255 * 32 + 1, () => {}); } catch (e) { console.log("hkdf too long", e.code); }
      try { crypto.pbkdf2("pw", "salt", 0, 32, "sha256", () => {}); } catch (e) { console.log("pbkdf2 iterations", e.code); }
      try { crypto.scrypt("pw", "salt", 16, { N: 3 }); } catch (e) { console.log("scrypt args before callback", e.code); }
    });
  });
});
console.log("sync code first");
