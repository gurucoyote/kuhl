// nextTick callbacks queued in one turn run together, ahead of promise
// callbacks queued after the first of them, and with their arguments.
const out = [];
process.nextTick(() => out.push("a"));
Promise.resolve().then(() => out.push("b"));
process.nextTick((x, y) => {
  out.push("c" + x + y);
  process.nextTick(() => out.push("d"));
}, 1, 2);
setTimeout(() => console.log(out.join(" ")), 1);
