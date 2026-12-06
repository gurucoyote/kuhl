//go:build !windows

package nodejs

import "github.com/dop251/goja"

// RequirePath on a POSIX host is the same module as path/posix. path.win32 is
// deliberately absent here: kuhl does not emulate another host's separators.
func RequirePath(rt *goja.Runtime, module *goja.Object) {
	RequirePathPosix(rt, module)
}
