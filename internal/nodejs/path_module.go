package nodejs

// Which flavour `require("path")` answers with: POSIX everywhere except
// Windows, where Node hands out the win32 one. `path/posix` is always POSIX,
// also on Windows, because package code branches on it.

import (
	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

func init() {
	require.RegisterCoreModule("path", RequirePath)
	require.RegisterCoreModule("path/posix", RequirePathPosix)
}

// addWin32 hangs path.win32 off a path module object. Node offers the win32
// flavour on every platform, and path.posix.win32 / path.win32.posix point at
// each other, so this is not the host's separator but a second module.
func addWin32(rt *goja.Runtime, exports *goja.Object) {
	win := win32Exports(rt)
	_ = win.Set("posix", exports)
	_ = exports.Set("win32", win)
}

// RequirePathPosix is the POSIX module, the same one `path/posix` names.
func RequirePathPosix(rt *goja.Runtime, module *goja.Object) {
	exports := module.Get("exports").(*goja.Object)
	fillPosix(rt, exports)
	_ = exports.Set("posix", exports)
	addWin32(rt, exports)
}
