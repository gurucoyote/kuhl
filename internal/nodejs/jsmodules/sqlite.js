// node:sqlite: node's synchronous SQLite API over the engine in
// internal/sqlite3 (globalThis.__kuhlSqlite).
//
// Covered: DatabaseSync (open, close, exec, prepare, location), StatementSync
// (run, get, all, iterate, columns, setAllowBareNamedParameters,
// setAllowUnknownNamedParameters, setReadBigInts, setReturnArrays), the
// module-level backup() and constants.
//
// Not covered, and honest about it: createFunction, loadExtension,
// applyChangeset/createSession, createTagStore, aggregate, serialize and
// deserialize raise ERR_SQLITE_UNSUPPORTED instead of pretending. Session is
// exported because node exports it, and constructing one raises.
//
// Rows come from Go as {types, values}: integers travel as decimal digits, so
// a 64-bit value never passes through a double. By default they become Numbers
// and a value outside the safe range throws ERR_OUT_OF_RANGE, as in node;
// setReadBigInts(true) makes them BigInt.
"use strict";

var bridge = typeof __kuhlSqlite !== "undefined" ? __kuhlSqlite : null;

function fail(e) {
  var err = new Error(e.message === undefined ? String(e) : e.message);
  // SQLITE_MISUSE (21) is node's ERR_INVALID_STATE; everything else is the
  // engine's own failure.
  err.code = e.errcode === 21 ? "ERR_INVALID_STATE" : "ERR_SQLITE_ERROR";
  if (e.errcode !== undefined) err.errcode = e.errcode;
  return err;
}

function check(r) {
  if (r && typeof r === "object" && r.__error === true) throw fail(r);
  return r;
}

function unsupported(what) {
  var err = new Error(what + " is not implemented in kuhl's node:sqlite");
  err.code = "ERR_SQLITE_UNSUPPORTED";
  return err;
}

var constants = {
  SQLITE_OK: 0,
  SQLITE_DENY: 1,
  SQLITE_IGNORE: 2,
  SQLITE_CHANGESET_OMIT: 0,
  SQLITE_CHANGESET_REPLACE: 1,
  SQLITE_CHANGESET_ABORT: 2,
  SQLITE_CHANGESET_DATA: 1,
  SQLITE_CHANGESET_NOTFOUND: 2,
  SQLITE_CHANGESET_CONFLICT: 3,
  SQLITE_CHANGESET_CONSTRAINT: 4,
  SQLITE_CHANGESET_FOREIGN_KEY: 5,
  SQLITE_CHANGESET_APPLY: 0,
  SQLITE_CHANGESET_CLOSE: 1,
  SQLITE_CHANGESET_DONE: 2,
};

function rowFrom(p, bigints, arrays) {
  var types = p.types;
  var values = p.values;
  var out = arrays ? [] : {};
  var cols = p.columns;
  for (var i = 0; i < types.length; i++) {
    var t = types[i];
    var v = values[i];
    if (t === "i") {
      if (bigints) {
        v = BigInt(v);
      } else {
        v = Number(v);
        if (!Number.isSafeInteger(v)) {
          var err = new RangeError("Value is too large to be represented as a JavaScript number: " + values[i]);
          err.code = "ERR_OUT_OF_RANGE";
          throw err;
        }
      }
    } else if (t === "b") {
      v = new Uint8Array(v);
    }
    if (arrays) out.push(v);
    else out[cols[i]] = v;
  }
  return out;
}

function StatementSync(db, prep) {
  this._db = db;
  this._id = prep.id;
  this._params = prep.params || [];
  this._bigints = false;
  this._arrays = false;
  this._bare = true;
  this._unknown = false;
}

StatementSync.prototype.setAllowBareNamedParameters = function (enabled) {
  this._bare = !!enabled;
};

// Unknown keys are an error by default, as in node; with this set they are
// dropped, which leaves the parameter unbound (NULL).
StatementSync.prototype.setAllowUnknownNamedParameters = function (enabled) {
  this._unknown = !!enabled;
};

StatementSync.prototype.setReadBigInts = function (enabled) {
  this._bigints = !!enabled;
};

StatementSync.prototype.setReturnArrays = function (enabled) {
  this._arrays = !!enabled;
};

// _bind takes the call's arguments: either one object of named parameters or
// positional values.
StatementSync.prototype._bind = function (args) {
  var i, j;
  if (args.length === 1 && args[0] !== null && typeof args[0] === "object" &&
      !(args[0] instanceof Uint8Array) && !Buffer.isBuffer(args[0])) {
    var obj = args[0];
    var keys = Object.keys(obj);
    for (i = 0; i < keys.length; i++) {
      var key = keys[i];
      var tried = [key];
      if (this._bare && key.charAt(0) !== ":" && key.charAt(0) !== "@" && key.charAt(0) !== "$") {
        tried.push(":" + key, "@" + key, "$" + key);
      }
      var bound = false;
      for (j = 0; j < tried.length; j++) {
        if (check(bridge.bindName(this._id, tried[j], obj[key])) === true) {
          bound = true;
          break;
        }
      }
      if (!bound && !this._unknown) {
        var err = new Error("Unknown named parameter '" + key + "'");
        err.code = "ERR_INVALID_STATE";
        throw err;
      }
    }
    return;
  }
  var want = this._params.length;
  if (args.length > want) {
    // node answers this through SQLite ("column index out of range"), so the
    // code is ERR_SQLITE_ERROR, not a JS one.
    var tooMany = new Error("column index out of range");
    tooMany.code = "ERR_SQLITE_ERROR";
    tooMany.errcode = 25;
    throw tooMany;
  }
  for (i = 0; i < args.length; i++) {
    check(bridge.bind(this._id, i + 1, args[i]));
  }
};

StatementSync.prototype._row = function (cols) {
  var p = check(bridge.row(this._id));
  p.columns = cols;
  return rowFrom(p, this._bigints, this._arrays);
};

StatementSync.prototype.columns = function () {
  var names = check(bridge.columnNames(this._id));
  var out = [];
  for (var i = 0; i < names.length; i++) {
    out.push({ column: null, database: null, name: names[i], table: null, type: null });
  }
  return out;
};

StatementSync.prototype.run = function () {
  try {
    this._bind(arguments);
    check(bridge.step(this._id));
    return {
      changes: bridge.changes(this._db._conn),
      lastInsertRowid: bridge.lastInsertRowid(this._db._conn),
    };
  } finally {
    check(bridge.reset(this._id));
  }
};

StatementSync.prototype.get = function () {
  try {
    this._bind(arguments);
    var isRow = check(bridge.step(this._id));
    if (!isRow) return undefined;
    return this._row(check(bridge.columnNames(this._id)));
  } finally {
    check(bridge.reset(this._id));
  }
};

StatementSync.prototype.all = function () {
  var out = [];
  var cols = null;
  try {
    this._bind(arguments);
    while (check(bridge.step(this._id))) {
      if (cols === null) cols = check(bridge.columnNames(this._id));
      out.push(this._row(cols));
    }
  } finally {
    check(bridge.reset(this._id));
  }
  return out;
};

StatementSync.prototype.iterate = function () {
  var bound = arguments;
  var self = this;
  var cols = null;
  this._bind(bound);
  return {
    next: function () {
      var isRow = check(bridge.step(self._id));
      if (!isRow) {
        check(bridge.reset(self._id));
        return { value: undefined, done: true };
      }
      if (cols === null) cols = check(bridge.columnNames(self._id));
      return { value: self._row(cols), done: false };
    },
    return: function () {
      check(bridge.reset(self._id));
      return { value: undefined, done: true };
    },
    [Symbol.iterator]: function () { return this; },
  };
};

function DatabaseSync(path, options) {
  if (!(this instanceof DatabaseSync)) throw new TypeError("DatabaseSync must be called with new");
  if (arguments.length === 0) throw new TypeError("DatabaseSync requires a path");
  if (options !== undefined && (options === null || typeof options !== "object")) {
    throw new TypeError("options must be an object");
  }
  options = options || {};
  this._path = String(path);
  this._options = options;
  this._conn = null;
  if (options.open !== false) this.open();
}

DatabaseSync.prototype.open = function () {
  if (this._conn !== null) {
    var err = new Error("database is already open");
    err.code = "ERR_INVALID_STATE";
    throw err;
  }
  this._conn = check(bridge.open(this._path, this._options.readOnly === true));
  if (this._options.enableForeignKeyConstraints !== false) {
    check(bridge.exec(this._conn, "PRAGMA foreign_keys = ON"));
  }
};

DatabaseSync.prototype.close = function () {
  if (this._conn === null) return;
  check(bridge.close(this._conn));
  this._conn = null;
};

Object.defineProperty(DatabaseSync.prototype, "isOpen", {
  get: function () { return this._conn !== null && check(bridge.isOpen(this._conn)); },
});

Object.defineProperty(DatabaseSync.prototype, "isTransaction", {
  get: function () { return this._conn !== null && check(bridge.inTransaction(this._conn)); },
});

DatabaseSync.prototype.exec = function (sql) {
  if (typeof sql !== "string") throw new TypeError("exec requires a string");
  check(bridge.exec(this._conn, sql));
};

DatabaseSync.prototype.prepare = function (sql) {
  if (typeof sql !== "string") throw new TypeError("prepare requires a string");
  return new StatementSync(this, check(bridge.prepare(this._conn, sql)));
};

DatabaseSync.prototype.location = function (dbName) {
  if (this._conn === null) return null;
  return check(bridge.location(this._conn, dbName === undefined ? "main" : String(dbName)));
};

DatabaseSync.prototype.createFunction = function () {
  throw unsupported("createFunction");
};
DatabaseSync.prototype.loadExtension = function () {
  throw unsupported("loadExtension");
};
DatabaseSync.prototype.enableLoadExtension = function () {
  throw unsupported("enableLoadExtension");
};
DatabaseSync.prototype.createSession = function () {
  throw unsupported("createSession");
};
DatabaseSync.prototype.applyChangeset = function () {
  throw unsupported("applyChangeset");
};
DatabaseSync.prototype.createTagStore = function () {
  throw unsupported("createTagStore");
};
DatabaseSync.prototype.aggregate = function () {
  throw unsupported("aggregate");
};
DatabaseSync.prototype.function = DatabaseSync.prototype.createFunction;
DatabaseSync.prototype.serialize = function () {
  throw unsupported("serialize");
};
DatabaseSync.prototype.deserialize = function () {
  throw unsupported("deserialize");
};
DatabaseSync.prototype.setAuthorizer = function () {
  throw unsupported("setAuthorizer");
};
DatabaseSync.prototype.enableDefensive = function () {
  throw unsupported("enableDefensive");
};

function Session() {
  throw unsupported("Session");
}

// backup(sourceDb, path): node's module-level form. The copy is synchronous
// here and short, so the promise resolves on the next tick.
function backup(sourceDb, path) {
  return Promise.resolve().then(function () {
    if (!(sourceDb instanceof DatabaseSync) || sourceDb._conn === null) {
      throw new TypeError("backup requires an open DatabaseSync");
    }
    check(bridge.backup(sourceDb._conn, String(path)));
  });
}

module.exports = {
  DatabaseSync: DatabaseSync,
  StatementSync: StatementSync,
  Session: Session,
  constants: constants,
  backup: backup,
};
