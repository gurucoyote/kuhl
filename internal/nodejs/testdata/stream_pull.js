// The order of pull calls and the backpressure rules of the web streams, run
// under node and under kuhl with the same log. A pull that changes the queue is
// repeated while there is room below the high water mark; one that does not is
// not repeated.
"use strict";
var consume = require("stream/consumers");

function case1() {
  var log = [];
  var rs = new ReadableStream({
    start: function (c) { log.push("start"); c.enqueue("a"); },
    pull: function (c) { log.push("pull:" + c.desiredSize); c.enqueue("b"); c.close(); },
  });
  var r = rs.getReader();
  log.push("d1:" + r.desiredSize);
  return r.read()
    .then(function (v) { log.push("got:" + v.value); return r.read(); })
    .then(function (v) { log.push("got:" + v.value); return r.read(); })
    .then(function (v) { log.push("done:" + v.done); return "case1 " + log.join("|"); });
}

function case2() {
  var log = [];
  var rs = new ReadableStream({
    pull: function (c) {
      var n = log.length;
      log.push("pull" + n + ":" + c.desiredSize);
      if (n < 2) c.enqueue(n); else c.close();
    },
  }, { highWaterMark: 3 });
  return new Promise(function (r) { setTimeout(r, 20); }).then(function () {
    return "case2 " + log.join("|");
  });
}

function case3() {
  var pulls = 0;
  var rs = new ReadableStream({ pull: function () { pulls++; } });
  return new Promise(function (r) { setTimeout(r, 20); }).then(function () {
    return "case3 pulls:" + pulls;
  });
}

function case4() {
  var chunks = [];
  var dest = new WritableStream({
    write: function (c) { chunks.push(c); },
    close: function () { chunks.push("closed"); },
  });
  var src = new ReadableStream({ start: function (c) { c.enqueue("x"); c.close(); } });
  return src.pipeTo(dest, { preventClose: true }).then(function () {
    return "case4 " + chunks.join(",");
  });
}

function case5() {
  var pair = ReadableStream.from([1, 2]).tee();
  return pair[0].getReader().read().then(function (first) {
    return consume.buffer(pair[1]).then(function (rest) {
      return "case5 " + first.value + "/" + rest.length;
    });
  });
}

function case6() {
  var ac = new AbortController();
  ac.abort();
  var src = new ReadableStream({ start: function (c) { c.enqueue("x"); } });
  var dest = new WritableStream({ write: function () {} });
  return src.pipeTo(dest, { signal: ac.signal }).then(function () {
    return "case6 no-throw";
  }, function (e) {
    return "case6 " + e.name + "/" + e.code;
  });
}

case1()
  .then(function (l) { console.log(l); return case2(); })
  .then(function (l) { console.log(l); return case3(); })
  .then(function (l) { console.log(l); return case4(); })
  .then(function (l) { console.log(l); return case5(); })
  .then(function (l) { console.log(l); return case6(); })
  .then(function (l) { console.log(l); });
