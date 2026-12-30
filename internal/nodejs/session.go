package nodejs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/eventloop"
	"github.com/dop251/goja_nodejs/require"
	url "github.com/gurucoyote/kuhl/internal/nodeurl"
)

// Session is a runtime that runs more than one script: the runtime and the event
// loop stay, every block is a fresh function scope, and globalThis is shared.
//
// It exists for callers that have several scripts to run in one process - a
// Bruno request has a pre-request script, tests and a post-response script - and
// it is the place where a later live channel from a goroutine can hang its
// cleanup registry. Run() keeps its contract: one script, then the process ends.
type Session struct {
	rt   *goja.Runtime
	loop *eventloop.EventLoop
	opts SessionOptions
	// blocks counts the scripts run, so a filename can be told apart.
	blocks int
	// proc is the process object of this session, for exit handlers.
	proc *processState
	// live carries goroutine events into the loop and holds the cleanups.
	live *liveHost
	// closed is atomic: a feed goroutine reads it while the owner closes.
	closed atomic.Bool
}

// SessionOptions describes a session. Filename and Dir are the base for
// __filename and __dirname of every block, and for relative require().
type SessionOptions struct {
	Filename string
	Dir      string
	Argv     []string
	Stdin    *os.File
	Stdout   *os.File
	Stderr   *os.File
	// Timeout stops a block that runs too long; zero means no limit.
	Timeout time.Duration
	// MaxJSHeapBytes stops a block while the process's live Go heap is more
	// than this many bytes above where it was when the block started. The heap
	// is process-wide: Go cannot attribute it per goroutine, so allocations by
	// the host or another Session in the same process count too. Zero or
	// negative means no limit (the default).
	MaxJSHeapBytes int64
	// AllowProcesses names the programs child_process may start. Empty means
	// none: the module loads, every start is refused.
	AllowProcesses []string
	// SelfName is the command name this process answers to inside a multicall
	// host; see Options.SelfName. Empty means the file name.
	SelfName string
}

// NewSession builds the runtime once: buffers, url, process, globals and the
// file-relative require, the same set a script run through Run() sees.
func NewSession(opts SessionOptions) (*Session, error) {
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Filename == "" {
		opts.Filename = "[session]"
	}
	if opts.Dir == "" {
		opts.Dir = cwd()
	}
	s := &Session{opts: opts}
	registry := require.NewRegistry()
	s.loop = eventloop.NewEventLoop(eventloop.WithRegistry(registry))
	s.live = newLiveHost(s.loop)

	s.loop.Run(func(vm *goja.Runtime) {
		s.rt = vm
		buffer.Enable(vm)
		enableBufferUtf16le(vm)
		enableBufferSearch(vm)
		url.Enable(vm)

		setState(vm, s.live, opts.AllowProcesses, opts.SelfName)
		proc := installProcess(vm, opts.Argv, DefaultNodeVersion, ToolVersion, opts.Stdin, opts.Stdout, opts.Stderr)
		s.proc = proc
		routeUncaughtTo(s.live, proc)
		wasm := installGlobals(vm, opts.Timeout)
		s.live.OnClose(wasm.close)

		coreRegistry := require.NewRegistry()
		coreModule := coreRegistry.Enable(vm)
		modules := newModuleSystem(vm, coreModule)
		reqVal := modules.requireFor(opts.Dir)
		_ = vm.Set("require", reqVal)
		_ = vm.Set("global", vm.GlobalObject())
		_ = vm.Set("__filename", opts.Filename)
		_ = vm.Set("__dirname", opts.Dir)
		_ = vm.Set("module", vm.NewObject())
		_ = vm.Set("exports", vm.NewObject())
	})
	if s.rt == nil {
		return nil, fmt.Errorf("session: runtime did not start")
	}
	return s, nil
}

// Runtime exposes the goja runtime, for a caller that has to put values in
// before the first block (a request object, an assertion library).
func (s *Session) Runtime() *goja.Runtime { return s.rt }

// RunBlock runs one script. It is wrapped in a function, so a top-level const
// or let lives as long as the block and cannot collide with the next one; what a
// block wants to keep must go to globalThis (or to an object the host provides).
//
// It returns when the block and everything it scheduled have finished. A
// rejected promise is returned as the error: a script that fails in an async
// function must not look like a success.
func (s *Session) RunBlock(name, src string) (goja.Value, error) {
	if s.closed.Load() {
		return nil, fmt.Errorf("session: closed")
	}
	s.blocks++
	filename := name
	if !strings.HasPrefix(name, "[") && !strings.HasPrefix(name, "/") {
		filename = filepath.Join(s.opts.Dir, name)
	}

	wrapped := "(function () { var __kuhlImport = __kuhlImportFor(__dirname);" + stripShebang(src) + "\n})"
	prog, err := goja.Compile(filename, rewriteDynamicImport(wrapped), false)
	if err != nil {
		return nil, err
	}

	var value goja.Value
	var runErr error
	var timer *time.Timer
	stopHeap := func() {}
	s.loop.Run(func(vm *goja.Runtime) {
		if s.opts.Timeout > 0 {
			// As in Run: stop the loop and close the host, so a block that
			// waits on a server or a request ends too. The session is done.
			timer = time.AfterFunc(s.opts.Timeout, func() {
				s.live.fail(errTimedOut)
				vm.Interrupt(errTimedOut.Error())
				s.live.close()
			})
		}
		stopHeap = watchHeap(vm, s.live, s.opts.MaxJSHeapBytes, s.live.close)
		s.live.guard(func() {
			fnVal, err := vm.RunProgram(prog)
			if err != nil {
				runErr = err
				return
			}
			fn, ok := goja.AssertFunction(fnVal)
			if !ok {
				runErr = fmt.Errorf("%s: block is not a function", filename)
				return
			}
			v, err := fn(goja.Undefined())
			if err != nil {
				runErr = err
				return
			}
			value = v
		})
	})
	if timer != nil {
		timer.Stop()
	}
	stopHeap()
	switch f := s.live.takeFailure().(type) {
	case nil:
	case exitSignal:
		// process.exit inside a block ends the session's block, not the
		// host: the caller decides what an exit means for a run. The exit
		// handlers run first, on the stopped loop.
		if s.proc != nil {
			s.proc.emitExit(f.code)
		}
		value, runErr = s.rt.ToValue(f.code), nil
	default:
		if f == errTimedOut {
			s.Close()
			return nil, fmt.Errorf("session: %w", errTimedOut)
		}
		if runErr == nil {
			runErr = fmt.Errorf("%v", f)
		}
	}
	// A block may return a promise. It is inspected only now, after the loop has
	// run to completion: before that every promise is pending, and a rejected one
	// would look like a success.
	if runErr == nil && value != nil {
		if p, ok := value.Export().(*goja.Promise); ok {
			switch p.State() {
			case goja.PromiseStateRejected:
				if e, ok := p.Result().Export().(error); ok {
					runErr = e
				} else {
					runErr = fmt.Errorf("%v", p.Result())
				}
			case goja.PromiseStatePending:
				runErr = fmt.Errorf("%s: block returned a promise that did not settle", filename)
			}
		}
	}
	if runErr != nil {
		return nil, runErr
	}
	return value, nil
}

// Close ends the loop and drops every pending timer. Calling it twice is fine.
func (s *Session) Close() {
	if s.closed.Swap(true) {
		return
	}
	// Cleanups first: a child process is killed while the loop still exists, so
	// its last output is delivered instead of lost.
	s.live.close()
	s.loop.Terminate()
}

// SetGlobal sets a value on globalThis, the shared state between blocks.
func (s *Session) SetGlobal(name string, v any) error {
	return s.rt.Set(name, s.rt.ToValue(v))
}
