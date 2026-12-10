// node:dns/promises - dns as promises, plus a Resolver whose server list is
// its own. The callbacks live in dns.js; this file only changes the shape and
// keeps the resolver instances apart.
//
// Written here from node v24's observable behaviour.
"use strict";

var dns = require("dns");

function promisify(fn) {
  return function () {
    var args = Array.prototype.slice.call(arguments);
    return new Promise(function (resolve, reject) {
      fn.apply(null, args.concat([function (err, value) {
        if (err) reject(err);
        else resolve(value);
      }]));
    });
  };
}

// The record types Go's resolver can answer. The others have a name here, the
// way node has one, but refuse with a clear message instead of a wrong record.
var clientResolve = function (hostname, rrtype, servers, options) {
  if (options && options.ttl) {
    return Promise.reject(new Error("dns.resolve" + rrtype + ": options.ttl is not supported in kuhl"));
  }
  return new Promise(function (resolve, reject) {
    dns.__resolveOn(hostname, rrtype, servers, function (err, records) {
      if (err) reject(err);
      else resolve(records);
    });
  });
};

var resultOrder = "verbatim";

function orderList(list) {
  if (!Array.isArray(list) || resultOrder === "verbatim") return list;
  var v4 = list.filter(function (e) { return e.family === 4; });
  var v6 = list.filter(function (e) { return e.family === 6; });
  var others = list.filter(function (e) { return e.family !== 4 && e.family !== 6; });
  return resultOrder === "ipv4first" ? v4.concat(v6, others) : v6.concat(v4, others);
}

function lookup(hostname, options) {
  options = options || {};
  return new Promise(function (resolve, reject) {
    dns.lookup(hostname, options, function (err, address, family) {
      if (err) return reject(err);
      if (options.all) resolve(orderList(address));
      else resolve({ address: address, family: family });
    });
  });
}

function lookupService(address, port) {
  return new Promise(function (resolve, reject) {
    dns.lookupService(address, port, function (err, hostname, service) {
      if (err) return reject(err);
      resolve({ hostname: hostname, service: service });
    });
  });
}

function reverse(ip) {
  return new Promise(function (resolve, reject) {
    dns.reverse(ip, function (err, names) {
      if (err) return reject(err);
      resolve(names);
    });
  });
}

// Resolver: an instance with its own server list. setServers on it must not
// touch the module-level servers, which is the whole reason the class exists.
function Resolver() {
  this.__servers = dns.getServers();
}

Resolver.prototype.getServers = function () {
  return this.__servers.slice();
};

Resolver.prototype.setServers = function (servers) {
  if (!Array.isArray(servers) || servers.length === 0) {
    throw new TypeError("Resolver.setServers needs a non-empty array of addresses");
  }
  this.__servers = servers.map(String);
};

var recordMethods = {
  resolve4: "A",
  resolve6: "AAAA",
  resolveAny: "ANY",
  resolveCaa: "CAA",
  resolveCname: "CNAME",
  resolveMx: "MX",
  resolveNaptr: "NAPTR",
  resolveNs: "NS",
  resolvePtr: "PTR",
  resolveSoa: "SOA",
  resolveSrv: "SRV",
  resolveTlsa: "TLSA",
  resolveTxt: "TXT",
};

Object.keys(recordMethods).forEach(function (name) {
  Resolver.prototype[name] = function (hostname, options) {
    return clientResolve(hostname, recordMethods[name], this.__servers, options);
  };
});

Resolver.prototype.resolve = function (hostname, rrtype, options) {
  if (typeof rrtype === "object" && rrtype !== null) {
    options = rrtype;
    rrtype = "A";
  }
  return clientResolve(hostname, String(rrtype || "A").toUpperCase(), this.__servers, options);
};

Resolver.prototype.reverse = function (ip) {
  var servers = this.__servers;
  return new Promise(function (resolve, reject) {
    dns.__reverseOn(ip, servers, function (err, names) {
      if (err) reject(err);
      else resolve(names);
    });
  });
};

var module_ = {
  lookup: lookup,
  lookupService: lookupService,
  resolve: function (hostname, rrtype, options) {
    if (typeof rrtype === "object" && rrtype !== null) {
      options = rrtype;
      rrtype = "A";
    }
    return clientResolve(hostname, String(rrtype || "A").toUpperCase(), null, options);
  },
  reverse: reverse,
  Resolver: Resolver,
  getServers: function () { return dns.getServers(); },
  setServers: function (servers) { return dns.setServers(servers); },
  setDefaultResultOrder: function (order) {
    if (order !== "ipv4first" && order !== "ipv6first" && order !== "verbatim") {
      throw new TypeError("setDefaultResultOrder: unknown order: " + order);
    }
    resultOrder = order;
  },
  getDefaultResultOrder: function () { return resultOrder; },
};

Object.keys(recordMethods).forEach(function (name) {
  module_[name] = function (hostname, options) {
    return clientResolve(hostname, recordMethods[name], null, options);
  };
});

// node exports the error codes here too; scripts compare err.code against them.
var codes = {
  NOTFOUND: "ENOTFOUND", NODATA: "ENODATA", REFUSED: "EREFUSED", TIMEOUT: "ETIMEOUT",
  EOF: "EOF", FILE: "EFILE", FORMERR: "EFORMERR", CONNREFUSED: "ECONNREFUSED",
  SERVFAIL: "ESERVFAIL", CANCELLED: "ECANCELLED", BADQUERY: "EBADQUERY",
  BADNAME: "EBADNAME", NOMEM: "ENOMEM", NONAME: "ENONAME", NOTIMP: "ENOTIMP",
  NOTINITIALIZED: "ENOTINITIALIZED", DESTRUCTION: "EDESTRUCTION",
  BADFAMILY: "EBADFAMILY", BADHINTS: "EBADHINTS", BADFLAGS: "EBADFLAGS",
  BADRESP: "EBADRESP", BADSTR: "EBADSTR", LOADIPHLPAPI: "ELOADIPHLPAPI",
  ADDRGETNETWORKPARAMS: "EADDRGETNETWORKPARAMS",
};
Object.keys(codes).forEach(function (name) {
  module_[name] = codes[name];
});

module.exports = module_;
