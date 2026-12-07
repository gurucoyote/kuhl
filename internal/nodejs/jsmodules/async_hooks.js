// async_hooks: AsyncLocalStorage, as far as a run can have it.
//
// Playwright's zones keep a store per async context. goja has no notion of an
// async context - the loop runs jobs one after another - so this store follows
// the synchronous nesting: run() sets it, the callback sees it, and it is
// restored afterwards. A value read after an await sees whatever the store is at
// that moment, not what it was when the chain started.
//
// That is a real difference from Node and it is written down here instead of
// being papered over: a zone in kuhl is right for straight-line code and may be
// wrong across a promise chain.
"use strict";

var stack = [];
var current;

function AsyncLocalStorage() {
  this._stack = [];
}

AsyncLocalStorage.prototype.run = function (store, callback) {
  this._stack.push(store);
  try {
    return callback();
  } finally {
    this._stack.pop();
  }
};

AsyncLocalStorage.prototype.getStore = function () {
  if (this._stack.length === 0) return undefined;
  return this._stack[this._stack.length - 1];
};

AsyncLocalStorage.prototype.enterWith = function (store) {
  this._stack.push(store);
};

AsyncLocalStorage.prototype.exit = function (callback) {
  var saved = this._stack.slice();
  this._stack = [];
  try {
    return callback();
  } finally {
    this._stack = saved;
  }
};

AsyncLocalStorage.prototype.disable = function () {
  this._stack = [];
};

function AsyncResource(type, options) {
  this.type = type || "AsyncResource";
  this._options = options || {};
}
AsyncResource.prototype.runInAsyncScope = function (fn, thisArg) {
  var args = Array.prototype.slice.call(arguments, 2);
  return fn.apply(thisArg, args);
};
AsyncResource.prototype.emitDestroy = function () {
  return this;
};

module.exports = {
  AsyncLocalStorage: AsyncLocalStorage,
  AsyncResource: AsyncResource,
  createHook: function () {
    return {
      enable: function () {
        return this;
      },
      disable: function () {
        return this;
      },
    };
  },
  executionAsyncId: function () {
    return 1;
  },
  triggerAsyncId: function () {
    return 1;
  },
  executionAsyncResource: function () {
    return {};
  },
  constants: { NONE: 0 },
};
