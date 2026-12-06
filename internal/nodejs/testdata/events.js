const EventEmitter = require("events");

const e = new EventEmitter();
const seen = [];
e.on("x", function (v) { seen.push("on:" + v); });
e.once("x", function (v) { seen.push("once:" + v); });
e.emit("x", 1);
e.emit("x", 2);
console.log(seen.join(","));
console.log(e.listenerCount("x"), e.eventNames().join(","));

// extend with a plain constructor, the way old libraries do
function Box() {
  EventEmitter.call(this);
}
Box.prototype = Object.create(EventEmitter.prototype);
const box = new Box();
let got = "";
box.on("data", function (d) { got += d; });
box.emit("data", "a");
box.emit("data", "b");
console.log("box:" + got);

// error without a listener must throw
try {
  new EventEmitter().emit("error", new Error("boom"));
  console.log("no throw");
} catch (err) {
  console.log("threw:" + err.message);
}
