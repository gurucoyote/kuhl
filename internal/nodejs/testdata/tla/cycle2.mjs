import { v, h } from "./cycle1.mjs";
import "./cycle3.mjs";
try { v; console.log("no TDZ", v); } catch (e) { console.log(e.name); }
await 0;
export const f = () => v;
export const late = () => h();
console.log("cycle2", h());
