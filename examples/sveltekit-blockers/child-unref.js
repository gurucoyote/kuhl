// A child that is unref'd must not keep the program alive; esbuild starts its
// service child and calls child.unref() so the build command can exit.
"use strict";

var path = require("path");
var child = require("child_process").spawn(
  process.execPath,
  [path.join(__dirname, "child-sleeper.js")],
  { stdio: "ignore" }
);
console.log("spawned", typeof child.pid, child.unref() === child);
