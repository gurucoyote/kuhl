const one = require("./a/one");
const path = require("path");
console.log(one.name, one.sibling);
console.log(path.basename(__filename), path.basename(one.here));
