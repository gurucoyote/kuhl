const lib = require("./lib");
const path = require("path");

console.log(lib.double(21));
console.log(path.basename(__filename));
console.log(path.basename(__dirname));
console.log(lib.self === path.join(__dirname, "lib.js"));
console.log(typeof module.exports === "object");
