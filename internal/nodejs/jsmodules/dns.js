// dns: real lookups through Go's resolver (globalThis.__kuhlDns).
//
// The signatures are node's: lookup answers (err, address, family) or with
// {all: true} (err, [{address, family}]), resolve answers records, reverse
// names. Errors carry code, errno and syscall, because libraries check
// err.code === "ENOTFOUND" and not the text.
"use strict";

var bridge = typeof __kuhlDns !== "undefined" ? __kuhlDns : null;

function noBridge(what) {
  return new Error("dns." + what + " is not available in kuhl: no resolver");
}

function lookup(hostname, options, callback) {
  var cb = typeof options === "function" ? options : callback;
  var opts = options && typeof options === "object" ? options : {};
  if (typeof cb !== "function") throw new TypeError("dns.lookup requires a callback");
  if (!bridge) {
    process.nextTick(function () {
      cb(noBridge("lookup"));
    });
    return;
  }
  var family = Number(opts.family || 0) || 0;
  var all = opts.all === true;
  bridge.lookup(String(hostname), family, all, function (err, result) {
    if (err) {
      cb(err);
      return;
    }
    if (all) {
      cb(null, result);
    } else {
      cb(null, result[0], result[1]);
    }
  });
}

function resolve(hostname, rrtype, callback) {
  if (typeof rrtype === "function") {
    callback = rrtype;
    rrtype = "A";
  }
  if (typeof callback !== "function") throw new TypeError("dns.resolve requires a callback");
  if (!bridge) return callback(noBridge("resolve"));
  bridge.resolve(String(hostname), String(rrtype || "A"), null, callback);
}

function resolverFor(type) {
  return function (hostname, callback) {
    resolve(hostname, type, callback);
  };
}

function reverse(ip, callback) {
  if (typeof callback !== "function") throw new TypeError("dns.reverse requires a callback");
  if (!bridge) return callback(noBridge("reverse"));
  bridge.reverse(String(ip), null, callback);
}

// lookupService answers (err, hostname, service); the service name comes from
// /etc/services, the number when the port is not listed.
function lookupService(address, port, callback) {
  var cb = typeof port === "function" ? port : callback;
  var p = typeof port === "function" ? 0 : Number(port);
  if (typeof cb !== "function") throw new TypeError("dns.lookupService requires a callback");
  if (!bridge) {
    process.nextTick(function () {
      cb(new Error("dns.lookupService is not available in kuhl: no resolver"));
    });
    return;
  }
  bridge.lookupService(String(address), p, function (err, pair) {
    if (err) {
      cb(err);
      return;
    }
    cb(null, pair[0], pair[1]);
  });
}

function promisify(fn) {
  return function () {
    var args = Array.prototype.slice.call(arguments);
    return new Promise(function (resolvePromise, rejectPromise) {
      args.push(function (err, value) {
        if (err) rejectPromise(err);
        else resolvePromise(value);
      });
      fn.apply(null, args);
    });
  };
}

// resolveOn is the internal form a Resolver instance uses: its own server
// list travels with the call, so two resolvers do not fight over one global.
function resolveOn(hostname, rrtype, servers, callback) {
  if (!bridge) return callback(noBridge("resolve"));
  bridge.resolve(String(hostname), String(rrtype || "A"), servers || null, callback);
}

function reverseOn(ip, servers, callback) {
  if (!bridge) return callback(noBridge("reverse"));
  bridge.reverse(String(ip), servers || null, callback);
}

module.exports = {
  lookup: lookup,
  resolve: resolve,
  resolve4: resolverFor("A"),
  resolve6: resolverFor("AAAA"),
  resolveCname: resolverFor("CNAME"),
  resolveMx: resolverFor("MX"),
  resolveNs: resolverFor("NS"),
  resolveTxt: resolverFor("TXT"),
  resolveSrv: resolverFor("SRV"),
  resolvePtr: resolverFor("PTR"),
  reverse: reverse,
  lookupService: lookupService,
  getServers: function () {
    return bridge ? bridge.servers() : [];
  },
  setServers: function (servers) {
    if (!Array.isArray(servers) || servers.length === 0) {
      throw new TypeError("dns.setServers needs a non-empty array of addresses");
    }
    bridge.setServers(servers);
  },
  __resolveOn: resolveOn,
  __reverseOn: reverseOn,
};

// dns.promises is node:dns/promises, the same object: packages compare them.
// A getter, not a value: dns/promises loads dns itself, and requiring it while
// dns is still loading would loop in the loader.
Object.defineProperty(module.exports, "promises", {
  enumerable: true,
  configurable: true,
  get: function () {
    return require("dns/promises");
  },
});
