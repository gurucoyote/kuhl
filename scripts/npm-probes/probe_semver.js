const semver = require("semver");
console.log(semver.valid("1.2.3"), semver.satisfies("1.4.0", "^1.2.0"), semver.inc("1.2.3", "minor"));
console.log(semver.sort(["2.0.0", "1.0.0", "1.10.0"]).join(","));
console.log(semver.prerelease("1.2.3-alpha.1") ? "pre" : "stable");
