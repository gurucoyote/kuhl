package nodejs

import (
	"path"
	"slices"
	"strings"

	"github.com/dop251/goja"
)

// fillPosix installs the POSIX flavour of Node's path module into exports. The
// platform file decides which flavour `require("path")` gets; `path/posix` is
// always this one, also on Windows, because package code branches on it.
func fillPosix(rt *goja.Runtime, exports *goja.Object) {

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
		return rt.ToValue(path.Clean(strings.Join(parts, "/")))
	})

	exports.Set("resolve", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, a := range call.Arguments {
			parts = append(parts, a.String())
		}
		return rt.ToValue(resolvePath(parts))
	})

	exports.Set("normalize", func(call goja.FunctionCall) goja.Value {
		s := arg(call, 0).String()
		if s == "" {
			return rt.ToValue(".")
		}
		cleaned := path.Clean(s)
		if strings.HasSuffix(s, "/") && !strings.HasSuffix(cleaned, "/") {
			cleaned += "/"
		}
		return rt.ToValue(cleaned)
	})

	exports.Set("isAbsolute", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(path.IsAbs(arg(call, 0).String()))
	})

	exports.Set("dirname", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(path.Dir(arg(call, 0).String()))
	})

	exports.Set("basename", func(call goja.FunctionCall) goja.Value {
		base := path.Base(arg(call, 0).String())
		ext := arg(call, 1).String()
		if ext != "" && ext != base && strings.HasSuffix(base, ext) {
			base = strings.TrimSuffix(base, ext)
		}
		return rt.ToValue(base)
	})

	exports.Set("extname", func(call goja.FunctionCall) goja.Value {
		base := path.Base(arg(call, 0).String())
		ext := path.Ext(base)
		if ext == base {
			ext = ""
		}
		return rt.ToValue(ext)
	})

	exports.Set("relative", func(call goja.FunctionCall) goja.Value {
		from := posixAbs(arg(call, 0).String())
		to := posixAbs(arg(call, 1).String())
		rel, err := relPath(from, to)
		if err != nil {
			return rt.ToValue("")
		}
		return rt.ToValue(rel)
	})

	exports.Set("parse", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		dir, base := path.Dir(p), path.Base(p)
		if dir == p {
			base = ""
		}
		ext := path.Ext(base)
		root := ""
		if strings.HasPrefix(p, "/") {
			root = "/"
			if p == "/" {
				dir, base = "/", ""
			}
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
		dir := propString(o, "dir")
		if dir == "" {
			// Node derives dir from root when dir is absent, keeping the
			// trailing separator of root.
			if root := propString(o, "root"); root != "" {
				if strings.HasSuffix(root, "/") {
					dir = root
				} else {
					dir = root + "/"
				}
			}
		}
		base := propString(o, "base")
		if base == "" {
			base = propString(o, "name") + propString(o, "ext")
		}
		if dir != "" && base != "" {
			return rt.ToValue(path.Join(dir, base))
		}
		return rt.ToValue(dir + base)
	})

	exports.Set("toNamespacedPath", func(call goja.FunctionCall) goja.Value {
		return arg(call, 0)
	})

	_ = exports.Set("sep", "/")
	_ = exports.Set("delimiter", ":")
}

// resolvePath implements path.resolve: walk the arguments from right to left
// until an absolute one stops the walk, then clean and prefix the cwd.
func resolvePath(parts []string) string {
	resolved := ""
	for _, p := range slices.Backward(parts) {

		if p == "" {
			continue
		}
		resolved = p + "/" + resolved
		if path.IsAbs(p) {
			return path.Clean(resolved)
		}
	}
	return path.Clean(cwd() + "/" + resolved)
}

// posixAbs resolves a path the way path.posix does: against the process
// working directory, with forward slashes, independent of the host separator.
// filepath.Abs is the wrong tool here - on Windows it answers with backslashes
// inside a module that promises POSIX paths.
func posixAbs(p string) string {
	if strings.HasPrefix(p, "/") {
		return path.Clean(p)
	}
	return path.Clean(cwd() + "/" + p)
}

// relPath is filepath.Rel without pulling the OS separator into the answer.
func relPath(from, to string) (string, error) {
	fromParts := strings.Split(strings.Trim(path.Clean(from), "/"), "/")
	toParts := strings.Split(strings.Trim(path.Clean(to), "/"), "/")
	i := 0
	for i < len(fromParts) && i < len(toParts) && fromParts[i] == toParts[i] {
		i++
	}
	out := make([]string, 0, len(fromParts)-i+len(toParts)-i)
	for j := i; j < len(fromParts); j++ {
		out = append(out, "..")
	}
	out = append(out, toParts[i:]...)
	if len(out) == 0 {
		return "", nil
	}
	return strings.Join(out, "/"), nil
}
