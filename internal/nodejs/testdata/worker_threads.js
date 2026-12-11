// node:worker_threads without threads: the names match, the single-thread
// parts work, and starting a worker says what is missing.
"use strict";
var wt = require("worker_threads");

// "locks" is node 24; kuhl answers as node 22, so it stays out of the comparison.
console.log("names", Object.keys(wt).filter(function (n) { return n !== "locks"; }).sort().join(","));
console.log("main", wt.isMainThread, wt.threadId, typeof wt.threadName);
console.log("ports", wt.MessageChannel === MessageChannel, wt.MessagePort === MessagePort);
console.log("share-env", typeof wt.SHARE_ENV, String(wt.SHARE_ENV).indexOf("SHARE_ENV") >= 0);
console.log("parent", wt.parentPort === null, wt.workerData === null, JSON.stringify(wt.resourceLimits));

wt.setEnvironmentData("probe", { n: 7 });
var env = wt.getEnvironmentData("probe");
console.log("env", env && env.n, wt.getEnvironmentData("missing") === undefined);

var ch = new wt.MessageChannel();
var got = new Promise(function (resolve) {
  ch.port2.onmessage = function (ev) { resolve("message " + ev.data.n); };
});
ch.port1.postMessage({ n: 5 });
ch.port1.close();
got.then(function (line) {
  ch.port2.close();
  console.log(line);
  try {
    new wt.Worker("x.js");
  } catch (e) {
    console.log("worker-path", e.name, e.code);
  }
  // postMessageToThread is left out on purpose: node raises an error that is
  // not catchable, so there is nothing to compare against.
  console.log("internal-thread", wt.isInternalThread);
});
