const fs = require("fs");
const path = require("path");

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
