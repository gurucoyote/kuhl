#!/usr/bin/env node
// Every import and export form in a graph with top-level await.
import "./slow.mjs"; import * as b from "./barrel.mjs"; import C, { x, y } from "./named.cjs";
import { inc } from "./plain.mjs";
import fs, { existsSync as ex } from "node:fs";
import "./a.mjs";
import "./b.mjs";
import { "odd name" as odd } from "./odd.mjs";
import { leaf } from "./undeclared.js";
import j from "./data.json" with { type: "json" };
const s = `
import nope from "nope";
export { nope };
${x}`;
console.log(s, j.k, typeof ex, typeof fs.readFileSync, x, C.x, y());
console.log(Object.keys(b).join(), b.slow, b.renamed, b.p, b.two.fast, b.default, b.Foo.name, "p" in b, "zz" in b);
inc();
console.log("live", b.n, b.reN);
try { b.p = 3; } catch (e) { console.log(e.name); }
console.log(odd, leaf, typeof require, typeof module, typeof __filename);
const tag = () => String.raw`a\n${1}`;
console.log(tag(), tag.toString());
console.log(typeof this, import.meta.url.endsWith("graph.mjs"), import.meta.dirname.length > 0);
const again = await import("./slow.mjs");
console.log(again.slow, again === await import("./slow.mjs"), b.two === await import("./fast.mjs"));
for await (const q of (async function* () { yield 1; yield x; })()) console.log("q", q);
{ let x = 5; console.log({ x }.x); }
let i = 0;
setTimeout(() => console.log("timer", i), 1);
i = await new Promise((r) => setTimeout(() => r(9), 20));
process.on("exit", (c) => console.log("exit", c, i));
