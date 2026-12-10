// fetch against a local server, run under node and under kuhl with the same
// output: methods, headers, JSON, status, redirect and a refused connection.
"use strict";

var base = process.argv[2];

function show(label, value) {
  console.log(label, value);
}

(async function () {
  var res = await fetch(base + "/hello");
  show("get-status", res.status + " " + res.ok + " " + res.headers.get("content-type"));
  show("get-body", await res.text());
  show("get-tag", Object.prototype.toString.call(res));
  show("get-stream", Object.prototype.toString.call(res.body));

  var sent = await fetch(base + "/echo", {
    method: "POST",
    headers: { "content-type": "application/json", "x-probe": "7" },
    body: JSON.stringify({ a: 1 }),
  });
  var echo = await sent.json();
  show("post", echo.method + " " + echo.probe + " " + echo.body);

  var missing = await fetch(base + "/missing");
  show("missing", missing.status + " " + missing.ok + " " + (await missing.text()));

  var followed = await fetch(base + "/redirect");
  show("follow", followed.status + " " + followed.redirected + " " + (await followed.text()));

  var manual = await fetch(base + "/redirect", { redirect: "manual" });
  show("manual", manual.status);

  try {
    var dead = await fetch("http://127.0.0.1:1/nothing", { timeout: 2000 });
    show("refused", "no error " + dead.status);
  } catch (e) {
    // node's cause carries no code for a refused connection here; kuhl's does.
    // Compared: name, the message shape, and that a cause exists.
    show("refused", e.name + " " + /fetch failed/.test(e.message) + " " + (e.cause ? "cause" : "nocause"));
  }

  try {
    await fetch("not a url");
  } catch (e) {
    show("bad-url", e.name);
  }

  var controller = new AbortController();
  controller.abort();
  try {
    await fetch(base + "/hello", { signal: controller.signal });
  } catch (e) {
    show("aborted", e.name + " " + e.code);
  }
})();
