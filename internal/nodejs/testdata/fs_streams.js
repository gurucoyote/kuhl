// fs.createReadStream reads ranges in chunks; createWriteStream does not fsync.
const fs = require("fs");
const os = require("os");
const path = require("path");

const dir = fs.mkdtempSync(path.join(os.tmpdir(), "kuhl-fss-"));
const f = path.join(dir, "data.txt");
fs.writeFileSync(f, "0123456789abcdefghij");

function collect(opts) {
  return new Promise((resolve, reject) => {
    const parts = [];
    fs.createReadStream(f, opts)
      .on("data", (c) => parts.push(typeof c === "string" ? c : c.toString()))
      .on("error", reject)
      .on("end", () => resolve(parts));
  });
}

// node does not fsync a write stream; counting the calls shows it.
let fsyncs = 0;
fs.fsyncSync = () => { fsyncs++; };
fs.fsync = (fd, cb) => { fsyncs++; cb(null); };

(async () => {
  console.log("all:", (await collect()).join(""));
  console.log("range:", (await collect({ start: 3, end: 7 })).join(""));
  console.log("chunks:", JSON.stringify(await collect({ start: 2, end: 12, highWaterMark: 4 })));
  console.log("hex:", (await collect({ start: 0, end: 1, encoding: "hex" })).join(""));
  console.log("past end:", JSON.stringify(await collect({ start: 30 })));
  try {
    await new Promise((resolve, reject) =>
      fs.createReadStream(path.join(dir, "nope")).on("error", reject).on("end", resolve).resume());
  } catch (e) {
    console.log("missing:", e.code);
  }

  const out = path.join(dir, "out.txt");
  const ws = fs.createWriteStream(out);
  ws.write("hello ");
  ws.end("world", () => {
    console.log("written:", fs.readFileSync(out, "utf8"), "fsync calls:", fsyncs);
    fs.rmSync(dir, { recursive: true });
  });
})();
