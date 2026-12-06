// jsonwebtoken 9 and fast-glob 3: the two packages that were blocked on the
// stream module. Fixed timestamps keep the tokens identical between runs, so
// the whole output can be compared with real node line by line.
var jwt = require("jsonwebtoken");
var fg = require("fast-glob");
var path = require("path");

var secret = "s3cr3t";
var token = jwt.sign({ sub: "42", n: 7 }, secret, { algorithm: "HS256", noTimestamp: true });
console.log("token", token);
console.log("verify", JSON.stringify(jwt.verify(token, secret)));
console.log("decode", JSON.stringify(jwt.decode(token)));

try {
  jwt.verify(token, "wrong");
} catch (e) {
  console.log("wrong-secret", e.name, e.message);
}

var expired = jwt.sign({ sub: "42", exp: 1 }, secret, { algorithm: "HS256" });
try {
  jwt.verify(expired, secret);
} catch (e) {
  console.log("expired", e.name, e.message);
}

var dir = process.env.GLOB_FIXTURE;
var found = fg.sync("**/*.js", { cwd: dir, dot: true }).sort();
console.log("glob-sync", found.join(","));

fg("**/*.js", { cwd: dir, dot: true }).then(function (files) {
  console.log("glob-async", files.sort().join(","));
  return fg.stream("**/*.js", { cwd: dir, dot: true });
}).then(function (stream) {
  var names = [];
  stream.on("data", function (entry) { names.push(path.basename(String(entry))); });
  stream.on("end", function () { console.log("glob-stream", names.sort().join(",")); });
}).catch(function (err) {
  console.log("glob-error", err.message);
});
