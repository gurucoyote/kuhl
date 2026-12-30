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
// flags, "--" ends option parsing, strict mode refuses what is not declared,
// allowNegative turns --no-name into name: false. The phases follow node's
// lib/internal/util/parse_args so tokens and errors come out the same.
function parseArgs(config) {
  config = config === undefined ? {} : config;
  var own = function (obj, key) {
    return obj !== null && typeof obj === 'object' && Object.prototype.hasOwnProperty.call(obj, key) ? obj[key] : undefined;
  };
  var orDefault = function (v, d) { return v === undefined || v === null ? d : v; };
  var args = orDefault(own(config, 'args'), process.argv.slice(2));
  var strict = orDefault(own(config, 'strict'), true);
  var allowPositionals = orDefault(own(config, 'allowPositionals'), !strict);
  var wantTokens = orDefault(own(config, 'tokens'), false);
  var allowNegative = orDefault(own(config, 'allowNegative'), false);
  var options = orDefault(own(config, 'options'), {});

  function fail(code, message) {
    var err = new TypeError(message);
    err.code = code;
    throw err;
  }
  function badType(name, what, value) {
    fail('ERR_INVALID_ARG_TYPE', 'The "' + name + '" property must be ' + what + '. Received ' + inspect(value));
  }
  var isBool = function (v) { return typeof v === 'boolean'; };
  var isString = function (v) { return typeof v === 'string'; };
  var isObject = function (v) { return v !== null && typeof v === 'object' && !Array.isArray(v); };

  if (!Array.isArray(args)) badType('args', 'an instance of Array', args);
  [['strict', strict], ['allowPositionals', allowPositionals], ['tokens', wantTokens],
    ['allowNegative', allowNegative]].forEach(function (pair) {
    if (!isBool(pair[1])) badType(pair[0], 'of type boolean', pair[1]);
  });
  if (!isObject(options)) badType('options', 'of type object', options);
  var names = Object.keys(options);
  names.forEach(function (name) {
    var spec = options[name];
    var path = 'options.' + name;
    if (!isObject(spec)) badType(path, 'of type object', spec);
    var type = own(spec, 'type');
    if (type !== 'string' && type !== 'boolean') badType(path + '.type', "one of: 'string', 'boolean'", type);
    if (Object.prototype.hasOwnProperty.call(spec, 'short')) {
      if (!isString(spec.short)) badType(path + '.short', 'of type string', spec.short);
      if (spec.short.length !== 1) {
        fail('ERR_INVALID_ARG_VALUE', "The property '" + path + ".short' must be a single character. Received " + inspect(spec.short));
      }
    }
    var multiple = own(spec, 'multiple');
    if (Object.prototype.hasOwnProperty.call(spec, 'multiple') && !isBool(multiple)) {
      badType(path + '.multiple', 'of type boolean', multiple);
    }
    var def = own(spec, 'default');
    if (def !== undefined) {
      var check = type === 'string' ? isString : isBool;
      if (multiple ? !(Array.isArray(def) && def.every(check)) : !check(def)) {
        badType(path + '.default', multiple ? 'an instance of Array of ' + type : 'of type ' + type, def);
      }
    }
  });

  var optionType = function (name) { return own(own(options, name), 'type'); };
  var longFor = function (ch) {
    for (var k = 0; k < names.length; k++) {
      if (own(options[names[k]], 'short') === ch) return names[k];
    }
    return ch;
  };

  // Phase 1, as in node: turn args into tokens without judging them. A string
  // option takes the next argument whatever it looks like; strict mode
  // complains about a dash value afterwards.
  var tokens = [];
  var rest = args.slice();
  var index = -1;
  var groupCount = 0;
  while (rest.length > 0) {
    var arg = rest.shift();
    var next = rest[0];
    if (groupCount > 0) groupCount--;
    else index++;
    var value, inlineValue, name, eq;
    if (arg === '--') {
      tokens.push({ kind: 'option-terminator', index: index });
      rest.forEach(function (a) { tokens.push({ kind: 'positional', index: ++index, value: a }); });
      break;
    }
    var shortForm = arg.length >= 2 && arg[0] === '-' && arg[1] !== '-';
    if (shortForm && arg.length === 2) {
      name = longFor(arg[1]);
      value = inlineValue = undefined;
      if (optionType(name) === 'string' && next !== undefined && next !== null) {
        value = rest.shift();
        inlineValue = false;
      }
      tokens.push({ kind: 'option', name: name, rawName: arg, index: index, value: value, inlineValue: inlineValue });
      if (value !== undefined && value !== null) index++;
      continue;
    }
    if (shortForm) {
      name = longFor(arg[1]);
      if (optionType(name) === 'string') {
        tokens.push({ kind: 'option', name: name, rawName: '-' + arg[1], index: index, value: arg.slice(2), inlineValue: true });
        continue;
      }
      // -abfFILE is -a -b -fFILE: the group shares the index of its argument
      var expanded = [];
      for (var k = 1; k < arg.length; k++) {
        if (optionType(longFor(arg[k])) !== 'string' || k === arg.length - 1) {
          expanded.push('-' + arg[k]);
        } else {
          expanded.push('-' + arg.slice(k));
          break;
        }
      }
      rest.unshift.apply(rest, expanded);
      groupCount = expanded.length;
      continue;
    }
    if (arg.length > 2 && arg.slice(0, 2) === '--') {
      eq = arg.indexOf('=', 3);
      if (eq < 0) {
        name = arg.slice(2);
        value = inlineValue = undefined;
        if (optionType(name) === 'string' && next !== undefined && next !== null) {
          value = rest.shift();
          inlineValue = false;
        }
        tokens.push({ kind: 'option', name: name, rawName: arg, index: index, value: value, inlineValue: inlineValue });
        if (value !== undefined && value !== null) index++;
      } else {
        name = arg.slice(2, eq);
        tokens.push({ kind: 'option', name: name, rawName: '--' + name, index: index, value: arg.slice(eq + 1), inlineValue: true });
      }
      continue;
    }
    tokens.push({ kind: 'positional', index: index, value: arg });
  }

  // Phase 2: check (strict) and store. values has no prototype, like node's,
  // so an option named "constructor" or "toString" is just a key.
  var values = Object.create(null);
  var positionals = [];
  tokens.forEach(function (token) {
    if (token.kind === 'positional') {
      if (!allowPositionals) {
        fail('ERR_PARSE_ARGS_UNEXPECTED_POSITIONAL',
          "Unexpected argument '" + token.value + "'. This command does not take positional arguments");
      }
      positionals.push(token.value);
      return;
    }
    if (token.kind !== 'option') return;
    var negated = allowNegative && token.name.slice(0, 3) === 'no-';
    if (strict) {
      var known = token.name;
      if (!Object.prototype.hasOwnProperty.call(options, known)) {
        known = negated ? token.name.slice(3) : null;
        if (known === null || !Object.prototype.hasOwnProperty.call(options, known) || optionType(known) !== 'boolean') {
          fail('ERR_PARSE_ARGS_UNKNOWN_OPTION', "Unknown option '" + token.rawName + "'" + (allowPositionals
            ? ". To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- " + JSON.stringify(token.rawName)
            : '')); // sic: node's text has no closing quote
        }
      }
      var short = own(options[known], 'short');
      var label = (short ? '-' + short + ', ' : '') + '--' + known;
      var type = optionType(known);
      if (type === 'string' && typeof token.value !== 'string') {
        fail('ERR_PARSE_ARGS_INVALID_OPTION_VALUE', "Option '" + label + " <value>' argument missing");
      }
      if (type === 'boolean' && token.value !== undefined && token.value !== null) {
        fail('ERR_PARSE_ARGS_INVALID_OPTION_VALUE', "Option '" + label + "' does not take an argument");
      }
      var v = token.value;
      if (!token.inlineValue && typeof v === 'string' && v.length > 1 && v[0] === '-') {
        var example = token.rawName.slice(0, 2) === '--'
          ? "'" + token.rawName + "=-XYZ'"
          : "'--" + token.name + "=-XYZ' or '" + token.rawName + "-XYZ'";
        fail('ERR_PARSE_ARGS_INVALID_OPTION_VALUE', "Option '" + token.rawName + "' argument is ambiguous.\n" +
          "Did you forget to specify the option argument for '" + token.rawName + "'?\n" +
          'To specify an option argument starting with a dash use ' + example + '.');
      }
    }
    if (token.name === '__proto__') return;
    var stored = token.value === undefined || token.value === null ? true : token.value;
    if (negated && token.value === undefined) {
      token.name = token.name.slice(3);
      stored = false;
    }
    if (own(own(options, token.name), 'multiple')) {
      if (values[token.name]) values[token.name].push(stored);
      else values[token.name] = [stored];
    } else {
      values[token.name] = stored;
    }
  });

  // Phase 3: defaults only for what the arguments left out, after the parsed
  // keys, as in node.
  names.forEach(function (name) {
    var def = own(options[name], 'default');
    if (def !== undefined && values[name] === undefined && name !== '__proto__') values[name] = def;
  });

  var out = { values: values, positionals: positionals };
  if (wantTokens) out.tokens = tokens;
  return out;
}

// util.types is node:util/types, the same object: packages compare them.
var types = require("util/types");

module.exports = {
  inherits: inherits,
  format: format,
  // The options colour inspected values; format() here never colours.
  formatWithOptions: function (options) { return format.apply(null, Array.prototype.slice.call(arguments, 1)); },
  inspect: inspect,
  isDeepStrictEqual: isDeepStrictEqual,
  promisify: promisify,
  callbackify: callbackify,
  deprecate: deprecate,
  parseArgs: parseArgs,
  types: types,
  TextDecoder: globalThis.TextDecoder,
  TextEncoder: globalThis.TextEncoder,
  debuglog: function () { return function () {}; },
  debug: function () { return function () {}; }
};
