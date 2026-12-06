const yaml = require("js-yaml");
const doc = yaml.load("a: 1\nb: [x, y]\n");
console.log(JSON.stringify(doc));
console.log(yaml.dump({ n: 1, m: [1, 2] }).replace(/\n/g, "|"));
