'use strict';

// A small assert, not a copy of Node's. It covers what libraries actually
// call: truthiness, loose and strict equality, a structural deep equal,
// throws and fail. The comparisons are documented as approximations; nothing
// here pretends to be Node's diff output.

function AssertionError(opts) {
  opts = opts || {};
  var message = opts.message || 'Assertion failed';
  var err = new Error(message);
  // Keep the real Error instance (its stack) but give it the AssertionError
  // prototype: code branches on `err instanceof assert.AssertionError`.
  Object.setPrototypeOf(err, AssertionError.prototype);
  err.code = 'ERR_ASSERTION';
  err.actual = opts.actual;
  err.expected = opts.expected;
  err.operator = opts.operator;
  return err;
}
AssertionError.prototype = Object.create(Error.prototype, {
  name: { value: 'AssertionError', writable: true, configurable: true },
  constructor: { value: AssertionError, writable: true, configurable: true }
});

function fail(message) {
  throw AssertionError({ message: message || 'Failed', operator: 'fail' });
}

function assert(value, message) {
  if (!value) {
    throw AssertionError({
      message: message || 'The expression evaluated to a falsy value',
      actual: value,
      operator: '=='
    });
  }
}

assert.ok = assert;

function describe(v) {
  try {
    if (typeof v === 'string') return JSON.stringify(v);
    if (typeof v === 'function') return '[Function: ' + (v.name || 'anonymous') + ']';
    return JSON.stringify(v);
  } catch (e) {
    return String(v);
  }
}

// deepEqualValue compares two values; strict is node's Object.is plus a
// prototype check, loose is == for primitives. Both are approximations of
// node's diff, not of its answers.
function deepEqualValue(a, b, strict) {
  if (strict ? Object.is(a, b) : a === b) return true;
  if (a === null || b === null) return false;
  if (!strict && a !== a && b !== b) return true; // loose: NaN equals NaN
  if (typeof a !== 'object' || typeof b !== 'object') {
    if (strict) return Object.is(a, b);
    return a == b;
  }
  if (typeof a !== typeof b) return false;
  if (strict && Object.getPrototypeOf(a) !== Object.getPrototypeOf(b)) return false;
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  if (a instanceof Date && b instanceof Date) return a.getTime() === b.getTime();
  if (a instanceof RegExp && b instanceof RegExp) return String(a) === String(b);
  var ka = Object.keys(a), kb = Object.keys(b);
  if (ka.length !== kb.length) return false;
  for (var i = 0; i < ka.length; i++) {
    if (!Object.prototype.hasOwnProperty.call(b, ka[i])) return false;
    if (!deepEqualValue(a[ka[i]], b[ka[i]], strict)) return false;
  }
  return true;
}

assert.equal = function (actual, expected, message) {
  if (actual != expected) {
    throw AssertionError({
      message: message || describe(actual) + ' == ' + describe(expected),
      actual: actual, expected: expected, operator: '=='
    });
  }
};

assert.notEqual = function (actual, expected, message) {
  if (actual == expected) {
    throw AssertionError({
      message: message || describe(actual) + ' != ' + describe(expected),
      actual: actual, expected: expected, operator: '!='
    });
  }
};

assert.strictEqual = function (actual, expected, message) {
  if (!Object.is(actual, expected)) {
    throw AssertionError({
      message: message || describe(actual) + ' === ' + describe(expected),
      actual: actual, expected: expected, operator: 'strictEqual'
    });
  }
};

assert.notStrictEqual = function (actual, expected, message) {
  if (Object.is(actual, expected)) {
    throw AssertionError({
      message: message || describe(actual) + ' !== ' + describe(expected),
      actual: actual, expected: expected, operator: 'notStrictEqual'
    });
  }
};

assert.deepEqual = function (actual, expected, message) {
  if (!deepEqualValue(actual, expected, false)) {
    throw AssertionError({
      message: message || describe(actual) + ' deepEqual ' + describe(expected),
      actual: actual, expected: expected, operator: 'deepEqual'
    });
  }
};

assert.deepStrictEqual = function (actual, expected, message) {
  if (!deepEqualValue(actual, expected, true)) {
    throw AssertionError({
      message: message || describe(actual) + ' deepStrictEqual ' + describe(expected),
      actual: actual, expected: expected, operator: 'deepStrictEqual'
    });
  }
};

assert.notDeepEqual = function (actual, expected, message) {
  if (deepEqualValue(actual, expected, false)) {
    throw AssertionError({
      message: message || 'values are deep equal: ' + describe(actual),
      actual: actual, expected: expected, operator: 'notDeepEqual'
    });
  }
};

// matchesExpected follows Node: a function is a class check, a RegExp is
// tested against the message, an object compares its listed properties and a
// plain string is the assertion message.
function matchesExpected(err, expected) {
  if (typeof expected === 'function') return err instanceof expected;
  if (expected instanceof RegExp) return expected.test(String(err && err.message));
  if (expected && typeof expected === 'object') {
    for (var k in expected) {
      var want = expected[k];
      if (want instanceof RegExp) {
        if (!want.test(String(err && err[k]))) return false;
      } else if (!err || err[k] !== want) {
        return false;
      }
    }
    return true;
  }
  return true;
}

assert.throws = function (fn, expected, message) {
  if (typeof expected === 'string' && message === undefined) {
    message = expected;
    expected = undefined;
  }
  var threw = false, caught;
  try { fn(); } catch (e) { threw = true; caught = e; }
  if (!threw) {
    throw AssertionError({ message: message || 'Missing expected exception', operator: 'throws' });
  }
  if (expected !== undefined && !matchesExpected(caught, expected)) {
    throw AssertionError({
      message: message || 'The thrown value did not match the expectation',
      actual: caught, expected: expected, operator: 'throws'
    });
  }
  return caught;
};

assert.doesNotThrow = function (fn, message) {
  try { fn(); } catch (e) {
    throw AssertionError({
      message: message || 'Got unwanted exception: ' + e.message,
      actual: e, operator: 'doesNotThrow'
    });
  }
};

assert.fail = fail;

assert.ifError = function (err) {
  if (err) {
    throw AssertionError({
      message: "ifError got unwanted exception: " + describe(err),
      actual: err, expected: null, operator: "ifError"
    });
  }
};

assert.match = function (value, re, message) {
  if (!re.test(value)) {
    throw AssertionError({
      message: message || describe(value) + ' does not match ' + String(re),
      actual: value, expected: re, operator: 'match'
    });
  }
};

assert.AssertionError = AssertionError;

// assert.strict (and require("assert/strict"), which is the same object):
// node's strict flavour. The functions are shared where they behave the same;
// the loose comparisons are replaced by their strict names.
function makeStrict() {
  function strict(value, message) {
    return assert(value, message);
  }
  Object.keys(assert).forEach(function (k) {
    strict[k] = assert[k];
  });
  strict.equal = assert.strictEqual;
  strict.notEqual = assert.notStrictEqual;
  strict.deepEqual = assert.deepStrictEqual;
  strict.notDeepEqual = assert.notDeepStrictEqual;
  strict.strict = strict;
  strict.strict.strict = strict;
  return strict;
}

var strictAssert = makeStrict();
assert.strict = strictAssert;
strictAssert.strict = strictAssert;
module.exports = assert;
module.exports.default = assert;
