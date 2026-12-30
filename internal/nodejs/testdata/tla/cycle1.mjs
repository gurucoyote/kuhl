import { f, late } from "./cycle2.mjs";
await 0;
export let v = 1;
export function h() { return "hoisted"; }
console.log("cycle1", f(), late());
