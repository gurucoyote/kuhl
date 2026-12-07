const EventEmitter = require("events");
const events = require("events");

// events.once(emitter, name) resolves with the arguments of the next event.
const waiter = new EventEmitter();
events.once(waiter, "ready").then(function (args) {
  console.log("once:" + args.join("+"));
});

// newListener fires before the listener is registered, so it names the event
// and the function that is about to be added.
const watcher = new EventEmitter();
watcher.on("newListener", function (name, fn) {
  console.log("newListener:" + name + ":" + typeof fn);
});
watcher.on("later", function () {});

setTimeout(function () {
  waiter.emit("ready", "a", "b");
}, 0);
