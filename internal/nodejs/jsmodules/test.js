'use strict';

// node:test, the runner packages use for their own tests. Loading the file
// builds a tree (root suite -> suites and tests, hooks per suite); the run walks
// it one node after the other and prints TAP shaped like node's: each node opens
// with "# Subtest:", children are indented four spaces per level, and a node's
// test point follows its children. Sequential by design: no concurrency, no
// snapshots, no other reporters, no --test-only.

var assert = require('assert');

function Node(kind, name, options, fn, parent) {
  this.kind = kind;
  this.name = name;
  this.options = options;
  this.fn = fn;
  this.parent = parent;
  this.depth = parent ? parent.depth + 1 : -1;
  this.children = [];
  this.hooks = { before: [], after: [], beforeEach: [], afterEach: [] };
  this.skip = options.skip;
  this.todo = options.todo;
  this.error = null;
  this.cancelled = false;
  this.blocked = null;
  this.reported = 0;
  this.asserts = 0;
  this.subtests = [];
  this.diagnostics = [];
}

var root = new Node('suite', '<root>', {}, null, null);
var current = root; // the suite whose describe callback is running
var totals = { tests: 0, suites: 0, pass: 0, fail: 0, cancelled: 0, skipped: 0, todo: 0 };
var startedAt = 0;
var started = false;
var done = false;

// The loop drained with tests still pending: node cancels them and still
// prints the summary. abortPromise takes part in every race below.
var aborted = null;
var abortRun;
var abortPromise = new Promise(function (_, reject) { abortRun = reject; });
abortPromise.catch(function () {});
process.on('beforeExit', function () {
  if (!started || done || aborted) return;
  aborted = cancellation('Promise resolution is still pending but the event loop has already resolved');
  abortRun(aborted);
});

function cancellation(message) {
  var err = new Error(message);
  err.cancelled = true;
  return err;
}

// args accepts node's shapes: (name, options, fn), (name, fn), (fn), (options, fn).
function args(name, options, fn) {
  if (typeof name === 'function') { fn = name; options = undefined; name = fn.name; }
  else if (name && typeof name === 'object') { fn = options; options = name; name = fn && fn.name; }
  else if (typeof options === 'function') { fn = options; options = undefined; }
  return { name: String(name || '<anonymous>'), options: options || {}, fn: fn };
}

function print(depth, line) {
  console.log('    '.repeat(Math.max(depth, 0)) + line);
}

// guard runs fn and settles with it, unless the run was aborted or the
// timeout passed first; a timeout aborts the test's signal.
function guard(fn, node, timeout) {
  var timer;
  var racers = [abortPromise, Promise.resolve().then(fn)];
  if (timeout > 0 && timeout !== Infinity) {
    racers.push(new Promise(function (_, reject) {
      timer = setTimeout(function () {
        var err = cancellation('test timed out after ' + timeout + 'ms');
        if (node.controller) node.controller.abort(err);
        reject(err);
      }, timeout);
    }));
  }
  return Promise.race(racers).finally(function () { clearTimeout(timer); });
}

function runHooks(list, ctx, node) {
  return list.reduce(function (chain, hook) {
    return chain.then(function () { return guard(function () { return hook(ctx); }, node); });
  }, Promise.resolve());
}

// inherited collects a hook kind from every ancestor: beforeEach outermost
// first, afterEach innermost first, as node runs them (subtests included).
function inherited(node, kind) {
  var lists = [];
  for (var p = node.parent; p; p = p.parent) lists.push(p.hooks[kind]);
  if (kind === 'beforeEach') lists.reverse();
  return [].concat.apply([], lists);
}

function blockedBy(node) {
  if (aborted) return aborted;
  for (var p = node; p; p = p.parent) if (p.blocked) return p.blocked;
  return null;
}

function fail(node, err) {
  if (node.error) return;
  node.error = err;
  node.cancelled = !!(err && err.cancelled);
}

function failedChildren(node) {
  var n = node.children.filter(function (c) { return c.error && !c.todo; }).length;
  return n ? new Error(n + ' subtest' + (n > 1 ? 's' : '') + ' failed') : null;
}

function countingAssert(node) {
  var out = {};
  Object.keys(assert).forEach(function (k) {
    if (typeof assert[k] !== 'function' || !/^[a-z]/.test(k)) return;
    out[k] = function () {
      node.asserts++;
      return assert[k].apply(assert, arguments);
    };
  });
  return out;
}

function makeContext(node) {
  node.controller = new AbortController();
  return {
    name: node.name,
    signal: node.controller.signal,
    assert: countingAssert(node),
    diagnostic: function (message) { node.diagnostics.push(String(message)); },
    plan: function (n) { node.planned = n; },
    todo: function (message) { node.todo = message === undefined ? true : message; },
    skip: function (message) { node.skip = message === undefined ? true : message; },
    after: function (fn) { node.hooks.after.push(fn); },
    beforeEach: function (fn) { node.hooks.beforeEach.push(fn); },
    afterEach: function (fn) { node.hooks.afterEach.push(fn); },
    // A subtest starts when it is created: `await t.test(...)` would deadlock
    // if the parent first had to finish. The parent waits for it either way.
    // shortcut: subtests started without await run interleaved and their TAP
    // lines mix; serialise them if a package relies on that.
    test: function (name, options, fn) {
      var a = args(name, options, fn);
      var child = new Node('test', a.name, a.options, a.fn, node);
      node.children.push(child);
      var p = runTest(child);
      node.subtests.push(p);
      return p;
    }
  };
}

function runTest(node) {
  print(node.depth, '# Subtest: ' + node.name);
  var stop = blockedBy(node);
  if (stop) fail(node, stop);
  if (node.skip || stop) return Promise.resolve(finish(node));
  var ctx = makeContext(node);
  var onError = function (err) { fail(node, err); };
  return runHooks(inherited(node, 'beforeEach'), ctx, node)
    .then(function () { return guard(function () { return node.fn && node.fn(ctx); }, node, node.options.timeout); })
    .then(function () { return Promise.all(node.subtests); })
    .then(function () {
      var err = failedChildren(node);
      if (err) throw err;
      var got = node.asserts + node.children.length;
      if (node.planned !== undefined && got !== node.planned) {
        throw new Error('plan expected ' + node.planned + ' assertions but received ' + got);
      }
    })
    .catch(onError)
    .then(function () { return runHooks(node.hooks.after, ctx, node); })
    .catch(onError)
    .then(function () { return runHooks(inherited(node, 'afterEach'), ctx, node); })
    .catch(onError)
    .then(function () { finish(node); });
}

function runSuite(suite) {
  if (suite !== root) print(suite.depth, '# Subtest: ' + suite.name);
  if (suite.skip) return Promise.resolve(finish(suite));
  var ctx = { name: suite.name };
  var setup = blockedBy(suite) ? Promise.resolve() : runHooks(suite.hooks.before, ctx, suite);
  return setup
    .catch(function (err) {
      // node cancels every test of a suite whose before hook failed
      suite.blocked = err;
      err.cancelled = true;
      fail(suite, err);
    })
    .then(function () {
      return suite.children.reduce(function (chain, child) {
        return chain.then(function () { return child.kind === 'suite' ? runSuite(child) : runTest(child); });
      }, Promise.resolve());
    })
    .then(function () { return runHooks(suite.hooks.after, ctx, suite); })
    .catch(function (err) { fail(suite, err); })
    .then(function () {
      var err = failedChildren(suite);
      if (err) fail(suite, err);
      if (suite !== root) finish(suite);
    });
}

function directive(value) {
  return typeof value === 'string' && value ? ' ' + value : '';
}

function finish(node) {
  if (node.reported) print(node.depth + 1, '1..' + node.reported);
  var suffix = node.skip ? ' # SKIP' + directive(node.skip) : node.todo ? ' # TODO' + directive(node.todo) : '';
  print(node.depth, (node.error ? 'not ok ' : 'ok ') + ++node.parent.reported + ' - ' + node.name + suffix);
  if (node.error) {
    var message = node.error && node.error.message ? node.error.message : String(node.error);
    print(node.depth, '  ---');
    print(node.depth, '  error: |');
    String(message).split('\n').forEach(function (l) { print(node.depth, '    ' + l); });
    print(node.depth, '  ...');
  }
  node.diagnostics.forEach(function (d) { print(node.depth, '# ' + d); });

  if (node.kind === 'suite') totals.suites++;
  else {
    totals.tests++;
    if (node.skip) totals.skipped++;
    else if (node.todo) totals.todo++;
    else if (node.cancelled) totals.cancelled++;
    else if (node.error) totals.fail++;
    else totals.pass++;
  }
}

// run walks the tree registered so far: node starts it when the file ends.
function run() {
  if (started) return Promise.resolve();
  started = true;
  startedAt = Date.now();
  console.log('TAP version 13');
  return runSuite(root).then(function () {
    done = true;
    print(0, '1..' + root.reported);
    Object.keys(totals).forEach(function (k) { console.log('# ' + k + ' ' + totals[k]); });
    console.log('# duration_ms ' + (Date.now() - startedAt));
    if (totals.fail > 0 || totals.cancelled > 0) process.exitCode = 1;
  });
}

function test(name, options, fn) {
  var a = args(name, options, fn);
  current.children.push(new Node('test', a.name, a.options, a.fn, current));
}

function describe(name, options, fn) {
  var a = args(name, options, fn);
  var suite = new Node('suite', a.name, a.options, a.fn, current);
  current.children.push(suite);
  var previous = current;
  current = suite;
  try { if (typeof a.fn === 'function') a.fn({ name: suite.name }); } finally { current = previous; }
}

[test, describe].forEach(function (register) {
  ['skip', 'todo'].forEach(function (flag) {
    register[flag] = function (name, options, fn) {
      var a = args(name, options, fn);
      var extra = {};
      extra[flag] = true;
      register(a.name, Object.assign({}, a.options, extra), a.fn);
    };
  });
  register.only = register;
});

['before', 'after', 'beforeEach', 'afterEach'].forEach(function (kind) {
  exports[kind] = function (fn) { current.hooks[kind].push(fn); };
});

// The file itself is the test file: registration happens as it loads, and the
// run starts after the last synchronous statement. A 0 ms timer is the seam:
// node's runner starts in the same place.
// Only a file that registered something gets a report: node prints nothing
// for a bare require("node:test").
setTimeout(function () { if (root.children.length) run(); }, 0);

// As in node, the module is the test function itself, carrying the rest.
var hooks = {};
['before', 'after', 'beforeEach', 'afterEach'].forEach(function (kind) { hooks[kind] = exports[kind]; });
module.exports = Object.assign(test, hooks, {
  test: test,
  it: test,
  describe: describe,
  suite: describe,
  run: run,
  default: test
});
