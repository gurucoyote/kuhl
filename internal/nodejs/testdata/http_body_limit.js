// A response body is untrusted input; the runtime must refuse one that is too
// large instead of reading it into memory. A body cut off by the cap must not
// also report 'end', or a truncated download looks complete.
const http = require("http");

const host = process.env.HOST;
const port = Number(process.env.PORT);

const req = http.request({ hostname: host, port: port, path: "/huge" }, function (res) {
  console.log("accepted: " + res.statusCode);
  res.on("error", function () {});
  res.on("end", function () { console.log("end"); });
  res.resume();
});
req.on("error", function (e) {
  console.log("error: " + (e.code || "") + " " + (/exceeds/.test(e.message) ? "exceeds" : e.message));
});
req.end();
