// url: the legacy shapes next to the modern class.
//
// The URL class and URLSearchParams come from the runtime itself. On top of them
// sit the names that older libraries still call - url.parse, url.format,
// url.resolve, url.fileURLToPath, url.pathToFileURL - because playwright's
// httpRequest begins with url.parse and stops dead without it.
//
// parse answers in the old field names: protocol, host, hostname, port, auth,
// pathname, search, query, hash, path, href. What it does not do is the old
// leniency about malformed input: a string the URL parser rejects is parsed as a
// relative path instead, and that is what the fields then show.
"use strict";

var URL_ = globalThis.URL;
var URLSearchParams_ = globalThis.URLSearchParams;

function querystringParse(search) {
  var out = {};
  String(search).split("&").forEach(function (pair) {
    if (!pair) return;
    var i = pair.indexOf("=");
    var k = i < 0 ? pair : pair.slice(0, i);
    var v = i < 0 ? "" : pair.slice(i + 1);
    try {
      k = decodeURIComponent(k.replace(/\+/g, " "));
      v = decodeURIComponent(v.replace(/\+/g, " "));
    } catch (e) {
      // A broken escape stays as it was written.
    }
    if (Object.prototype.hasOwnProperty.call(out, k)) {
      if (!Array.isArray(out[k])) out[k] = [out[k]];
      out[k].push(v);
    } else {
      out[k] = v;
    }
  });
  return out;
}

function parse(input, parseQueryString, slashesDenoteHost) {
  var s = String(input).trim();
  var out = {
    href: s,
    protocol: null,
    slashes: null,
    auth: null,
    host: null,
    port: null,
    hostname: null,
    hash: null,
    search: null,
    query: null,
    pathname: null,
    path: null,
  };
  var rest = s;
  if (slashesDenoteHost && rest.indexOf("//") !== 0 && rest.indexOf("://") < 0) {
    rest = "//" + rest;
  }
  var u;
  try {
    u = new URL_(rest);
  } catch (e) {
    // Relative: everything after a scheme or host does not apply, but the path,
    // the query and the fragment still can be named.
    var q = rest.indexOf("?");
    var h = rest.indexOf("#");
    var ends = [q, h].filter(function (i) { return i >= 0; });
    var pathEnd = ends.length ? Math.min.apply(null, ends) : rest.length;
    out.pathname = rest.slice(0, pathEnd);
    out.path = rest.slice(0, h >= 0 ? h : rest.length);
    if (q >= 0) {
      out.search = rest.slice(q, h >= 0 ? h : rest.length);
      out.query = out.search.slice(1);
    }
    if (h >= 0) out.hash = rest.slice(h);
    if (parseQueryString && out.query !== null) out.query = querystringParse(out.query);
    return out;
  }
  out.protocol = u.protocol;
  out.slashes = rest.indexOf("//") >= 0;
  out.host = u.host;
  // The legacy parser drops the brackets of an IPv6 literal; host keeps them.
  out.hostname = u.hostname.charAt(0) === "[" ? u.hostname.slice(1, -1) : u.hostname;
  out.port = u.port === "" ? null : u.port;
  out.auth = u.username ? u.username + (u.password ? ":" + u.password : "") : null;
  out.hash = u.hash === "" ? null : u.hash;
  out.search = u.search === "" ? null : u.search;
  out.pathname = u.pathname;
  out.path = u.pathname + u.search;
  out.query = u.search === "" ? null : u.search.slice(1);
  if (parseQueryString && out.query !== null) out.query = querystringParse(out.query);
  return out;
}

function format(obj) {
  if (typeof obj === "string") return obj;
  if (!obj || typeof obj !== "object") return "";
  var auth = obj.auth ? obj.auth + "@" : "";
  var host = obj.host || (obj.hostname ? obj.hostname + (obj.port ? ":" + obj.port : "") : "");
  var path = obj.path || ((obj.pathname || "") + (obj.search || ""));
  var protocol = obj.protocol || "";
  var slashes = obj.slashes;
  if (slashes === undefined || slashes === null) slashes = protocol !== "";
  return (protocol ? protocol + (slashes ? "//" : "") : "") + auth + host + path + (obj.hash || "");
}

function resolve(from, to) {
  try {
    return new URL_(String(to), new URL_(String(from), "file:///")).href;
  } catch (e) {
    return format(parse(String(to)));
  }
}

function fileURLToPath(value) {
  var u = value instanceof URL_ ? value : new URL_(String(value));
  if (u.protocol !== "file:") {
    throw new TypeError('The URL must be of scheme file, got "' + u.protocol + '"');
  }
  var p = decodeURIComponent(u.pathname);
  if (/^\/[A-Za-z]:\//.test(p)) p = p.slice(1);
  return p;
}

function pathToFileURL(path) {
  var p = String(path).replace(/\\/g, "/");
  if (p.charAt(0) !== "/") p = "/" + p;
  return new URL_("file://" + p.split("/").map(function (part) {
    return encodeURIComponent(part);
  }).join("/"));
}

module.exports = {
  URL: URL_,
  URLSearchParams: URLSearchParams_,
  parse: parse,
  format: format,
  resolve: resolve,
  fileURLToPath: fileURLToPath,
  pathToFileURL: pathToFileURL,
  urlToHttpOptions: function (u) {
    return {
      protocol: u.protocol,
      hostname: u.hostname.charAt(0) === "[" ? u.hostname.slice(1, -1) : u.hostname,
      hash: u.hash,
      search: u.search,
      pathname: u.pathname,
      path: u.pathname + u.search,
      href: u.href,
      port: u.port === "" ? undefined : Number(u.port),
    };
  },
};
