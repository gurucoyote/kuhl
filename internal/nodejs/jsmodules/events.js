'use strict';

// EventEmitter as libraries expect it: a constructor that can be extended,
// with the listener bookkeeping Node's events module has. Written in JS so
// `class X extends EventEmitter` keeps working inside goja.

function EventEmitter() {
  EventEmitter.init.call(this);
}

EventEmitter.init = function () {
  this._events = Object.create(null);
  this._maxListeners = undefined;
};

EventEmitter.defaultMaxListeners = 10;

function store(self) {
  if (!self._events || self._events === EventEmitter.prototype._events) {
    self._events = Object.create(null);
  }
  return self._events;
}

function addListener(self, name, fn, prepend, once) {
  if (typeof fn !== 'function') {
    var err = new TypeError('The "listener" argument must be of type function');
    err.code = 'ERR_INVALID_ARG_TYPE';
    throw err;
  }
  var ev = store(self);
  // The watchers are read before this listener is stored: for a 'newListener'
  // listener that is the same array it lands in, and Node does not announce the
  // first one to itself. The map holds arrays of entries, not functions, so the
  // call goes through the entry.
  var watchers = ev.newListener;
  var list = ev[name] || (ev[name] = []);
  var entry = { fn: fn, once: !!once };
  if (prepend) list.unshift(entry); else list.push(entry);
  if (watchers) {
    for (var i = 0; i < watchers.length; i++) {
      watchers[i].fn.call(self, name, fn);
    }
  }
  return self;
}

EventEmitter.prototype.setMaxListeners = function (n) {
  this._maxListeners = n;
  return this;
};

EventEmitter.prototype.getMaxListeners = function () {
  return this._maxListeners === undefined
    ? EventEmitter.defaultMaxListeners
    : this._maxListeners;
};

EventEmitter.prototype.on = function (name, fn) {
  return addListener(this, name, fn, false, false);
};

EventEmitter.prototype.addListener = EventEmitter.prototype.on;

EventEmitter.prototype.prependListener = function (name, fn) {
  return addListener(this, name, fn, true, false);
};

EventEmitter.prototype.once = function (name, fn) {
  return addListener(this, name, fn, false, true);
};

EventEmitter.prototype.prependOnceListener = function (name, fn) {
  return addListener(this, name, fn, true, true);
};

EventEmitter.prototype.emit = function (name) {
  var ev = this._events || {};
  var list = ev[name];
  var args = Array.prototype.slice.call(arguments, 1);
  if (!list || list.length === 0) {
    if (name === 'error') {
      var e = args[0];
      if (e instanceof Error) throw e;
      var wrapped = new Error('Unhandled error. (' + String(e) + ')');
      wrapped.code = 'ERR_UNHANDLED_ERROR';
      throw wrapped;
    }
    return false;
  }
  var copy = list.slice();
  for (var i = 0; i < copy.length; i++) {
    var entry = copy[i];
    if (entry.once) this.removeListener(name, entry.fn);
    entry.fn.apply(this, args);
  }
  return true;
};

EventEmitter.prototype.removeListener = function (name, fn) {
  var ev = this._events;
  if (!ev || !ev[name]) return this;
  ev[name] = ev[name].filter(function (entry) { return entry.fn !== fn; });
  if (ev[name].length === 0) delete ev[name];
  return this;
};

EventEmitter.prototype.off = EventEmitter.prototype.removeListener;

EventEmitter.prototype.removeAllListeners = function (name) {
  if (!this._events) return this;
  if (name === undefined) {
    this._events = Object.create(null);
  } else {
    delete this._events[name];
  }
  return this;
};

EventEmitter.prototype.listeners = function (name) {
  var ev = this._events;
  if (!ev || !ev[name]) return [];
  return ev[name].map(function (entry) { return entry.fn; });
};

EventEmitter.prototype.rawListeners = EventEmitter.prototype.listeners;

EventEmitter.prototype.listenerCount = function (name) {
  var ev = this._events;
  return ev && ev[name] ? ev[name].length : 0;
};

EventEmitter.prototype.eventNames = function () {
  return this._events ? Object.keys(this._events) : [];
};

// events.once(emitter, name) resolves on the next event of that name.
function once(emitter, name) {
  return new Promise(function (resolve, reject) {
    function done() {
      emitter.removeListener(name, done);
      emitter.removeListener('error', onError);
      resolve(Array.prototype.slice.call(arguments));
    }
    function onError(err) {
      emitter.removeListener(name, done);
      emitter.removeListener('error', onError);
      reject(err);
    }
    emitter.once(name, done);
    if (name !== 'error') emitter.once('error', onError);
  });
}

module.exports = EventEmitter;
module.exports.EventEmitter = EventEmitter;
module.exports.once = once;
module.exports.listenerCount = function (emitter, name) {
  return emitter.listenerCount(name);
};
