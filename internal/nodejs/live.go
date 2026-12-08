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
	return h.loop.RunOnLoop(fn)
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
