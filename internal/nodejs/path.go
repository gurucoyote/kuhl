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
			if s := pathArg(rt, a, "path"); s != "" {
				parts = append(parts, s)
			}
		}
		return rt.ToValue(normalizePosix(strings.Join(parts, "/")))
	})

	exports.Set("resolve", func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, a := range call.Arguments {
			parts = append(parts, pathArg(rt, a, "paths[0]"))
		}
		return rt.ToValue(resolvePath(parts))
	})

	exports.Set("normalize", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(normalizePosix(pathArg(rt, arg(call, 0), "path")))
	})

	exports.Set("isAbsolute", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(path.IsAbs(pathArg(rt, arg(call, 0), "path")))
	})

	exports.Set("dirname", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(dirnamePosix(pathArg(rt, arg(call, 0), "path")))
	})

	exports.Set("basename", func(call goja.FunctionCall) goja.Value {
		base := basenamePosix(pathArg(rt, arg(call, 0), "path"))
		if ext := arg(call, 1); !goja.IsUndefined(ext) {
			// Node strips a matching suffix even when it is the whole name.
			base = strings.TrimSuffix(base, pathArg(rt, ext, "suffix"))
		}
		return rt.ToValue(base)
	})

	exports.Set("extname", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(extnamePosix(basenamePosix(pathArg(rt, arg(call, 0), "path"))))
	})

	exports.Set("relative", func(call goja.FunctionCall) goja.Value {
		from := posixAbs(pathArg(rt, arg(call, 0), "from"))
		to := posixAbs(pathArg(rt, arg(call, 1), "to"))
		rel, err := relPath(from, to)
		if err != nil {
			return rt.ToValue("")
		}
		return rt.ToValue(rel)
	})

	exports.Set("parse", func(call goja.FunctionCall) goja.Value {
		p := pathArg(rt, arg(call, 0), "path")
		root := ""
		if strings.HasPrefix(p, "/") {
			root = "/"
		}
		base := basenamePosix(p)
		dir := ""
		if base != "" {
			// parse cuts at the last slash without dirname's double-slash
			// rule: parse("//a").dir is "/", dirname("//a") is "//".
			q := strings.TrimRight(p, "/")
			if q == "" {
				q = "/"
			}
			if i := strings.LastIndexByte(q, '/'); i >= 0 {
				dir = q[:i]
				if dir == "" {
					dir = "/"
				}
			}
			if !strings.Contains(strings.TrimRight(p, "/"), "/") {
				dir = ""
			}
		} else if root != "" {
			dir = "/"
		}
		ext := extnamePosix(base)
		o := rt.NewObject()
		_ = o.Set("root", root)
		_ = o.Set("dir", dir)
		_ = o.Set("base", base)
		_ = o.Set("ext", ext)
		_ = o.Set("name", strings.TrimSuffix(base, ext))
		return o
	})

	// format follows Node: dir (or root), then base (or name + ext, with the
	// dot added when ext lacks it), joined without cleaning.
	exports.Set("format", func(call goja.FunctionCall) goja.Value {
		o := argObject(rt, arg(call, 0))
		if o == nil {
			panic(newTypeErrorCode(rt, "The \"pathObject\" argument must be of type object.", "ERR_INVALID_ARG_TYPE"))
		}
		root := propString(o, "root")
		dir := propString(o, "dir")
		if dir == "" {
			dir = root
		}
		base := propString(o, "base")
		if base == "" {
			ext := propString(o, "ext")
			if ext != "" && !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}
			base = propString(o, "name") + ext
		}
		if dir == "" {
			return rt.ToValue(base)
		}
		if dir == root {
			return rt.ToValue(dir + base)
		}
		return rt.ToValue(dir + "/" + base)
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
	// FieldsFunc, not Split: the root must be zero parts, not one empty one.
	isSep := func(r rune) bool { return r == '/' }
	fromParts := strings.FieldsFunc(path.Clean(from), isSep)
	toParts := strings.FieldsFunc(path.Clean(to), isSep)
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

// pathArg is Node's validateString for the path functions: anything but a
// string is ERR_INVALID_ARG_TYPE, not the text "null" or "undefined".
func pathArg(rt *goja.Runtime, v goja.Value, name string) string {
	if !goja.IsString(v) {
		panic(newTypeErrorCode(rt, "The \""+name+"\" argument must be of type string. Received "+v.String(), "ERR_INVALID_ARG_TYPE"))
	}
	return v.String()
}

func newTypeErrorCode(rt *goja.Runtime, text, code string) *goja.Object {
	e := rt.NewTypeError(text)
	_ = e.Set("code", code)
	return e
}

// normalizePosix is path.normalize: clean, "." for empty, trailing slash kept.
func normalizePosix(s string) string {
	if s == "" {
		return "."
	}
	cleaned := path.Clean(s)
	if strings.HasSuffix(s, "/") && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return cleaned
}

// dirnamePosix ignores trailing slashes, as Node does: dirname("/x/y/") is "/x".
// A leading double slash survives, because POSIX gives it a meaning of its own:
// dirname("//a") is "//" in Node, not "/".
func dirnamePosix(p string) string {
	orig := p
	p = strings.TrimRight(p, "/")
	if p == "" {
		if orig == "" {
			return "."
		}
		return "/"
	}
	i := strings.LastIndexByte(p, '/')
	switch {
	case i < 0:
		return "."
	case i == 0:
		// A leading double slash keeps its meaning: dirname("//a") is "//".
		if strings.HasPrefix(p, "//") {
			return "//"
		}
		return "/"
	}
	// Node cuts at the last slash and keeps a trailing slash before it:
	// dirname("/a//b") is "/a/".
	d := p[:i]
	if strings.Trim(d, "/") == "" && strings.HasPrefix(p, "//") {
		return "//"
	}
	return d
}

// basenamePosix is the last segment after trailing slashes; "" for "/" and "".
func basenamePosix(p string) string {
	p = strings.TrimRight(p, "/")
	return p[strings.LastIndexByte(p, '/')+1:]
}

// extnamePosix: from the last dot of a base name; none for ".x", "." and "..".
func extnamePosix(base string) string {
	i := strings.LastIndexByte(base, '.')
	if i <= 0 || base == ".." {
		return ""
	}
	return base[i:]
}
