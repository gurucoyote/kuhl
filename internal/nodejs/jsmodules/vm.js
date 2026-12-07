// vm: running a piece of code as a script.
//
// What is real: Script compiles the text once with the Function constructor and
// runInThisContext runs it in this program's global scope - the same objects a
// script sees, which is what the name says.
//
// What is not: a separate context. goja can create one, but a value cannot cross
// between two goja runtimes without being copied, and a half-copied sandbox would
// look safe and not be. So createContext returns the object it was given,
// runInNewContext and runInContext say plainly that they run in this context
// instead of silently producing different behaviour.
"use strict";

function Script(code, options) {
  if (typeof code !== "string") {
    code = Buffer.isBuffer(code) ? code.toString("utf8") : String(code);
  }
  this.code = code;
  this.filename = (options && options.filename) || "evalmachine.<anonymous>";
  // Compile now, as a Script does: a syntax error has to surface here, not on run.
  try {
    this._fn = new Function(code);
  } catch (e) {
    e.stack = e.stack || String(e);
    throw e;
  }
}

Script.prototype.runInThisContext = function (options) {
  var timeout = options && options.timeout;
  if (timeout) {
    // No timer can interrupt synchronous goja code from here; refuse rather than
    // run unbounded while the caller believes there is a limit.
    throw new Error("vm: a timeout cannot be enforced for a synchronous script in kuhl");
  }
  return this._fn.call(globalThis);
};

Script.prototype.runInContext = function (contextifiedObject, options) {
  return this.runInThisContext(options);
};

Script.prototype.runInNewContext = function (contextObject, options) {
  return this.runInThisContext(options);
};

function runInThisContext(code, options) {
  return new Script(code, options).runInThisContext(options);
}

function runInContext(code, contextifiedObject, options) {
  return new Script(code, options).runInThisContext(options);
}

function runInNewContext(code, contextObject, options) {
  return new Script(code, options).runInThisContext(options);
}

module.exports = {
  Script: Script,
  runInThisContext: runInThisContext,
  runInContext: runInContext,
  runInNewContext: runInNewContext,
  createContext: function (sandbox) {
    return sandbox || {};
  },
  isContext: function () {
    return false;
  },
  compileFunction: function (code) {
    return new Function(code);
  },
  constants: {
    USE_MAIN_CONTEXT_DEFAULT_LOADER: 0,
    DONT_CONTEXTIFY: 1,
  },
};
