package nodejs

import (
	"maps"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"

	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/eventloop"
	"github.com/dop251/goja_nodejs/require"
	"github.com/gurucoyote/kuhl/internal/sqlite3"
)

func init() {
	require.RegisterCoreModule("process", requireProcess)
}

// exitSignal unwinds the Go stack when a script calls process.exit(). It is
// caught in Run so that timers are cancelled and the code is returned.
type exitSignal struct{ code int }

// tickJob is one process.nextTick callback.
type tickJob struct {
	fn   goja.Callable
	args []goja.Value
}

// processState is the one process object of this runtime. Scripts and the
// require("process") answer must be the same object, otherwise
// process.exitCode set in one place is invisible in the other.
type processState struct {
	rt     *goja.Runtime
	obj    *goja.Object
	stdin  *os.File
	stdout *os.File
	stderr *os.File
	// execPath is what process.execPath reports (the file on disk), selfName
	// the command name to start it under when embedded in a multicall host.
	execPath string
	selfName string
	// exitCode is process.exitCode. It lives in Go because the event loop
	// outlives execute: a timer may set it long after the script body is done.
	exitCode int
	// main is the evaluation of an entry script with top-level await, else nil.
	main *goja.Promise
	// sig holds the signal and exit handlers (process_signals.go).
	sig *signalSet
}

func installProcess(rt *goja.Runtime, argv []string, nodeVersion, toolVersion string, stdin, stdout, stderr *os.File) *processState {
	p := &processState{rt: rt, stdin: stdin, stdout: stdout, stderr: stderr}
	obj := rt.NewObject()

	// Both come from the run's state so that process.execPath and what a child
	// process has to be called by are read in one place.
	if s := stateOf(rt); s != nil {
		p.execPath, p.selfName = s.execPath, s.selfName
	}
	if p.execPath == "" {
		execPath, err := os.Executable()
		if err != nil {
			execPath = os.Args[0]
		}
		p.execPath = execPath
	}
	execPath := p.execPath

	_ = obj.Set("argv", argv)
	_ = obj.Set("argv0", os.Args[0])
	_ = obj.Set("execPath", execPath)
	_ = obj.Set("env", environ(rt))
	_ = obj.Set("platform", nodePlatform())
	_ = obj.Set("arch", nodeArch())
	_ = obj.Set("pid", os.Getpid())
	_ = obj.Set("ppid", os.Getppid())
	_ = obj.Set("title", "node")
	listen := func(once bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
				p.addHandler(call.Argument(0).String(), fn, call.Argument(1), once)
			}
			return obj
		}
	}
	_ = obj.Set("on", listen(false))
	_ = obj.Set("addListener", listen(false))
	_ = obj.Set("once", listen(true))
	_ = obj.Set("off", func(call goja.FunctionCall) goja.Value {
		if name := call.Argument(0).String(); name != "" {
			p.removeHandler(name, call.Argument(1))
		}
		return obj
	})
	_ = obj.Set("removeAllListeners", func(call goja.FunctionCall) goja.Value {
		if v := call.Argument(0); !goja.IsUndefined(v) {
			p.removeHandler(v.String(), nil)
		} else {
			set := p.signals()
			set.mu.Lock()
			clear(set.handlers)
			set.mu.Unlock()
		}
		return obj
	})
	// emit and listenerCount make process an EventEmitter as far as packages
	// check it; uncaughtException is routed by the host (liveHost.guard).
	_ = obj.Set("emit", func(call goja.FunctionCall) goja.Value {
		fns := p.handlersFor(call.Argument(0).String())
		var args []goja.Value
		if len(call.Arguments) > 1 {
			args = call.Arguments[1:]
		}
		for _, fn := range fns {
			if _, err := fn(obj, args...); err != nil {
				panic(err)
			}
		}
		return rt.ToValue(len(fns) > 0)
	})
	_ = obj.Set("listenerCount", func(call goja.FunctionCall) goja.Value {
		set := p.signals()
		set.mu.Lock()
		defer set.mu.Unlock()
		return rt.ToValue(len(set.handlers[call.Argument(0).String()]))
	})
	_ = obj.Set("listeners", func(call goja.FunctionCall) goja.Value {
		set := p.signals()
		set.mu.Lock()
		defer set.mu.Unlock()
		out := []any{}
		for _, h := range set.handlers[call.Argument(0).String()] {
			out = append(out, h.val)
		}
		return rt.ToValue(out)
	})
	_ = obj.Set("removeListener", obj.Get("off"))
	_ = obj.Set("kill", func(call goja.FunctionCall) goja.Value {
		pid := int(call.Argument(0).ToInteger())
		name := "SIGTERM"
		if v := call.Argument(1); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			name = v.String()
		}
		if err := killProcess(pid, name); err != nil {
			panic(rt.NewGoError(err))
		}
		return rt.ToValue(true)
	})
	_ = obj.DefineAccessorProperty("exitCode",
		rt.ToValue(func(goja.FunctionCall) goja.Value { return rt.ToValue(p.exitCode) }),
		rt.ToValue(func(call goja.FunctionCall) goja.Value {
			p.exitCode = int(call.Argument(0).ToInteger())
			return goja.Undefined()
		}), goja.FLAG_FALSE, goja.FLAG_TRUE)

	versions := rt.NewObject()
	// The Node version is a claim, not a fact: packages choose their code path
	// on it. process.versions.kuhl names what is actually running.
	_ = versions.Set("node", nodeVersion)
	_ = versions.Set("v8", "")
	_ = versions.Set("kuhl", toolVersion)
	_ = versions.Set("goja", "")
	_ = versions.Set("sqlite", sqlite3.Version())
	_ = obj.Set("versions", versions)
	_ = obj.Set("version", "v"+nodeVersion)

	// process.report: libraries such as rollup call getReport() to tell musl
	// from glibc. The header carries glibcVersionRuntime only on a glibc host,
	// which is the field they read.
	report := rt.NewObject()
	_ = report.Set("getReport", func(goja.FunctionCall) goja.Value {
		r := rt.NewObject()
		_ = r.Set("header", rustReportHeader(rt))
		return r
	})
	_ = obj.Set("report", report)

	// process.getBuiltinModule answers a core module without going through the
	// file-relative require: Node added it so a module can be reached before
	// require exists. Only node's core names answer, with the prefix rules of
	// require (node:test, never bare sqlite); kuhl's own modules and anything
	// else are undefined, as in Node. The loader is asked lazily because it is
	// installed after this.
	_ = obj.Set("getBuiltinModule", func(call goja.FunctionCall) goja.Value {
		v := call.Argument(0)
		if !goja.IsString(v) {
			panic(newTypeErrorCode(rt, "The \"id\" argument must be of type string", "ERR_INVALID_ARG_TYPE"))
		}
		id := v.String()
		if !isNodeBuiltin(id) {
			return goja.Undefined()
		}
		req, ok := goja.AssertFunction(rt.GlobalObject().Get("require"))
		if !ok {
			return goja.Undefined()
		}
		out, err := req(goja.Undefined(), rt.ToValue(id))
		if err != nil {
			return goja.Undefined()
		}
		return out
	})

	_ = obj.Set("cwd", func() string { return cwd() })
	_ = obj.Set("chdir", func(call goja.FunctionCall) goja.Value {
		target := arg(call, 0).String()
		if err := os.Chdir(target); err != nil {
			throw(rt, err, "chdir", target)
		}
		return goja.Undefined()
	})
	_ = obj.Set("exit", func(call goja.FunctionCall) goja.Value {
		// process.exit() without an argument uses exitCode, as Node does.
		code := p.exitCode
		if len(call.Arguments) > 0 && !goja.IsUndefined(call.Arguments[0]) {
			code = int(call.Arguments[0].ToInteger())
		}
		panic(exitSignal{code: code})
	})
	_ = obj.Set("uptime", func() float64 {
		return time.Since(startTime).Seconds()
	})
	_ = obj.Set("hrtime", func(call goja.FunctionCall) goja.Value {
		d := time.Since(startTime)
		out := rt.NewArray()
		_ = out.Set("0", int64(d/time.Second))
		_ = out.Set("1", int64(d%time.Second))
		return out
	})
	_ = obj.Set("memoryUsage", func() goja.Value {
		m := rt.NewObject()
		_ = m.Set("rss", readRSS())
		_ = m.Set("heapTotal", 0)
		_ = m.Set("heapUsed", 0)
		_ = m.Set("external", 0)
		return m
	})
	// nextTick callbacks wait in their own queue, drained by one promise job
	// that is queued when the queue fills: ticks queued in one turn run
	// together and ahead of promise callbacks queued after the first tick.
	// shortcut: a promise callback queued before the first tick still runs
	// first, and a tick queued inside a promise callback runs before the
	// promise callbacks queued after it (node: the other way round in both);
	// goja has no hook between its microtasks to do better.
	var ticks []tickJob
	scheduled := false
	resolved, _ := goja.AssertFunction(rt.Get("Promise").ToObject(rt).Get("resolve"))
	var drain goja.Value
	schedule := func() {
		scheduled = true
		pv, err := resolved(rt.Get("Promise"))
		if err != nil {
			panic(err)
		}
		then, _ := goja.AssertFunction(pv.ToObject(rt).Get("then"))
		if _, err := then(pv, drain); err != nil {
			panic(err)
		}
	}
	drain = rt.ToValue(func(goja.FunctionCall) goja.Value {
		for len(ticks) > 0 {
			t := ticks[0]
			ticks = ticks[1:]
			if _, err := t.fn(goja.Undefined(), t.args...); err != nil {
				scheduled = false
				if len(ticks) > 0 {
					schedule()
				}
				panic(err)
			}
		}
		ticks, scheduled = nil, false
		return goja.Undefined()
	})
	_ = obj.Set("nextTick", func(call goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(arg(call, 0))
		if !ok {
			panic(rt.NewTypeError("The \"callback\" argument must be of type function"))
		}
		// The arguments must be copied out of the call: goja values that came in
		// as arguments are only valid while the call is on the stack, and the
		// job runs later. Passing the raw slice handed out garbage (42 came out
		// as 5), which is how ws lost its socket.
		var extra []goja.Value
		for _, a := range call.Arguments[1:] {
			// Primitives live on the call's stack and must be copied out; an
			// object is a Go pointer and stays itself. Copying every argument
			// through Export/ToValue turned a Buffer into a plain array.
			if _, isObj := a.(*goja.Object); isObj {
				extra = append(extra, a)
				continue
			}
			// undefined and null export as nil and would come back as null.
			if goja.IsUndefined(a) || goja.IsNull(a) {
				extra = append(extra, a)
				continue
			}
			extra = append(extra, rt.ToValue(a.Export()))
		}
		ticks = append(ticks, tickJob{fn, extra})
		if !scheduled {
			schedule()
		}
		return goja.Undefined()
	})

	_ = obj.Set("stdout", stream(rt, stdout))
	_ = obj.Set("stderr", stream(rt, stderr))
	// process.stdin is a stream.Readable built on first access, as in Node: a
	// script that never touches it neither loads the stream module nor reads
	// the descriptor. readline reads a pipe through it.
	var stdinObj goja.Value
	_ = obj.DefineAccessorProperty("stdin", rt.ToValue(func(goja.FunctionCall) goja.Value {
		if stdinObj == nil {
			stdinObj = p.stdinStream()
		}
		return stdinObj
	}), nil, goja.FLAG_FALSE, goja.FLAG_TRUE)

	p.obj = obj
	// A forked child speaks over descriptor 3 (NODE_CHANNEL_FD): process.send and
	// "message" come from there.
	installChildIPC(rt, p)
	_ = rt.Set("process", obj)
	// The state hangs on the runtime, not in a package variable: two kuhl.Run
	// calls in one host are two runtimes, and a global made tty and
	// require("process") read each other's streams.
	_ = rt.GlobalObject().DefineDataProperty("__kuhlProcess", rt.ToValue(p),
		goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	return p
}

// requireProcess hands out the installed object so require("process") and the
// global cannot drift apart.
func requireProcess(rt *goja.Runtime, module *goja.Object) {
	if p := processStateOf(rt); p != nil {
		_ = module.Set("exports", p.obj)
		return
	}
	exports := module.Get("exports").(*goja.Object)
	_ = exports.Set("env", environ(rt))
	_ = exports.Set("platform", nodePlatform())
	_ = exports.Set("arch", nodeArch())
	_ = exports.Set("argv", []string{os.Args[0]})
	_ = exports.Set("cwd", func() string { return cwd() })
}

// nodePlatform is the value Node reports as process.platform: "win32" on
// Windows, not Go's "windows". Packages branch on the string, so the
// difference is not cosmetic.
func nodePlatform() string { return nodePlatformFor(runtime.GOOS) }

func nodePlatformFor(goos string) string {
	switch goos {
	case "windows":
		return "win32"
	case "darwin", "linux", "freebsd", "openbsd", "netbsd", "solaris", "illumos", "aix", "android":
		return goos
	default:
		return goos
	}
}

// processStateOf returns the state installed for this runtime, or nil when no
// process object was installed (the module loaded outside a kuhl run).
func processStateOf(rt *goja.Runtime) *processState {
	v := rt.GlobalObject().Get("__kuhlProcess")
	if v == nil || goja.IsUndefined(v) {
		return nil
	}
	p, _ := v.Export().(*processState)
	return p
}

// environ is process.env: every value assigned is stored as a string, as in
// Node (process.env.N = 1 reads back "1").
func environ(rt *goja.Runtime) *goja.Object {
	env := envObject{rt: rt, vars: map[string]string{}}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			env.vars[k] = v
		}
	}
	return rt.NewDynamicObject(env)
}

type envObject struct {
	rt   *goja.Runtime
	vars map[string]string
}

func (e envObject) Get(key string) goja.Value {
	if v, ok := e.vars[key]; ok {
		return e.rt.ToValue(v)
	}
	return nil
}

func (e envObject) Set(key string, val goja.Value) bool {
	e.vars[key] = val.String()
	return true
}

func (e envObject) Has(key string) bool { _, ok := e.vars[key]; return ok }

func (e envObject) Delete(key string) bool { delete(e.vars, key); return true }

func (e envObject) Keys() []string { return slices.Sorted(maps.Keys(e.vars)) }

// stdinSource builds process.stdin as a stream.Readable over fd 0. Reading
// starts with the first _read (a data listener, resume, read, pipe), and only
// a stream that wants data keeps the loop alive: pause or the end lets the
// script finish, so a script that never reads stdin never waits for it.
const stdinSource = `(function (Readable, start, ref, isTTY) {
  var s = new Readable({ read: function () {
    start();
    // flow() calls _read after the data events, also when a listener paused.
    if (this._readableState.flowing !== false) ref(true);
  } });
  var pause = s.pause;
  s.pause = function () { ref(false); return pause.call(this); };
  s.fd = 0;
  s.isTTY = isTTY;
  s.setRawMode = function () { return s; };
  return s;
})`

func (p *processState) stdinStream() goja.Value {
	rt := p.rt
	state := stateOf(rt)
	req, ok := goja.AssertFunction(rt.Get("require"))
	if !ok || state == nil || state.host == nil {
		return rt.NewObject()
	}
	streamMod, err := req(goja.Undefined(), rt.ToValue("stream"))
	if err != nil {
		panic(err)
	}
	build, err := rt.RunString(stdinSource)
	if err != nil {
		panic(err)
	}
	host := state.host
	var keep *eventloop.Interval
	ref := func(want bool) {
		if want && keep == nil {
			keep = host.loop.SetInterval(func(*goja.Runtime) {}, 200*time.Millisecond)
		} else if !want && keep != nil {
			host.loop.ClearInterval(keep)
			keep = nil
		}
	}
	var self goja.Value
	// Every _read asks the file's reader for one chunk, so a paused or full
	// stream holds the pipe back instead of buffering it all.
	var sub *stdinSub
	start := func() {
		if p.stdin == nil {
			return
		}
		reader := stdinReaderFor(p.stdin)
		if sub == nil {
			sub = &stdinSub{}
			sub.wake = func() {
				host.Go(func(rt *goja.Runtime) {
					c := reader.take(sub)
					if c == nil {
						return
					}
					push, _ := goja.AssertFunction(self.ToObject(rt).Get("push"))
					if len(c.data) > 0 {
						_, _ = push(self, buffer.WrapBytes(rt, c.data))
					}
					if c.eof {
						_, _ = push(self, goja.Null())
						ref(false)
					}
				})
			}
			host.OnClose(func() { reader.unsubscribe(sub) })
		}
		reader.request(sub)
	}
	fn, _ := goja.AssertFunction(build)
	self, err = fn(goja.Undefined(), streamMod.ToObject(rt).Get("Readable"),
		rt.ToValue(start), rt.ToValue(ref), rt.ToValue(IsTerminal(p.stdin)))
	if err != nil {
		panic(err)
	}
	return self
}

func stream(rt *goja.Runtime, f *os.File) *goja.Object {
	o := rt.NewObject()
	_ = o.Set("isTTY", IsTerminal(f))
	_ = o.Set("write", func(call goja.FunctionCall) goja.Value {
		data := argBytes(rt, arg(call, 0))
		if _, err := f.Write(data); err != nil {
			return rt.ToValue(false)
		}
		return rt.ToValue(true)
	})
	_ = o.Set("fd", f.Fd())
	return o
}

// IsTerminal reports whether the file is a terminal. The command line asks the
// same question, so the answer lives in one place.
func IsTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func readRSS() int64 {
	b, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) < 2 {
		return 0
	}
	pages, _ := strconv.ParseInt(fields[1], 10, 64)
	return pages * int64(os.Getpagesize())
}
