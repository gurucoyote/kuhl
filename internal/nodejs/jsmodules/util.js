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
    if (level > depth && depth >= 0 && !Array.isArray(v)) return '[Object]';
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

// parseArgs is node:util's command-line parser, not a reduced copy: packages
// (and this project's own scripts) pick their arguments with it. The rules are
// node's: --name=value, --name value, -x value, -xvalue, bundled short boolean
// flags, "--" ends option parsing, strict mode refuses what is not declared.
function parseArgs(config) {
  config = config || {};
  var args = config.args === undefined ? process.argv.slice(2) : config.args;
  var options = config.options || {};
  var allowPositionals = config.allowPositionals === true;
  var strict = config.strict !== false;
  var wantTokens = config.tokens === true;

  function fail(code, message) {
    var err = new TypeError(message);
    err.code = code;
    throw err;
  }

  var byShort = {};
  var names = Object.keys(options);
  names.forEach(function (name) {
    var spec = options[name] || {};
    if (spec.short !== undefined) {
      var s = spec.short;
      if (typeof s !== 'string' || s.length !== 1 || s === '-') {
        fail('ERR_INVALID_ARG_VALUE', "'short' option must be exactly one character and not a hyphen");
      }
      if (byShort[s]) {
        fail('ERR_INVALID_ARG_VALUE', "Duplicate short option '" + s + "'");
      }
      byShort[s] = name;
    }
  });

  var values = {};
  var positionals = [];
  var tokens = [];
  var seen = {};
  names.forEach(function (name) {
    var spec = options[name] || {};
    if (spec.default !== undefined) {
      values[name] = spec.multiple && Array.isArray(values[name]) === false
        ? [].concat(spec.default)
        : spec.default;
      if (!spec.multiple) seen[name] = 1;
    }
  });

  function set(name, value, rawName, index, inline) {
    var spec = options[name] || {};
    var isMultiple = spec.multiple === true;
    if (spec.type === 'boolean') {
      if (inline) {
        fail('ERR_PARSE_ARGS_INVALID_OPTION_VALUE',
          "Option '" + rawName + "' does not take an argument");
      }
      value = true;
    }
    if (isMultiple) {
      if (!seen[name]) { values[name] = []; seen[name] = 1; }
      values[name].push(value);
    } else {
      // A second occurrence is not an error: node keeps the last value.
      values[name] = value;
      seen[name] = 1;
    }
    if (wantTokens) tokens.push({ kind: "option", name: name, rawName: rawName, index: index, value: value, inlineValue: !!inline });
  }

  var at = 0;
  while (at < args.length) {
    var arg = String(args[at]);
    var index = at;
    if (arg === '--') {
      if (wantTokens) tokens.push({ kind: 'option-terminator', index: index });
      for (at++; at < args.length; at++) {
        positionals.push(String(args[at]));
        if (wantTokens && !allowPositionals) {
          // node still reports the token; values alone decide the refusal
          tokens.push({ kind: 'positional', index: at, value: String(args[at]) });
        }
      }
      break;
    }
    if (arg.length > 1 && arg[0] === '-') {
      if (arg[1] === '-') {
        var body = arg.slice(2);
        if (body === '') {
          positionals.push(arg);
          at++;
          continue;
        }
        var eq = body.indexOf('=');
        var longName = eq < 0 ? body : body.slice(0, eq);
        var inline = eq >= 0 ? body.slice(eq + 1) : undefined;
        var name = longName;
        if (!Object.prototype.hasOwnProperty.call(options, name)) {
          if (strict) {
            fail('ERR_PARSE_ARGS_UNKNOWN_OPTION', "Unknown option '--" + longName + "'");
          }
          values[name] = inline === undefined ? true : inline;
          if (wantTokens) tokens.push({ kind: 'option', name: name, rawName: "--" + longName, index: index, value: values[name], inlineValue: inline !== undefined });
          at++;
          continue;
        }
        var spec = options[name] || {};
        if (spec.type === 'string') {
          if (inline === undefined) {
            var next = args[at + 1];
            if (next === undefined || (String(next).length > 1 && String(next)[0] === '-')) {
              fail('ERR_PARSE_ARGS_INVALID_OPTION_VALUE', "Option '--" + longName + "' argument is missing");
            }
            inline = String(next);
            at++;
          }
          set(name, inline, "--" + longName, index, false);
        } else {
          set(name, true, "--" + longName, index, inline !== undefined);
        }
        at++;
        continue;
      }
      // short options, possibly bundled: -abc, -ovalue
      var bundle = arg.slice(1);
      var consumed = false;
      for (var k = 0; k < bundle.length; k++) {
        var ch = bundle[k];
        var target = byShort[ch];
        if (!target) {
          if (strict) {
            fail('ERR_PARSE_ARGS_UNKNOWN_OPTION', "Unknown option '-" + ch + "'");
          }
          values[ch] = true;
          if (wantTokens) tokens.push({ kind: 'option', name: ch, rawName: "-" + ch, index: index, value: true, inlineValue: false });
          continue;
        }
        var targetSpec = options[target] || {};
        if (targetSpec.type === 'string') {
          var rest = bundle.slice(k + 1);
          if (rest === '') {
            var following = args[at + 1];
            if (following === undefined || (String(following).length > 1 && String(following)[0] === '-')) {
              fail('ERR_PARSE_ARGS_INVALID_OPTION_VALUE', "Option '-" + ch + "' argument is missing");
            }
            rest = String(following);
            at++;
          }
          set(target, rest, "-" + ch, index, false);
          consumed = true;
          break;
        }
        set(target, true, "-" + ch, index, false);
      }
      at++;
      continue;
    }
    positionals.push(arg);
    if (wantTokens) tokens.push({ kind: 'positional', index: index, value: arg });
    at++;
  }

  if (strict && !allowPositionals && positionals.length > 0) {
    fail('ERR_PARSE_ARGS_UNEXPECTED_POSITIONAL', "Unexpected argument '" + positionals[0] + "'");
  }
  var out = { values: values, positionals: positionals };
  if (wantTokens) out.tokens = tokens;
  return out;
}

// util.types is node:util/types, the same object: packages compare them.
var types = require("util/types");

module.exports = {
  inherits: inherits,
  format: format,
  inspect: inspect,
  isDeepStrictEqual: isDeepStrictEqual,
  promisify: promisify,
  callbackify: callbackify,
  deprecate: deprecate,
  parseArgs: parseArgs,
  types: types,
  debuglog: function () { return function () {}; },
  debug: function () { return function () {}; }
};
