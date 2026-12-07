const fs = require("fs");
const os = require("os");
const path = require("path");

const dir = path.join(os.tmpdir(), "kuhl-fs-" + process.pid);
fs.mkdirSync(dir, { recursive: true });

function codeOf(fn) {
  try {
    fn();
    return "no error";
  } catch (e) {
    return e.code || e.name;
  }
}

// realpathSync of a missing path is an error, not a cleaned string.
console.log("realpath missing:", codeOf(() => fs.realpathSync(path.join(dir, "nope"))));

const file = path.join(dir, "file.txt");
fs.writeFileSync(file, "x");
const sub = path.join(dir, "sub");
fs.mkdirSync(sub);

// unlinkSync only removes files, rmdirSync only removes directories.
console.log("unlink dir:", codeOf(() => fs.unlinkSync(sub)));
console.log("rmdir file:", codeOf(() => fs.rmdirSync(file)));

const st = fs.statSync(file);
console.log("mtime is Date:", st.mtime instanceof Date, typeof st.mtime.getTime);
console.log("mtimeMs matches:", Math.abs(st.mtime.getTime() - st.mtimeMs) < 1);
console.log("realpath file:", fs.realpathSync(file) === file);
