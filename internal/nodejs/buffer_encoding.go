package nodejs

import (
	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
)

// The Buffer that goja_nodejs ships knows utf8, hex, base64, ascii and latin1.
// utf16le is a byte encoding like the others, and files from a Windows tool
// ask for it: Buffer.from(s, "utf16le") and buf.toString("utf16le") have to
// work instead of throwing ERR_UNKNOWN_ENCODING.
const bufferUtf16lePatch = `(function () {
  var isUtf16 = function (enc) {
    enc = String(enc === undefined ? "" : enc).toLowerCase();
    return enc === "utf16le" || enc === "ucs2" || enc === "ucs-2";
  };
  var toString = Buffer.prototype.toString;
  Buffer.prototype.toString = function (encoding) {
    if (isUtf16(encoding)) return __kuhlUtf16leDecode(this);
    return toString.apply(this, arguments);
  };
  var from = Buffer.from;
  Buffer.from = function (value, encoding) {
    if (typeof value === "string" && isUtf16(encoding)) return __kuhlUtf16leEncode(value);
    return from.apply(Buffer, arguments);
  };
})();`

func enableBufferUtf16le(rt *goja.Runtime) {
	_ = rt.Set("__kuhlUtf16leDecode", func(v goja.Value) string {
		return utf16leDecode(buffer.Bytes(rt, v))
	})
	_ = rt.Set("__kuhlUtf16leEncode", func(s string) goja.Value {
		return buffer.WrapBytes(rt, utf16leBytes(s))
	})
	_, _ = rt.RunString(bufferUtf16lePatch)
}
