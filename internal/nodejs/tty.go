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
			return rt.ToValue(isTerminal(fd))
		})

		newStream := func(call goja.FunctionCall) goja.Value {
			fd := int(call.Argument(0).ToInteger())
			obj := rt.NewObject()
			_ = obj.Set("fd", fd)
			_ = obj.Set("isTTY", isTerminal(fd))
			_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
				data := argBytes(rt, call.Argument(0))
				if f := stdFile(fd); f != nil {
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
// the hands of the garbage collector.
func stdFile(fd int) *os.File {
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

func isTerminal(fd int) bool {
	f := stdFile(fd)
	if f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
