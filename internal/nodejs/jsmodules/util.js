'use strict';

// util, written for what packages ask of it. goja_nodejs brings only format(),
// while jws needs inherits() and the rest of the ecosystem expects inspect(),
// promisify() and the type checks. This module replaces that one.

function inherits(ctor, superCtor) {
  if (typeof ctor !== 'function') {
    throw new TypeError('The "ctor" argument must be of type function');
  }
  if (typeof superCtor !== 'function') {
    throw new TypeError('The "superCtor" argument must be of type function');
  }
  ctor.super_ = superCtor;
  ctor.prototype = Object.create(superCtor.prototype, {
    constructor: { value: ctor, writable: true, configurable: true }
  });
}

function format(f) {
  var args = Array.prototype.slice.call(arguments, 1);
  var at = 0;
  var out = String(f).replace(/%[sdifjoO%]/g, function (m) {
    if (m === '%%') return '%';
    if (at >= args.length) return m;
    var value = args[at++];
    switch (m) {
      case '%s':
        return typeof value === 'string' ? value : inspect(value, { depth: 0 });
      case '%d':
        return String(Number(value));
      case '%i':
        return String(parseInt(value, 10));
      case '%f':
        return String(parseFloat(value));
      case '%j':
        try { return JSON.stringify(value); } catch (e) { return '[Circular]'; }
      default:
        return inspect(value, { depth: 2 });
    }
  });
  for (var i = at; i < args.length; i++) {
    out += ' ' + (typeof args[i] === 'string' ? args[i] : inspect(args[i]));
  }
  return out;
}

function quoteString(s) {
  var out = "'";
  for (var i = 0; i < s.length; i++) {
    var c = s[i];
    if (c === "'") out += "\\'";
    else if (c === '\\') out += '\\\\';
    else if (c === '\n') out += '\\n';
    else if (c === '\t') out += '\\t';
    else if (c === '\r') out += '\\r';
    else out += c;
  }
  return out + "'";
}

// inspect prints a value the way Node's util.inspect does for the plain cases:
// strings with single quotes, arrays with brackets, objects with braces. The
// output is not byte-identical for exotic values (getters, proxies); nothing
// in the packages here depends on that.
function inspect(value, options) {
  options = options || {};
  var seen = [];
  var depth = options.depth === undefined ? 2 : options.depth;

  function render(v, level) {
    if (v === null) return 'null';
    if (v === undefined) return 'undefined';
    var t = typeof v;
    if (t === 'string') return level === 0 ? v : quoteString(v);
    if (t === 'number') return Object.is(v, -0) ? '-0' : String(v);
    if (t === 'bigint') return String(v) + 'n';
    if (t === 'boolean') return String(v);
    if (t === 'symbol') return String(v);
    if (t === 'function') return v.name ? '[Function: ' + v.name + ']' : '[Function (anonymous)]';
    if (seen.indexOf(v) >= 0) return '[Circular]';
    if (level > depth && depth >= 0 && !Array.isArray(v)) return Array.isArray(v) ? '[Array]' : '[Object]';
    seen.push(v);
    var result;
    if (Buffer.isBuffer(v)) {
      result = '<Buffer ' + Array.prototype.map.call(v, function (b) {
        return ('0' + b.toString(16)).slice(-2);
      }).join(' ') + '>';
    } else if (Array.isArray(v)) {
      result = '[ ' + v.map(function (item) { return render(item, level + 1); }).join(', ') + ' ]';
      if (v.length === 0) result = '[]';
    } else if (v instanceof Date) {
      result = v.toISOString();
    } else if (v instanceof Error) {
      result = v.stack || (v.name + ': ' + v.message);
    } else if (v instanceof Map) {
      result = 'Map(' + v.size + ') {}';
    } else if (v instanceof Set) {
      result = 'Set(' + v.size + ') {}';
    } else {
      var keys = Object.keys(v);
      var parts = keys.map(function (key) {
        return /^[A-Za-z_$][A-Za-z0-9_$]*$/.test(key)
          ? key + ': ' + render(v[key], level + 1)
          : quoteString(key) + ': ' + render(v[key], level + 1);
      });
      var name = v.constructor && v.constructor !== Object && v.constructor.name
        ? v.constructor.name + ' '
        : '';
      result = name + (parts.length ? '{ ' + parts.join(', ') + ' }' : '{}');
    }
    seen.pop();
    return result;
  }

  return render(value, 0);
}

function isDeepStrictEqual(a, b) {
  if (Object.is(a, b)) return true;
  if (a === null || b === null || typeof a !== 'object' || typeof b !== 'object') return false;
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  if (a instanceof Date && b instanceof Date) return a.getTime() === b.getTime();
  if (a instanceof RegExp && b instanceof RegExp) return String(a) === String(b);
  var ka = Object.keys(a), kb = Object.keys(b);
  if (ka.length !== kb.length) return false;
  for (var i = 0; i < ka.length; i++) {
    if (!Object.prototype.hasOwnProperty.call(b, ka[i])) return false;
    if (!isDeepStrictEqual(a[ka[i]], b[ka[i]])) return false;
  }
  return true;
}

function promisify(fn) {
  if (typeof fn !== 'function') {
    throw new TypeError('The "original" argument must be of type function');
  }
  if (fn[promisify.custom]) return fn[promisify.custom];
  var wrapped = function () {
    var self = this;
    var args = Array.prototype.slice.call(arguments);
    return new Promise(function (resolve, reject) {
      args.push(function (err, value) {
        if (err) reject(err); else resolve(value);
      });
      fn.apply(self, args);
    });
  };
  if (fn[promisify.custom]) wrapped[promisify.custom] = fn[promisify.custom];
  return wrapped;
}
promisify.custom = Symbol.for('nodejs.util.promisify.custom');

function callbackify(fn) {
  return function () {
    var self = this;
    var args = Array.prototype.slice.call(arguments);
    var cb = args.pop();
    fn.apply(self, args).then(
      function (value) { cb(null, value); },
      function (err) { cb(err || new Error('Promise was rejected with a falsy value')); }
    );
  };
}

function deprecate(fn, message) {
  var warned = false;
  return function () {
    if (!warned) {
      warned = true;
      process.stderr.write('DeprecationWarning: ' + message + '\n');
    }
    return fn.apply(this, arguments);
  };
}

var types = {
  isDate: function (v) { return v instanceof Date; },
  isRegExp: function (v) { return v instanceof RegExp; },
  isNativeError: function (v) { return v instanceof Error; },
  isPromise: function (v) { return v instanceof Promise; },
  isArrayBuffer: function (v) { return v instanceof ArrayBuffer; },
  isTypedArray: function (v) { return v instanceof Uint8Array || v instanceof Int8Array ||
    v instanceof Uint16Array || v instanceof Int16Array || v instanceof Uint32Array ||
    v instanceof Int32Array || v instanceof Float32Array || v instanceof Float64Array; },
  isUint8Array: function (v) { return v instanceof Uint8Array; },
  isMap: function (v) { return v instanceof Map; },
  isSet: function (v) { return v instanceof Set; },
  isFunction: function (v) { return typeof v === 'function'; },
  isString: function (v) { return typeof v === 'string'; },
  isNumber: function (v) { return typeof v === 'number'; },
  isObject: function (v) { return v !== null && typeof v === 'object'; },
  isNullOrUndefined: function (v) { return v === null || v === undefined; }
};

module.exports = {
  inherits: inherits,
  format: format,
  inspect: inspect,
  isDeepStrictEqual: isDeepStrictEqual,
  promisify: promisify,
  callbackify: callbackify,
  deprecate: deprecate,
  types: types,
  debuglog: function () { return function () {}; },
  debug: function () { return function () {}; }
};
