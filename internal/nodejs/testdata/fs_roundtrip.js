const fs = require("fs");
const path = require("path");

const dir = process.env.WORKDIR;
const sub = path.join(dir, "sub");
fs.mkdirSync(sub, { recursive: true });

const file = path.join(sub, "a.txt");
fs.writeFileSync(file, "hällo\n");
fs.appendFileSync(file, "zweite\n");

console.log(fs.readFileSync(file, "utf8").trim().split("\n").join("|"));
const st = fs.statSync(file);
console.log(st.isFile(), st.isDirectory(), st.size);
console.log(fs.readdirSync(sub).join(","));
console.log(fs.existsSync(path.join(dir, "nope")));
console.log(fs.readFileSync(file).length);
