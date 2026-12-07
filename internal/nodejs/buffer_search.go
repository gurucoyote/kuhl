package nodejs

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
)

// Buffer.indexOf and Buffer.includes were missing: Buffer.prototype answered
// -1 for every search, which looks like "not there" and is silent. Playwright's
// transport finds the end of a message with buffer.indexOf('\0'), so every
// message stayed unfinished and the browser start hung - with a message about a
// closed page, nowhere near the cause.
//
// Both follow Node: a string is encoded with the given encoding (utf8 by
// default), a Buffer/number/array is taken as bytes, and byteOffset may be
// negative, counting from the end.
func enableBufferSearch(rt *goja.Runtime) {
	ctor := rt.Get("Buffer")
	if ctor == nil || goja.IsUndefined(ctor) {
		return
	}
	protoVal := ctor.ToObject(rt).Get("prototype")
	if protoVal == nil || goja.IsUndefined(protoVal) {
		return
	}
	proto := protoVal.ToObject(rt)

	// needleBytes turns Node's first argument into the bytes to search for.
	needleBytes := func(rt *goja.Runtime, v goja.Value, enc string) ([]byte, bool) {
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return nil, false
		}
		if s, ok := v.Export().(string); ok {
			switch enc {
			case "latin1", "binary", "ascii":
				return []byte(s), true
			case "hex":
				b, err := hex.DecodeString(s)
				return b, err == nil
			case "base64":
				b, err := base64.StdEncoding.DecodeString(s)
				return b, err == nil
			default:
				return []byte(s), true
			}
		}
		if n, ok := v.Export().(int64); ok {
			return []byte{byte(n)}, true
		}
		return buffer.Bytes(rt, v), true
	}

	search := func(call goja.FunctionCall, wantIndex bool) goja.Value {
		self := buffer.Bytes(rt, call.This)
		enc := call.Argument(2).String()
		if goja.IsUndefined(call.Argument(2)) {
			enc = "utf8"
		}
		needle, ok := needleBytes(rt, call.Argument(0), enc)
		if !ok {
			panic(rt.NewTypeError("The first argument must be of type string or an instance of Buffer"))
		}
		start := int(call.Argument(1).ToInteger())
		if start < 0 {
			start += len(self)
		}
		if start < 0 {
			start = 0
		}
		if start > len(self) {
			if wantIndex {
				return rt.ToValue(-1)
			}
			return rt.ToValue(len(needle) == 0)
		}
		i := bytes.Index(self[start:], needle)
		if i >= 0 {
			i += start
		}
		if wantIndex {
			return rt.ToValue(i)
		}
		return rt.ToValue(i >= 0)
	}

	_ = proto.Set("indexOf", func(call goja.FunctionCall) goja.Value {
		return search(call, true)
	})
	_ = proto.Set("includes", func(call goja.FunctionCall) goja.Value {
		return search(call, false)
	})
}
