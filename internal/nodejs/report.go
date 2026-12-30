package nodejs

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"

	"github.com/dop251/goja"
)

// processReport is process.report.getReport(), as far as packages read it: they
// choose a native binding by the C library. glibcVersionRuntime is there on a
// glibc host only and is the real version, because sharp and detect-libc
// compare it; sharedObjects names the loader of a musl host.
func processReport(rt *goja.Runtime, argv []string, nodeVersion string) *goja.Object {
	header := map[string]any{
		"event":         "JavaScript API",
		"trigger":       "GetReport",
		"processId":     os.Getpid(),
		"cwd":           cwd(),
		"commandLine":   argv,
		"nodejsVersion": "v" + nodeVersion,
		"arch":          nodeArch(),
		"platform":      nodePlatform(),
	}
	shared := []string{}
	if runtime.GOOS == "linux" {
		if shared = muslLoaders(); len(shared) == 0 {
			if version := glibcVersion(); version != "" {
				header["glibcVersionRuntime"] = version
			}
		}
	}
	report := rt.NewObject()
	_ = report.Set("header", header)
	_ = report.Set("sharedObjects", rt.ToValue(shared))
	return report
}

func muslLoaders() []string {
	for _, pattern := range []string{"/lib/ld-musl-*.so.1", "/usr/lib/ld-musl-*.so.1", "/lib/libc.musl-*.so.1"} {
		if matches, _ := filepath.Glob(pattern); len(matches) > 0 {
			return matches
		}
	}
	return []string{}
}

var glibcBanner = regexp.MustCompile(`GNU C Library [^\n]*version (\d+\.\d+)`)

// glibcVersion reads the version out of the C library itself: kuhl is not
// linked against it and cannot ask.
func glibcVersion() string {
	for _, pattern := range []string{"/lib/*-linux-gnu*/libc.so.6", "/lib64/libc.so.6", "/lib/libc.so.6", "/usr/lib/libc.so.6"} {
		matches, _ := filepath.Glob(pattern)
		for _, file := range matches {
			if lib, err := os.ReadFile(file); err == nil {
				if m := glibcBanner.FindSubmatch(lib); m != nil {
					return string(m[1])
				}
			}
		}
	}
	return ""
}
