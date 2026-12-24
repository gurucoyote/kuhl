// A request to an IPv6 literal: a server on ::1, http.get with a URL object
// (path kept, brackets dropped for the dial) and fetch. A host without IPv6
// loopback prints one line in either runtime.
const http = require("http"), url = require("url");
console.log(JSON.stringify(url.urlToHttpOptions(new URL("http://[::1]:9/p"))));
const srv = http.createServer((q, s) => s.end("hi " + q.url));
srv.on("error", () => console.log("no IPv6 loopback"));
srv.listen(0, "::1", () => {
  const port = srv.address().port;
  http.get(new URL("http://[::1]:" + port + "/a?b=1"), (res) => {
    let body = "";
    res.on("data", (d) => { body += d; });
    res.on("end", () => {
      console.log("url-object", body);
      fetch("http://[::1]:" + port + "/f").then((r) => r.text()).then((t) => {
        console.log("fetch", t);
        srv.close();
      });
    });
  });
});
