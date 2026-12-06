const timers = require("timers");

timers.setTimeout(function () {
  console.log("timer fired", typeof timers.clearTimeout, typeof timers.setImmediate);
}, 0);
