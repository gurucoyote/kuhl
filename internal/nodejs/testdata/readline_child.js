// What readline has to do: a child writes lines, the interface reports them in
// order, the last one without a line break included, and \r\n reads like \n.
// Run under kuhl and under node, the lines must be identical.
const cp = require("child_process");
const readline = require("readline");

const python = process.env.KUHL_PYTHON || "python3";
const child = cp.spawn(python, ["-c", "import sys;sys.stdout.write('eins\\r\\nzwei\\n');sys.stdout.flush();sys.stdout.write('drei')"], {
  stdio: ["ignore", "pipe", "pipe"],
});

const lines = [];
const rl = readline.createInterface({ input: child.stdout });
rl.on("line", function (line) {
  lines.push(line);
});
rl.on("close", function () {
  console.log("lines:", lines.join("|"));
});
