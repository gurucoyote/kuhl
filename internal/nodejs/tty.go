package nodejs

import (
	"os"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

// tty answers the question packages ask before choosing a code path: is this
// descriptor a terminal? Our own stdout may well be one, so the answer is
// measured and not hardwired to false.
//
// Descriptors 0, 1 and 2 are answered through the os.Std* values, never through
// os.NewFile(fd). os.NewFile attaches a finalizer that CLOSES the descriptor, so
// every isatty(1) call from a package (chalk does it through supports-color)
// left a File behind that closed our stdout on the next garbage collection: the
// process kept running and its output silently went nowhere.
func init() {
	require.RegisterCoreModule("tty", func(rt *goja.Runtime, module *goja.Object) {
		exports := module.Get("exports").(*goja.Object)

		_ = exports.Set("isatty", func(call goja.FunctionCall) goja.Value {
			fd := int(call.Argument(0).ToInteger())
			return rt.ToValue(isTerminal(rt, fd))
		})

		newStream := func(call goja.FunctionCall) goja.Value {
			fd := int(call.Argument(0).ToInteger())
			obj := rt.NewObject()
			_ = obj.Set("fd", fd)
			_ = obj.Set("isTTY", isTerminal(rt, fd))
			_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
				data := argBytes(rt, call.Argument(0))
				if f := stdFile(rt, fd); f != nil {
					_, _ = f.Write(data)
				}
				return rt.ToValue(true)
			})
			return obj
		}
		_ = exports.Set("WriteStream", newStream)
		_ = exports.Set("ReadStream", newStream)
	})
}

// stdFile returns the process file for a standard descriptor and nil for
// anything else: wrapping an arbitrary descriptor would put its lifetime into
// the hands of the garbage collector. The files come from the run's Options
// when the caller supplied them, so an embedding host keeps its own streams.
func stdFile(rt *goja.Runtime, fd int) *os.File {
	if activeProcess != nil && activeProcess.rt == rt {
		switch fd {
		case 0:
			return activeProcess.stdin
		case 1:
			return activeProcess.stdout
		case 2:
			return activeProcess.stderr
		}
	}
	switch fd {
	case 0:
		return os.Stdin
	case 1:
		return os.Stdout
	case 2:
		return os.Stderr
	}
	return nil
}

func isTerminal(rt *goja.Runtime, fd int) bool {
	f := stdFile(rt, fd)
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
