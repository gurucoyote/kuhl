// Many POSTs at once, then close(cb). Before 2026-12-10 the body reader set
// fields on the request object off the loop and the run died under load, and
// close(cb) handed the callback a broken error value.
const http = require("http");
const N = 200;
const srv = http.createServer((req, res) => {
  let n = 0;
  req.on("data", (c) => { n += c.length; });
  req.on("end", () => res.end(String(n) + ":" + req.complete));
});
srv.listen(0, "127.0.0.1", () => {
  const port = srv.address().port;
  const body = "x".repeat(4096);
  let ok = 0, done = 0;
  for (let i = 0; i < N; i++) {
    const r = http.request({ port, host: "127.0.0.1", method: "POST", path: "/" }, (res) => {
      let s = "";
      res.on("data", (c) => { s += c; });
      res.on("end", () => {
        if (s === "4096:true") ok++;
        if (++done === N) {
          srv.close((err) => console.log("closed", err));
          srv.on("close", () => console.log("close event"));
          console.log("ok", ok);
        }
      });
    });
    r.end(body);
  }
});
