package nodejs

import (
	"path/filepath"
	"runtime"

	"github.com/dop251/goja"
)

// rustReportHeader builds the process.report.getReport().header object.
// A toolchain wrapper only asks whether glibcVersionRuntime exists to choose
// a native binding: musl hosts (Alpine) have no glibc loader, glibc hosts do.
func rustReportHeader(rt *goja.Runtime) *goja.Object {
	h := rt.NewObject()
	if runtime.GOOS == "linux" && !muslHost() {
		_ = h.Set("glibcVersionRuntime", "2.0")
	}
	return h
}

func muslHost() bool {
	for _, pattern := range []string{"/lib/ld-musl-*.so.1", "/usr/lib/ld-musl-*.so.1", "/lib/libc.musl-*.so.1"} {
		if matches, _ := filepath.Glob(pattern); len(matches) > 0 {
			return true
		}
	}
	return false
}
