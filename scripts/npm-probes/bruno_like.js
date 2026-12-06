// A script in the shape Bruno collections use: a pre-request part that signs,
// and a test part that asserts.
const CryptoJS = require("crypto-js");
const { expect } = require("chai");

const method = "POST";
const path = "/v1/orders";
const body = JSON.stringify({ id: 7, item: "a" });
const toSign = [method, path, body].join("\n");

const sig = CryptoJS.HmacSHA256(toSign, "s3cr3t").toString(CryptoJS.enc.Base64);
console.log("sig", sig);
console.log("canonical", Buffer.from(toSign, "utf8").toString("base64"));

// HS256 JWT by hand, the way a collection does it without node's crypto
const b64url = function (s) {
  return Buffer.from(s, "utf8").toString("base64").replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
};
const header = b64url(JSON.stringify({ alg: "HS256", typ: "JWT" }));
const payload = b64url(JSON.stringify({ sub: "42", iat: 1700000000 }));
const signInput = header + "." + payload;
const jwtSig = CryptoJS.HmacSHA256(signInput, "s3cr3t").toString(CryptoJS.enc.Base64)
  .replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
console.log("jwt", signInput + "." + jwtSig);

// test script part
const res = { status: 200, body: { id: 7, items: [{ sku: "a", qty: 2 }] } };
expect(res.status).to.equal(200);
expect(res.body).to.have.property("items").that.has.lengthOf(1);
expect(res.body.items[0]).to.deep.equal({ sku: "a", qty: 2 });
console.log("tests ok");
