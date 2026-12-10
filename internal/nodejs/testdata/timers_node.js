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
setTimeout(() => console.log("order", order.join(",")), 30);

const cleared = setTimeout(() => console.log("cleared: must not fire"), 5);
clearTimeout(+cleared);

let n = 0;
const iv = setInterval(() => {
  if (++n === 3) {
    clearInterval(iv);
    console.log("interval ran", n);
  }
}, 2);

const im = setImmediate((a, b) => console.log("immediate", a, b), "x", "y");
console.log(im.hasRef());

let refreshed = 0;
const r = setTimeout(() => {
  refreshed++;
  if (refreshed === 1) r.refresh();
  else console.log("refreshed", refreshed);
}, 5);

setTimeout(() => {
  console.log("throwing");
  throw new Error("from a timer");
}, 60);
setTimeout(() => console.log("not reached"), 200);
