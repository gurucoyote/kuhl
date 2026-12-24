// process.on("uncaughtException") takes what would end the run: a top-level
// throw, a timer, an unhandled rejection (origin "unhandledRejection") and a
// throwing EventTarget listener (the other listeners still run). Plus once,
// emit, off with listener identity, listenerCount and listeners.
const seen = [];
process.on("uncaughtException", (e, origin) => { seen.push(origin + ":" + e.message); });
setTimeout(() => { throw new Error("timer"); }, 1);
Promise.reject(new Error("rejected"));
const t = new EventTarget();
t.addEventListener("x", () => { throw new Error("listener"); });
t.addEventListener("x", () => seen.push("second listener ran"));
t.dispatchEvent(new Event("x"));
function once() { seen.push("once"); }
process.once("custom", once);
console.log("emit", process.emit("custom"), process.emit("custom"), process.listenerCount("custom"));
const f = () => {}; process.on("y", f); process.on("y", () => {}); process.off("y", f);
console.log("after off", process.listenerCount("y"), process.listeners("y").length);
setTimeout(() => { console.log(seen.sort().join(" | ")); process.exitCode = 0; }, 30);
throw new Error("top");
