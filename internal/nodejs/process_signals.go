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
	handlers map[string][]goja.Callable
	notified map[string]chan os.Signal
	// dying is set by process.exit, so a late signal does not restart the work.
	dying bool
}

func (p *processState) signals() *signalSet {
	if p.sig == nil {
		p.sig = &signalSet{handlers: map[string][]goja.Callable{}, notified: map[string]chan os.Signal{}}
	}
	return p.sig
}

// addHandler registers a listener. A signal name gets a real signal channel the
// first time it is listened to; "exit" is called by the host when the run ends.
func (p *processState) addHandler(name string, fn goja.Callable, once bool) {
	set := p.signals()
	set.mu.Lock()
	set.handlers[name] = append(set.handlers[name], fn)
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

// emit calls the handlers for name with one argument, on the loop goroutine.
func (p *processState) emit(name string, arg any) {
	set := p.signals()
	set.mu.Lock()
	list := set.handlers[name]
	set.mu.Unlock()
	for _, fn := range list {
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
	list := set.handlers["exit"]
	set.mu.Unlock()
	for _, fn := range list {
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
