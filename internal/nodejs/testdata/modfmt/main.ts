// The entry is TypeScript with an import statement, no package.json says so.
import { value, fail } from "./undeclared.js";
import cjs = require("./types.cts");

const list: string[] = [];
list.push(`undeclared .js: ${value}`);
list.push(`cts: ${cjs.n}`);
list.push(`plain .js with export in a string: ${require("./text.js")}`);
try {
  require("./commonjs/declared.js");
  list.push("declared commonjs: loaded");
} catch {
  list.push(`declared commonjs: refused`);
}
try {
  require("./broken.js");
} catch {
  list.push(`broken: refused`);
}
console.log(list.join("\n"));
export { fail };
