package nodejs

import (
	"strings"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

// StringDecoder keeps the tail of an incomplete UTF-8 sequence between calls.
// Packages that read a stream in chunks depend on this: without it a multi-byte
// character split across two chunks turns into two replacement characters.
type decoderState struct {
	pending []byte
	enc     string
}

func init() {
	require.RegisterCoreModule("string_decoder", func(rt *goja.Runtime, module *goja.Object) {
		exports := module.Get("exports").(*goja.Object)
		// A constructor signature (ConstructorCall) is what makes `new
		// StringDecoder(...)` work; a plain function value would not be
		// constructible in goja.
		_ = exports.Set("StringDecoder", func(call goja.ConstructorCall) *goja.Object {
			enc := "utf8"
			if len(call.Arguments) > 0 {
				if e := call.Argument(0); !goja.IsUndefined(e) && !goja.IsNull(e) {
					enc = e.String()
				}
			}
			st := &decoderState{enc: normalizeEncoding(enc)}

			obj := call.This
			_ = obj.Set("encoding", st.enc)
			_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
				return rt.ToValue(st.write(argBytes(rt, call.Argument(0))))
			})
			_ = obj.Set("end", func(call goja.FunctionCall) goja.Value {
				return rt.ToValue(st.end(argBytes(rt, call.Argument(0))))
			})
			return nil
		})
	})
}

func normalizeEncoding(enc string) string {
	switch strings.ToLower(strings.ReplaceAll(enc, "-", "")) {
	case "utf8", "":
		return "utf8"
	case "utf16le", "ucs2":
		return "utf16le"
	case "latin1", "binary":
		return "latin1"
	case "ascii":
		return "ascii"
	case "base64":
		return "base64"
	case "hex":
		return "hex"
	}
	return "utf8"
}

// bytesToString is the decoding direction the buffer and fs modules also need;
// it lives here so the decoder can answer every encoding without a round trip
// through JS.
func bytesToString(b []byte, enc string) (string, bool) {
	switch enc {
	case "utf8", "utf-8", "":
		return string(b), true
	case "latin1", "binary", "ascii":
		return string(b), true
	case "base64":
		return base64Encode(b), true
	case "hex":
		return hexEncode(b), true
	case "utf16le", "ucs2", "ucs-2":
		return utf16leDecode(b), true
	}
	return "", false
}

func (st *decoderState) write(b []byte) string {
	switch st.enc {
	case "utf16le":
		if len(b)%2 == 1 {
			st.pending = append(st.pending, b[len(b)-1])
			b = b[:len(b)-1]
		}
		out, _ := bytesToString(b, st.enc)
		return out
	case "latin1", "ascii":
		return string(b)
	case "hex":
		return hexEncode(b)
	case "utf8":
	default:
		// Node's StringDecoder decodes everything but base64 (and the
		// exotic buffer encodings); base64 writes an empty string.
		return ""
	}
	st.pending = append(st.pending, b...)
	var out strings.Builder
	for len(st.pending) > 0 {
		if !utf8.FullRune(st.pending) {
			break
		}
		r, size := utf8.DecodeRune(st.pending)
		if r == utf8.RuneError && size == 1 {
			out.WriteRune(utf8.RuneError)
			st.pending = st.pending[1:]
			continue
		}
		out.Write(st.pending[:size])
		st.pending = st.pending[size:]
	}
	return out.String()
}

func (st *decoderState) end(b []byte) string {
	out := st.write(b)
	rest := strings.ToValidUTF8(string(st.pending), "\uFFFD")
	st.pending = nil
	return out + rest
}
