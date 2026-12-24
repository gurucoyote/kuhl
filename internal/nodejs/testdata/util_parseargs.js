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
  { name: "dash alone", config: { options: {}, allowPositionals: true, args: ["-"] } },
  { name: "tokens after terminator", config: { options: { foo: opt("boolean") }, allowPositionals: true, tokens: true, args: ["--foo", "--", "a", "b"] } },
  { name: "tokens inline", config: { options: { foo: opt("string"), b: opt("boolean") }, tokens: true, args: ["--foo=bar", "--b"] } },
  { name: "tokens short group", config: { options: { a: opt("boolean", "a"), f: opt("string", "f") }, tokens: true, args: ["-afx", "-f", "y"] } },
  { name: "order parsed then defaults", config: { options: { d: opt("string", undefined, false, "dv"), a: opt("boolean"), m: opt("string", undefined, true, ["x"]) }, args: ["--a"] } },
  { name: "multiple default replaced", config: { options: { m: opt("string", undefined, true, ["x"]) }, args: ["--m", "y", "--m", "z"] } },
  { name: "loose value with dash", config: { options: { foo: opt("string") }, strict: false, args: ["--foo", "-5"] } },
  { name: "loose string at end", config: { options: { foo: opt("string") }, strict: false, args: ["--foo"] } },
  { name: "loose short group", config: { options: {}, strict: false, args: ["-xy"] } },
  { name: "strict ambiguous value", config: { options: { foo: opt("string") }, args: ["--foo", "-5"] } },
  { name: "strict inline dash value", config: { options: { foo: opt("string") }, args: ["--foo=-5"] } },
  { name: "strict dash as value", config: { options: { foo: opt("string") }, args: ["--foo", "-"] } },
  { name: "negative", config: { options: { color: opt("boolean") }, allowNegative: true, args: ["--no-color"] } },
  { name: "negative then positive", config: { options: { color: opt("boolean") }, allowNegative: true, tokens: true, args: ["--no-color", "--color"] } },
  { name: "negative off", config: { options: { color: opt("boolean") }, args: ["--no-color"] } },
  { name: "negative of string", config: { options: { name: opt("string") }, allowNegative: true, args: ["--no-name"] } },
  { name: "loose no positionals", config: { options: {}, strict: false, allowPositionals: false, args: ["x"] } },
  { name: "proto option", config: { options: {}, strict: false, args: ["--__proto__", "--constructor"] } },
  { name: "duplicate short", config: { options: { a: opt("boolean", "x"), b: opt("boolean", "x") }, args: ["-x"] } },
  { name: "bad default type", config: { options: { foo: opt("string", undefined, false, 5) }, args: [] } },
  { name: "bad boolean default", config: { options: { foo: opt("boolean", undefined, false, "yes") }, args: [] } },
  { name: "missing type", config: { options: { foo: {} }, args: [] } },
  { name: "unknown type", config: { options: { foo: { type: "number" } }, args: [] } },
  { name: "multiple scalar default", config: { options: { foo: opt("string", undefined, true, "a") }, args: [] } },
  { name: "short too long", config: { options: { foo: opt("string", "ff") }, args: [] } },
  { name: "multiple not boolean", config: { options: { foo: { type: "string", multiple: "yes" } }, args: [] } },
  { name: "args not array", config: { options: {}, args: "x" } },
  { name: "strict not boolean", config: { options: {}, strict: "no", args: [] } },
  { name: "option not object", config: { options: { foo: "string" }, args: [] } }
];

cases.forEach(function (c) {
  var out = c.name + " => ";
  try {
    var result = parseArgs(c.config);
    out += JSON.stringify(result) + " nullproto " + (Object.getPrototypeOf(result.values) === null);
  } catch (e) {
    out += "error " + e.name + " " + (e.code || "");
    // The parse errors carry the text a CLI shows; config errors only the code.
    if (/^ERR_PARSE_ARGS/.test(e.code)) out += " " + JSON.stringify(e.message);
  }
  console.log(out);
});
