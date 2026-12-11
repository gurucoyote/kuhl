//go:build windows

package nodejs

// The win32 flavour of Node's path module. On Windows a script that calls
// require("path") expects backslashes, drive letters and ";" as the list
// separator. The implementation is the host-independent win32 module in
// path_win32.go (node's own rules, checked against node on Linux, where
// path.win32 answers the same on every platform); `path/posix` and
// `path.posix` stay the POSIX module.

import (
	"os"
	"path/filepath"

	"github.com/dop251/goja"
)

// RequirePath is the win32 module: on Windows node's require("path") and
// require("path/win32") are the SAME object, and packages compare them, so
// this hands out the shared one instead of building a second copy.
func RequirePath(rt *goja.Runtime, module *goja.Object) {
	_ = module.Set("exports", win32Exports(rt))
	exports := module.Get("exports").(*goja.Object)
	posix := rt.NewObject()
	fillPosix(rt, posix)
	_ = posix.Set("posix", posix)
	_ = posix.Set("win32", exports)
	_ = exports.Set("posix", posix)
	_ = exports.Set("win32", exports)
}

// resolvePathWin is path.resolve with Windows rules: walk right to left until
// an absolute path stops the walk, then clean and prepend the working dir.
func resolvePathWin(parts []string) string {
	resolved := ""
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		if p == "" {
			continue
		}
		if resolved == "" {
			resolved = p
		} else {
			resolved = p + `\` + resolved
		}
		if filepath.IsAbs(p) {
			return filepath.Clean(resolved)
		}
	}
	wd, err := os.Getwd()
	if err != nil {
		wd = "."
	}
	return filepath.Clean(wd + `\` + resolved)
}
