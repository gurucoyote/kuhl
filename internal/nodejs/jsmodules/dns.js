// dns: names, not answers.
"use strict";

function notAvailable(what) {
  return new Error("dns." + what + " is not available in kuhl: no resolver");
}

function lookup(hostname, options, callback) {
  var cb = typeof options === "function" ? options : callback;
  if (typeof cb === "function") {
    var err = notAvailable("lookup");
    // Node's callback form answers an error instead of throwing; a library that
    // waits for the callback must not wait forever.
    process.nextTick(function () {
      cb(err);
    });
    return;
  }
  throw notAvailable("lookup");
}

module.exports = {
  lookup: lookup,
  resolve: function () {
    throw notAvailable("resolve");
  },
  resolve4: function () {
    throw notAvailable("resolve4");
  },
  resolve6: function () {
    throw notAvailable("resolve6");
  },
  reverse: function () {
    throw notAvailable("reverse");
  },
  lookupService: function (address, port, callback) {
    var cb = typeof port === "function" ? port : callback;
    if (typeof cb === "function") {
      callback && callback(notAvailable("lookupService"));
      return;
    }
    throw notAvailable("lookupService");
  },
  getServers: function () {
    return [];
  },
  setServers: function () {},
  promises: {
    lookup: function () {
      return Promise.reject(notAvailable("promises.lookup"));
    },
    resolve: function () {
      return Promise.reject(notAvailable("promises.resolve"));
    },
  },
};
