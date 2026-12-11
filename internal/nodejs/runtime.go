package nodejs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/eventloop"
	"github.com/dop251/goja_nodejs/require"
	"github.com/dop251/goja_nodejs/url"
)

// DefaultNodeVersion is what the runtime reports as process.version. Scripts
// and packages choose their code path on it, so it has to look like a Node the
// package knows. What actually runs is named in process.versions.kuhl.
const DefaultNodeVersion = "22.11.0"

// ToolVersion is this runtime's own version, in semantic versioning. It is a
// variable so a release build can stamp it: -X .../internal/nodejs.ToolVersion.
var ToolVersion = "0.3.0"

var startTime = time.Now()

// Options describes one run.
type Options struct {
	Source      string   // the JavaScript to execute
	Filename    string   // module name used in stack traces; "[eval]" or "[stdin]" are allowed
	Argv        []string // process.argv, complete
	NodeVersion string
	ToolVersion string
	// Stdin/Stdout/Stderr are the process streams a script sees. A multicall
	// host passes its own files here; nil means this process's os.Std*.
	Stdin  *os.File
	Stdout *os.File
	Stderr *os.File
	// Timeout stops a script that runs too long (a loop that never ends, a
	// request that hangs). Zero means no limit.
	Timeout time.Duration
	// AllowProcesses names the programs child_process may start. Empty means
	// none: the module loads, every start is refused.
	AllowProcesses []string
	// SelfName is the name this process answers to when it runs inside a
	// multicall host (the binary on disk is akmesh, the command is kuhl).
	// Child processes that start this binary again get it as argv[0], because
	// a multicall dispatcher decides from argv[0] which command it is running;
	// with the file name alone the child would be an unknown command. Empty
	// means the file name is the name, as for the standalone binary.
	SelfName string
}

// Run executes one script and returns the exit code the process should have.
func Run(opts Options) (code int) {
	if opts.NodeVersion == "" {
		opts.NodeVersion = DefaultNodeVersion
	}
	if opts.ToolVersion == "" {
		opts.ToolVersion = ToolVersion
	}
	if opts.Filename == "" {
		opts.Filename = "[stdin]"
	}
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}

	registry := require.NewRegistry()
	loop := eventloop.NewEventLoop(eventloop.WithRegistry(registry))
	host := newLiveHost(loop)

	var proc *processState
	var vm *goja.Runtime
	defer func() {
		// Last resort: a panic that escaped the loop. The loop is unusable
		// then, so there is nothing left to clean up through it.
		if r := recover(); r != nil {
			if sig, ok := r.(exitSignal); ok {
				code = sig.code
				return
			}
			report(opts.Stderr, nil, r)
			code = 1
		}
	}()

	var timer *time.Timer
	loop.Run(func(rt *goja.Runtime) {
		vm = rt
		if opts.Timeout > 0 {
			// Interrupt is the only way out of a script that holds the thread;
			// stopping the loop and closing the host ends a run that waits (a
			// server, a request, a long timer).
			timer = time.AfterFunc(opts.Timeout, func() {
				host.fail(errTimedOut)
				rt.Interrupt(errTimedOut.Error())
				host.close()
			})
		}
		code, proc = execute(rt, host, opts)
	})
	// The loop drained by itself: 'beforeExit' may schedule more work, and
	// then the loop runs again, as in node.
	for proc != nil && host.failed() == nil && proc.listens("beforeExit") {
		before := host.ran.Load()
		loop.Run(func(*goja.Runtime) {
			host.guard(func() { proc.emit("beforeExit", proc.exitCode) })
		})
		if host.ran.Load() == before {
			break
		}
	}
	if timer != nil {
		timer.Stop()
	}
	if proc != nil {
		switch f := host.failed().(type) {
		case nil:
			code = proc.exitCode
		case exitSignal:
			code = f.code
		default:
			if f == errTimedOut {
				fmt.Fprintln(opts.Stderr, "Terminated:", errTimedOut)
			} else {
				report(opts.Stderr, vm, f)
			}
			code = 1
		}
		// 'exit' handlers run on the stopped loop: nothing queued runs
		// between them, as in node. A timed-out run gets none; its script
		// is what did not end.
		if host.failed() != errTimedOut {
			code = proc.runExit(code)
		}
	}
	// Children and servers first: a browser that outlives its script is a
	// leak the next run inherits. Then cancel the timers a script left behind.
	host.close()
	loop.Terminate()
	return code
}

// errTimedOut ends a run that took longer than Options.Timeout.
var errTimedOut = errors.New("execution timed out")

func execute(vm *goja.Runtime, host *liveHost, opts Options) (code int, proc *processState) {
	filename := opts.Filename
	dir := cwd()
	if !strings.HasPrefix(filename, "[") {
		filename = absPath(filename)
		dir = filepath.Dir(filename)
	}

	buffer.Enable(vm)
	enableBufferUtf16le(vm)
	enableBufferSearch(vm)
	url.Enable(vm)

	// The state comes first: process.on needs the live host to deliver a signal.
	setState(vm, host, opts.AllowProcesses, opts.SelfName)
	proc = installProcess(vm, opts.Argv, opts.NodeVersion, opts.ToolVersion, opts.Stdin, opts.Stdout, opts.Stderr)
	installGlobals(vm)
	// Only the CLI turns an unhandled rejection into a fatal error; a Session
	// reports it to its caller instead (see RunBlock).
	installUnhandledRejections(vm)

	// Our own registry handle is only used to reach the core modules; the
	// file-relative loader below replaces the global require().
	coreRegistry := require.NewRegistry()
	coreModule := coreRegistry.Enable(vm)
	modules := newModuleSystem(vm, coreModule)
	requireVal := modules.requireFor(dir)
	_ = vm.Set("require", requireVal)

	moduleObj := vm.NewObject()
	exportsObj := vm.NewObject()
	_ = moduleObj.Set("exports", exportsObj)
	modules.setMain(moduleObj, filename)
	_ = vm.Set("module", moduleObj)
	_ = vm.Set("exports", exportsObj)
	_ = vm.Set("__filename", filename)
	_ = vm.Set("__dirname", dir)
	_ = vm.Set("global", vm.GlobalObject())

	// The main script runs in a module scope, like every required file: a
	// top-level var must not become a global the next module can read.
	wrapped := "(function (exports, require, module, __filename, __dirname) {" +
		stripShebang(opts.Source) + "\n})"
	prog, err := goja.Compile(filename, rewriteDynamicImport(wrapped), false)
	if err != nil {
		report(opts.Stderr, vm, err)
		return 1, nil
	}

	// A throw or process.exit becomes the run's failure; Run reports it.
	host.guard(func() {
		v, runErr := vm.RunProgram(prog)
		if runErr == nil {
			if fn, ok := goja.AssertFunction(v); ok {
				_, runErr = fn(goja.Undefined(), exportsObj, requireVal, moduleObj,
					vm.ToValue(filename), vm.ToValue(dir))
			}
		}
		if runErr != nil {
			panic(runErr)
		}
	})
	return 0, proc
}

// stripShebang replaces a leading "#!" line with a comment of the same length,
// so line numbers in stack traces stay right. Node ignores the line; goja does
// not, and a CLI script starts with one.
func stripShebang(src string) string {
	if !strings.HasPrefix(src, "#!") {
		return src
	}
	if i := strings.IndexByte(src, '\n'); i >= 0 {
		return "//" + src[2:i+1] + src[i+1:]
	}
	return "//"
}

// report prints an abort reason the way Node does: the stack for an Error,
// "Uncaught " plus the value for everything else.
// trackRejections does what node does with a rejected promise nobody handles:
// once the microtasks after the rejection have run and still no handler is
// attached, 'unhandledRejection' gets it, or without a listener the run fails
// with exit code 1. Before this, such a run ended silently with 0.
func trackRejections(vm *goja.Runtime, host *liveHost, proc *processState, stderr io.Writer) {
	pending := map[*goja.Promise]bool{} // touched on the loop goroutine only
	vm.SetPromiseRejectionTracker(func(p *goja.Promise, op goja.PromiseRejectionOperation) {
		if op == goja.PromiseRejectionHandle {
			delete(pending, p)
			return
		}
		pending[p] = true
		// A loop job runs after the current microtasks, so a .catch attached
		// in the meantime has already cleared the entry.
		host.Go(func(vm *goja.Runtime) {
			if !pending[p] {
				return
			}
			delete(pending, p)
			reason := p.Result()
			set := proc.signals()
			set.mu.Lock()
			hooks := set.handlers["unhandledRejection"]
			set.mu.Unlock()
			if len(hooks) > 0 {
				for _, fn := range hooks {
					if _, err := fn(goja.Undefined(), reason, vm.ToValue(p)); err != nil {
						panic(err)
					}
				}
				return
			}
			if obj, ok := reason.(*goja.Object); ok && obj.Get("stack") != nil && !goja.IsUndefined(obj.Get("stack")) {
				reportValue(stderr, reason)
			} else {
				fmt.Fprintf(stderr, "[UnhandledPromiseRejection: This error originated either by throwing inside of an async function without a catch block, or by rejecting a promise which was not handled with .catch(). The promise rejected with the reason \"%s\".] {\n  code: 'ERR_UNHANDLED_REJECTION'\n}\n", reason)
			}
			panic(exitSignal{code: 1})
		})
	})
}

func report(w io.Writer, vm *goja.Runtime, r any) {
	switch e := r.(type) {
	case *goja.Exception:
		reportValue(w, e.Value())
	case *goja.InterruptedError:
		fmt.Fprintln(w, "Terminated:", e.Error())
	case *goja.CompilerSyntaxError:
		fmt.Fprintln(w, e.Error())
	case *goja.CompilerReferenceError:
		fmt.Fprintln(w, e.Error())
	case exitSignal:
		// handled by the caller; nothing to print
	case error:
		fmt.Fprintln(w, e.Error())
	default:
		if vm != nil {
			reportValue(w, vm.ToValue(r))
			return
		}
		fmt.Fprintln(w, r)
	}
}

func reportValue(w io.Writer, v goja.Value) {
	if v == nil {
		fmt.Fprintln(w, "Uncaught undefined")
		return
	}
	if obj, ok := v.(*goja.Object); ok {
		if stack := obj.Get("stack"); stack != nil && !goja.IsUndefined(stack) {
			if s := strings.TrimSpace(stack.String()); s != "" {
				fmt.Fprintln(w, cleanStack(s))
				return
			}
		}
	}
	fmt.Fprintln(w, "Uncaught "+v.String())
}

// goja writes a position as line:col(offset). The offset is noise for anyone
// reading the trace, and Node never prints it.
var frameOffset = regexp.MustCompile(`:(\d+):(\d+)\((\d+)\)`)

func cleanStack(s string) string {
	return frameOffset.ReplaceAllString(s, ":$1:$2")
}
