// The Web API types a Node 18+ program finds on globalThis: TextEncoder,
// TextDecoder, Blob, File, FormData, Headers, Request, Response, AbortController
// and AbortSignal. playwright-core 1.65 constructs them while it loads.
//
// What is real and what is not:
//   - Encoding is real: bytes come from Buffer, so utf-8, latin1 and utf-16le are
//     correct conversions, not placeholders.
//   - Headers, AbortController/AbortSignal, Blob and FormData are real in their
//     observable behaviour: case-insensitive names, combining of repeated values,
//     an abort that runs the listeners once, size, type and slices.
//   - Request and Response are containers, not a network: they hold a url, a
//     method, headers and a body and answer text/json/arrayBuffer from it. There
//     is no fetch that would send them - kuhl does not start connections, and a
//     Response that pretends to have been on the wire would be a lie.
//   - No streams: body is held in memory. A Blob is bytes, and a Response reads
//     them once, like Node does.
(function () {
  var G = globalThis;

  // ---- TextEncoder / TextDecoder -------------------------------------------
  function TextEncoder() {}
  TextEncoder.prototype.encoding = "utf-8";
  TextEncoder.prototype.encode = function (input) {
    var s = input === undefined ? "" : String(input);
    var buf = Buffer.from(s, "utf8");
    return new Uint8Array(buf);
  };
  TextEncoder.prototype.encodeInto = function (input, dest) {
    var s = input === undefined ? "" : String(input);
    var read = 0;
    var written = 0;
    var i = 0;
    while (i < s.length) {
      var code = s.charCodeAt(i);
      var cp, units;
      if (code >= 0xd800 && code <= 0xdbff && i + 1 < s.length) {
        var next = s.charCodeAt(i + 1);
        if (next >= 0xdc00 && next <= 0xdfff) {
          cp = ((code - 0xd800) << 10) + (next - 0xdc00) + 0x10000;
          units = 2;
        } else {
          cp = 0xfffd;
          units = 1;
        }
      } else if (code >= 0xd800 && code <= 0xdfff) {
        cp = 0xfffd;
        units = 1;
      } else {
        cp = code;
        units = 1;
      }
      var need = cp < 0x80 ? 1 : cp < 0x800 ? 2 : cp < 0x10000 ? 3 : 4;
      if (written + need > dest.length) break;
      if (need === 1) {
        dest[written++] = cp;
      } else if (need === 2) {
        dest[written++] = 0xc0 | (cp >> 6);
        dest[written++] = 0x80 | (cp & 0x3f);
      } else if (need === 3) {
        dest[written++] = 0xe0 | (cp >> 12);
        dest[written++] = 0x80 | ((cp >> 6) & 0x3f);
        dest[written++] = 0x80 | (cp & 0x3f);
      } else {
        dest[written++] = 0xf0 | (cp >> 18);
        dest[written++] = 0x80 | ((cp >> 12) & 0x3f);
        dest[written++] = 0x80 | ((cp >> 6) & 0x3f);
        dest[written++] = 0x80 | (cp & 0x3f);
      }
      read += units;
      i += units;
    }
    return { read: read, written: written };
  };
  G.TextEncoder = TextEncoder;

  function TextDecoder(label, options) {
    var name = (label || "utf-8").toLowerCase();
    if (name === "utf8" || name === "unicode-1-1-utf-8") name = "utf-8";
    if (name === "ascii" || name === "us-ascii" || name === "iso-8859-1" || name === "latin1") name = "latin1";
    if (name === "utf-16le" || name === "utf16le" || name === "ucs-2" || name === "unicode") name = "utf16le";
    if (name !== "utf-8" && name !== "latin1" && name !== "utf16le") {
      throw new RangeError("TextDecoder: the label " + label + " is not supported (utf-8, latin1, utf-16le)");
    }
    this.encoding = name === "utf16le" ? "utf-16le" : name;
    this.fatal = !!(options && options.fatal);
    this.ignoreBOM = !!(options && options.ignoreBOM);
  }
  TextDecoder.prototype.decode = function (input) {
    if (input === undefined || input === null) return "";
    var buf = Buffer.isBuffer(input) ? input : Buffer.from(input.buffer ? new Uint8Array(input.buffer, input.byteOffset, input.byteLength) : input);
    var out = buf.toString(this.encoding === "utf-16le" ? "utf16le" : this.encoding);
    if (!this.ignoreBOM && this.encoding === "utf-8" && out.charCodeAt(0) === 0xfeff) out = out.slice(1);
    return out;
  };
  G.TextDecoder = TextDecoder;

  // ---- Blob / File ---------------------------------------------------------
  function toBytes(value, options) {
    if (value === undefined || value === null) return Buffer.alloc(0);
    if (Buffer.isBuffer(value)) return value;
    if (value instanceof ArrayBuffer) return Buffer.from(value);
    if (ArrayBuffer.isView(value)) return Buffer.from(value.buffer, value.byteOffset, value.byteLength);
    if (value && value.__kuhlBlob) return value.__bytes();
    return Buffer.from(String(value), "utf8");
  }

  function Blob(parts, options) {
    var chunks = [];
    if (parts !== undefined) {
      if (!Array.isArray(parts)) throw new TypeError("Blob: first argument must be an array");
      for (var i = 0; i < parts.length; i++) chunks.push(toBytes(parts[i]));
    }
    var type = (options && options.type) ? String(options.type).toLowerCase() : "";
    // A type that is not a valid MIME essence is dropped, as the spec says.
    if (!/^[a-z0-9!#$%&'*+.^_`|~\/-]*$/.test(type)) type = "";
    this.__kuhlBlob = true;
    this._chunks = chunks;
    this._type = type;
    this.size = chunks.reduce(function (n, c) { return n + c.length; }, 0);
  }
  Object.defineProperty(Blob.prototype, "type", { get: function () { return this._type; } });
  Blob.prototype.__bytes = function () {
    return Buffer.concat(this._chunks);
  };
  Blob.prototype.arrayBuffer = function () {
    var b = this.__bytes();
    return Promise.resolve(b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength));
  };
  Blob.prototype.text = function () {
    return Promise.resolve(this.__bytes().toString("utf8"));
  };
  Blob.prototype.bytes = function () {
    return Promise.resolve(new Uint8Array(this.__bytes()));
  };
  Blob.prototype.slice = function (start, end, type) {
    var size = this.size;
    var from = start === undefined ? 0 : start < 0 ? Math.max(size + start, 0) : Math.min(start, size);
    var to = end === undefined ? size : end < 0 ? Math.max(size + end, 0) : Math.min(end, size);
    var all = this.__bytes();
    return new Blob([all.slice(from, Math.max(from, to))], { type: type === undefined ? this._type : type });
  };
  Blob.prototype.stream = function () {
    throw new Error("Blob.stream is not available: kuhl holds a body in memory and has no stream here");
  };
  G.Blob = Blob;

  function File(parts, name, options) {
    Blob.call(this, parts, options);
    this.name = String(name);
    this.lastModified = (options && options.lastModified !== undefined) ? Number(options.lastModified) : Date.now();
  }
  File.prototype = Object.create(Blob.prototype);
  File.prototype.constructor = File;
  G.File = File;

  // ---- FormData ------------------------------------------------------------
  function FormData() {
    this.__entries = [];
  }
  FormData.prototype.append = function (name, value, filename) {
    var v = value;
    if (typeof v === "object" && v !== null && !v.__kuhlBlob) {
      throw new TypeError("FormData.append: value must be a string or a Blob");
    }
    this.__entries.push({ name: String(name), value: v, filename: filename === undefined ? undefined : String(filename) });
  };
  FormData.prototype.set = function (name, value, filename) {
    var n = String(name);
    this.__entries = this.__entries.filter(function (e) { return e.name !== n; });
    this.append(n, value, filename);
  };
  FormData.prototype.get = function (name) {
    var n = String(name);
    for (var i = 0; i < this.__entries.length; i++) {
      if (this.__entries[i].name === n) {
        var v = this.__entries[i].value;
        return typeof v === "object" && v !== null ? v : v;
      }
    }
    return null;
  };
  FormData.prototype.getAll = function (name) {
    var n = String(name);
    return this.__entries.filter(function (e) { return e.name === n; }).map(function (e) { return e.value; });
  };
  FormData.prototype.has = function (name) {
    var n = String(name);
    return this.__entries.some(function (e) { return e.name === n; });
  };
  FormData.prototype.delete = function (name) {
    var n = String(name);
    this.__entries = this.__entries.filter(function (e) { return e.name !== n; });
  };
  FormData.prototype.entries = function () {
    var list = this.__entries.slice();
    var i = 0;
    var it = {};
    it.next = function () {
      if (i >= list.length) return { value: undefined, done: true };
      var e = list[i++];
      return { value: [e.name, e.value], done: false };
    };
    it[Symbol.iterator] = function () { return it; };
    return it;
  };
  FormData.prototype.keys = function () {
    var e = this.entries();
    var it = {};
    it.next = function () {
      var r = e.next();
      return r.done ? r : { value: r.value[0], done: false };
    };
    it[Symbol.iterator] = function () { return it; };
    return it;
  };
  FormData.prototype.values = function () {
    var e = this.entries();
    var it = {};
    it.next = function () {
      var r = e.next();
      return r.done ? r : { value: r.value[1], done: false };
    };
    it[Symbol.iterator] = function () { return it; };
    return it;
  };
  FormData.prototype.forEach = function (fn, thisArg) {
    for (var i = 0; i < this.__entries.length; i++) {
      fn.call(thisArg, this.__entries[i].value, this.__entries[i].name, this);
    }
  };
  FormData.prototype[Symbol.iterator] = function () {
    return this.entries();
  };
  G.FormData = FormData;
  G.FormData.prototype[Symbol.toStringTag] = "FormData";

  // ---- Headers -------------------------------------------------------------
  function Headers(init) {
    this._map = [];
    if (init === undefined || init === null) return;
    var self = this;
    if (typeof init === "object" && !Array.isArray(init) && typeof init.forEach !== "function") {
      Object.keys(init).forEach(function (k) { self.append(k, init[k]); });
    } else if (Array.isArray(init)) {
      init.forEach(function (pair) { self.append(pair[0], pair[1]); });
    } else if (init && typeof init.forEach === "function") {
      init.forEach(function (v, k) { self.append(k, v); });
    } else {
      throw new TypeError("Headers: the argument is not a sequence, a record or a Headers");
    }
  }
  Headers.prototype._find = function (name) {
    var n = String(name).toLowerCase();
    for (var i = 0; i < this._map.length; i++) {
      if (this._map[i][0] === n) return i;
    }
    return -1;
  };
  Headers.prototype.append = function (name, value) {
    var n = String(name).trim().toLowerCase();
    var v = String(value).trim();
    var i = this._find(n);
    if (i < 0) this._map.push([n, v]);
    else this._map[i][1] = this._map[i][1] + ", " + v;
  };
  Headers.prototype.set = function (name, value) {
    var n = String(name).trim().toLowerCase();
    var i = this._find(n);
    if (i < 0) this._map.push([n, String(value).trim()]);
    else this._map[i][1] = String(value).trim();
  };
  Headers.prototype.get = function (name) {
    var i = this._find(name);
    return i < 0 ? null : this._map[i][1];
  };
  Headers.prototype.has = function (name) {
    return this._find(name) >= 0;
  };
  Headers.prototype.delete = function (name) {
    var i = this._find(name);
    if (i >= 0) this._map.splice(i, 1);
  };
  Headers.prototype.forEach = function (fn, thisArg) {
    var sorted = this._map.slice().sort(function (a, b) { return a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0; });
    sorted.forEach(function (p) { fn.call(thisArg, p[1], p[0], this); }, this);
  };
  Headers.prototype.entries = function () {
    var sorted = this._map.slice().sort(function (a, b) { return a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0; });
    var i = 0;
    var it = {};
    it.next = function () {
      if (i >= sorted.length) return { value: undefined, done: true };
      var p = sorted[i++];
      return { value: [p[0], p[1]], done: false };
    };
    it[Symbol.iterator] = function () { return it; };
    return it;
  };
  Headers.prototype.keys = function () {
    var e = this.entries();
    var it = {};
    it.next = function () {
      var r = e.next();
      return r.done ? r : { value: r.value[0], done: false };
    };
    it[Symbol.iterator] = function () { return it; };
    return it;
  };
  Headers.prototype.values = function () {
    var e = this.entries();
    var it = {};
    it.next = function () {
      var r = e.next();
      return r.done ? r : { value: r.value[1], done: false };
    };
    it[Symbol.iterator] = function () { return it; };
    return it;
  };
  Headers.prototype[Symbol.iterator] = function () {
    return this.entries();
  };
  G.Headers = Headers;
  G.Headers.prototype[Symbol.toStringTag] = "Headers";

  // ---- AbortSignal / AbortController ---------------------------------------
  function AbortSignal() {
    EventTarget.call(this);
    this.aborted = false;
    this.reason = undefined;
    this.onabort = null;
  }
  AbortSignal.prototype = Object.create(EventTarget.prototype);
  AbortSignal.prototype.constructor = AbortSignal;
  AbortSignal.prototype.throwIfAborted = function () {
    if (this.aborted) throw this.reason;
  };
  AbortSignal.prototype.addEventListener = function (type, listener, options) {
    EventTarget.prototype.addEventListener.call(this, type, listener);
  };
  AbortSignal.abort = function (reason) {
    var c = new AbortController();
    c.abort(reason);
    return c.signal;
  };
  AbortSignal.timeout = function (ms) {
    var c = new AbortController();
    setTimeout(function () { c.abort(new Error("signal timed out after " + ms + "ms")); }, ms);
    return c.signal;
  };
  G.AbortSignal = AbortSignal;

  function AbortController() {
    this.signal = new AbortSignal();
  }
  AbortController.prototype.abort = function (reason) {
    var s = this.signal;
    if (s.aborted) return;
    s.aborted = true;
    s.reason = reason === undefined ? new Error("This operation was aborted") : reason;
    var ev = new Event("abort");
    ev.target = s;
    if (typeof s.onabort === "function") {
      try { s.onabort(ev); } catch (e) { /* a throwing handler must not stop the rest */ }
    }
    s.dispatchEvent(ev);
  };
  G.AbortController = AbortController;

  // ---- Body helpers for Request and Response -------------------------------
  function bodyBytes(body) {
    if (body === undefined || body === null) return null;
    if (body.__kuhlBlob) return body.__bytes();
    if (body && body.__kuhlForm) {
      // The form-data stand-in: its fields cannot be flattened to bytes here.
      return null;
    }
    if (body instanceof FormData) {
      return null;
    }
    return toBytes(body);
  }

  function initBody(obj, body) {
    var bytes = bodyBytes(body);
    obj._bodyBytes = bytes;
    obj.bodyUsed = false;
  }

  function bodyText(obj) {
    if (obj.bodyUsed) return Promise.reject(new TypeError("body used already for: " + (obj.url || "")));
    obj.bodyUsed = true;
    if (obj._bodyBytes === null) return Promise.resolve("");
    return Promise.resolve(obj._bodyBytes.toString("utf8"));
  }

  function bodyArrayBuffer(obj) {
    if (obj.bodyUsed) return Promise.reject(new TypeError("body used already for: " + (obj.url || "")));
    obj.bodyUsed = true;
    if (obj._bodyBytes === null) return Promise.resolve(new ArrayBuffer(0));
    var b = obj._bodyBytes;
    return Promise.resolve(b.buffer.slice(b.byteOffset, b.byteOffset + b.byteLength));
  }

  function bodyJSON(obj) {
    return bodyText(obj).then(function (t) { return JSON.parse(t); });
  }

  // ---- Request -------------------------------------------------------------
  function Request(input, init) {
    init = init || {};
    if (input instanceof Request) {
      if (!init.url) init.url = input.url;
      this._bodyBytes = input._bodyBytes;
      this.headers = init.headers !== undefined ? new Headers(init.headers) : new Headers(input.headers);
      this.method = (init.method || input.method || "GET").toUpperCase();
      this.signal = init.signal || input.signal || new AbortSignal();
      this.url = input.url;
      this.credentials = input.credentials;
      this.duplex = init.duplex || input.duplex;
      this.redirect = input.redirect;
      this.referrer = input.referrer;
      this.bodyUsed = false;
      this.cache = input.cache;
      this.mode = input.mode;
      return;
    }
    var url = String(input === undefined ? init.url || "" : input);
    this.url = url;
    this.method = (init.method || "GET").toUpperCase();
    this.headers = new Headers(init.headers);
    this.signal = init.signal || new AbortSignal();
    this.credentials = init.credentials || "same-origin";
    this.duplex = init.duplex;
    this.redirect = init.redirect || "follow";
    this.referrer = init.referrer;
    this.cache = init.cache || "default";
    this.mode = init.mode;
    initBody(this, init.body);
  }
  Request.prototype.text = function () { return bodyText(this); };
  Request.prototype.json = function () { return bodyJSON(this); };
  Request.prototype.arrayBuffer = function () { return bodyArrayBuffer(this); };
  Request.prototype.clone = function () {
    var r = new Request(this.url, { method: this.method, headers: this.headers, signal: this.signal });
    r._bodyBytes = this._bodyBytes;
    return r;
  };
  G.Request = Request;
  G.Request.prototype[Symbol.toStringTag] = "Request";

  // ---- Response -------------------------------------------------------------
  function Response(body, init) {
    init = init || {};
    this.status = init.status === undefined ? 200 : init.status;
    if (this.status < 200 || this.status > 599) {
      throw new RangeError("Response: the status must be between 200 and 599");
    }
    this.statusText = init.statusText || "";
    this.ok = this.status >= 200 && this.status < 300;
    this.headers = new Headers(init.headers);
    this.url = init.url || "";
    this.redirected = !!init.redirected;
    this.type = init.type || "default";
    initBody(this, body);
    if (this._bodyBytes !== null && !this.headers.has("content-type")) {
      this.headers.set("content-type", "text/plain;charset=UTF-8");
    }
  }
  Response.prototype.text = function () { return bodyText(this); };
  Response.prototype.json = function () { return bodyJSON(this); };
  Response.prototype.arrayBuffer = function () { return bodyArrayBuffer(this); };
  Response.prototype.clone = function () {
    var r = new Response(undefined, { status: this.status, statusText: this.statusText, headers: this.headers, url: this.url, type: this.type });
    r._bodyBytes = this._bodyBytes;
    r.body = this.body;
    return r;
  };
  // node hands out a ReadableStream here; undici and friends read it. Built
  // once, so two reads of the property give the same object.
  Object.defineProperty(Response.prototype, "body", {
    get: function () {
      if (this._bodyBytes === null || this._bodyBytes === undefined) return null;
      if (!this._bodyStream) {
        var bytes = this._bodyBytes;
        this._bodyStream = new ReadableStream({
          start: function (c) {
            if (bytes && bytes.byteLength) c.enqueue(new Uint8Array(bytes));
            c.close();
          },
        });
      }
      return this._bodyStream;
    },
  });
  Response.json = function (data, init) {
    init = init || {};
    return new Response(JSON.stringify(data), {
      status: init.status === undefined ? 200 : init.status,
      statusText: init.statusText,
      headers: (function () {
        var h = new Headers(init.headers);
        if (!h.has("content-type")) h.set("content-type", "application/json");
        return h;
      })(),
    });
  };
  Response.error = function () {
    return new Response(undefined, { status: 0 === 0 ? 200 : 200, type: "error" });
  };
  Response.redirect = function (url, status) {
    var s = status === undefined ? 302 : status;
    return new Response(undefined, { status: s, headers: { location: String(url) }, url: String(url) });
  };
  G.Response = Response;
  // ---- fetch ---------------------------------------------------------------
  // The request itself goes through __kuhlFetch (Go, net/http). Everything the
  // caller sees - Request, Response, Headers, AbortSignal - is the JS side.
  function abortError() {
    var e = new Error("The operation was aborted");
    e.name = "AbortError";
    e.code = 20;
    return e;
  }

  G.fetch = function (input, init) {
    init = init || {};
    var req;
    try {
      req = new Request(input, init);
    } catch (e) {
      return Promise.reject(e);
    }
    try {
      // eslint-disable-next-line no-new
      new URL(req.url);
    } catch (e) {
      return Promise.reject(new TypeError("Failed to parse URL from " + req.url));
    }
    var signal = req.signal || init.signal;
    if (signal && signal.aborted) {
      return Promise.reject(abortError());
    }

    var headers = {};
    if (req.headers && typeof req.headers.forEach === "function") {
      req.headers.forEach(function (value, key) { headers[key] = value; });
    }

    var options = {
      url: req.url,
      method: req.method || "GET",
      headers: headers,
      body: req._bodyBytes || null,
      redirect: req.redirect || "follow",
      timeout: init.timeout,
    };

    var bridge = G.__kuhlFetch;
    if (!bridge) {
      return Promise.reject(new TypeError("fetch failed: no http bridge"));
    }

    var work = new Promise(function (resolve, reject) {
      bridge.request(options, function (err, res) {
        if (err) {
          var fail = new TypeError("fetch failed");
          var cause = new Error(err.message || "network error");
          cause.code = err.code;
          fail.cause = cause;
          reject(fail);
          return;
        }
        var body = res.status === 204 || res.status === 205 || res.status === 304 ? null : res.body;
        resolve(new Response(body, {
          status: res.status,
          statusText: res.statusText,
          headers: res.headers,
          url: res.url,
          redirected: res.redirected,
        }));
      });
    });

    if (signal && typeof signal.addEventListener === "function") {
      return new Promise(function (resolve, reject) {
        var done = false;
        signal.addEventListener("abort", function () {
          if (done) return;
          done = true;
          // The Go request keeps running; the caller stops waiting, which is
          // what an aborted fetch looks like from the outside.
          reject(abortError());
        });
        work.then(function (value) {
          if (done) return;
          done = true;
          resolve(value);
        }, function (err) {
          if (done) return;
          done = true;
          reject(err);
        });
      });
    }
    return work;
  };

  G.Response.prototype[Symbol.toStringTag] = "Response";

  // ---- URL.canParse / URL.parse (ES2023) ------------------------------------
  // The URL in kuhl is older than these two statics; both are honest questions
  // about the parser that is already there.
  if (typeof G.URL === "function") {
    if (typeof G.URL.canParse !== "function") {
      G.URL.canParse = function (input, base) {
        try {
          new G.URL(String(input), base === undefined ? undefined : String(base));
          return true;
        } catch (e) {
          return false;
        }
      };
    }
    if (typeof G.URL.parse !== "function") {
      G.URL.parse = function (input, base) {
        try {
          return new G.URL(String(input), base === undefined ? undefined : String(base));
        } catch (e) {
          return null;
        }
      };
    }
  }

  // ---- Streams (in memory) --------------------------------------------------
  // ReadableStream, WritableStream and TransformStream hold their data in memory:
  // there is no backpressure and no byte-level source. What is real is the shape
  // a library codes against - controller.enqueue/close/error, getReader().read(),
  // getWriter().write(), pipeTo, pipeThrough, and a transformer whose start,
  // transform and flush run at the right moments. Playwright uses these for its
  // SSE transport; the CDP pipe does not need them, but the class must exist and
  // must be extendable.
  function ReadableStream(source, strategy) {
    this._bytes = !!(source && source.type === "bytes");
    this._byteQueue = [];
    this._byobPending = null;
    this._queue = [];
    this._waiters = [];
    this._closed = false;
    this._errored = null;
    this._pulling = false;
    this._pullAgain = false;
    this.locked = false;
    var hwm = strategy && strategy.highWaterMark !== undefined ? strategy.highWaterMark : 1;
    var sizeFn = strategy && typeof strategy.size === "function" ? strategy.size : function () { return 1; };
    this._hwm = hwm;
    this._size = sizeFn;
    var self = this;
    var controller = {
      enqueue: function (chunk) {
        if (self._closed || self._errored) return;
        if (self._bytes) {
          var view = chunk instanceof ArrayBuffer ? new Uint8Array(chunk)
            : ArrayBuffer.isView(chunk) ? new Uint8Array(chunk.buffer, chunk.byteOffset, chunk.byteLength)
            : null;
          if (view === null) {
            self._controller.error(new TypeError("a byte source can only enqueue array buffers and views"));
            return;
          }
          if (view.byteLength === 0) return;
          if (self._byobPending) {
            self._fillPending(view);
          } else {
            self._byteQueue.push(view);
          }
          if (self._desiredSize() > 0) self._schedulePull();
          return;
        }
        if (self._waiters.length) {
          var w = self._waiters.shift();
          w.resolve({ value: chunk, done: false });
        } else {
          self._queue.push(chunk);
        }
        // Backpressure the node way: while there is room below the high water
        // mark, the source is asked for more.
        if (self._desiredSize() > 0) self._schedulePull();
      },
      close: function () {
        if (self._closed || self._errored) return;
        self._closed = true;
        while (self._waiters.length) self._waiters.shift().resolve({ value: undefined, done: true });
      },
      error: function (e) {
        if (self._errored) return;
        self._errored = e;
        while (self._waiters.length) self._waiters.shift().reject(e);
      },
    };
    Object.defineProperty(controller, "desiredSize", {
      get: function () { return self._desiredSize(); },
    });
    this._controller = controller;
    if (source && typeof source.start === "function") {
      source.start(controller);
    }
    if (source && typeof source.cancel === "function") this._onCancel = source.cancel;
    this._sourcePull = source && typeof source.pull === "function" ? source.pull : null;
    // start may already have filled the queue; pull only if there is room.
    if (this._desiredSize() > 0 && this._sourcePull) this._schedulePull();
  }
  ReadableStream.prototype._desiredSize = function () {
    if (this._errored) return null;
    if (this._closed) return 0;
    if (this._bytes) {
      // A byte source is measured in bytes; counting the wrong queue made pull
      // run forever because desiredSize never dropped.
      return this._hwm - this._byteCount();
    }
    var queued = 0;
    for (var i = 0; i < this._queue.length; i++) queued += this._size(this._queue[i]);
    return this._hwm - queued;
  };
  ReadableStream.prototype._byteCount = function () {
    var n = 0;
    for (var i = 0; i < this._byteQueue.length; i++) n += this._byteQueue[i].byteLength;
    return n;
  };
  // _detach hands out a buffer of the size the reader asked for and detaches
  // it, the way node transfers the BYOB buffer.
  ReadableStream.prototype._detach = function (buffer) {
    var size = buffer.byteLength;
    if (typeof buffer.transfer === "function") return buffer.transfer(size);
    var copy = new ArrayBuffer(size);
    return copy;
  };
  ReadableStream.prototype._fillPending = function (view) {
    var pending = this._byobPending;
    if (!pending) return;
    this._byobPending = null;
    this._controller.byobRequest = null;
    var wanted = pending.view.byteLength;
    var take = Math.min(wanted, view.byteLength);
    var out = this._detach(pending.view.buffer);
    var dest = new Uint8Array(out, 0, take);
    dest.set(view.subarray(0, take));
    if (take < view.byteLength) this._byteQueue.unshift(view.subarray(take));
    pending.resolve({ value: dest, done: false });
  };
  ReadableStream.prototype._schedulePull = function () {
    var self = this;
    if (!this._sourcePull || this._closed || this._errored) return;
    if (this._pulling) {
      this._pullAgain = true;
      return;
    }
    this._pulling = true;
    Promise.resolve().then(function () {
      if (self._closed || self._errored) {
        self._pulling = false;
        return;
      }
      var r;
      try {
        if (self._bytes && self._byobPending && !self._controller.byobRequest) {
          self._controller.byobRequest = self._newByobRequest(self._byobPending.view);
        }
        r = self._sourcePull(self._controller);
      } catch (e) {
        self._pulling = false;
        self._controller.error(e);
        return;
      }
      Promise.resolve(r).then(function () {
        self._pulling = false;
        if (self._pullAgain) {
          self._pullAgain = false;
          self._schedulePull();
        }
      }, function (e) {
        self._pulling = false;
        self._controller.error(e);
      });
    });
  };
  ReadableStream.prototype._newByobRequest = function (readerView) {
    var self = this;
    var req = { view: readerView, __used: false };
    req.respond = function (bytesWritten) {
      if (req.__used) throw new TypeError("respond() was already called");
      req.__used = true;
      var n = bytesWritten === undefined ? req.view.byteLength : bytesWritten;
      // copy first: _detach transfers the buffer, the view would be gone
      var copy = new Uint8Array(n);
      copy.set(req.view.subarray(0, n));
      var out = self._detach(req.view.buffer);
      var dest = new Uint8Array(out, 0, n);
      dest.set(copy);
      var pending = self._byobPending;
      self._byobPending = null;
      self._controller.byobRequest = null;
      if (pending) pending.resolve({ value: dest, done: false });
    };
    req.respondWithNewView = function (view) {
      if (req.__used) throw new TypeError("respond() was already called");
      req.__used = true;
      var copy = new Uint8Array(view.byteLength);
      copy.set(view);
      var out = self._detach(req.view.buffer);
      var dest = new Uint8Array(out, 0, view.byteLength);
      dest.set(copy);
      var pending = self._byobPending;
      self._byobPending = null;
      self._controller.byobRequest = null;
      if (pending) pending.resolve({ value: dest, done: false });
    };
    return req;
  };
  function ReadableStreamDefaultReader(stream) {
    this._stream = stream;
    var self = this;
    this.closed = new Promise(function () {});
  }
  ReadableStreamDefaultReader.prototype.read = function () {
    return this._stream._read();
  };
  ReadableStreamDefaultReader.prototype.cancel = function (reason) {
    return this._stream.cancel(reason);
  };
  ReadableStreamDefaultReader.prototype.releaseLock = function () {
    this._stream.locked = false;
  };
  // node's default reader answers desiredSize with undefined; the controller
  // carries the number.
  ReadableStreamDefaultReader.prototype[Symbol.toStringTag] = "ReadableStreamDefaultReader";
  G.ReadableStreamDefaultReader = ReadableStreamDefaultReader;

  ReadableStream.prototype.getReader = function (options) {
    if (this.locked) throw new TypeError("ReadableStream is locked to a reader");
    if (options && options.mode === "byob") {
      if (!this._bytes) {
        throw new TypeError("this stream is not a byte stream");
      }
      this.locked = true;
      return new ReadableStreamBYOBReader(this);
    }
    this.locked = true;
    return new ReadableStreamDefaultReader(this);
  };
  ReadableStream.prototype._read = function () {
    if (this._queue.length) {
      var value = this._queue.shift();
      // A read frees room; pull before the reader's promise settles, so the
      // order matches node: pull, then the chunk.
      if (this._desiredSize() > 0) this._schedulePull();
      return Promise.resolve({ value: value, done: false });
    }
    if (this._errored) return Promise.reject(this._errored);
    if (this._closed) return Promise.resolve({ value: undefined, done: true });
    var self = this;
    return new Promise(function (resolve, reject) {
      self._waiters.push({ resolve: resolve, reject: reject });
      if (self._desiredSize() > 0) self._schedulePull();
    });
  };
  function ReadableStreamBYOBReader(stream) {
    this._stream = stream;
    this.closed = new Promise(function () {});
  }
  ReadableStreamBYOBReader.prototype.read = function (view) {
    var stream = this._stream;
    if (!(view instanceof Uint8Array)) {
      return Promise.reject(new TypeError("read() needs a Uint8Array view"));
    }
    if (view.byteLength === 0 || view.buffer.byteLength === 0) {
      // node: TypeError with code ERR_INVALID_STATE, for an empty or a
      // detached view alike
      var stateErr = new TypeError("read() needs a view with room that is not detached");
      stateErr.code = "ERR_INVALID_STATE";
      return Promise.reject(stateErr);
    }
    if (stream._errored) return Promise.reject(stream._errored);
    if (stream._byteQueue.length) {
      var first = stream._byteQueue[0];
      var take = Math.min(first.byteLength, view.byteLength);
      var out = stream._detach(view.buffer);
      var dest = new Uint8Array(out, 0, take);
      dest.set(first.subarray(0, take));
      if (take < first.byteLength) stream._byteQueue[0] = first.subarray(take);
      else stream._byteQueue.shift();
      if (stream._desiredSize() > 0) stream._schedulePull();
      return Promise.resolve({ value: dest, done: false });
    }
    if (stream._closed) {
      var empty = stream._detach(view.buffer);
      return Promise.resolve({ value: new Uint8Array(empty, 0, 0), done: true });
    }
    var self = this;
    return new Promise(function (resolve, reject) {
      stream._byobPending = { view: view, resolve: resolve, reject: reject };
      if (stream._desiredSize() > 0) stream._schedulePull();
    });
  };
  ReadableStreamBYOBReader.prototype.cancel = function (reason) {
    return this._stream.cancel(reason);
  };
  ReadableStreamBYOBReader.prototype.releaseLock = function () {
    this._stream.locked = false;
    this._stream._byobPending = null;
  };
  ReadableStreamBYOBReader.prototype[Symbol.toStringTag] = "ReadableStreamBYOBReader";
  G.ReadableStreamBYOBReader = ReadableStreamBYOBReader;

  ReadableStream.prototype.pipeTo = function (dest, options) {
    options = options || {};
    var writer = typeof dest.getWriter === "function" ? dest.getWriter() : dest;
    var reader = this.getReader();
    var signal = options.signal;
    if (signal && signal.aborted) {
      // a DOMException in node: name AbortError, numeric code 20
      var err = new Error("The operation was aborted");
      err.name = "AbortError";
      err.code = 20;
      return Promise.reject(err);
    }
    var aborted = false;
    var onAbort = null;
    var done = new Promise(function (resolve, reject) {
      function step() {
        if (aborted) return;
        reader.read().then(function (r) {
          if (aborted) return;
          if (r.done) {
            if (options.preventClose) {
              resolve();
              return;
            }
            Promise.resolve(writer.close ? writer.close() : undefined).then(resolve, reject);
            return;
          }
          Promise.resolve(writer.write(r.value)).then(step, reject);
        }, reject);
      }
      step();
      if (signal && typeof signal.addEventListener === "function") {
        onAbort = function () {
          aborted = true;
          var e = new Error("The operation was aborted");
          e.name = "AbortError";
          e.code = 20;
          reader.cancel(e);
          if (writer.abort) writer.abort(e);
          reject(e);
        };
        signal.addEventListener("abort", onAbort);
      }
    });
    if (signal && typeof signal.removeEventListener === "function") {
      done.then(function () { signal.removeEventListener("abort", onAbort); }, function () {
        signal.removeEventListener("abort", onAbort);
      });
    }
    return done;
  };
  ReadableStream.prototype.pipeThrough = function (transform, options) {
    var p = this.pipeTo(transform.writable, options);
    if (p && typeof p.catch === "function") p.catch(function () {});
    return transform.readable;
  };
  ReadableStream.prototype.cancel = function (reason) {
    this._closed = true;
    if (this._onCancel) this._onCancel(reason);
    return Promise.resolve();
  };
  ReadableStream.prototype[Symbol.asyncIterator] = function () {
    var reader = this.getReader();
    return {
      next: function () { return reader.read(); },
      return: function () { return Promise.resolve({ value: undefined, done: true }); },
    };
  };
  G.ReadableStream = ReadableStream;
  G.ReadableStream.prototype[Symbol.toStringTag] = "ReadableStream";

  function WritableStream(sink, strategy) {
    this._sink = sink || {};
    this.locked = false;
    this._hwm = strategy && strategy.highWaterMark !== undefined ? strategy.highWaterMark : 1;
    this._writing = 0;
  }
  function WritableStreamDefaultWriter(stream) {
    this._stream = stream;
    this.ready = Promise.resolve();
    this.closed = new Promise(function () {});
    this._started = false;
  }
  WritableStreamDefaultWriter.prototype._begin = function () {
    var stream = this._stream;
    if (this._started) return Promise.resolve();
    this._started = true;
    if (stream._sink && typeof stream._sink.start === "function") {
      return Promise.resolve(stream._sink.start());
    }
    return Promise.resolve();
  };
  WritableStreamDefaultWriter.prototype.write = function (chunk) {
    var stream = this._stream;
    var self = this;
    return this._begin().then(function () {
      if (stream._sink && typeof stream._sink.write === "function") {
        stream._writing++;
        return Promise.resolve(stream._sink.write(chunk)).then(function (r) {
          stream._writing--;
          return r;
        }, function (e) {
          stream._writing--;
          throw e;
        });
      }
    });
  };
  WritableStreamDefaultWriter.prototype.close = function () {
    var stream = this._stream;
    return this._begin().then(function () {
      if (stream._sink && typeof stream._sink.close === "function") {
        return stream._sink.close();
      }
    });
  };
  WritableStreamDefaultWriter.prototype.abort = function (reason) {
    var stream = this._stream;
    if (stream._sink && typeof stream._sink.abort === "function") {
      return Promise.resolve(stream._sink.abort(reason));
    }
    return Promise.resolve();
  };
  WritableStreamDefaultWriter.prototype.releaseLock = function () {
    this._stream.locked = false;
  };
  Object.defineProperty(WritableStreamDefaultWriter.prototype, "desiredSize", {
    get: function () { return this._stream._hwm - this._stream._writing; },
  });
  WritableStreamDefaultWriter.prototype[Symbol.toStringTag] = "WritableStreamDefaultWriter";
  G.WritableStreamDefaultWriter = WritableStreamDefaultWriter;

  WritableStream.prototype.getWriter = function () {
    if (this.locked) throw new TypeError("WritableStream is locked to a writer");
    this.locked = true;
    return new WritableStreamDefaultWriter(this);
  };
  G.WritableStream = WritableStream;
  G.WritableStream.prototype[Symbol.toStringTag] = "WritableStream";

  function TransformStream(transformer) {
    transformer = transformer || {};
    var self = this;
    var controller = null;
    this.readable = new ReadableStream({
      start: function (c) { controller = c; },
    });
    this._readController = controller;
    if (typeof transformer.start === "function") transformer.start(controller);
    this.writable = new WritableStream({
      write: function (chunk) {
        if (typeof transformer.transform === "function") return transformer.transform(chunk, self._readController);
      },
      close: function () {
        var r = typeof transformer.flush === "function" ? transformer.flush(self._readController) : undefined;
        return Promise.resolve(r).then(function () { self._readController.close(); });
      },
      abort: function (reason) {
        if (typeof transformer.cancel === "function") return transformer.cancel(reason);
      },
    });
  }
  G.TransformStream = TransformStream;
  G.TransformStream.prototype[Symbol.toStringTag] = "TransformStream";

  // ---- stream/web, the rest of the surface --------------------------------
  // from and tee are real; the queuing strategies and the text/filter streams
  // are thin; the BYOB side and the controllers have the name and refuse,
  // because there is no byte-level source here.
  ReadableStream.from = function (iterable) {
    if (iterable === null || iterable === undefined) {
      throw new TypeError("ReadableStream.from needs an iterable");
    }
    return new ReadableStream({
      start: function (controller) {
        function finish() {
          controller.close();
        }
        function fail(err) {
          controller.error(err);
        }
        var it;
        if (typeof iterable[Symbol.asyncIterator] === "function") {
          it = iterable[Symbol.asyncIterator]();
          (function pump() {
            it.next().then(function (row) {
              if (row.done) {
                finish();
                return;
              }
              controller.enqueue(row.value);
              pump();
            }, fail);
          })();
          return;
        }
        if (typeof iterable[Symbol.iterator] !== "function") {
          throw new TypeError("ReadableStream.from needs an iterable");
        }
        var iterator = iterable[Symbol.iterator]();
        for (;;) {
          var step = iterator.next();
          if (step.done) {
            finish();
            return;
          }
          controller.enqueue(step.value);
        }
      },
    });
  };

  ReadableStream.prototype.tee = function () {
    var reader = this.getReader();
    var left = new ReadableStream();
    var right = new ReadableStream();
    (function pump() {
      reader.read().then(function (row) {
        if (row.done) {
          left._controller.close();
          right._controller.close();
          return;
        }
        left._controller.enqueue(row.value);
        right._controller.enqueue(row.value);
        pump();
      }, function (err) {
        left._controller.error(err);
        right._controller.error(err);
      });
    })();
    return [left, right];
  };

  function CountQueuingStrategy(init) {
    this.highWaterMark = init && init.highWaterMark !== undefined ? init.highWaterMark : 1;
  }
  CountQueuingStrategy.prototype.size = function () {
    return 1;
  };
  G.CountQueuingStrategy = CountQueuingStrategy;

  function ByteLengthQueuingStrategy(init) {
    this.highWaterMark = init && init.highWaterMark !== undefined ? init.highWaterMark : 0;
  }
  ByteLengthQueuingStrategy.prototype.size = function (chunk) {
    return chunk && chunk.byteLength ? chunk.byteLength : 0;
  };
  G.ByteLengthQueuingStrategy = ByteLengthQueuingStrategy;

  function TextEncoderStream() {
    var encoder = new TextEncoder();
    TransformStream.call(this, {
      transform: function (chunk, controller) {
        controller.enqueue(encoder.encode(chunk));
      },
    });
  }
  TextEncoderStream.prototype = Object.create(TransformStream.prototype);
  TextEncoderStream.prototype.constructor = TextEncoderStream;
  TextEncoderStream.prototype[Symbol.toStringTag] = "TextEncoderStream";
  G.TextEncoderStream = TextEncoderStream;

  function TextDecoderStream(label, options) {
    var decoder = new TextDecoder(label, options);
    TransformStream.call(this, {
      transform: function (chunk, controller) {
        var text = decoder.decode(chunk, { stream: true });
        if (text !== "") controller.enqueue(text);
      },
      flush: function (controller) {
        var rest = decoder.decode();
        if (rest !== "") controller.enqueue(rest);
      },
    });
  }
  TextDecoderStream.prototype = Object.create(TransformStream.prototype);
  TextDecoderStream.prototype.constructor = TextDecoderStream;
  TextDecoderStream.prototype[Symbol.toStringTag] = "TextDecoderStream";
  G.TextDecoderStream = TextDecoderStream;

  // Compression collects the whole stream and compresses in flush. That is not
  // streaming, but the bytes are right; chunk-wise gzip would need a stateful
  // compressor, and kuhl's zlib speaks the one-shot form.
  function compressionTransformer(format, decompress) {
    var zlib = require("zlib");
    var parts = [];
    return {
      transform: function (chunk) {
        parts.push(chunk);
      },
      flush: function (controller) {
        var total = 0;
        var buffers = parts.map(function (p) {
          if (Buffer.isBuffer(p)) return p;
          if (p instanceof ArrayBuffer) return Buffer.from(new Uint8Array(p));
          if (ArrayBuffer.isView(p)) return Buffer.from(p.buffer, p.byteOffset, p.byteLength);
          return Buffer.from(String(p), "utf8");
        });
        buffers.forEach(function (b) { total += b.length; });
        var input = Buffer.concat(buffers, total);
        var out;
        if (format === "gzip") out = decompress ? zlib.gunzipSync(input) : zlib.gzipSync(input);
        else if (format === "deflate") out = decompress ? zlib.inflateSync(input) : zlib.deflateSync(input);
        else if (format === "deflate-raw") out = decompress ? zlib.inflateRawSync(input) : zlib.deflateRawSync(input);
        else throw new TypeError("unsupported compression format: " + format);
        var bytes = new Uint8Array(out.length);
        for (var i = 0; i < out.length; i++) bytes[i] = out[i];
        controller.enqueue(bytes);
      },
    };
  }

  function CompressionStream(format) {
    TransformStream.call(this, compressionTransformer(format, false));
  }
  CompressionStream.prototype = Object.create(TransformStream.prototype);
  CompressionStream.prototype.constructor = CompressionStream;
  CompressionStream.prototype[Symbol.toStringTag] = "CompressionStream";
  G.CompressionStream = CompressionStream;

  function DecompressionStream(format) {
    TransformStream.call(this, compressionTransformer(format, true));
  }
  DecompressionStream.prototype = Object.create(TransformStream.prototype);
  DecompressionStream.prototype.constructor = DecompressionStream;
  DecompressionStream.prototype[Symbol.toStringTag] = "DecompressionStream";
  G.DecompressionStream = DecompressionStream;

  // The names node exports from stream/web that kuhl cannot construct. They are
  // here so that require('stream/web') lists what node lists; asking for a byte
  // source or a controller throws.
  function notSupported(name) {
    var fn = function () {
      throw new TypeError(name + " is not available in kuhl");
    };
    Object.defineProperty(fn, "name", { value: name });
    return fn;
  }
  G.ReadableStreamDefaultController = notSupported("ReadableStreamDefaultController");
  G.WritableStreamDefaultController = notSupported("WritableStreamDefaultController");
  G.TransformStreamDefaultController = notSupported("TransformStreamDefaultController");
  G.ReadableStreamBYOBRequest = notSupported("ReadableStreamBYOBRequest");
  G.ReadableByteStreamController = notSupported("ReadableByteStreamController");
})();

// ---- structuredClone and MessageChannel ------------------------------------
// Streams are transferable in node: handing one over without listing it in
// transferList is a DataCloneError, and a transferred stream leaves its
// original locked. MessagePorts hand messages over in the same thread here,
// with a timer between post and delivery.
(function () {
  var G = globalThis;

  function dataCloneError(message) {
    var e = new Error(message);
    e.name = "DataCloneError";
    e.code = 25;
    return e;
  }

  function isStream(v) {
    return v instanceof G.ReadableStream || v instanceof G.WritableStream || v instanceof G.TransformStream;
  }

  function transferStream(orig) {
    if (orig instanceof G.TransformStream) {
      return new G.TransformStream({
        transform: function (chunk, controller) {
          var w = orig.writable.getWriter();
          return w.write(chunk).then(function () {
            return orig.readable.getReader().read();
          }).then(function (row) {
            if (!row.done) controller.enqueue(row.value);
          });
        },
      });
    }
    if (orig instanceof G.WritableStream) {
      var writer = orig.getWriter();
      return new G.WritableStream({
        write: function (chunk) { return writer.write(chunk); },
        close: function () { return writer.close(); },
        abort: function (reason) { return writer.abort(reason); },
      });
    }
    var reader = orig.getReader();
    return new G.ReadableStream({
      pull: function (controller) {
        return reader.read().then(function (row) {
          if (row.done) controller.close();
          else controller.enqueue(row.value);
        });
      },
    });
  }

  // Node's serializer runs out of stack between 1600 (objects) and 3500
  // (maps) levels; goja's recursion through Map.forEach is still fine at 1e5.
  // So the cap sits above node's and answers with node's RangeError.
  var cloneMaxDepth = 10000;

  function cloneValue(v, transfers, seen, depth) {
    if (v === null || v === undefined) return v;
    var t = typeof v;
    if (t === "number" || t === "string" || t === "boolean" || t === "bigint") return v;
    if (t === "symbol" || t === "function") {
      throw dataCloneError("function or symbol cannot be cloned");
    }

    if (isStream(v)) {
      for (var i = 0; i < transfers.length; i++) {
        if (transfers[i] === v) return transferStream(v);
      }
      throw dataCloneError("Object that needs transfer was found in message but not listed in transferList");
    }
    if (typeof v.transfer === "function" && typeof v.byteLength === "number" && v.constructor && v.constructor.name === "ArrayBuffer") {
      for (var j = 0; j < transfers.length; j++) {
        if (transfers[j] === v) return v.transfer(v.byteLength);
      }
      return v.slice(0);
    }
    if (typeof v === "object" && seen.has(v)) return seen.get(v);
    if (depth > cloneMaxDepth) {
      throw new RangeError("Maximum call stack size exceeded");
    }

    if (v instanceof ArrayBuffer || Object.prototype.toString.call(v) === "[object SharedArrayBuffer]") {
      return v.slice ? v.slice(0) : v;
    }
    if (ArrayBuffer.isView(v)) {
      var buf = cloneValue(v.buffer, transfers, seen, depth + 1);
      if (v instanceof DataView) return new DataView(buf, v.byteOffset, v.byteLength);
      return new v.constructor(buf, v.byteOffset, v.length);
    }
    if (v instanceof Date) return new Date(v.getTime());
    if (v instanceof RegExp) return new RegExp(v.source, v.flags);
    if (v instanceof Error) {
      var err = new Error(v.message);
      err.name = v.name;
      return err;
    }

    if (v instanceof Map) {
      var m = new Map();
      seen.set(v, m);
      v.forEach(function (val, key) {
        m.set(cloneValue(key, transfers, seen, depth + 1), cloneValue(val, transfers, seen, depth + 1));
      });
      return m;
    }
    if (v instanceof Set) {
      var st = new Set();
      seen.set(v, st);
      v.forEach(function (val) { st.add(cloneValue(val, transfers, seen, depth + 1)); });
      return st;
    }

    var out = Array.isArray(v) ? [] : {};
    seen.set(v, out);
    var keys = Object.keys(v);
    for (var k = 0; k < keys.length; k++) {
      out[keys[k]] = cloneValue(v[keys[k]], transfers, seen, depth + 1);
    }
    return out;
  }

  G.structuredClone = function (value, options) {
    var transfers = (options && options.transfer) || [];
    return cloneValue(value, transfers, new Map(), 0);
  };

  function MessagePort() {
    this._closed = false;
    this._other = null;
    this._onmessage = null;
    this._listeners = [];
    this._started = false;
  }
  Object.defineProperty(MessagePort.prototype, "onmessage", {
    get: function () { return this._onmessage; },
    set: function (fn) { this._onmessage = fn; this._started = true; },
    enumerable: true,
  });
  MessagePort.prototype.addEventListener = function (type, fn) {
    if (type === "message") {
      this._listeners.push(fn);
      this._started = true;
    }
  };
  MessagePort.prototype.removeEventListener = function (type, fn) {
    if (type !== "message") return;
    var i = this._listeners.indexOf(fn);
    if (i >= 0) this._listeners.splice(i, 1);
  };
  MessagePort.prototype.start = function () { this._started = true; };
  MessagePort.prototype.close = function () { this._closed = true; };
  MessagePort.prototype.ref = function () {};
  MessagePort.prototype.unref = function () {};
  MessagePort.prototype.postMessage = function (value, transferList) {
    if (this._closed) return;
    var other = this._other;
    if (!other) return;
    var data = cloneValue(value, transferList || [], new Map(), 0);
    setTimeout(function () {
      if (other._closed) return;
      var event = { data: data, type: "message", target: other };
      if (typeof other._onmessage === "function") other._onmessage(event);
      var listeners = other._listeners.slice();
      for (var i = 0; i < listeners.length; i++) listeners[i](event);
    }, 0);
  };
  MessagePort.prototype[Symbol.toStringTag] = "MessagePort";
  G.MessagePort = MessagePort;

  function MessageChannel() {
    var a = new MessagePort();
    var b = new MessagePort();
    a._other = b;
    b._other = a;
    this.port1 = a;
    this.port2 = b;
  }
  MessageChannel.prototype[Symbol.toStringTag] = "MessageChannel";
  G.MessageChannel = MessageChannel;

  G.receiveMessageOnPort = function (port) {
    // Messages are delivered on a timer here, so there is no sync queue.
    return undefined;
  };

  // ---- WebAssembly streaming compile ---------------------------------------
  // The Go side owns compile/instantiate; these two await a Response (or a
  // promise of one) and hand its bytes to the synchronous core.
  if (G.WebAssembly) {
    var wasmBytesFrom = function (source) {
      return Promise.resolve(source).then(function (resp) {
        if (!resp || typeof resp.arrayBuffer !== "function") {
          throw new TypeError("WebAssembly streaming compile: argument did not resolve to a Response");
        }
        return resp.arrayBuffer();
      });
    };
    G.WebAssembly.compileStreaming = function (source) {
      return wasmBytesFrom(source).then(function (buf) {
        return G.WebAssembly.compile(buf);
      });
    };
    G.WebAssembly.instantiateStreaming = function (source, imports) {
      return wasmBytesFrom(source).then(function (buf) {
        return G.WebAssembly.instantiate(buf, imports);
      });
    };
  }

  // Object.prototype.toString names these classes, for a subclass too: that is
  // how fetch libraries recognise a URLSearchParams or an AbortSignal.
  ["URL", "URLSearchParams", "TextEncoder", "TextDecoder", "Event", "EventTarget",
    "AbortController", "AbortSignal", "Blob", "File"].forEach(function (name) {
    if (typeof G[name] !== "function") return;
    Object.defineProperty(G[name].prototype, Symbol.toStringTag, { value: name, configurable: true });
  });
})();
