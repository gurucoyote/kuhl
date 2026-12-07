const fs = require("fs");
const path = require("path");

// What this shows: callbacks registered in this order run in this order, and
// both run before a timer. It does not prove that nextTick has its own queue:
// nextTick is built on Promise.resolve().then here (see process.go), so the
// order is registration order. Node's stronger promise (every nextTick before
// any promise) is not claimed by this script.
const seen = [];

process.nextTick(function () { seen.push("tick"); });
Promise.resolve().then(function () { seen.push("promise"); });
setTimeout(function () {
  seen.push("timeout");
  console.log("order:" + seen.join(","));
}, 0);

(async function () {
  const data = await fs.promises.readFile(path.join(process.env.WORKDIR, "async.txt"), "utf8");
  console.log("read:" + data.trim());
})().catch(function (e) { console.log("fail:" + e.code); });
