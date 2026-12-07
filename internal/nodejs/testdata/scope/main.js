var leaked = "main";
const alsoLeaked = 1;
require("./child.js");
console.log("main:", typeof leaked, typeof alsoLeaked);
