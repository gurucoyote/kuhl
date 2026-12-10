package nodejs

// Unhandled promise rejections. goja knows when a promise is rejected with no
// handler; node turns that into a fatal error ("Uncaught (in promise) ...",
// exit 1) unless a process.on("unhandledRejection") listener takes it. Without
// this, a script could fail and still exit 0 - which hides every error that
// happens inside an async function.

import (
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/eventloop"
)

type rejectionTracker struct {
	mu        sync.Mutex
	pending   []*goja.Promise
	scheduled *eventloop.Timer
}

func installUnhandledRejections(rt *goja.Runtime) {
	host := hostOf(rt)
	if host == nil {
		return
	}
	tr := &rejectionTracker{}
	rt.SetPromiseRejectionTracker(func(p *goja.Promise, op goja.PromiseRejectionOperation) {
		tr.mu.Lock()
		if op == goja.PromiseRejectionHandle {
			// A handler was attached before the check ran: not unhandled.
			for i, q := range tr.pending {
				if q == p {
					tr.pending = append(tr.pending[:i], tr.pending[i+1:]...)
					break
				}
			}
			tr.mu.Unlock()
			return
		}
		tr.pending = append(tr.pending, p)
		needTimer := tr.scheduled == nil
		tr.mu.Unlock()
		if !needTimer {
			return
		}
		// The check runs after the microtask queue had its turn, the way node
		// reports at the end of the tick.
		timer := host.loop.SetTimeout(func(rt *goja.Runtime) {
			tr.mu.Lock()
			tr.scheduled = nil
			tr.mu.Unlock()
			tr.flush(rt)
		}, time.Millisecond)
		tr.mu.Lock()
		tr.scheduled = timer
		tr.mu.Unlock()
	})
}

// flush reports what is still rejected and unhandled.
func (tr *rejectionTracker) flush(rt *goja.Runtime) {
	tr.mu.Lock()
	reason := tr.pending
	tr.pending = nil
	tr.mu.Unlock()
	if len(reason) == 0 {
		return
	}

	p := processStateOf(rt)
	for _, promise := range reason {
		val := promise.Result()
		if p != nil && callHandlers(p, "unhandledRejection", val, rt.ToValue(promise)) {
			// A listener took it; node keeps running and prints nothing.
			continue
		}
		text := "Uncaught (in promise) " + describeRejection(val)
		if p != nil {
			_, _ = p.stderr.WriteString(text + "\n")
		}
		// No listener: node's default is to treat it as fatal.
		if p != nil {
			p.exitCode = 1
		}
		callExit(rt, 1)
		return
	}
}

// describeRejection prints the error the way node starts it: "Error: text" plus
// the stack when there is one.
func describeRejection(val goja.Value) string {
	if val == nil {
		return "undefined"
	}
	if obj, ok := val.(*goja.Object); ok {
		if stack := obj.Get("stack"); stack != nil && !goja.IsUndefined(stack) {
			if s := stack.String(); s != "" && s != "undefined" {
				return s
			}
		}
	}
	return val.String()
}

// callHandlers runs the process.on("unhandledRejection") listeners on the loop.
func callHandlers(p *processState, name string, args ...goja.Value) bool {
	set := p.signals()
	set.mu.Lock()
	list := append([]goja.Callable(nil), set.handlers[name]...)
	set.mu.Unlock()
	if len(list) == 0 {
		return false
	}
	for _, fn := range list {
		if _, err := fn(goja.Undefined(), args...); err != nil {
			// A throwing listener is a plain error and belongs to the runtime.
			panic(err)
		}
	}
	return true
}

// callExit goes through process.exit so 'exit' listeners run and the host's
// cleanup path is used.
func callExit(rt *goja.Runtime, code int) {
	proc := rt.GlobalObject().Get("process")
	if proc == nil || goja.IsUndefined(proc) {
		return
	}
	exit, ok := goja.AssertFunction(proc.ToObject(rt).Get("exit"))
	if !ok {
		return
	}
	_, _ = exit(goja.Undefined(), rt.ToValue(code))
}
