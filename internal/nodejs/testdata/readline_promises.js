// node:readline/promises over a pipe: run under node and under kuhl with the
// same stdin, output compared. The second answer is sent only after the second
// question is in place ("bereit"), so neither side can lose it in a race; and
// the close() at the end has to free the interface.
"use strict";
var rl = require("readline/promises").createInterface({
  input: process.stdin,
  output: process.stdout,
});

(async function () {
  var first = await rl.question("eins? ");
  console.log("antwort1=" + first);
  var second = rl.question("zwei? ");
  console.log("bereit");
  console.log("antwort2=" + (await second));
  rl.close();
})();
