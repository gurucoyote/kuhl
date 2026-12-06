const semver = require("semver");
const yaml = require("js-yaml");
const glob = require("glob");
const _ = require("lodash");
const dotenv = require("dotenv");

console.log("semver", semver.inc("1.2.3", "patch"), semver.validRange("^1.2.0"));
console.log("yaml", JSON.stringify(yaml.load("a: [1, 2]\nb: text\n")));
console.log("glob", glob.globSync("probe_*.js").sort().join(" "));
console.log("lodash", JSON.stringify(_.chunk([1, 2, 3, 4], 2)), _.camelCase("Hallo Welt"));
console.log("dotenv", JSON.stringify(dotenv.parse("A=1\nB=x y\n")));
