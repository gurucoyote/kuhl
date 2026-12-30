// What Vite 5 and import-meta-resolve ask at load time: v8.startupSnapshot
// and process.report.getReport().header.glibcVersionRuntime.
"use strict";

var v8 = require("v8");
console.log(typeof v8.startupSnapshot.isBuildingSnapshot, v8.startupSnapshot.isBuildingSnapshot());
var report = process.report.getReport();
console.log(typeof report, typeof report.header, "glibcVersionRuntime" in report.header || process.platform !== "linux" || report.sharedObjects.length > 0);
