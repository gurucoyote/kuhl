export * from "./slow.mjs";
export * from "./plain.mjs";
export * as two from "./fast.mjs";
export { slow as renamed, default as Foo } from "./slow.mjs";
import { n } from "./plain.mjs";
export { n as reN };
console.log("barrel");
