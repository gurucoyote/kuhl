// node:punycode, run under node and under kuhl, output compared.
"use strict";
var p = require("punycode");

var samples = ["münchen", "bücher.example", "日本語.jp", "mañana.com", "☃.net",
  "𝌆.example", "παράδειγμα.δοκιμή", "пример.испытание", "例え。テスト", "hello"];

console.log("version", p.version);
console.log("keys", Object.keys(p).join(","));
samples.forEach(function (s) {
  var ascii = p.toASCII(s);
  var label = ascii.split(".")[0].replace(/^xn--/, "");
  console.log("ascii", JSON.stringify(s), JSON.stringify(ascii),
    JSON.stringify(p.toUnicode(ascii)), JSON.stringify(p.decode(label)));
});
console.log("decode", JSON.stringify(p.decode("mnchen-3ya")));
console.log("decode-plain", JSON.stringify(p.decode("abc")));
console.log("ucs2", JSON.stringify(p.ucs2.decode("a𝌆b")), JSON.stringify(p.ucs2.encode([97, 119558, 98])));
console.log("ascii-puny", p.toASCII("xn--mnchen-3ya.de"));
console.log("unicode-plain", p.toUnicode("example.com"), p.toUnicode("XN--MNCHEN-3YA.DE"));

function outcome(fn) {
  try {
    return JSON.stringify(fn());
  } catch (e) {
    return (e.name || "Error") + ": " + e.message;
  }
}

console.log("invalid", outcome(function () { return p.decode("-abc"); }));
console.log("overflow", outcome(function () { return p.decode("99999999999"); }));
console.log("empty", JSON.stringify(p.toASCII("")), JSON.stringify(p.decode("")));
console.log("uppercase", outcome(function () { return p.decode("MNCHEN-3YA"); }));
