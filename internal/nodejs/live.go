package nodejs

import (
	"os"
	"sync"
	"sync/atomic"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/eventloop"
)

// liveHost carries work from a goroutine into a running event loop and holds
// what has to be cleaned up when the run ends.
//
// Everything else in this package is synchronous: a call returns when the host
// answered, and the notification is only a timer. That is enough for files and
// HTTP, but not for a child process: its output arrives while the script waits,
// and Playwright's pipe transport needs those bytes during the run. RunOnLoop is
// the one door into a running loop; this type gives it a place and a registry.
//
// Both runners use it - Run for one script, Session for several blocks - so a
// child process behaves the same in a plain script and in a Bruno request.
//
// The code in fn runs on the loop goroutine and may touch the runtime. Values
// captured outside stay outside: pass values, never a pointer into the runtime.
type liveHost struct {
	loop   *eventloop.EventLoop
	closed atomic.Bool
	// ran counts the jobs delivered through Go: beforeExit compares it to
	// learn whether its listeners scheduled more work.
	ran atomic.Int64

	// refs holds the loop open while it is above zero (loop goroutine
	// only). It uses the loop's own setTimeout, which counts the loop's jobs
	// at once; loop.SetTimeout and loop.SetInterval count only when the loop
	// gets to them, and a loop that drains in between ends the run.
	refs               int
	keep               goja.Value
	loopSet, loopClear goja.Callable
	noop, forever      goja.Value

	// uncaught offers a job's exception to process.on("uncaughtException");
	// true means a listener took it and the run goes on. Set by the runner
	// once process exists.
	uncaught func(r any) bool

	failMu  sync.Mutex
	failure any // the first panic of a job, or errTimedOut

	cleanMu  sync.Mutex
	cleanups []func()
}

func newLiveHost(loop *eventloop.EventLoop) *liveHost {
	return &liveHost{loop: loop}
}

// Go runs fn inside the event loop. It returns false once the loop is no longer
// running (the script ended or the session closed), which is how a feed
// goroutine learns to stop instead of waiting forever.
func (h *liveHost) Go(fn func(*goja.Runtime)) bool {
	if h == nil || h.closed.Load() {
		return false
	}
	return h.loop.RunOnLoop(func(vm *goja.Runtime) {
		h.ran.Add(1)
		// A job that ends one keep-alive and starts another (a response
		// whose 'end' sends the next request) must not let the loop drain in
		// between: the ref lasts until the jobs fn queued have run.
		h.ref(1)
		h.guard(func() { fn(vm) })
		h.loop.RunOnLoop(func(*goja.Runtime) { h.ref(-1) })
	})
}

// bindLoopTimers takes the loop's own timer functions, before installTimers
// replaces the globals.
func (h *liveHost) bindLoopTimers(vm *goja.Runtime) {
	h.loopSet, _ = goja.AssertFunction(vm.Get("setTimeout"))
	h.loopClear, _ = goja.AssertFunction(vm.Get("clearTimeout"))
	h.noop = vm.ToValue(func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	// 9e12 ms is about the longest delay that still fits a time.Duration.
	h.forever = vm.ToValue(int64(9e12))
}

// ref changes the hold on the loop; on the loop goroutine only.
func (h *liveHost) ref(d int) {
	if h.loopSet == nil {
		return
	}
	before := h.refs
	h.refs += d
	switch {
	case before <= 0 && h.refs > 0:
		h.keep, _ = h.loopSet(nil, h.noop, h.forever)
	case before > 0 && h.refs <= 0:
		_, _ = h.loopClear(nil, h.keep)
		h.keep = nil
	}
}

// guard runs fn on the loop and turns a panic (process.exit, an exception from
// a callback) into the run's failure. The panic must not escape: a loop left by
// a panic still counts as running and can never be stopped or terminated. Once
// the run failed no further job runs.
func (h *liveHost) guard(fn func()) {
	if h.failed() != nil {
		return
	}
	defer func() {
		if r := recover(); r != nil && !h.routeUncaught(r) {
			h.fail(r)
		}
	}()
	fn()
}

// handlerFailure is an uncaughtException listener that threw: node prints
// that error and exits 7.
type handlerFailure struct{ err any }

// routeUncaught hands r to the uncaughtException listeners. A listener that
// throws fails the run with its own error, as in node.
func (h *liveHost) routeUncaught(r any) (handled bool) {
	if h.uncaught == nil {
		return false
	}
	defer func() {
		if r2 := recover(); r2 != nil {
			h.fail(handlerFailure{r2})
			handled = true
		}
	}()
	return h.uncaught(r)
}

// fail records why the run ends and stops the loop. The first reason wins.
// Safe from any goroutine.
func (h *liveHost) fail(r any) {
	h.failMu.Lock()
	if h.failure == nil {
		h.failure = r
	}
	h.failMu.Unlock()
	h.loop.StopNoWait()
}

func (h *liveHost) failed() any {
	h.failMu.Lock()
	defer h.failMu.Unlock()
	return h.failure
}

// takeFailure returns the failure and clears it, for a session whose next
// block starts clean.
func (h *liveHost) takeFailure() any {
	h.failMu.Lock()
	defer h.failMu.Unlock()
	r := h.failure
	h.failure = nil
	return r
}

// OnClose registers a function to run when the run ends: kill a child, close a
// pipe. Registering from a goroutine is safe. The functions run once, in reverse
// registration order, before the loop is torn down; a cleanup that panics does
// not stop the others, because a run that cannot close is worse than a noisy
// close.
func (h *liveHost) OnClose(fn func()) {
	if h == nil || fn == nil {
		return
	}
	h.cleanMu.Lock()
	h.cleanups = append(h.cleanups, fn)
	h.cleanMu.Unlock()
}

// close marks the host closed and runs the registered cleanups. Calling it twice
// is fine; the second call does nothing.
func (h *liveHost) close() {
	if h == nil || h.closed.Swap(true) {
		return
	}
	h.cleanMu.Lock()
	fns := h.cleanups
	h.cleanups = nil
	h.cleanMu.Unlock()
	for i := len(fns) - 1; i >= 0; i-- {
		func() {
			defer func() { _ = recover() }()
			fns[i]()
		}()
	}
}

// Session.Go and Session.OnClose are the same door, named for the session.

// Go runs fn inside the session's event loop.
func (s *Session) Go(fn func(*goja.Runtime)) bool { return s.live.Go(fn) }

// OnClose registers a function to run when the session closes.
func (s *Session) OnClose(fn func()) { s.live.OnClose(fn) }

// runtimeState is what a runtime needs to know about its run: the host that
// delivers events, and which programs may start. It hangs on globalThis, not in
// a package variable: two runs in one host are two runtimes, and a package
// variable would leak one run's permission into the next.
type runtimeState struct {
	host  *liveHost
	allow []string
	// execPath is the file on disk; selfName is the command name this process
	// answers to inside a multicall host. Empty selfName means the file name
	// is the name, which is the standalone case.
	execPath string
	selfName string
}

const stateKey = "__kuhlRuntimeState"

// setState leaves the run's state in the runtime.
func setState(vm *goja.Runtime, host *liveHost, allow []string, selfName string) {
	execPath, err := os.Executable()
	if err != nil {
		execPath = os.Args[0]
	}
	host.bindLoopTimers(vm)
	state := &runtimeState{host: host, allow: allow, execPath: execPath, selfName: selfName}
	// Not enumerable: a script that walks globalThis must not see a Go pointer.
	_ = vm.GlobalObject().DefineDataProperty(stateKey, vm.ToValue(state), goja.Flag(0), goja.Flag(0), goja.Flag(0))
}

// stateOf reads it back. A run that did not set one (an older caller, a test)
// gets nil, and child_process then refuses every start - the safe default.
func stateOf(rt *goja.Runtime) *runtimeState {
	v := rt.Get(stateKey)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	if s, ok := v.Export().(*runtimeState); ok {
		return s
	}
	return nil
}
