package nodejs

import (
	"fmt"
	"os"
	"os/signal"
	"sync"

	"github.com/dop251/goja"
)

// process.on / process.off and process.kill.
//
// Playwright registers handlers for exit, SIGINT, SIGTERM and SIGHUP so a killed
// run can close its browser instead of leaving it behind, and it kills a whole
// process group with a negative pid. Both are small, but without them a browser
// survives a Ctrl-C.
//
// The handlers live in Go and are called on the loop goroutine; a signal handler
// runs on a goroutine of the runtime, which is exactly what the live host is for.

// signalSet is installed once per signal name that someone listens to.
type signalSet struct {
	mu       sync.Mutex
	handlers map[string][]handlerEntry
	notified map[string]chan os.Signal
	// dying is set by process.exit, so a late signal does not restart the work.
	dying bool
}

func (p *processState) signals() *signalSet {
	if p.sig == nil {
		p.sig = &signalSet{handlers: map[string][]handlerEntry{}, notified: map[string]chan os.Signal{}}
	}
	return p.sig
}

// addHandler registers a listener. A signal name gets a real signal channel the
// first time it is listened to; "exit" is called by the host when the run ends.
func (p *processState) addHandler(name string, fn goja.Callable, val goja.Value, once bool) {
	set := p.signals()
	set.mu.Lock()
	set.handlers[name] = append(set.handlers[name], handlerEntry{fn: fn, val: val, once: once})
	_, installed := set.notified[name]
	set.mu.Unlock()
	if installed || name == "exit" {
		return
	}
	sig, ok := signalFor(name)
	if !ok {
		return
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, sig)
	set.mu.Lock()
	set.notified[name] = ch
	set.mu.Unlock()
	state := stateOf(p.rt)
	go func() {
		for range ch {
			if state == nil || state.host == nil {
				continue
			}
			// The handler runs on the loop goroutine, like every other JS call.
			state.host.Go(func(rt *goja.Runtime) {
				p.emitSignal(name)
			})
		}
	}()
}

// emitSignal calls the handlers for a name on the loop goroutine.
func (p *processState) emitSignal(name string) { p.emit(name, name) }

// listens reports whether anyone listens to name.
func (p *processState) listens(name string) bool {
	set := p.signals()
	set.mu.Lock()
	defer set.mu.Unlock()
	return len(set.handlers[name]) > 0
}

// handlerEntry is one process listener: the callable, the function value it
// came from (for off and listeners) and whether it fires only once.
type handlerEntry struct {
	fn   goja.Callable
	val  goja.Value
	once bool
}

// handlersFor snapshots the listeners for name and drops the once-only ones,
// as an EventEmitter does before it calls them.
func (p *processState) handlersFor(name string) []goja.Callable {
	set := p.signals()
	set.mu.Lock()
	defer set.mu.Unlock()
	list := set.handlers[name]
	out := make([]goja.Callable, 0, len(list))
	keep := list[:0:0]
	for _, h := range list {
		out = append(out, h.fn)
		if !h.once {
			keep = append(keep, h)
		}
	}
	if len(keep) == 0 {
		delete(set.handlers, name)
	} else {
		set.handlers[name] = keep
	}
	return out
}

// removeHandler drops the first listener for name whose function is val, or
// every listener for name when val is undefined.
func (p *processState) removeHandler(name string, val goja.Value) {
	set := p.signals()
	set.mu.Lock()
	defer set.mu.Unlock()
	if val == nil || goja.IsUndefined(val) {
		delete(set.handlers, name)
		return
	}
	list := set.handlers[name]
	for i, h := range list {
		if h.val != nil && h.val.SameAs(val) {
			set.handlers[name] = append(list[:i:i], list[i+1:]...)
			return
		}
	}
}

// uncaught hands an exception that ended a job to process.on("uncaughtException")
// as node does: with listeners the run goes on, without them it fails. origin
// is "uncaughtException" or "unhandledRejection". A listener that throws fails
// the run with its own error (the panic leaves through the caller's guard).
func (p *processState) uncaught(err goja.Value, origin string) bool {
	if !p.listens("uncaughtException") {
		return false
	}
	for _, fn := range p.handlersFor("uncaughtException") {
		if _, e := fn(goja.Undefined(), err, p.rt.ToValue(origin)); e != nil {
			panic(e)
		}
	}
	return true
}

// routeUncaughtTo wires host's uncaught hook to p: only a JS exception is
// offered; process.exit, a timeout or an interrupt still ends the run.
func routeUncaughtTo(host *liveHost, p *processState) {
	if host == nil || p == nil {
		return
	}
	host.uncaught = func(r any) bool {
		ex, ok := r.(*goja.Exception)
		if !ok {
			return false
		}
		return p.uncaught(ex.Value(), "uncaughtException")
	}
}

// emit calls the handlers for name with one argument, on the loop goroutine.
func (p *processState) emit(name string, arg any) {
	set := p.signals()
	set.mu.Lock()
	set.mu.Unlock()
	for _, fn := range p.handlersFor(name) {
		if _, err := fn(goja.Undefined(), p.rt.ToValue(arg)); err != nil {
			panic(err)
		}
	}
}

// runExit ends a run the way node does: process.exitCode becomes the code,
// the 'exit' handlers see it and may change it, and process.exit inside a
// handler ends with its code. It returns the final code.
func (p *processState) runExit(code int) (final int) {
	p.exitCode = code
	defer func() {
		if r := recover(); r != nil {
			if sig, ok := r.(exitSignal); ok {
				final = sig.code
				return
			}
			report(p.stderr, p.rt, r)
			final = 1
		}
	}()
	p.emitExit(code)
	return p.exitCode
}

// emitExit calls the exit handlers once, with the exit code.
func (p *processState) emitExit(code int) {
	set := p.signals()
	set.mu.Lock()
	if set.dying {
		set.mu.Unlock()
		return
	}
	set.dying = true
	set.mu.Unlock()
	for _, fn := range p.handlersFor("exit") {
		if _, err := fn(goja.Undefined(), p.rt.ToValue(code)); err != nil {
			panic(err)
		}
	}
}

// killProcess implements process.kill(pid, signal): a negative pid is a process
// group, which is how Playwright kills a browser and everything it started.
func killProcess(pid int, name string) error {
	if pid == 0 {
		return fmt.Errorf("process.kill: pid 0 would end the whole group of kuhl itself")
	}
	if pid < 0 {
		return signalGroup(-pid, name)
	}
	return signalNumbered(pid, name)
}

// signalNumbered sends a named signal to one pid.
func signalNumbered(pid int, name string) error {
	sig, ok := signalFor(name)
	if !ok {
		return fmt.Errorf("process.kill: unknown signal %q", name)
	}
	return sendSignal(pid, sig)
}
