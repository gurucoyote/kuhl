// node:timers/promises - the same timers as promises. A thin wrapper over the
// globals, so there is only one clock in the process; the only new part is the
// abort handling, which node answers with an AbortError carrying ABORT_ERR.
//
// Written here from node v24's observable behaviour.
"use strict";

function abortError(reason) {
  var err = new Error("The operation was aborted");
  err.name = "AbortError";
  err.code = "ABORT_ERR";
  if (reason !== undefined) {
    err.cause = reason;
  }
  return err;
}

function checkSignal(signal) {
  if (signal && signal.aborted) {
    return abortError(signal.reason);
  }
  return null;
}

function timeout(ms, value, options) {
  options = options || {};
  var signal = options.signal;
  if (ms === undefined) {
    ms = 1;
  }
  return new Promise(function (resolve, reject) {
    var early = checkSignal(signal);
    if (early) {
      reject(early);
      return;
    }
    var timer = setTimeout(function () {
      if (signal && onAbort) {
        signal.removeEventListener("abort", onAbort);
      }
      resolve(value);
    }, ms);
    var onAbort = null;
    if (signal && typeof signal.addEventListener === "function") {
      onAbort = function () {
        clearTimeout(timer);
        reject(abortError(signal.reason));
      };
      signal.addEventListener("abort", onAbort);
    }
  });
}

function immediate(value, options) {
  options = options || {};
  var signal = options.signal;
  return new Promise(function (resolve, reject) {
    var early = checkSignal(signal);
    if (early) {
      reject(early);
      return;
    }
    var handle = setImmediate(function () {
      resolve(value);
    });
    if (signal && typeof signal.addEventListener === "function") {
      signal.addEventListener("abort", function () {
        clearImmediate(handle);
        reject(abortError(signal.reason));
      });
    }
  });
}

// interval is an async iterator: each round hands out the value, and return()
// clears the timer, so leaving the loop with break does not keep the process
// alive. That finally is the whole point of this module.
function interval(ms, value, options) {
  options = options || {};
  if (ms === undefined) {
    ms = 1;
  }
  return {
    next: function () {
      if (options.signal && options.signal.aborted) {
        return Promise.reject(abortError(options.signal.reason));
      }
      return new Promise(function (resolve, reject) {
        var timer = setTimeout(function () {
          if (onAbort && options.signal) {
            options.signal.removeEventListener("abort", onAbort);
          }
          resolve({ value: value, done: false });
        }, ms);
        var onAbort = null;
        if (options.signal && typeof options.signal.addEventListener === "function") {
          onAbort = function () {
            clearTimeout(timer);
            reject(abortError(options.signal.reason));
          };
          options.signal.addEventListener("abort", onAbort);
        }
      });
    },
    return: function () {
      return Promise.resolve({ value: undefined, done: true });
    },
    throw: function (err) {
      return Promise.reject(err);
    },
    [Symbol.asyncIterator]: function () {
      return this;
    },
  };
}

var scheduler = {
  wait: function (ms, options) {
    return timeout(ms, undefined, options);
  },
  yield: function () {
    return immediate(undefined);
  },
};

module.exports = {
  setTimeout: timeout,
  setImmediate: immediate,
  setInterval: interval,
  scheduler: scheduler,
};
