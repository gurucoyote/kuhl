console.log("before");
await import("./deadlock2.mjs");
console.log("never");
