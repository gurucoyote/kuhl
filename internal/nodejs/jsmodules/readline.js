// readline, as far as a run needs it: createInterface({input}) delivers lines
// and a close event. It sits on the streams child_process makes, so the lines a
// child writes arrive as they come, not when it ends.
//
// What is not here: the terminal editor (question, cursor keys, history). A
// script that wants to talk to a person is not what kuhl is for.
"use strict";

function Events() {
  this.__listeners = {};
}

Events.prototype.on = function (name, fn) {
  (this.__listeners[name] || (this.__listeners[name] = [])).push(fn);
  return this;
};

Events.prototype.once = function (name, fn) {
  var self = this;
  function wrapper() {
    self.off(name, wrapper);
    return fn.apply(self, arguments);
  }
  wrapper.__original = fn;
  return this.on(name, wrapper);
};

Events.prototype.off = function (name, fn) {
  var list = this.__listeners[name];
  if (!list) return this;
  for (var i = 0; i < list.length; i++) {
    if (list[i] === fn || list[i].__original === fn) {
      list.splice(i, 1);
      return this;
    }
  }
  return this;
};

Events.prototype.removeListener = Events.prototype.off;

Events.prototype.emit = function (name) {
  var args = Array.prototype.slice.call(arguments, 1);
  var list = (this.__listeners[name] || []).slice();
  for (var i = 0; i < list.length; i++) list[i].apply(this, args);
  return list.length > 0;
};

Events.prototype.listenerCount = function (name) {
  return (this.__listeners[name] || []).length;
};

// lines splits what arrives into complete lines. A \r before the \n belongs to
// the line break, not to the text: a file written on Windows must read like a
// file written on Unix.
function createInterface(options) {
  options = options || {};
  var input = options.input || process.stdin;
  var rl = new Events();
  var buffer = "";
  var ended = false;

  function emitLine(line) {
    rl.emit("line", line);
  }

  function takeLines(final) {
    var idx;
    while ((idx = buffer.indexOf("\n")) >= 0) {
      var line = buffer.slice(0, idx);
      buffer = buffer.slice(idx + 1);
      if (line.length > 0 && line.charCodeAt(line.length - 1) === 13) {
        line = line.slice(0, -1);
      }
      emitLine(line);
    }
    if (final && buffer.length > 0) {
      // The last piece without a line break is still a line. Dropping it is the
      // classic readline bug, and it loses the last record of a file.
      if (buffer.charCodeAt(buffer.length - 1) === 13) {
        buffer = buffer.slice(0, -1);
      }
      emitLine(buffer);
      buffer = "";
    }
  }

  if (input && typeof input.on === "function") {
    input.on("data", function (chunk) {
      buffer += typeof chunk === "string" ? chunk : chunk.toString("utf8");
      takeLines(false);
    });
    input.on("close", function () {
      if (ended) return;
      ended = true;
      takeLines(true);
      rl.emit("close");
    });
    input.on("end", function () {
      if (ended) return;
      ended = true;
      takeLines(true);
      rl.emit("close");
    });
  }

  rl.question = function () {
    throw new Error("readline.question is not available in kuhl: no terminal to answer");
  };
  rl.prompt = function () {};
  rl.setPrompt = function () {};
  rl.close = function () {
    if (ended) return;
    ended = true;
    if (input && typeof input.pause === "function") input.pause();
    rl.emit("close");
  };
  return rl;
}

function Interface(options) {
  return createInterface(options);
}

module.exports = { createInterface: createInterface, Interface: Interface, Events: Events };
