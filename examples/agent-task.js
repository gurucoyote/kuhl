// A task in the shape an agent writes it: read a config, inspect files, hash
// content, write a report. Run it against node and against bin/node and
// compare.
const fs = require("fs");
const path = require("path");
const crypto = require("crypto");

const dir = process.env.WORKDIR || ".";
const cfgFile = path.join(dir, "config.json");

fs.writeFileSync(cfgFile, JSON.stringify({ name: "demo", files: ["a.txt", "b.txt"] }));

const cfg = JSON.parse(fs.readFileSync(cfgFile, "utf8"));
const outDir = path.join(dir, "out");
fs.mkdirSync(outDir, { recursive: true });

for (const name of cfg.files) {
  const file = path.join(dir, name);
  fs.writeFileSync(file, name + " content\n");
  const hash = crypto.createHash("sha256").update(fs.readFileSync(file)).digest("hex");
  fs.writeFileSync(path.join(outDir, name + ".sha256"), hash + "  " + name + "\n");
}

const listing = fs.readdirSync(outDir).sort();
console.log("project:", cfg.name);
console.log("files:", listing.join(","));
console.log("report:", fs.readFileSync(path.join(outDir, "a.txt.sha256"), "utf8").trim().slice(0, 12));
console.log("stat:", fs.statSync(cfgFile).isFile(), fs.statSync(outDir).isDirectory());
console.log("uptime>0:", process.uptime() > 0);
