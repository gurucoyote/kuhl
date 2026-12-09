//go:build windows

package nodejs

// The win32 flavour of Node's path module. On Windows a script that calls
// require("path") expects backslashes, drive letters and ";" as the list
// separator; stdlib filepath is exactly that, so this is a thin layer over it.
// `path/posix` and `path.posix` stay the POSIX module.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/dop251/goja"
)

// RequirePath is the win32 module.
func RequirePath(rt *goja.Runtime, module *goja.Object) {
	exports := module.Get("exports").(*goja.Object)

	exports.Set("join", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, a := range call.Arguments {
			if s := a.String(); s != "" {
				parts = append(parts, s)
			}
		}
		if len(parts) == 0 {
			return rt.ToValue(".")
		}
		return rt.ToValue(filepath.Join(parts...))
	})

	exports.Set("resolve", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, a := range call.Arguments {
			parts = append(parts, a.String())
		}
		return rt.ToValue(resolvePathWin(parts))
	})

	exports.Set("normalize", func(call goja.FunctionCall) goja.Value {
		s := arg(call, 0).String()
		if s == "" {
			return rt.ToValue(".")
		}
		cleaned := filepath.Clean(s)
		if strings.HasSuffix(s, `\`) || strings.HasSuffix(s, "/") {
			if !strings.HasSuffix(cleaned, `\`) {
				cleaned += `\`
			}
		}
		return rt.ToValue(cleaned)
	})

	exports.Set("isAbsolute", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(filepath.IsAbs(arg(call, 0).String()))
	})

	exports.Set("dirname", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(filepath.Dir(arg(call, 0).String()))
	})

	exports.Set("basename", func(call goja.FunctionCall) goja.Value {
		base := filepath.Base(arg(call, 0).String())
		ext := arg(call, 1).String()
		if ext != "" && ext != base && strings.HasSuffix(base, ext) {
			base = strings.TrimSuffix(base, ext)
		}
		return rt.ToValue(base)
	})

	exports.Set("extname", func(call goja.FunctionCall) goja.Value {
		base := filepath.Base(arg(call, 0).String())
		ext := filepath.Ext(base)
		if ext == base {
			ext = ""
		}
		return rt.ToValue(ext)
	})

	exports.Set("relative", func(call goja.FunctionCall) goja.Value {
		from, err := filepath.Abs(arg(call, 0).String())
		if err != nil {
			return rt.ToValue("")
		}
		to, err := filepath.Abs(arg(call, 1).String())
		if err != nil {
			return rt.ToValue("")
		}
		rel, err := filepath.Rel(from, to)
		if err != nil {
			return rt.ToValue("")
		}
		return rt.ToValue(rel)
	})

	exports.Set("parse", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		root := ""
		if vol := filepath.VolumeName(p); vol != "" {
			root = vol
			if filepath.IsAbs(p) {
				root += `\`
			}
		} else if filepath.IsAbs(p) {
			root = `\`
		}
		dir, base := filepath.Dir(p), filepath.Base(p)
		if dir == p || p == root {
			base = ""
		}
		ext := filepath.Ext(base)
		if ext == base {
			ext = ""
		}
		o := rt.NewObject()
		_ = o.Set("root", root)
		_ = o.Set("dir", dir)
		_ = o.Set("base", base)
		_ = o.Set("ext", ext)
		_ = o.Set("name", strings.TrimSuffix(base, ext))
		return o
	})

	exports.Set("format", func(call goja.FunctionCall) goja.Value {
		o := argObject(rt, arg(call, 0))
		if o == nil {
			panic(rt.NewTypeError("Path must be an object"))
		}
		// propString, not o.Get(...).String(): a missing field comes back as nil
		// from Get, and path.format({}) has no dir at all - the bare .String()
		// panicked on Windows (kuhl-l1a).
		dir := propString(o, "dir")
		if dir == "" {
			if root := propString(o, "root"); root != "" {
				if strings.HasSuffix(root, `\`) || strings.HasSuffix(root, "/") {
					dir = root
				} else {
					dir = root + `\`
				}
			}
		}
		base := propString(o, "base")
		if base == "" {
			base = propString(o, "name") + propString(o, "ext")
		}
		if dir == "" {
			return rt.ToValue(base)
		}
		// Node concatenates here, it does not clean: filepath.Join("/a", "b")
		// would answer "\a\b" and lose the leading separator.
		if strings.HasSuffix(dir, `\`) || strings.HasSuffix(dir, "/") {
			return rt.ToValue(dir + base)
		}
		return rt.ToValue(dir + `\` + base)
	})

	// Node turns a path into the \\?\ form here; passing it through is honest
	// and keeps the shape, and Windows accepts both.
	exports.Set("toNamespacedPath", func(call goja.FunctionCall) goja.Value {
		return arg(call, 0)
	})

	_ = exports.Set("sep", `\`)
	_ = exports.Set("delimiter", ";")
	_ = exports.Set("win32", exports)

	posix := rt.NewObject()
	fillPosix(rt, posix)
	_ = posix.Set("posix", posix)
	_ = exports.Set("posix", posix)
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
