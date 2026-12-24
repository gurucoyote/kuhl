// node:test: a test whose promise never settles is cancelled when the loop
// drains, the summary still prints and the run ends with 1.
var test = require("node:test").test;

test("settles", function () {});
test("never settles", function () {
  return new Promise(function () {});
});
