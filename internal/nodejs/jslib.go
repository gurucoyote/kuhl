package nodejs

import (
	"embed"

	"github.com/dop251/goja"
)

// Modules that are cheaper and more faithful in JavaScript than in Go live as
// real module sources, so they get a proper module object, __filename and a
// require() like any other module.
//
//go:embed jsmodules/*.js
var jsModules embed.FS

func embeddedModule(name string) (string, bool) {
	b, err := jsModules.ReadFile("jsmodules/" + name + ".js")
	if err != nil {
		return "", false
	}
	return string(b), true
}

func (m *moduleSystem) loadEmbedded(name string) (goja.Value, error) {
	src, ok := embeddedModule(name)
	if !ok {
		return goja.Undefined(), errModuleNotFound
	}
	return m.runModule("node:internal/"+name, "internal/"+name+".js", "internal", []byte(src))
}
