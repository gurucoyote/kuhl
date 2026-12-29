package nodejs

// zlib with real compression: Go's compress/flate, compress/zlib and
// compress/gzip behind the names node uses.
//
// The earlier module was a shape without work - enough for a library that only
// inherits from Inflate, useless for one that reads a zip. Playwright's zip
// reader inflates every entry, so an extract needs these for real.
//
// The streaming form (createInflateRaw and friends) collects the input and
// inflates at the end. That is not byte-by-byte streaming, and it says so: a
// stream that buffered silently could look like it worked while holding a
// gigabyte. For an archive entry it is the right size of tool.

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/require"
)

func init() {
	require.RegisterCoreModule("zlib", requireZlib)
}

func requireZlib(rt *goja.Runtime, module *goja.Object) {
	exports := module.Get("exports").ToObject(rt)

	syncFn := func(name string, fn func([]byte) ([]byte, error)) {
		_ = exports.Set(name, func(call goja.FunctionCall) goja.Value {
			in := bytesOf(rt, arg(call, 0))
			out, err := fn(in)
			if err != nil {
				panic(rt.NewGoError(err))
			}
			return buffer.WrapBytes(rt, out)
		})
	}

	syncFn("inflateRawSync", func(in []byte) ([]byte, error) {
		r := flate.NewReader(bytes.NewReader(in))
		defer r.Close()
		return io.ReadAll(r)
	})
	syncFn("inflateSync", func(in []byte) ([]byte, error) {
		r, err := zlib.NewReader(bytes.NewReader(in))
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(r)
	})
	syncFn("gunzipSync", func(in []byte) ([]byte, error) {
		r, err := gzip.NewReader(bytes.NewReader(in))
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(r)
	})
	syncFn("deflateRawSync", func(in []byte) ([]byte, error) {
		var buf bytes.Buffer
		w, err := flate.NewWriter(&buf, flate.DefaultCompression)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(in); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	})
	syncFn("deflateSync", func(in []byte) ([]byte, error) {
		var buf bytes.Buffer
		w := zlib.NewWriter(&buf)
		if _, err := w.Write(in); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	})
	syncFn("gzipSync", func(in []byte) ([]byte, error) {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		if _, err := w.Write(in); err != nil {
			return nil, err
		}
		if err := w.Close(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	})

	// The stream form, built on the sync functions and the stream module.
	_ = rt.Set("__zlibExports", exports)
	defer func() { _ = rt.Set("__zlibExports", goja.Undefined()) }()
	_, err := rt.RunString(`
(function () {
  var z = __zlibExports;
  var stream = require("stream");
  var Transform = stream.Transform;

  function collector(syncName) {
    return new Transform({
      transform: function (chunk, encoding, cb) {
        if (!this._parts) this._parts = [];
        this._parts.push(Buffer.from(chunk));
        cb();
      },
      flush: function (cb) {
        var all = Buffer.concat(this._parts || []);
        this._parts = [];
        try {
          this.push(z[syncName](all));
          cb();
        } catch (e) {
          cb(e);
        }
      }
    });
  }

  z.createInflateRaw = function () { return collector("inflateRawSync"); };
  z.createInflate = function () { return collector("inflateSync"); };
  z.createUnzip = function () { return collector("inflateSync"); };
  z.createGunzip = function () { return collector("gunzipSync"); };
  z.createDeflateRaw = function () { return collector("deflateRawSync"); };
  z.createDeflate = function () { return collector("deflateSync"); };
  z.createGzip = function () { return collector("gzipSync"); };

  // The classes exist for libraries that inherit from them (pngjs); each is a
  // Transform of the matching kind.
  function classOf(factory) {
    function C(options) {
      var s = factory();
      if (options && typeof options === "object") {
        if (options.chunkSize) { s.chunkSize = options.chunkSize; }
      }
      return s;
    }
    C.prototype = Transform.prototype;
    return C;
  }
  z.Inflate = classOf(z.createInflate);
  z.InflateRaw = classOf(z.createInflateRaw);
  z.Gunzip = classOf(z.createGunzip);
  z.Unzip = classOf(z.createInflate);
  z.Deflate = classOf(z.createDeflate);
  z.DeflateRaw = classOf(z.createDeflateRaw);
  z.Gzip = classOf(z.createGzip);
  z.BrotliCompress = classOf(z.createDeflate);
  z.BrotliDecompress = classOf(z.createInflate);
  z.constants = z.constants || {};
  if (!z.constants.Z_NO_FLUSH) {
    z.constants.Z_NO_FLUSH = 0;
    z.constants.Z_SYNC_FLUSH = 2;
    z.constants.Z_FULL_FLUSH = 3;
    z.constants.Z_FINISH = 4;
    z.constants.Z_DEFAULT_COMPRESSION = -1;
    z.constants.Z_BEST_SPEED = 1;
    z.constants.Z_BEST_COMPRESSION = 9;
  }

  ["inflateRaw", "inflate", "gunzip", "deflateRaw", "deflate", "gzip"].forEach(function (name) {
    z[name] = function (buf, opts, cb) {
      if (typeof opts === "function") { cb = opts; }
      process.nextTick(function () {
        var out;
        try { out = z[name + "Sync"](buf); } catch (e) { cb(e); return; }
        cb(null, out);
      });
    };
  });
})();
`)
	if err != nil {
		panic(err)
	}
}
