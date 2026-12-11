// Timer objects as node hands them out, clear* on anything, equal deadlines in
// creation order, unref'd timers that do not hold the run, a throw that fails it.
const t = setTimeout(() => console.log("unref'd: must not fire"), 10000);
console.log(typeof t.unref, typeof t.ref, typeof t.hasRef, typeof t.refresh);
console.log(t.unref() === t, t.hasRef());
clearTimeout(123);
clearTimeout(undefined);
clearInterval(null);
clearImmediate(undefined);

const order = [];
for (let i = 0; i < 10; i++) setTimeout(() => order.push(i), 1);

const cleared = setTimeout(() => console.log("cleared: must not fire"), 5);
clearTimeout(+cleared);

// The order of the lines below is decided by one callback, not by the clock:
// ten 1 ms timers, an interval that fires three times and a refreshed timer all
// finish long before the 100 ms mark, and what they produced is printed there.
// Printing as things happen compares timer granularity (Windows ticks in ~15 ms
// steps, Go in 1 ms) instead of behaviour.
const seen = {};
let n = 0;
const iv = setInterval(() => {
  if (++n === 3) {
    seen.interval = n;
    clearInterval(iv);
  }
}, 2);

const im = setImmediate((a, b) => console.log("immediate", a, b), "x", "y");
console.log(im.hasRef());

let refreshed = 0;
const r = setTimeout(() => {
  refreshed++;
  if (refreshed === 1) r.refresh();
  else seen.refreshed = refreshed;
}, 5);

setTimeout(() => {
  console.log("order", order.join(","));
  console.log("interval ran " + seen.interval);
  console.log("refreshed " + seen.refreshed);
}, 100);

setTimeout(() => {
  console.log("throwing");
  throw new Error("from a timer");
}, 150);
setTimeout(() => console.log("not reached"), 400);
