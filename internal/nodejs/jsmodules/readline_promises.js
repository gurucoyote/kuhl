// node:readline/promises - readline with question() as a promise. It sits on
// the plain readline interface, so the line splitting and the stream handling
// stay in one place.
//
// Written here from node v24's observable behaviour: question() writes the
// query, resolves with the next line, and the iterator hands out lines.
"use strict";

var readline = require("readline");

function createInterface(options) {
  options = options || {};
  var output = options.output || process.stdout;
  var base = readline.createInterface(options);
  var lines = [];
  var waiters = [];
  var closed = false;

  base.on("line", function (line) {
    if (waiters.length > 0) {
      waiters.shift().resolve({ value: line, done: false });
    } else {
      lines.push(line);
    }
  });

  base.on("close", function () {
    closed = true;
    while (waiters.length > 0) {
      waiters.shift().resolve({ value: undefined, done: true });
    }
  });

  function iface() {}

  iface.prototype.question = function (query, opts) {
    void opts;
    if (query !== undefined && query !== null && query !== "") {
      output.write(String(query));
    }
    if (lines.length > 0) {
      return Promise.resolve(lines.shift());
    }
    if (closed) {
      return Promise.resolve(null);
    }
    var self = this;
    return new Promise(function (resolve, reject) {
      waiters.push({
        resolve: function (row) {
          if (row.done) {
            resolve(null);
            return;
          }
          resolve(row.value);
        },
        reject: reject,
        self: self,
      });
    });
  };

  iface.prototype.close = function () {
    closed = true;
    base.close();
  };

  iface.prototype.pause = function () {
    if (typeof base.pause === "function") base.pause();
    return this;
  };

  iface.prototype.resume = function () {
    if (typeof base.resume === "function") base.resume();
    return this;
  };

  iface.prototype[Symbol.asyncIterator] = function () {
    var self = this;
    return {
      next: function () {
        if (lines.length > 0) {
          return Promise.resolve({ value: lines.shift(), done: false });
        }
        if (closed) {
          return Promise.resolve({ value: undefined, done: true });
        }
        return new Promise(function (resolve) {
          waiters.push({
            resolve: function (row) {
              resolve(row);
            },
            reject: function () {},
            self: self,
          });
        });
      },
      return: function () {
        self.close();
        return Promise.resolve({ value: undefined, done: true });
      },
    };
  };

  var api = Object.create(iface.prototype);
  api.terminal = Boolean(options.terminal);
  return api;
}

module.exports = {
  Interface: function Interface() {},
  createInterface: createInterface,
  Readline: readline,
};
