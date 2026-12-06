const a = require("exp-string");
const b = require("exp-cond");
const c = require("exp-sub/sync");
const root = require("exp-sub");
const d = require("exp-star/feature/x");

console.log(a.name, b.kind, c.kind, root.kind, d.name);
