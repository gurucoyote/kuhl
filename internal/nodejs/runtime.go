package nodejs

import (
	"fmt"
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
// package knows. What actually runs is named in process.versions.akmesh.
const DefaultNodeVersion = "22.11.0"

// ToolVersion is this program's own version.
const ToolVersion = "0.1.0"

var startTime = time.Now()

// Options describes one run.
type Options struct {
	Source      string   // the JavaScript to execute
	Filename    string   // module name used in stack traces; "[eval]" or "[stdin]" are allowed
	Argv        []string // process.argv, complete
	NodeVersion string
	ToolVersion string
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

	registry := require.NewRegistry()
	loop := eventloop.NewEventLoop(eventloop.WithRegistry(registry))

	defer func() {
		if r := recover(); r != nil {
			report(nil, r)
			code = 1
		}
	}()

	loop.Run(func(vm *goja.Runtime) {
		code = execute(vm, loop, opts)
	})
	// Cancel whatever timers are still pending: a script that exited or threw
	// must not keep the process alive.
	loop.Terminate()
	return code
}

func execute(vm *goja.Runtime, loop *eventloop.EventLoop, opts Options) (code int) {
	filename := opts.Filename
	dir := cwd()
	if !strings.HasPrefix(filename, "[") {
		filename = absPath(filename)
		dir = filepath.Dir(filename)
	}

	buffer.Enable(vm)
	url.Enable(vm)

	proc := installProcess(vm, opts.Argv, opts.NodeVersion, opts.ToolVersion)
	installGlobals(vm)

	// Our own registry handle is only used to reach the core modules; the
	// file-relative loader below replaces the global require().
	coreRegistry := require.NewRegistry()
	coreModule := coreRegistry.Enable(vm)
	modules := newModuleSystem(vm, coreModule)
	_ = vm.Set("require", modules.requireFor(dir))

	moduleObj := vm.NewObject()
	exportsObj := vm.NewObject()
	_ = moduleObj.Set("exports", exportsObj)
	_ = vm.Set("module", moduleObj)
	_ = vm.Set("exports", exportsObj)
	_ = vm.Set("__filename", filename)
	_ = vm.Set("__dirname", dir)
	_ = vm.Set("global", vm.GlobalObject())

	prog, err := goja.Compile(filename, opts.Source, false)
	if err != nil {
		report(vm, err)
		return 1
	}

	func() {
		defer func() {
			if r := recover(); r != nil {
				if sig, ok := r.(exitSignal); ok {
					code = sig.code
					loop.StopNoWait()
					return
				}
				report(vm, r)
				code = 1
				loop.StopNoWait()
			}
		}()
		_, runErr := vm.RunProgram(prog)
		if runErr != nil {
			report(vm, runErr)
			code = 1
			loop.StopNoWait()
		}
	}()

	if code == 0 {
		if v := proc.obj.Get("exitCode"); v != nil && !goja.IsUndefined(v) {
			code = int(v.ToInteger())
		}
	}
	return code
}

// report prints an abort reason the way Node does: the stack for an Error,
// "Uncaught " plus the value for everything else.
func report(vm *goja.Runtime, r interface{}) {
	switch e := r.(type) {
	case *goja.Exception:
		reportValue(e.Value())
	case *goja.InterruptedError:
		fmt.Fprintln(os.Stderr, "Terminated:", e.Error())
	case *goja.CompilerSyntaxError:
		fmt.Fprintln(os.Stderr, e.Error())
	case *goja.CompilerReferenceError:
		fmt.Fprintln(os.Stderr, e.Error())
	case exitSignal:
		// handled by the caller; nothing to print
	case error:
		fmt.Fprintln(os.Stderr, e.Error())
	default:
		if vm != nil {
			reportValue(vm.ToValue(r))
			return
		}
		fmt.Fprintln(os.Stderr, r)
	}
}

func reportValue(v goja.Value) {
	if v == nil {
		fmt.Fprintln(os.Stderr, "Uncaught undefined")
		return
	}
	if obj, ok := v.(*goja.Object); ok {
		if stack := obj.Get("stack"); stack != nil && !goja.IsUndefined(stack) {
			if s := strings.TrimSpace(stack.String()); s != "" {
				fmt.Fprintln(os.Stderr, cleanStack(s))
				return
			}
		}
	}
	fmt.Fprintln(os.Stderr, "Uncaught "+v.String())
}

// goja writes a position as line:col(offset). The offset is noise for anyone
// reading the trace, and Node never prints it.
var frameOffset = regexp.MustCompile(`:(\d+):(\d+)\((\d+)\)`)

func cleanStack(s string) string {
	return frameOffset.ReplaceAllString(s, ":$1:$2")
}
