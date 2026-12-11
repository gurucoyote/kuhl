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

// The interval and the refresh timer print into one list that is sorted when
// both have finished. Their relative order is the platform's timer
// granularity (Windows ticks in ~15 ms steps, Go in 1 ms), so printing them
// as they happen compares clocks, not behaviour. What is checked stays: the
// interval fires three times, refresh restarts the timer, and a cleared
// interval stops.
const events = [];
let finished = 0;
function both() {
  if (++finished === 2) events.sort().forEach(function (l) { console.log(l); });
}

let n = 0;
const iv = setInterval(() => {
  if (++n === 3) {
    clearInterval(iv);
    events.push("interval ran " + n);
    both();
  }
}, 2);

const im = setImmediate((a, b) => console.log("immediate", a, b), "x", "y");
console.log(im.hasRef());

let refreshed = 0;
const r = setTimeout(() => {
  refreshed++;
  if (refreshed === 1) r.refresh();
  else { events.push("refreshed " + refreshed); both(); }
}, 5);

setTimeout(() => {
  console.log("throwing");
  throw new Error("from a timer");
}, 150);
setTimeout(() => console.log("not reached"), 400);
