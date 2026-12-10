package nodejs

import (
	_ "embed"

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

func init() {
	require.RegisterCoreModule("console", func(rt *goja.Runtime, module *goja.Object) {
		_ = module.Set("exports", rt.Get("console"))
	})
}

// installGlobals must run after the process object exists: console writes
// through process.stdout and process.stderr. The bootstrap after it repairs
// library-level gaps that are cheaper to patch than to reimplement.
func installGlobals(rt *goja.Runtime) {
	// First, so that every module below captures node's timers.
	installTimers(rt)
	if _, err := rt.RunString(consoleJS); err != nil {
		panic(err)
	}
	installStackError(rt)
	installNet(rt)
	installDNS(rt)
	installFetch(rt)
	installDgram(rt)
	installSQLite(rt)
	installHTTP2Bridge(rt)
	installWebGlobals(rt)
	if _, err := rt.RunString(eventsWebJS); err != nil {
		panic(err)
	}
	if _, err := rt.RunString(webAPIJS); err != nil {
		panic(err)
	}
	if _, err := rt.RunString(bootstrapJS); err != nil {
		panic(err)
	}
}
