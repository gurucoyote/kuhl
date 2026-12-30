package nodejs

import (
	_ "embed"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

// consoleJS implements the console object. goja_nodejs's own console writes
// through Go's log package (timestamps on every line) and formats arrays as
// comma lists, which is exactly the shape an agent misreads. This one writes
// plain lines.
//
//go:embed js/console.js
var consoleJS string

//go:embed js/bootstrap.js
var bootstrapJS string

//go:embed js/events-web.js
var eventsWebJS string

//go:embed js/web-api.js
var webAPIJS string

// bootPrograms compiles the four scripts once per process: a goja.Program can
// run in any runtime, and compiling them again for every run or session is
// what made many short runs slow.
var bootPrograms = sync.OnceValue(func() map[string]*goja.Program {
	return map[string]*goja.Program{
		"console":    goja.MustCompile("", consoleJS, false),
		"events-web": goja.MustCompile("", eventsWebJS, false),
		"web-api":    goja.MustCompile("", webAPIJS, false),
		"bootstrap":  goja.MustCompile("", bootstrapJS, false),
	}
})

func runBoot(rt *goja.Runtime, name string) {
	if _, err := rt.RunProgram(bootPrograms()[name]); err != nil {
		panic(err)
	}
}

func init() {
	require.RegisterCoreModule("console", func(rt *goja.Runtime, module *goja.Object) {
		_ = module.Set("exports", rt.Get("console"))
	})
}

// installGlobals must run after the process object exists: console writes
// through process.stdout and process.stderr. The bootstrap after it repairs
// library-level gaps that are cheaper to patch than to reimplement.
func installGlobals(rt *goja.Runtime, timeout time.Duration) *wasmEnv {
	// Node 24 has a global crypto: the same object as crypto.webcrypto.
	rt.GlobalObject().Set("crypto", newWebCrypto(rt))
	wasm := installWasm(rt, timeout)
	// First, so that every module below captures node's timers.
	installTimers(rt)
	runBoot(rt, "console")
	installStackError(rt)
	installNet(rt)
	installDNS(rt)
	installFetch(rt)
	installDgram(rt)
	installChildProcess(rt)
	installSQLite(rt)
	installHTTP2Bridge(rt)
	installWebGlobals(rt)
	runBoot(rt, "events-web")
	runBoot(rt, "web-api")
	runBoot(rt, "bootstrap")
	return wasm
}
