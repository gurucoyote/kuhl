const fs = require("fs");

try {
  fs.readFileSync("/nonexistent/dir/x.txt");
  console.log("no throw");
} catch (e) {
  console.log([
    e instanceof Error,
    e.code,
    e.errno,
    e.syscall,
    e.path,
    e.message
  ].join("|"));
}

try {
  fs.mkdirSync("/nonexistent/dir/x", { recursive: false });
} catch (e) {
  console.log("mkdir", e.code);
}
