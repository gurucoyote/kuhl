'use strict';

// node:test, the runner packages use for their own tests. Sequential by design:
// one test after the other, subtests awaited, hooks in order. What it does not
// do yet is the reporter's depth (no nested TAP subtests as indented blocks),
// concurrency, or snapshots - each of those is named in the README.

var current = { children: [], hooks: {} };

function defaults() {
  return { before: [], after: [], beforeEach: [], afterEach: [] };
}

function makeContext(record, parent) {
  var ctx;
  ctx = {
    name: record.name,
    diagnostic: function (message) {
      record.diagnostics.push(String(message));
    },
    plan: function (n) {
      record.planned = n;
    },
    // t.test awaits its subtest: the promise settles when the subtest is done,
    // which is what `await t.test(...)` relies on.
    test: function (name, options, fn) {
      // A subtest starts when it is created, as in node: `await t.test(...)`
      // would deadlock if the parent first had to finish. The parent's child
      // phase skips what already ran.
      var child = addTest(record.children, name, options, fn, record);
      child.started = true;
      return runRecord(child, makeContext(child, ctx));
    },
    todo: function (message) {
      record.todo = message || true;
    },
    skip: function (message) {
      record.skip = message || true;
    }
  };
  if (parent) for (var k in parent) if (!(k in ctx)) ctx[k] = parent[k];
  return ctx;
}

function addTest(list, name, options, fn, parent) {
  if (typeof options === 'function') { fn = options; options = undefined; }
  options = options || {};
  var record = {
    name: String(name),
    fn: fn,
    options: options,
    children: [],
    diagnostics: [],
    parent: parent || null,
    skip: options.skip,
    todo: options.todo,
    failed: 0,
    passed: 0
  };
  list.push(record);
  return record;
}

function runHooks(hooks) {
  var chain = Promise.resolve();
  hooks.forEach(function (h) {
    chain = chain.then(function () { return h(); });
  });
  return chain;
}

function runRecord(record, ctx) {
  var started = Date.now();
  if (record.skip) {
    report(record, "ok", " # SKIP " + (typeof record.skip === 'string' ? record.skip : ""));
    return Promise.resolve();
  }
  var body = Promise.resolve();
  if (typeof record.fn === 'function') {
    body = body.then(function () {
      var out = record.fn(ctx);
      if (out && typeof out.then === 'function') return out;
      return undefined;
    });
  }
  body = body.then(function () {
    var chain = Promise.resolve();
    record.children.forEach(function (child) {
      if (child.started) return;
      chain = chain.then(function () { return runRecord(child, makeContext(child, ctx)); });
    });
    return chain;
  });
  return body.then(function () {
    if (record.todo) {
      report(record, "ok", " # TODO " + (typeof record.todo === 'string' ? record.todo : ""));
      return;
    }
    report(record, record.failed ? "not ok" : "ok", "");
    totals.duration += Date.now() - started;
  }, function (err) {
    record.failed++;
    totals.duration += Date.now() - started;
    report(record, "not ok", "", err);
  });
}

var totals = { tests: 0, pass: 0, fail: 0, skipped: 0, todo: 0, duration: 0 };

function pad(n) { return String(n).padStart(3, " "); }

function report(record, ok, suffix, err) {
  totals.tests++;
  if (ok === "ok") {
    if (suffix.indexOf("SKIP") >= 0) totals.skipped++;
    else if (suffix.indexOf("TODO") >= 0) totals.todo++;
    else totals.pass++;
  } else {
    totals.fail++;
  }
  var line = ok + " " + totals.tests + " - " + record.name + suffix;
  console.log(line);
  if (err) {
    var message = err && err.message ? err.message : String(err);
    console.log("  ---");
    console.log("  error: |");
    String(message).split("\n").forEach(function (l) { console.log("    " + l); });
    console.log("  ...");
  }
  record.diagnostics.forEach(function (d) {
    console.log("  # " + d);
  });
}

var root = { name: "", children: [], hooks: defaults(), entries: [] };

function test(name, options, fn) {
  var record = addTest(root.children, name, options, fn, null);
  root.entries.push({ kind: "test", record: record });
  return record;
}
test.skip = function (name, options, fn) {
  if (typeof options === 'function') { fn = options; options = undefined; }
  var record = addTest(root.children, name, Object.assign({}, options || {}, { skip: true }), fn, null);
  root.entries.push({ kind: "test", record: record });
  return record;
};
test.todo = function (name, options, fn) {
  if (typeof options === 'function') { fn = options; options = undefined; }
  var record = addTest(root.children, name, Object.assign({}, options || {}, { todo: true }), fn, null);
  root.entries.push({ kind: "test", record: record });
  return record;
};
test.only = test;

function describe(name, options, fn) {
  if (typeof options === 'function') { fn = options; options = undefined; }
  var suite = { name: String(name), children: [], hooks: defaults(), parent: null, options: options || {} };
  root.entries.push({ kind: "suite", suite: suite });
  var previous = current;
  current = suite;
  try { fn(); } finally { current = previous; }
  return suite;
}
describe.skip = function (name, options, fn) {
  if (typeof options === 'function') { fn = options; options = undefined; }
  var suite = { name: String(name), children: [], hooks: defaults(), skip: true };
  root.entries.push({ kind: "suite", suite: suite });
  return suite;
};
describe.only = describe;

["before", "after", "beforeEach", "afterEach"].forEach(function (name) {
  exports[name] = function (fn) { current.hooks[name].push(fn); };
});

function it(name, options, fn) {
  return addTest(current.children, name, options, fn, null);
}
it.skip = function (name, options, fn) {
  if (typeof options === 'function') { fn = options; options = undefined; }
  return addTest(current.children, name, Object.assign({}, options || {}, { skip: true }), fn, null);
};
it.todo = it.skip;
it.only = it;

// run walks the tests registered so far: node starts them when the file ends.
function run() {
  console.log("TAP version 13");
  var chain = Promise.resolve();
  // Declarations run in file order: a suite sits where it was declared, and a
  // test after it sees its hooks already run.
  root.entries.forEach(function (entry) {
    if (entry.kind === "test") {
      chain = chain.then(function () { return runRecord(entry.record, makeContext(entry.record, null)); });
      return;
    }
    var suite = entry.suite;
    if (suite.skip) {
      chain = chain.then(function () {
        totals.tests++;
        totals.skipped++;
        console.log("ok " + totals.tests + " - " + suite.name + " # SKIP");
      });
      return;
    }
    chain = chain.then(function () {
      return runHooks(suite.hooks.before).then(function () {
        var inner = Promise.resolve();
        suite.children.forEach(function (record) {
          inner = inner.then(function () {
            return runHooks(suite.hooks.beforeEach)
              .then(function () { return runRecord(record, makeContext(record, null)); })
              .then(function () { return runHooks(suite.hooks.afterEach); },
                function () { return runHooks(suite.hooks.afterEach); });
          });
        });
        return inner.then(function () { return runHooks(suite.hooks.after); });
      });
    });
  });
  return chain.then(function () {
    console.log("1.." + totals.tests);
    console.log("# tests " + totals.tests);
    console.log("# suites " + root.entries.filter(function (e) { return e.kind === "suite"; }).length);
    console.log("# pass " + totals.pass);
    console.log("# fail " + totals.fail);
    console.log("# cancelled 0");
    console.log("# skipped " + totals.skipped);
    console.log("# todo " + totals.todo);
    console.log("# duration_ms " + totals.duration);
    if (totals.fail > 0) process.exitCode = 1;
  });
}

// The file itself is the test file: registration happens as it loads, and the
// run starts after the last synchronous statement. A 0 ms timer is the seam:
// node's runner starts in the same place.
setTimeout(function () {
  run();
}, 0);

exports.test = test;
exports.describe = describe;
exports.it = it;
exports.suite = describe;
exports.run = run;
exports.default = test;
