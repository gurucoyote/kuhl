// console for the node shim. Node's console is mostly util.inspect plus a
// stream, so this file reimplements the parts a script can observe: one line
// per call, top-level strings bare, everything else inspected.
(function () {
  'use strict';

  function inspect(value, top) {
    if (typeof value === 'string') {
      return top ? value : JSON.stringify(value);
    }
    if (value === null) return 'null';
    if (value === undefined) return 'undefined';
    if (typeof value === 'number') {
      return Object.is(value, -0) ? '-0' : String(value);
    }
    if (typeof value === 'bigint') return String(value) + 'n';
    if (typeof value === 'boolean') return String(value);
    if (typeof value === 'function') {
      return '[Function: ' + (value.name || 'anonymous') + ']';
    }
    if (typeof value === 'symbol') return String(value);
    if (value instanceof Error) return value.stack || String(value);
    // Before toJSON: a Buffer has one now, and Node prints <Buffer ..> here.
    if (typeof Buffer === 'function' && Buffer.isBuffer(value)) {
      var hex = Array.prototype.slice.call(value, 0, 50).map(function (b) {
        return (b < 16 ? '0' : '') + b.toString(16);
      }).join(' ');
      var more = value.length - 50;
      if (more > 0) hex += ' ... ' + more + ' more byte' + (more > 1 ? 's' : '');
      return '<Buffer ' + hex + '>';
    }
    if (typeof value.toJSON === 'function') {
      try { return JSON.stringify(value, null, 2); } catch (e) { /* fall through */ }
    }
    if (Array.isArray(value)) {
      if (value.length === 0) return '[]';
      return '[ ' + value.map(function (v) { return inspect(v, false); }).join(', ') + ' ]';
    }
    try {
      var s = JSON.stringify(value, null, 2);
      if (s !== undefined) return s;
    } catch (e) { /* circular */ }
    return String(value);
  }

  function format(args) {
    if (args.length === 0) return '';
    var first = args[0];
    if (typeof first !== 'string') {
      return Array.prototype.map.call(args, function (a) { return inspect(a, true); }).join(' ');
    }
    var i = 1;
    var out = first.replace(/%[sdifjoO%]/g, function (m) {
      if (m === '%%') return '%';
      if (i >= args.length) return m;
      var a = args[i++];
      switch (m) {
        case '%s': return typeof a === 'string' ? a : inspect(a, true);
        case '%d': return String(Number(a));
        case '%i': return String(parseInt(a, 10));
        case '%f': return String(parseFloat(a));
        case '%j':
          try { return JSON.stringify(a); } catch (e) { return '[Circular]'; }
        default: return inspect(a, true);
      }
    });
    while (i < args.length) out += ' ' + inspect(args[i++], true);
    return out;
  }

  function write(stream, line) {
    stream.write(line + '\n');
  }

  var console = {
    log: function () { write(process.stdout, format(arguments)); },
    info: function () { write(process.stdout, format(arguments)); },
    debug: function () { write(process.stdout, format(arguments)); },
    warn: function () { write(process.stderr, format(arguments)); },
    error: function () { write(process.stderr, format(arguments)); },
    dir: function (value) { write(process.stdout, inspect(value, true)); },
    trace: function () {
      var e = new Error(format(arguments));
      write(process.stderr, (e.stack || String(e)).replace(/^Error: ?/, 'Trace: '));
    },
    assert: function (ok) {
      if (!ok) {
        var rest = Array.prototype.slice.call(arguments, 1);
        write(process.stderr, 'Assertion failed' + (rest.length ? ': ' + format(rest) : ''));
      }
    },
    time: function (label) { timers[label || 'default'] = Date.now(); },
    timeEnd: function (label) {
      var key = label || 'default';
      if (timers[key] !== undefined) {
        write(process.stdout, key + ': ' + (Date.now() - timers[key]) + 'ms');
        delete timers[key];
      }
    }
  };

  var timers = {};

  Object.defineProperty(globalThis, 'console', {
    value: console,
    writable: true,
    configurable: true,
    enumerable: false
  });
})();
