// consumers.bytes is node 24; node 22 has none, so this runs without a node to compare.
var c = require("stream/consumers");
c.bytes(require("stream").Readable.from(["ab"])).then(function (b) {
  console.log(b.constructor.name + ":" + b.length + ":" + b[0]);
});
