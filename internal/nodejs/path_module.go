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

// RequirePathPosix is the POSIX module, the same one `path/posix` names.
func RequirePathPosix(rt *goja.Runtime, module *goja.Object) {
	exports := module.Get("exports").(*goja.Object)
	fillPosix(rt, exports)
	_ = exports.Set("posix", exports)
}
