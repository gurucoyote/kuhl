package nodejs

import (
	"encoding/base64"
	"strings"
	"time"

	"github.com/dop251/goja"
)

// The web globals a bundled library expects to find without requiring anything:
// performance, atob, btoa.
//
// They are here because playwright-core reads performance.now() while it loads,
// and its utility script uses btoa. Both are small and honest: performance.now
// really measures, atob and btoa really decode and encode.

// installWebGlobals adds the globals that a browser-facing library assumes.
func installWebGlobals(vm *goja.Runtime) {
	start := time.Now()
	perf := vm.NewObject()
	_ = perf.Set("now", func(goja.FunctionCall) goja.Value {
		// Milliseconds with a fraction, like the browser: Date.now() is too coarse
		// for a library that measures a request.
		return vm.ToValue(float64(time.Since(start).Nanoseconds()) / 1e6)
	})
	_ = perf.Set("timeOrigin", float64(start.UnixNano())/1e6)
	_ = perf.Set("mark", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = perf.Set("measure", func(goja.FunctionCall) goja.Value { return goja.Undefined() })
	_ = perf.Set("getEntries", func(goja.FunctionCall) goja.Value { return vm.NewArray() })
	_ = perf.Set("getEntriesByName", func(goja.FunctionCall) goja.Value { return vm.NewArray() })
	_ = vm.Set("performance", perf)

	_ = vm.Set("atob", func(call goja.FunctionCall) goja.Value {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(call.Argument(0).String()))
		if err != nil {
			// The browser answers a broken string with a throw, and a library that
			// gets an empty string instead cannot tell.
			panic(vm.NewTypeError("atob: the string to be decoded is not correctly encoded"))
		}
		return vm.ToValue(string(raw))
	})
	installDynamicImportStub(vm)
	_ = vm.Set("btoa", func(call goja.FunctionCall) goja.Value {
		s := call.Argument(0).String()
		// Node encodes Latin-1: one code point, one byte. Reading s as bytes
		// would both hide the range check (a byte is never above 0xFF) and
		// encode UTF-8 instead, so "ÿ" came out as two bytes.
		raw := make([]byte, 0, len(s))
		for _, r := range s {
			if r > 0xff {
				panic(vm.NewTypeError("btoa: the string contains characters outside of the Latin1 range"))
			}
			raw = append(raw, byte(r))
		}
		return vm.ToValue(base64.StdEncoding.EncodeToString(raw))
	})
}
