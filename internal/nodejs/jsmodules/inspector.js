// inspector: the names a program requires, without a debugger behind them.
//
// kuhl is a program, not a runtime you attach V8's inspector to - goja is not V8
// and there is no debug agent. So the module exists (a require must not fail
// while a library loads) and every call that would start a session says so
// instead of pretending to work.
"use strict";

function Session() {
  this.connected = false;
}

Session.prototype.connect = function () {
  throw new Error("inspector.Session.connect is not available: kuhl runs on goja, which has no V8 inspector");
};

Session.prototype.connectToMainThread = function () {
  throw new Error("inspector.Session.connectToMainThread is not available: kuhl runs on goja, which has no V8 inspector");
};

Session.prototype.post = function (method, params, callback) {
  var cb = typeof params === "function" ? params : callback;
  var err = new Error("inspector.Session.post is not available: kuhl has no debugger (" + method + ")");
  if (typeof cb === "function") {
    cb(err);
    return;
  }
  if (typeof params === "function") params(err);
};

Session.prototype.disconnect = function () {
  this.connected = false;
};

module.exports = {
  Session: Session,
  open: function () {
    throw new Error("inspector.open is not available: kuhl has no debugger");
  },
  close: function () {},
  url: function () {
    return undefined;
  },
  waitForDebugger: function () {},
  console: {
    log: function () {},
    error: function () {},
  },
};
