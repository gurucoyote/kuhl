// Loading node:test without registering a test prints no report, and the
// module is the test function itself, as in node.
var t = require("node:test");
console.log(typeof t, typeof t.describe, typeof t.beforeEach, t.test === t, t.it === t);
