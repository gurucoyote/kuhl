// child_process: a child is an EventEmitter and its pipes are real streams, so
// pipe(), for await, setEncoding and removeListener work as in node. Starting,
// permissions and descriptors live in Go (globalThis.__kuhlChildProcess).
"use strict";

var EventEmitter = require("events");
var stream = require("stream");
var util = require("util");

var bridge = globalThis.__kuhlChildProcess;

function isObject(v) { return v !== null && typeof v === "object" && !Array.isArray(v); }

// splitArgs reads (args, options): the list may be left out.
function splitArgs(args, options) {
  if (isObject(args)) return { args: [], options: args };
  return { args: args ? args.map(String) : [], options: options || {} };
}

// pipeStream puts a stream on one pipe of the child. What the reader does not
// take stays in the pipe: a full buffer pauses the read loop in Go.
function pipeStream(raw) {
  var options = {
    destroy: function (err, cb) {
      raw.end();
      cb(err);
    }
  };
  if (raw.readable) options.read = function () { raw.resume(); };
  if (raw.writable) {
    options.write = function (chunk, encoding, cb) {
      if (raw.write(chunk)) return cb();
      var err = new Error("write EPIPE");
      err.code = "EPIPE";
      err.syscall = "write";
      cb(err);
    };
    options.final = function (cb) {
      if (!raw.readable) raw.end();
      cb();
    };
  }
  var s = !raw.readable ? new stream.Writable(options)
    : !raw.writable ? new stream.Readable(options) : new stream.Duplex(options);
  if (raw.readable) {
    raw.on("data", function (chunk) {
      if (!s.destroyed && !s.push(chunk)) raw.pause();
    });
    raw.on("close", function () {
      if (!s.destroyed) s.push(null);
    });
  }
  // node's pipes are handles of the loop; here only the child itself is one.
  s.ref = s.unref = function () { return s; };
  return s;
}

class ChildProcess extends EventEmitter {
  constructor() {
    super();
    this.exitCode = null;
    this.signalCode = null;
    this.killed = false;
    this.connected = false;
  }

  ref() { if (this._raw) this._raw.ref(); }
  unref() { if (this._raw) this._raw.unref(); }

  kill(signal) {
    if (!this._raw || this.exitCode !== null || this.signalCode !== null) return false;
    var sent = this._raw.kill(signal === undefined ? "SIGTERM" : signal);
    if (sent) this.killed = true;
    return sent;
  }

  send(message, handle, options, callback) {
    var cb = [handle, options, callback].find(function (v) { return typeof v === "function"; });
    var sent = this.connected && this._raw.send(message);
    if (cb) process.nextTick(cb, sent ? null : channelClosed());
    else if (!sent) process.nextTick(this.emit.bind(this), "error", channelClosed());
    return sent;
  }

  disconnect() {
    if (!this.connected) return;
    this.connected = false;
    this._raw.disconnect();
    process.nextTick(this.emit.bind(this), "disconnect");
  }

  [Symbol.dispose || Symbol.for("nodejs.dispose")]() { if (!this.killed) this.kill(); }
}

function channelClosed() {
  var err = new Error("Channel closed");
  err.code = "ERR_IPC_CHANNEL_CLOSED";
  return err;
}

function setStdio(child, stdio) {
  child.stdio = stdio;
  child.stdin = stdio[0];
  child.stdout = stdio[1];
  child.stderr = stdio[2];
}

// launch starts the program and wires its events. A program that cannot be
// started is an 'error' event, as in node; a refused one throws.
function launch(start, file, args, options, forked) {
  var child = new ChildProcess();
  child.spawnfile = file;
  child.spawnargs = [file].concat(args);
  var raw;
  try {
    raw = start(file, args, options);
  } catch (err) {
    if (!err || !err.syscall) throw err;
    var none = function () { var r = new stream.Readable({ read: function () {} }); r.push(null); return r; };
    setStdio(child, [new stream.Writable({ write: function (c, e, cb) { cb(); } }), none(), none()]);
    process.nextTick(function () {
      child.emit("error", err);
      child.emit("close", err.errno, null);
    });
    return child;
  }
  child._raw = raw;
  child.pid = raw.pid;
  setStdio(child, raw.stdio.map(function (r) { return r && pipeStream(r); }));

  var open = 1; // the process itself, and every pipe that can still deliver
  function closed() {
    if (--open > 0) return;
    raw.release();
    child.emit("close", child.exitCode, child.signalCode);
  }
  var readable = child.stdio.filter(function (s) { return s && s._readableState; });
  readable.forEach(function (s) {
    open++;
    s.once("close", closed);
  });

  if (forked) {
    child.connected = true;
    child.channel = { ref: function () { raw.ref(); }, unref: function () { raw.unref(); } };
    raw.on("message", function (message) { child.emit("message", message, undefined); });
  }
  raw.on("exit", function (code, signal) {
    if (signal) child.signalCode = signal;
    else child.exitCode = code;
    if (child.stdin) child.stdin.destroy();
    clearTimeout(child._timer);
    child.emit("exit", child.exitCode, child.signalCode);
    child.disconnect();
    // Output nobody asked for must not hold back 'close'.
    process.nextTick(function () {
      readable.forEach(function (s) { if (!s._readableState.readableListening) s.resume(); });
    });
    closed();
  });
  if (options.timeout > 0) {
    child._timer = setTimeout(function () { child.kill(options.killSignal); }, options.timeout);
  }
  process.nextTick(function () { child.emit("spawn"); });
  return child;
}

function spawn(file, args, options) {
  var a = splitArgs(args, options);
  return launch(bridge.spawn, String(file), a.args, a.options, false);
}

// fork starts kuhl itself; its output goes where ours goes unless silent.
function fork(modulePath, args, options) {
  var a = splitArgs(args, options);
  var opts = a.options;
  if (!opts.stdio) {
    var mode = opts.silent ? "pipe" : "inherit";
    opts = Object.assign({}, opts, { stdio: [mode, mode, mode, "ipc"] });
  }
  return launch(bridge.fork, String(modulePath), a.args, opts, true);
}

function commandFailed(file, args, stderr) {
  var cmd = [file].concat(args).join(" ");
  var err = new Error("Command failed: " + cmd + (stderr.length ? "\n" + stderr : ""));
  err.cmd = cmd;
  return err;
}

function execFile(file, args, options, callback) {
  var rest = [args, options, callback];
  callback = rest.find(function (v) { return typeof v === "function"; });
  var a = splitArgs(typeof args === "function" ? null : args, typeof options === "function" ? null : options);
  var encoding = a.options.encoding === undefined ? "utf8" : a.options.encoding;
  var limit = a.options.maxBuffer === undefined ? 1024 * 1024 : a.options.maxBuffer;
  var child = spawn(file, a.args, a.options);
  var failure = null;

  function collect(s, name) {
    var chunks = [], size = 0;
    if (s) {
      s.on("data", function (chunk) {
        size += chunk.length;
        if (size > limit && !failure) {
          failure = new RangeError(name + " maxBuffer length exceeded");
          failure.code = "ERR_CHILD_PROCESS_STDIO_MAXBUFFER";
          child.kill(a.options.killSignal);
        }
        var over = Math.max(0, size - limit);
        if (over < chunk.length) chunks.push(Buffer.from(chunk).subarray(0, chunk.length - over));
      });
    }
    return function () {
      var all = Buffer.concat(chunks);
      return encoding && encoding !== "buffer" ? all.toString(encoding) : all;
    };
  }
  var stdout = collect(child.stdout, "stdout"), stderr = collect(child.stderr, "stderr");
  child.on("error", function (err) { failure = failure || err; });
  child.on("close", function (code, signal) {
    var out = stdout(), errOut = stderr();
    if (!failure && (code !== 0 || signal)) {
      failure = commandFailed(file, a.args, errOut);
      failure.code = code;
      failure.killed = child.killed;
      failure.signal = signal;
    }
    if (callback) callback(failure, out, errOut);
  });
  return child;
}

Object.defineProperty(execFile, util.promisify.custom, {
  value: function (file, args, options) {
    var child;
    var promise = new Promise(function (resolve, reject) {
      child = execFile(file, args, options, function (err, stdout, stderr) {
        if (err) reject(Object.assign(err, { stdout: stdout, stderr: stderr }));
        else resolve({ stdout: stdout, stderr: stderr });
      });
    });
    promise.child = child;
    return promise;
  }
});

function spawnSync(file, args, options) {
  var a = splitArgs(args, options);
  var opts = a.options;
  if (opts.input !== undefined && opts.input !== null) {
    opts = Object.assign({}, opts, { input: Buffer.from(opts.input) });
  }
  var r = bridge.spawnSync(String(file), a.args, opts);
  if (!r.error) delete r.error;
  return r;
}

function execFileSync(file, args, options) {
  var a = splitArgs(args, options);
  var r = spawnSync(file, a.args, a.options);
  if (r.error) throw Object.assign(r.error, r);
  if (r.status !== 0) {
    throw Object.assign(commandFailed(file, a.args, String(r.stderr || "")), r);
  }
  return r.stdout;
}

// A script that asks for a shell gets the policy, not a shell.
function noShell(name) {
  return function () {
    throw new Error("child_process." + name + " is not available in kuhl: no shell (use spawn with an allowed program)");
  };
}

module.exports = {
  ChildProcess: ChildProcess,
  exec: noShell("exec"),
  execFile: execFile,
  execFileSync: execFileSync,
  execSync: noShell("execSync"),
  fork: fork,
  spawn: spawn,
  spawnSync: spawnSync
};
