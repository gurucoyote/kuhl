// Encodings and flags of writeFile/readFile, and the errno of a non-empty rmdir.
const fs = require("fs");
const os = require("os");
const path = require("path");

const dir = fs.mkdtempSync(path.join(os.tmpdir(), "kuhl-enc-"));
const f = path.join(dir, "data.bin");
const hex = () => fs.readFileSync(f).toString("hex");

fs.writeFileSync(f, Buffer.from([0xe9, 0x41, 0xff]));
console.log("latin1:", JSON.stringify(fs.readFileSync(f, "latin1")));
console.log("binary:", JSON.stringify(fs.readFileSync(f, { encoding: "binary" })));
console.log("ascii:", JSON.stringify(fs.readFileSync(f, "ascii")));

fs.writeFileSync(f, "ff00", "hex");
console.log("hex:", hex());
fs.writeFileSync(f, "aGk=", { encoding: "base64" });
console.log("base64:", hex());
fs.writeFileSync(f, "é", "latin1");
console.log("latin1 write:", hex());
fs.writeFileSync(f, "é");
console.log("utf8 write:", hex());

fs.writeFileSync(f, "a");
fs.writeFileSync(f, "b", { flag: "a" });
console.log("flag a:", fs.readFileSync(f, "utf8"));
try {
  fs.writeFileSync(f, "c", { flag: "wx" });
  console.log("flag wx: no error");
} catch (e) {
  console.log("flag wx:", e.code, fs.readFileSync(f, "utf8"));
}
fs.appendFileSync(f, "6869", "hex");
console.log("append hex:", fs.readFileSync(f, "utf8"));

const sub = path.join(dir, "sub");
fs.mkdirSync(sub);
fs.writeFileSync(path.join(sub, "x"), "x");
try {
  fs.rmdirSync(sub);
} catch (e) {
  // The errno number is the platform's; Windows has its own.
  console.log("rmdir non-empty:", e.code, process.platform === "win32" ? "" : e.errno, e.syscall);
}

fs.promises.writeFile(f, "6f6b", "hex").then(() => {
  console.log("promises hex:", fs.readFileSync(f, "utf8"));
  fs.writeFile(f, "b2s=", "base64", (err) => {
    console.log("callback base64:", err, fs.readFileSync(f, "utf8"));
    fs.rmSync(dir, { recursive: true });
  });
});
