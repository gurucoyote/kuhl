// diagnostics_channel: named channels and tracing channels, in JS.
//
// The point of the module is the seam, not the transport: a library publishes
// and a tracer subscribes when it wants to. No subscriber means the publish is
// a no-op, which is what `hasSubscribers` reports. router 2.x (express 5) asks
// for a TracingChannel on "express.router.request" at load time.
"use strict";

const channels = Object.create(null);

function Channel(name) {
  this.name = name;
  this._subscribers = [];
}

Object.defineProperty(Channel.prototype, "hasSubscribers", {
  get: function () {
    return this._subscribers.length > 0;
  },
});

Channel.prototype.subscribe = function (fn) {
  if (typeof fn !== "function") {
    throw new TypeError("The subscriber must be a function");
  }
  if (this._subscribers.indexOf(fn) === -1) this._subscribers.push(fn);
  return this;
};

Channel.prototype.unsubscribe = function (fn) {
  const i = this._subscribers.indexOf(fn);
  if (i !== -1) this._subscribers.splice(i, 1);
  return this;
};

Channel.prototype.publish = function (message) {
  // Copy, so a subscriber that unsubscribes another cannot skip one.
  const list = this._subscribers.slice();
  for (let i = 0; i < list.length; i++) {
    try {
      list[i](message);
    } catch (e) {
      // Node reports this through 'uncaughtException'; here it would end the
      // script, and a broken tracer must not break the traced code.
      if (typeof process !== "undefined" && process.emit) {
        process.emit("warning", e);
      }
    }
  }
  return list.length > 0;
};

function channel(name) {
  if (typeof name !== "string") {
    throw new TypeError("The channel name must be a string");
  }
  if (!channels[name]) channels[name] = new Channel(name);
  return channels[name];
}

// tracingChannel groups five channels under one name: start, end, asyncStart,
// asyncEnd, error - the shape OpenTelemetry and router expect.
function tracingChannel(name) {
  if (typeof name !== "string") {
    throw new TypeError("The channel name must be a string");
  }
  return {
    name: name,
    start: channel(name + ":start"),
    end: channel(name + ":end"),
    asyncStart: channel(name + ":asyncStart"),
    asyncEnd: channel(name + ":asyncEnd"),
    error: channel(name + ":error"),
    traceSync: function (fn, context, thisArg) {
      // Node's signature: traceSync(fn[, context[, thisArg[, ...args]]]).
      // The third argument is `this`, not the first function argument.
      const args = Array.prototype.slice.call(arguments, 3);
      const self = thisArg === undefined || thisArg === null ? context : thisArg;
      if (!this.start.hasSubscribers && !this.end.hasSubscribers) {
        return fn.apply(self, args);
      }
      context = context || {};
      this.start.publish(context);
      try {
        const result = fn.apply(self, args);
        this.end.publish(context);
        return result;
      } catch (e) {
        this.error.publish(Object.assign(context, { error: e }));
        throw e;
      }
    },
    tracePromise: function (fn, context, thisArg) {
      const args = Array.prototype.slice.call(arguments, 3);
      const self = thisArg === undefined || thisArg === null ? context : thisArg;
      const channel = this;
      if (!this.start.hasSubscribers && !this.end.hasSubscribers) {
        return fn.apply(self, args);
      }
      context = context || {};
      this.start.publish(context);
      const p = fn.apply(self, args);
      if (p && typeof p.then === "function") {
        return p.then(function (v) {
          channel.end.publish(context);
          return v;
        }, function (e) {
          channel.error.publish(Object.assign(context, { error: e }));
          throw e;
        });
      }
      this.end.publish(context);
      return p;
    },
    traceCallback: function (fn, context, thisArg) {
      const args = Array.prototype.slice.call(arguments, 3);
      const self = thisArg === undefined || thisArg === null ? context : thisArg;
      const channel = this;
      if (!this.start.hasSubscribers && !this.end.hasSubscribers) {
        return fn.apply(self, args);
      }
      context = context || {};
      this.start.publish(context);
      args.push(function (err) {
        if (err) channel.error.publish(Object.assign(context, { error: err }));
        channel.end.publish(context);
      });
      return fn.apply(self, args);
    },
  };
}

module.exports = {
  channel: channel,
  tracingChannel: tracingChannel,
  hasSubscribers: false,
  Channel: Channel,
};
