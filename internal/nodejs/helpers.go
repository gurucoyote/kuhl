// Package nodejs runs CommonJS scripts on goja and gives them the parts of the
// Node.js runtime that goja_nodejs does not provide: fs, path, os, crypto and a
// process object that reports the fields real scripts read on start-up.
//
// The point is not to be Node. The point is that a script written for Node
// finds the shape it expects (argv, require, module resolution, ENOENT errors,
// timers, promises) and fails only where the host really cannot follow.
package nodejs

import (
	"errors"
	"io/fs"
	"math"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
)

// arg returns the i-th argument, or undefined.
func arg(call goja.FunctionCall, i int) goja.Value {
	if i < len(call.Arguments) {
		return call.Arguments[i]
	}
	return goja.Undefined()
}

// argBytes accepts a string, a Buffer or a typed array.
func argBytes(rt *goja.Runtime, v goja.Value) []byte {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	if s, ok := v.Export().(string); ok {
		return []byte(s)
	}
	return buffer.Bytes(rt, v)
}

// argData is argBytes for data that comes with an encoding: a string is
// turned into bytes the way Buffer.from(s, enc) does it ("ff00" in hex is two
// bytes, not four characters).
func argData(rt *goja.Runtime, v goja.Value, enc string) []byte {
	if _, ok := v.Export().(string); !ok || enc == "" || enc == "utf8" || enc == "utf-8" {
		return argBytes(rt, v)
	}
	bufCtor := rt.Get("Buffer").ToObject(rt)
	from, _ := goja.AssertFunction(bufCtor.Get("from"))
	b, err := from(bufCtor, v, rt.ToValue(enc))
	if err != nil {
		panic(err)
	}
	return buffer.Bytes(rt, b)
}

func argObject(rt *goja.Runtime, v goja.Value) *goja.Object {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	return v.ToObject(rt)
}

// argOption reads a named option from a value that may be either the option
// itself (Node allows fs.readFileSync(p, "utf8")) or an options object.
func argOption(rt *goja.Runtime, v goja.Value, name string) goja.Value {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return goja.Undefined()
	}
	if _, ok := v.Export().(string); ok {
		if name == "encoding" {
			return v
		}
		return goja.Undefined()
	}
	if o := argObject(rt, v); o != nil {
		if val := o.Get(name); val != nil {
			return val
		}
	}
	return goja.Undefined()
}

func argOptionString(rt *goja.Runtime, v goja.Value, name string) string {
	val := argOption(rt, v, name)
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return ""
	}
	return val.String()
}

func argOptionBool(rt *goja.Runtime, v goja.Value, name string) bool {
	val := argOption(rt, v, name)
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return false
	}
	return val.ToBoolean()
}

func argOptionInt(rt *goja.Runtime, v goja.Value, name string, def int64) int64 {
	val := argOption(rt, v, name)
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return def
	}
	return val.ToInteger()
}

// encodeString turns raw bytes into the string form the caller asked for.
func encodeString(b []byte, enc string) (string, bool) {
	switch enc {
	case "", "utf8", "utf-8":
		return string(b), true
	case "latin1", "binary", "ascii":
		// One byte is one character; ascii also drops the high bit, as node does.
		r := make([]rune, len(b))
		for i, c := range b {
			if enc == "ascii" {
				c &= 0x7f
			}
			r[i] = rune(c)
		}
		return string(r), true
	case "base64":
		return base64Encode(b), true
	case "hex":
		return hexEncode(b), true
	case "utf16le", "ucs2", "ucs-2":
		return utf16leDecode(b), true
	}
	return "", false
}

// nodeErr builds the error shape Node throws for filesystem calls: an Error
// whose message starts with the code, plus code, errno, syscall and path.
// Agents branch on `e.code` and `e.syscall`, so those two must be right.
func nodeErr(rt *goja.Runtime, err error, syscallName string, path string) *goja.Object {
	code := "UNKNOWN"
	errno := 0
	msg := "unknown error"

	var dnsErr *net.DNSError
	var errnoErr syscall.Errno
	switch {
	case errors.As(err, &dnsErr):
		code, errno, msg = "ENOTFOUND", 0, "getaddrinfo "+dnsErr.Name
	case errors.Is(err, fs.ErrNotExist):
		code, errno, msg = "ENOENT", -int(syscall.ENOENT), "no such file or directory"
	case errors.Is(err, fs.ErrPermission):
		code, errno, msg = "EACCES", -int(syscall.EACCES), "permission denied"
	// Before ErrExist: Go counts ENOTEMPTY as "exists", node does not.
	// On Windows the number is ERROR_DIR_NOT_EMPTY, which Go maps to
	// fs.ErrExist as well, so the check is per platform.
	case dirNotEmpty(err):
		code, errno, msg = "ENOTEMPTY", -int(syscall.ENOTEMPTY), "directory not empty"
	case errors.Is(err, fs.ErrExist):
		code, errno, msg = "EEXIST", -int(syscall.EEXIST), "file already exists"
	// Network errors first, by identity: on Windows the number is
	// WSAECONNREFUSED, which is not in the syscall name table, and a refused
	// connection must still read ECONNREFUSED there.
	case errors.Is(err, syscall.ECONNREFUSED):
		code, errno, msg = "ECONNREFUSED", -int(syscall.ECONNREFUSED), "connect ECONNREFUSED"
	case errors.Is(err, syscall.ECONNRESET):
		code, errno, msg = "ECONNRESET", -int(syscall.ECONNRESET), "read ECONNRESET"
	case errors.Is(err, syscall.ETIMEDOUT):
		code, errno, msg = "ETIMEDOUT", -int(syscall.ETIMEDOUT), "connect ETIMEDOUT"
	case errors.Is(err, syscall.EHOSTUNREACH):
		code, errno, msg = "EHOSTUNREACH", -int(syscall.EHOSTUNREACH), "connect EHOSTUNREACH"
	case errors.Is(err, syscall.ENETUNREACH):
		code, errno, msg = "ENETUNREACH", -int(syscall.ENETUNREACH), "connect ENETUNREACH"
	case errors.As(err, &errnoErr):
		code = errnoName(errnoErr)
		errno = -int(errnoErr)
		msg = errnoErr.Error()
	}

	text := code + ": " + msg
	if path != "" {
		text += ", " + syscallName + " '" + path + "'"
	}

	return newJSError(rt, text, map[string]any{
		"code":    code,
		"errno":   errno,
		"syscall": syscallName,
		"path":    path,
	})
}

func errnoName(e syscall.Errno) string {
	names := map[syscall.Errno]string{
		syscall.ENOENT: "ENOENT", syscall.EACCES: "EACCES", syscall.EEXIST: "EEXIST",
		syscall.ENOTDIR: "ENOTDIR", syscall.EISDIR: "EISDIR", syscall.ENOTEMPTY: "ENOTEMPTY",
		syscall.EPERM: "EPERM", syscall.EINVAL: "EINVAL", syscall.ELOOP: "ELOOP",
		syscall.ENOSPC: "ENOSPC", syscall.EROFS: "EROFS", syscall.ENAMETOOLONG: "ENAMETOOLONG",
		syscall.EBUSY: "EBUSY", syscall.EMFILE: "EMFILE", syscall.ENFILE: "ENFILE",
		syscall.ECONNREFUSED: "ECONNREFUSED", syscall.ECONNRESET: "ECONNRESET",
		syscall.ETIMEDOUT: "ETIMEDOUT", syscall.EHOSTUNREACH: "EHOSTUNREACH",
		syscall.ENETUNREACH: "ENETUNREACH", syscall.EADDRINUSE: "EADDRINUSE",
		syscall.EPIPE: "EPIPE",
	}
	if n, ok := names[e]; ok {
		return n
	}
	if n, ok := platformErrnoName(e); ok {
		return n
	}
	return "UNKNOWN"
}

// newJSError creates a real Error object (so instanceof Error holds and the
// stack is filled) and then adds the extra fields.
func newJSError(rt *goja.Runtime, text string, fields map[string]any) *goja.Object {
	ctor, ok := goja.AssertFunction(rt.Get("Error"))
	if !ok {
		obj := rt.NewObject()
		_ = obj.Set("message", text)
		for k, v := range fields {
			_ = obj.Set(k, v)
		}
		return obj
	}
	v, err := ctor(goja.Undefined(), rt.ToValue(text))
	if err != nil {
		obj := rt.NewObject()
		_ = obj.Set("message", text)
		return obj
	}
	obj := v.ToObject(rt)
	for k, val := range fields {
		_ = obj.Set(k, val)
	}
	return obj
}

// throw aborts the current JS call with a Node-shaped error.
func throw(rt *goja.Runtime, err error, syscallName, path string) {
	panic(rt.ToValue(nodeErr(rt, err, syscallName, path)))
}

func absPath(p string) string {
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

func cwd() string {
	d, err := os.Getwd()
	if err != nil {
		return "."
	}
	return d
}

// argEncoding reads an optional encoding argument. A missing or undefined
// argument means "no encoding" (a Buffer in Node); ToString() alone would turn
// it into the string "undefined" and fail the lookup.
func argEncoding(call goja.FunctionCall, i int) string {
	if len(call.Arguments) <= i {
		return ""
	}
	v := call.Arguments[i]
	if goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	return v.String()
}

// propString reads an object property as a string, treating a missing property
// as "". goja's Object.Get returns nil for a property that is not there, and
// calling String() on it is a Go panic, not a JS error.
func propString(o *goja.Object, name string) string {
	if o == nil {
		return ""
	}
	v := o.Get(name)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	return v.String()
}

// jsDate builds a real JavaScript Date from a Go time. rt.ToValue(time.Time)
// yields an opaque object without getTime(), which breaks every script that
// reads a timestamp the way Node shows it.
func jsDate(rt *goja.Runtime, t time.Time) goja.Value {
	ctor := rt.Get("Date")
	if ctor == nil || goja.IsUndefined(ctor) {
		return rt.ToValue(t)
	}
	// Date has to be called with new; a plain call answers a string.
	construct, ok := goja.AssertConstructor(ctor)
	if !ok {
		return rt.ToValue(t)
	}
	v, err := construct(nil, rt.ToValue(math.Round(float64(t.UnixNano())/1e6)))
	if err != nil {
		return rt.ToValue(t)
	}
	return v
}
