// util.parseArgs: the documented cases, printed as one JSON line each so the
// answer can be compared with node's. Errors are reported by code, which is
// what a program branches on.
var parseArgs = require("util").parseArgs;

function opt(type, short, multiple, def) {
  var o = { type: type };
  if (short !== undefined) o.short = short;
  if (multiple) o.multiple = true;
  if (def !== undefined) o.default = def;
  return o;
}

var cases = [
  { name: "long boolean", config: { options: { foo: opt("boolean") }, args: ["--foo"] } },
  { name: "long string", config: { options: { foo: opt("string") }, args: ["--foo", "bar"] } },
  { name: "inline value", config: { options: { foo: opt("string") }, args: ["--foo=bar"] } },
  { name: "short value", config: { options: { foo: opt("string", "f") }, args: ["-f", "bar"] } },
  { name: "short attached", config: { options: { foo: opt("string", "f") }, args: ["-fbar"] } },
  { name: "bundled booleans", config: { options: { a: opt("boolean", "a"), b: opt("boolean", "b") }, args: ["-ab"] } },
  { name: "many", config: { options: { inc: opt("boolean", "i", true) }, args: ["-i", "-i", "-i"] } },
  { name: "defaults", config: { options: { foo: opt("string", "f", false, "baz"), num: opt("boolean", "n") }, args: [] } },
  { name: "positionals", config: { options: {}, allowPositionals: true, args: ["a", "b"] } },
  { name: "after terminator", config: { options: { foo: opt("boolean") }, allowPositionals: true, args: ["--foo", "--", "--bar"] } },
  { name: "unknown strict", config: { options: {}, args: ["--nope"] } },
  { name: "unknown loose", config: { options: {}, strict: false, allowPositionals: true, args: ["--nope", "x"] } },
  { name: "unexpected positional", config: { options: {}, args: ["x"] } },
  { name: "missing value", config: { options: { foo: opt("string") }, args: ["--foo"] } },
  { name: "boolean with value", config: { options: { foo: opt("boolean") }, args: ["--foo=1"] } },
  { name: "twice", config: { options: { foo: opt("string") }, args: ["--foo", "a", "--foo", "b"] } },
  { name: "tokens", config: { options: { foo: opt("string", "f") }, allowPositionals: true, tokens: true, args: ["-f", "v", "pos"] } },
  { name: "negative number", config: { options: {}, allowPositionals: true, args: ["-5"] } },
  { name: "dash alone", config: { options: {}, allowPositionals: true, args: ["-"] } }
];

cases.forEach(function (c) {
  var out = c.name + " => ";
  try {
    out += JSON.stringify(parseArgs(c.config));
  } catch (e) {
    out += "error " + (e.code || e.name);
  }
  console.log(out);
});
