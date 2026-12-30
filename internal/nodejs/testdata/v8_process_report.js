// The load-time surface Vite 5 and import-meta-resolve touch: v8's
// startupSnapshot and process.report.getReport().header.
"use strict";
var v8 = require("v8");
console.log(typeof v8.startupSnapshot.isBuildingSnapshot, v8.startupSnapshot.isBuildingSnapshot());
var report = process.report.getReport();
console.log(typeof report, typeof report.header, typeof report.header.glibcVersionRuntime);
console.log(require("node:v8") === v8, process.getBuiltinModule("v8") === v8);
