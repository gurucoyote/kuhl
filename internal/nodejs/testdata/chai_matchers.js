// The matchers a Bruno-style test block uses, run against the pinned chai.
// Each line is "pass <name>" or "fail <name>: <message>", so a diff shows which
// matcher moved rather than just that something broke.
const chai = require("chai");
const expect = chai.expect;

const res = {
  status: 200,
  statusText: "OK",
  body: { ok: true, user: { id: 7, name: "Knoten" }, tags: ["a", "b"] },
  headers: { "content-type": "application/json" },
};

const out = [];
function t(name, fn) {
  try {
    fn();
    out.push("pass " + name);
  } catch (e) {
    out.push("fail " + name + ": " + e.message);
  }
}

t("equal", () => expect(res.status).to.equal(200));
t("deep equal", () => expect(res.body.user).to.deep.equal({ id: 7, name: "Knoten" }));
t("property with value", () => expect(res.body).to.have.property("ok", true));
t("be true", () => expect(res.body.ok).to.be.true);
t("include", () => expect(res.headers["content-type"]).to.include("json"));
t("length", () => expect(res.body.tags).to.have.lengthOf(2));
t("be a", () => expect(res.statusText).to.be.a("string"));
t("nested property", () => expect(res.body).to.have.nested.property("user.name", "Knoten"));
t("one of", () => expect(res.status).to.be.oneOf([200, 201]));
t("empty", () => expect([]).to.be.empty);
t("members", () => expect(res.body.tags).to.include.members(["b"]));

// A failing assertion must throw, with the message a test report shows.
let threw = false;
try {
  expect(res.status).to.equal(404);
} catch (e) {
  threw = true;
  out.push("message " + e.message);
}
if (!threw) out.push("fail: a wrong expectation did not throw");

// assert style is part of chai and cheap to keep working.
t("assert style", () => chai.assert.equal(res.status, 200));

console.log(out.join("\n"));
