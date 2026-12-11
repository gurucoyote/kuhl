// Readable: data attached after push(null), and async iteration.
const { Readable, PassThrough } = require("stream");

const late = new Readable({ read() {} });
late.push("a");
late.push("b");
late.push(null);
const seen = [];
late.on("data", (c) => seen.push(c.toString()));
late.on("end", () => console.log("late data:", seen.join(","), "end"));

(async () => {
  const out = [];
  for await (const c of Readable.from(["x", "y", "z"])) out.push(c);
  console.log("for await from:", out.join(","));

  const pt = new PassThrough();
  setTimeout(() => { pt.write("1"); pt.write("2"); pt.end(); }, 1);
  const parts = [];
  for await (const c of pt) parts.push(c.toString());
  console.log("for await passthrough:", parts.join(""));

  const r = Readable.from(["p", "q", "r"]);
  for await (const c of r) {
    console.log("first then break:", c);
    break;
  }
  console.log("destroyed after break:", r.destroyed);

  const bad = new Readable({ read() { this.destroy(new Error("kaputt")); } });
  try {
    for await (const c of bad) console.log("unexpected", c);
  } catch (e) {
    console.log("error:", e.message);
  }
})();
