const glob = require("glob");
console.log(typeof glob.globSync, typeof glob.glob);
console.log(glob.globSync("*.js").sort().join(","));
