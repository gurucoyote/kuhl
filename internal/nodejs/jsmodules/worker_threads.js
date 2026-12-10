// node:worker_threads, without threads. The module carries the names node
// lists and the parts that work in one thread (MessageChannel, MessagePort,
// isMainThread, threadId, environment data); anything that would start a real
// thread refuses with a message that says so.
//
// Written here from node v24's observable behaviour.
"use strict";

var G = globalThis;

function notAvailable(name) {
  var fn = function () {
    throw new Error("worker_threads." + name + " is not available in kuhl: there are no threads");
  };
  Object.defineProperty(fn, "name", { value: name });
  return fn;
}

var environmentData = new Map();

// A worker needs an absolute script path in node before anything else happens;
// that half is real here too. An absolute path would start a real thread in
// node, and that is where kuhl says no.
function Worker(filename, options) {
  var absolute = typeof filename === "string" &&
    (filename.charAt(0) === "/" || /^[A-Za-z]:[\\/]/.test(filename));
  if (!absolute) {
    var pathErr = new TypeError("The worker script or module filename must be an absolute path.");
    pathErr.code = "ERR_WORKER_PATH";
    throw pathErr;
  }
  throw new Error("worker_threads.Worker is not available in kuhl: there are no threads");
}

function BroadcastChannel(name) {
  this.name = String(name);
  this.onmessage = null;
  this._closed = false;
  this._listeners = [];
  var self = this;
  var registry = G.__kuhlBroadcastChannels || (G.__kuhlBroadcastChannels = new Map());
  var list = registry.get(this.name);
  if (!list) registry.set(this.name, (list = []));
  list.push(this);
  this._registry = list;
  this.postMessage = function (data) {
    if (self._closed) return;
    list.forEach(function (other) {
      if (other === self || other._closed) return;
      setTimeout(function () {
        var event = { data: data, type: "message", target: other };
        if (typeof other.onmessage === "function") other.onmessage(event);
        other._listeners.slice().forEach(function (fn) { fn(event); });
      }, 0);
    });
  };
  this.addEventListener = function (type, fn) {
    if (type === "message") self._listeners.push(fn);
  };
  this.removeEventListener = function (type, fn) {
    var i = self._listeners.indexOf(fn);
    if (i >= 0) self._listeners.splice(i, 1);
  };
  this.close = function () {
    self._closed = true;
    var i = self._registry.indexOf(self);
    if (i >= 0) self._registry.splice(i, 1);
  };
}
BroadcastChannel.prototype[Symbol.toStringTag] = "BroadcastChannel";

module.exports = {
  BroadcastChannel: BroadcastChannel,
  MessageChannel: G.MessageChannel,
  MessagePort: G.MessagePort,
  SHARE_ENV: Symbol("nodejs.worker_threads.SHARE_ENV"),
  Worker: Worker,

  getEnvironmentData: function (key) {
    return environmentData.get(key);
  },
  setEnvironmentData: function (key, value) {
    environmentData.set(key, value);
  },

  isInternalThread: false,
  isMainThread: true,
  isMarkedAsUntransferable: function () {
    return false;
  },
  locks: Object.create(null),
  markAsUncloneable: function () {},
  markAsUntransferable: function () {},
  moveMessagePortToContext: notAvailable("moveMessagePortToContext"),
  parentPort: null,
  postMessageToThread: function (threadId, value) {
    // node: "Cannot find the destination thread or listener" with this code;
    // there is no thread here to find.
    var e = new Error("Cannot find the destination thread or listener");
    e.code = "ERR_WORKER_MESSAGING_FAILED";
    throw e;
  },
  receiveMessageOnPort: function () {
    return undefined;
  },
  resourceLimits: {},
  threadId: 0,
  threadName: "MainThread",
  workerData: null,
};
