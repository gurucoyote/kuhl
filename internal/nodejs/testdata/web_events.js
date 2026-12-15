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
