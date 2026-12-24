package nodejs

// The win32 flavour of Node's path module, host independent: Node offers
// require("path/win32") on every platform and answers with backslashes, drive
// letters and ";" as the list separator, so kuhl does the same and does not tie
// the answers to the host it happens to run on.
//
// The rules follow Node's behaviour, which is measurable here: node on Linux
// still hands out win32 answers, and testdata/path_win32.js compares both.

import (
	"os"
	"strings"
	"sync"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

const winSep = '\\'

func init() {
	require.RegisterCoreModule("path/win32", RequirePathWin32)
}

func winIsSep(c byte) bool { return c == '\\' || c == '/' }

func winIsDeviceRoot(s string) bool {
	if len(s) < 2 {
		return false
	}
	c := s[0]
	return ((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) && s[1] == ':'
}

// winNormalizeString collapses "." and ".." inside a path body under win32
// separators; allowAboveRoot keeps leading ".." for relative paths.
func winNormalizeString(path string, allowAboveRoot bool) string {
	var out []string
	start := 0
	for i := 0; i <= len(path); i++ {
		if i < len(path) && !winIsSep(path[i]) {
			continue
		}
		seg := path[start:i]
		start = i + 1
		switch seg {
		case "", ".":
		case "..":
			if len(out) > 0 && out[len(out)-1] != ".." {
				out = out[:len(out)-1]
			} else if allowAboveRoot {
				out = append(out, "..")
			}
		default:
			out = append(out, seg)
		}
	}
	return strings.Join(out, "\\")
}

// winDriveCwd answers the working directory Windows keeps per drive, in the
// hidden variable "=D:"; a variable so tests can supply one on any host.
var winDriveCwd = func(device string) string { return os.Getenv("=" + device) }

// winResolve is node's win32.resolve (lib/path.js), step for step: walk the
// arguments right to left until a device and an absolute path are known; a
// drive-relative path ("C:foo") resolves against that drive's working
// directory, which is cwd when cwd is on that drive.
func winResolve(args []string, cwd string) string {
	var resolvedDevice, resolvedTail string
	resolvedAbsolute := false

	for i := len(args) - 1; i >= -1; i-- {
		var path string
		switch {
		case i >= 0:
			path = args[i]
			if path == "" {
				continue
			}
		case resolvedDevice == "":
			path = cwd
			if len(args) == 0 || len(args) == 1 && (args[0] == "" || args[0] == ".") && len(path) > 0 && winIsSep(path[0]) {
				return strings.ReplaceAll(path, "/", `\`)
			}
		default:
			path = winDriveCwd(resolvedDevice)
			if path == "" {
				path = cwd
			}
			// The cwd found must be on our drive, else the drive's root is meant.
			if len(path) > 2 && !strings.EqualFold(path[:2], resolvedDevice) && path[2] == '\\' {
				path = resolvedDevice + `\`
			}
		}

		device, rootEnd, isAbsolute := winResolveRoot(path)
		if device != "" {
			if resolvedDevice != "" {
				if !strings.EqualFold(device, resolvedDevice) {
					continue
				}
			} else {
				resolvedDevice = device
			}
		}
		if resolvedAbsolute {
			if resolvedDevice != "" {
				break
			}
		} else {
			resolvedTail = path[rootEnd:] + `\` + resolvedTail
			resolvedAbsolute = isAbsolute
			if isAbsolute && resolvedDevice != "" {
				break
			}
		}
	}

	resolvedTail = winNormalizeString(resolvedTail, !resolvedAbsolute)
	if resolvedAbsolute {
		return resolvedDevice + `\` + resolvedTail
	}
	if r := resolvedDevice + resolvedTail; r != "" {
		return r
	}
	return "."
}

// winResolveRoot is the root matching inside node's win32.resolve; it differs
// from winDevice for an incomplete UNC root ("\\srv"), which has no device.
func winResolveRoot(path string) (device string, rootEnd int, isAbsolute bool) {
	n := len(path)
	switch {
	case n == 0:
	case n == 1:
		if winIsSep(path[0]) {
			return "", 1, true
		}
	case winIsSep(path[0]):
		if !winIsSep(path[1]) {
			return "", 1, true
		}
		j := 2
		for j < n && !winIsSep(path[j]) {
			j++
		}
		if j < n && j != 2 {
			first := path[2:j]
			last := j
			for j < n && winIsSep(path[j]) {
				j++
			}
			if j < n && j != last {
				last = j
				for j < n && !winIsSep(path[j]) {
					j++
				}
				return `\\` + first + `\` + path[last:j], j, true
			}
		}
		return "", 0, true
	case winIsDeviceRoot(path):
		if n > 2 && winIsSep(path[2]) {
			return path[:2], 3, true
		}
		return path[:2], 2, false
	}
	return "", 0, false
}

// winDevice splits a path into its device (a drive "C:", a UNC
// "\\server\share", or nothing), the index where the body starts, and whether
// the path is absolute and whether a separator followed the device or the
// leading "\".
// isDriveLetter reports whether b is an ASCII letter, which is what a drive
// name starts with.
func isDriveLetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func winDevice(p string) (device string, rootEnd int, absolute, rootSep bool) {
	if len(p) == 0 {
		return "", 0, false, false
	}
	if winIsSep(p[0]) {
		if len(p) > 1 && winIsSep(p[1]) {
			j := 2
			for j < len(p) && !winIsSep(p[j]) {
				j++
			}
			if j > 2 && j < len(p) {
				server := p[2:j]
				k := j
				for k < len(p) && winIsSep(p[k]) {
					k++
				}
				m := k
				for m < len(p) && !winIsSep(p[m]) {
					m++
				}
				if m > k {
					return "\\\\" + server + "\\" + p[k:m], m, true, true
				}
				return "\\\\" + server, len(p), true, true
			}
			return "", 1, true, true
		}
		return "", 1, true, true
	}
	if winIsDeviceRoot(p) {
		device = p[:2]
		if len(p) > 2 && winIsSep(p[2]) {
			return device, 3, true, true
		}
		return device, 2, false, false
	}
	return "", 0, false, false
}

func winNormalize(p string) string {
	if len(p) == 0 {
		return "."
	}
	device, rootEnd, absolute, _ := winDevice(p)
	tail := winNormalizeString(p[rootEnd:], !absolute)
	endsSep := winIsSep(p[len(p)-1])

	if absolute {
		head := device
		if head == "" {
			head = "\\"
		} else {
			head += "\\"
		}
		if tail == "" {
			return head
		}
		if endsSep {
			tail += "\\"
		}
		return head + tail
	}
	if device != "" {
		if tail == "" {
			return device + "."
		}
		return device + tail
	}
	if tail == "" {
		if endsSep {
			return ".\\"
		}
		return "."
	}
	if endsSep {
		tail += "\\"
	}
	return tail
}

func winIsAbsolute(p string) bool {
	_, _, absolute, _ := winDevice(p)
	return absolute
}

func winJoin(args []string) string {
	var parts []string
	for _, a := range args {
		if a != "" {
			parts = append(parts, a)
		}
	}
	if len(parts) == 0 {
		return "."
	}
	return winNormalize(strings.Join(parts, "\\"))
}

func winDirname(p string) string {
	if len(p) == 0 {
		return "."
	}
	device, rootEnd, absolute, _ := winDevice(p)
	rootEndD := rootEnd
	for rootEndD < len(p) && winIsSep(p[rootEndD]) {
		rootEndD++
	}
	end := -1
	matchedSlash := true
	for i := len(p) - 1; i >= rootEnd; i-- {
		if winIsSep(p[i]) {
			if !matchedSlash {
				end = i
				break
			}
		} else {
			matchedSlash = false
		}
	}
	if end == -1 {
		if absolute {
			if device == "" {
				return p[:rootEnd]
			}
			return p[:rootEndD]
		}
		if device != "" {
			return device
		}
		return "."
	}
	if end < rootEndD {
		if device == "" {
			return p[:rootEnd]
		}
		return p[:rootEndD]
	}
	return p[:end]
}

// winBasenameParts returns the last path component and its start index. The
// exported basename also answers the share of a bare UNC root ("share" for
// "\\\\srv\\sh"), parse does not: node gives base "" there.
func winBasenameParts(p, suffix string, rootFallback bool) (string, int) {
	if len(p) == 0 {
		return "", 0
	}
	device, rootEnd, _, _ := winDevice(p)
	start := rootEnd
	end := -1
	matchedSlash := true
	for i := len(p) - 1; i >= rootEnd; i-- {
		if winIsSep(p[i]) {
			if !matchedSlash {
				start = i + 1
				break
			}
		} else if end == -1 {
			matchedSlash = false
			end = i + 1
		}
	}
	if end == -1 {
		if rootFallback {
			if i := strings.LastIndexByte(device, winSep); i != -1 {
				return device[i+1:], i + 1
			}
		}
		return "", start
	}
	name := p[start:end]
	if suffix != "" && len(name) > len(suffix) && strings.HasSuffix(name, suffix) {
		name = name[:len(name)-len(suffix)]
	}
	return name, start
}

func winBasename(p, suffix string) string {
	name, _ := winBasenameParts(p, suffix, true)
	return name
}

func winExtname(p string) string {
	if len(p) == 0 {
		return ""
	}
	_, rootEnd, _, _ := winDevice(p)
	startDot := -1
	startPart := rootEnd
	end := -1
	matchedSlash := true
	preDotState := 0
	for i := len(p) - 1; i >= rootEnd; i-- {
		if winIsSep(p[i]) {
			if !matchedSlash {
				startPart = i + 1
				break
			}
			continue
		}
		if end == -1 {
			matchedSlash = false
			end = i + 1
		}
		if p[i] == '.' {
			if startDot == -1 {
				startDot = i
			} else if preDotState != 1 {
				preDotState = 1
			}
		} else if startDot != -1 {
			preDotState = 2
		}
	}
	if startDot == -1 || startDot == end || preDotState == 0 ||
		(preDotState == 1 && startDot == end-1 && startDot == startPart+1) {
		return ""
	}
	return p[startDot:end]
}

// winParseParts returns the parsed parts in Node's key order, so a caller
// that runs JSON.stringify on it sees the same document as node.
// winParseParts returns the parsed parts in Node's key order, so a caller
// that runs JSON.stringify on it sees the same document as node.
func winParseParts(p string) (root, dir, base, ext, name string) {
	device, rootEnd, absolute, _ := winDevice(p)
	rootEndD := rootEnd
	for rootEndD < len(p) && winIsSep(p[rootEndD]) {
		rootEndD++
	}
	switch {
	case device != "" && absolute:
		root = p[:rootEndD]
	case device != "":
		root = device
	case absolute:
		root = p[:rootEnd]
	}
	var baseStart int
	base, baseStart = winBasenameParts(p, "", false)
	ext = winExtname(p)
	name = base
	if ext != "" {
		name = base[:len(base)-len(ext)]
	}
	dirEnd := baseStart
	if dirEnd > 0 && winIsSep(p[dirEnd-1]) {
		dirEnd--
	}
	dir = p[:dirEnd]
	if len(dir) < len(root) {
		dir = root
	}
	return root, dir, base, ext, name
}

func winFormat(obj map[string]any) string {
	get := func(k string) (string, bool) {
		v, ok := obj[k]
		if !ok || v == nil {
			return "", false
		}
		s, ok := v.(string)
		return s, ok
	}
	dir, hasDir := get("dir")
	if dir == "" {
		// node treats an empty dir as absent and falls back to the root.
		dir, _ = get("root")
		hasDir = false
	}
	base, hasBase := get("base")
	if !hasBase {
		name, hasName := get("name")
		ext, _ := get("ext")
		if hasName {
			if ext != "" && !strings.HasPrefix(ext, ".") {
				ext = "." + ext
			}
			base = name + ext
		}
	}
	if dir == "" {
		return base
	}
	if !hasDir {
		// dir came from root: node concatenates root and base, and "\" +
		// "x.js" is "/x.js", not "/\x.js".
		return dir + base
	}
	if base == "" {
		// node appends a separator even when dir already ends with one.
		return dir + "\\"
	}
	if dir == string(winSep) || dir[len(dir)-1] == winSep {
		return dir + base
	}
	return dir + "\\" + base
}

// winToNamespacedPath turns a win32 path into the \\?\ form Node hands out:
// a UNC path keeps the UNC marker, a drive path gets the prefix, a relative
// path is resolved first, and a plain "\x" path stays as written.
func winToNamespacedPath(p string) string {
	if p == "" {
		return p
	}
	if strings.HasPrefix(p, "\\\\?\\") {
		return p
	}
	device, _, absolute, _ := winDevice(p)
	if absolute {
		if device == "" {
			// Rooted on the current drive ("//x"): node resolves it first, so
			// on Windows the drive appears and the result is namespaced. On a
			// POSIX host the resolve leaves it alone, as node does there.
			if r := winResolve([]string{p}, cwd()); len(r) > 2 && r[1] == ':' && winIsSep(r[2]) {
				return `\\?\` + r
			}
			return p
		}
		if strings.HasPrefix(device, "\\\\") {
			return "\\\\?\\UNC\\" + winNormalize(p)[2:]
		}
		return "\\\\?\\" + winNormalize(p)
	}
	r := winResolve([]string{p}, cwd())
	// Only a drive with a root separator is namespaced; "C:." is not.
	if len(r) > 2 && r[1] == ':' && winIsSep(r[2]) {
		return "\\\\?\\" + r
	}
	return r
}

func winRelative(from, to string) string {
	fromResolved := winResolve([]string{from}, cwd())
	toResolved := winResolve([]string{to}, cwd())
	if fromResolved == toResolved {
		return ""
	}
	fromParts := strings.Split(strings.TrimLeft(fromResolved, "\\"), "\\")
	toParts := strings.Split(strings.TrimLeft(toResolved, "\\"), "\\")
	fromDevice := ""
	toDevice := ""
	if winIsDeviceRoot(fromResolved) {
		fromDevice = fromResolved[:2]
	}
	if winIsDeviceRoot(toResolved) {
		toDevice = toResolved[:2]
	}
	if fromDevice != "" || toDevice != "" {
		if !strings.EqualFold(fromDevice, toDevice) {
			return toResolved
		}
	}
	length := len(fromParts)
	if len(toParts) < length {
		length = len(toParts)
	}
	lastCommon := -1
	for i := 0; i < length; i++ {
		if strings.EqualFold(fromParts[i], toParts[i]) {
			lastCommon = i
		} else {
			break
		}
	}
	if lastCommon == -1 {
		// No segment in common below the root: node answers with the target.
		return toResolved
	}
	var out []string
	for i := lastCommon + 1; i < len(fromParts); i++ {
		if fromParts[i] != "" {
			out = append(out, "..")
		}
	}
	for i := lastCommon + 1; i < len(toParts); i++ {
		out = append(out, toParts[i])
	}
	res := strings.Join(out, "\\")
	if res == "" {
		return ""
	}
	return res
}

// win32Objects keeps one win32 module object per runtime: require("path/win32")
// and require("path").win32 are the same object in node, and packages compare
// them.
var win32Objects sync.Map // *goja.Runtime -> *goja.Object

func win32Exports(rt *goja.Runtime) *goja.Object {
	if v, ok := win32Objects.Load(rt); ok {
		return v.(*goja.Object)
	}
	obj := rt.NewObject()
	fillWin32(rt, obj)
	win32Objects.Store(rt, obj)
	return obj
}

// RequirePathWin32 answers require("path/win32") and require("path").win32.
func RequirePathWin32(rt *goja.Runtime, module *goja.Object) {
	_ = module.Set("exports", win32Exports(rt))
}

// fillWin32 builds the win32 exports on an existing object, so the POSIX path
// module can hang the same object off path.win32.
func fillWin32(rt *goja.Runtime, exports *goja.Object) {
	str := func(v goja.Value) string { return v.String() }
	joinArgs := func(call goja.FunctionCall) []string {
		out := make([]string, len(call.Arguments))
		for i, a := range call.Arguments {
			out[i] = a.String()
		}
		return out
	}

	exports.Set("resolve", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(winResolve(joinArgs(call), cwd()))
	})
	exports.Set("normalize", func(call goja.FunctionCall) goja.Value {
		p := str(call.Argument(0))
		if p == "" {
			return rt.ToValue(".")
		}
		return rt.ToValue(winNormalize(p))
	})
	exports.Set("isAbsolute", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(winIsAbsolute(str(call.Argument(0))))
	})
	exports.Set("join", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(winJoin(joinArgs(call)))
	})
	exports.Set("relative", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(winRelative(str(call.Argument(0)), str(call.Argument(1))))
	})
	exports.Set("toNamespacedPath", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(winToNamespacedPath(str(call.Argument(0))))
	})
	exports.Set("dirname", func(call goja.FunctionCall) goja.Value {
		p := str(call.Argument(0))
		if p == "" {
			return rt.ToValue(".")
		}
		return rt.ToValue(winDirname(p))
	})
	exports.Set("basename", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(winBasename(str(call.Argument(0)), str(call.Argument(1))))
	})
	exports.Set("extname", func(call goja.FunctionCall) goja.Value {
		p := str(call.Argument(0))
		if p == "" {
			return rt.ToValue("")
		}
		return rt.ToValue(winExtname(p))
	})
	exports.Set("parse", func(call goja.FunctionCall) goja.Value {
		root, dir, base, ext, name := winParseParts(str(call.Argument(0)))
		obj := rt.NewObject()
		obj.Set("root", root)
		obj.Set("dir", dir)
		obj.Set("base", base)
		obj.Set("ext", ext)
		obj.Set("name", name)
		return obj
	})
	exports.Set("format", func(call goja.FunctionCall) goja.Value {
		obj := call.Argument(0).ToObject(rt)
		m := map[string]any{}
		for _, k := range obj.Keys() {
			v := obj.Get(k)
			if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
				m[k] = v.String()
			}
		}
		return rt.ToValue(winFormat(m))
	})
	exports.Set("sep", "\\")
	exports.Set("delimiter", ";")
}
