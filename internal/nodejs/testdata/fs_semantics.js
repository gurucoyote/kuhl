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
// Linux refuses a directory with EISDIR, macOS with EPERM, Windows with
// EACCES; "no error" is what this line guards against, so all three codes
// count as refused.
const unlinkDir = codeOf(() => fs.unlinkSync(sub));
console.log("unlink dir:", unlinkDir === "EISDIR" || unlinkDir === "EPERM" || unlinkDir === "EACCES" ? "refused" : unlinkDir);
// rmdirSync of a file: Linux says ENOTDIR, Windows says ENOENT (measured on the
// runner); the same code counts as refused.
const rmdirFile = codeOf(() => fs.rmdirSync(file));
console.log("rmdir file:", rmdirFile === "ENOTDIR" || rmdirFile === "ENOENT" ? "refused" : rmdirFile);

const st = fs.statSync(file);
console.log("mtime is Date:", st.mtime instanceof Date, typeof st.mtime.getTime);
console.log("mtimeMs matches:", Math.abs(st.mtime.getTime() - st.mtimeMs) < 1);
// The temp directory can be behind a symlink (macOS: /var -> /private/var), so
// the resolved file is compared with the resolved directory, not with the path
// as it was written.
const realDir = fs.realpathSync(dir);
console.log("realpath file:", fs.realpathSync(file) === path.join(realDir, path.basename(file)));
