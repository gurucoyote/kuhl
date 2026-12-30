// The entry: an ES module with top-level await, a static import of a TLA
// module, a live binding check and an awaited dynamic import.
import cfg, { ready, counter, bump } from "./config.mjs";

console.log("start");
console.log("ready", ready);
console.log("config", cfg.ready);
console.log("counter", counter);
bump();
console.log("counter after", counter);

const dyn = await import("./dynamic.mjs");
console.log("dynamic", dyn.default);
