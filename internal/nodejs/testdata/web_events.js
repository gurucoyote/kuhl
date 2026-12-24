"use strict";

// EventTarget: duplicate listeners, once, stopImmediatePropagation, handleEvent.

const t = new EventTarget();
let calls = 0;
function f() {
  calls++;
}
t.addEventListener("x", f);
t.addEventListener("x", f);
t.dispatchEvent(new Event("x"));
console.log("dedup=" + calls);

let onceCalls = 0;
function g() {
  onceCalls++;
}
t.addEventListener("y", g, { once: true });
t.dispatchEvent(new Event("y"));
t.dispatchEvent(new Event("y"));
console.log("once=" + onceCalls);

let removedCalls = 0;
function h() {
  removedCalls++;
}
t.addEventListener("q", h, { once: true });
t.removeEventListener("q", h);
t.dispatchEvent(new Event("q"));
console.log("removed=" + removedCalls);

const order = [];
const t2 = new EventTarget();
t2.addEventListener("z", function () {
  order.push("a");
});
t2.addEventListener("z", function (e) {
  order.push("b");
  e.stopImmediatePropagation();
});
t2.addEventListener("z", function () {
  order.push("c");
});
t2.dispatchEvent(new Event("z"));
console.log("stop=" + order.join(""));

let objCalls = 0;
const obj = {
  handleEvent: function () {
    objCalls++;
  },
};
t2.addEventListener("obj", obj);
t2.addEventListener("obj", obj);
t2.dispatchEvent(new Event("obj"));
console.log("obj=" + objCalls);

// capture is part of a listener's identity: the same function once with and
// once without capture is two listeners, and removal names the capture flag.
const t3 = new EventTarget();
let capCalls = 0;
function cap() {
  capCalls++;
}
t3.addEventListener("c", cap, { capture: true });
t3.addEventListener("c", cap);
t3.addEventListener("c", cap, true);
t3.dispatchEvent(new Event("c"));
t3.removeEventListener("c", cap, { capture: true });
t3.dispatchEvent(new Event("c"));
console.log("capture=" + capCalls);

// signal: an aborted signal adds nothing, aborting removes the listener.
let sigCalls = 0;
const ac = new AbortController();
t3.addEventListener("s", () => sigCalls++, { signal: ac.signal });
t3.dispatchEvent(new Event("s"));
ac.abort();
t3.dispatchEvent(new Event("s"));
t3.addEventListener("s", () => sigCalls++, { signal: ac.signal });
t3.dispatchEvent(new Event("s"));
console.log("signal=" + sigCalls);

console.log("private=" + JSON.stringify(Object.keys(new Event("k")).filter((k) => k.startsWith("_"))));
