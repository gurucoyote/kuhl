package nodejs

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"hash"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/require"
)

func init() {
	require.RegisterCoreModule("crypto", RequireCrypto)
}

// RequireCrypto covers the calls that appear in ordinary agent scripts:
// a hash, a random token, a UUID, and the AES-GCM and RSA calls of cipher.go.
// X.509 and signatures are absent.
func RequireCrypto(rt *goja.Runtime, module *goja.Object) {
	exports := module.Get("exports").(*goja.Object)

	exports.Set("createHash", func(call goja.FunctionCall) goja.Value {
		alg := arg(call, 0).String()
		h := newHash(alg)
		if h == nil {
			panic(newJSError(rt, "Digest method not supported: "+alg, map[string]any{"code": "ERR_OSSL_EVP_UNSUPPORTED"}))
		}
		state := &hashState{}
		o := rt.NewObject()
		_ = o.Set("update", func(call goja.FunctionCall) goja.Value {
			if state.done {
				panic(newJSError(rt, "Digest already called", map[string]any{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
			}
			h.Write(argBytes(rt, arg(call, 0)))
			return o
		})
		_ = o.Set("digest", func(call goja.FunctionCall) goja.Value {
			if state.done {
				panic(newJSError(rt, "Digest already called", map[string]any{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
			}
			state.done = true
			sum := h.Sum(nil)
			enc := argEncoding(call, 0)
			if enc == "" {
				return buffer.WrapBytes(rt, sum)
			}
			if enc == "hex" {
				return rt.ToValue(hex.EncodeToString(sum))
			}
			s, ok := encodeString(sum, enc)
			if !ok {
				panic(rt.NewTypeError("Unknown encoding: " + enc))
			}
			return rt.ToValue(s)
		})
		return o
	})

	exports.Set("createHmac", func(call goja.FunctionCall) goja.Value {
		alg := arg(call, 0).String()
		key := argBytes(rt, unwrapKey(rt, exports, arg(call, 1)))
		var h hash.Hash
		switch alg {
		case "sha256":
			h = hmac.New(sha256.New, key)
		case "sha512":
			h = hmac.New(sha512.New, key)
		case "sha1":
			h = hmac.New(sha1.New, key)
		case "md5":
			h = hmac.New(md5.New, key)
		default:
			panic(newJSError(rt, "Digest method not supported: "+alg, map[string]any{"code": "ERR_OSSL_EVP_UNSUPPORTED"}))
		}
		state := &hashState{}
		o := rt.NewObject()
		_ = o.Set("update", func(call goja.FunctionCall) goja.Value {
			if state.done {
				panic(newJSError(rt, "Digest already called", map[string]any{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
			}
			h.Write(argBytes(rt, arg(call, 0)))
			return o
		})
		_ = o.Set("digest", func(call goja.FunctionCall) goja.Value {
			if state.done {
				panic(newJSError(rt, "Digest already called", map[string]any{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
			}
			state.done = true
			sum := h.Sum(nil)
			enc := argEncoding(call, 0)
			if enc == "" {
				return buffer.WrapBytes(rt, sum)
			}
			if enc == "hex" {
				return rt.ToValue(hex.EncodeToString(sum))
			}
			s, ok := encodeString(sum, enc)
			if !ok {
				panic(rt.NewTypeError("Unknown encoding: " + enc))
			}
			return rt.ToValue(s)
		})
		return o
	})

	exports.Set("randomBytes", func(call goja.FunctionCall) goja.Value {
		n := int(arg(call, 0).ToInteger())
		// Node caps the size too; without a cap one call can allocate the
		// whole memory of the host.
		const maxRandomBytes = 64 << 20
		if n < 0 || n > maxRandomBytes {
			panic(newJSError(rt, "The value of \"size\" is out of range.", map[string]any{"code": "ERR_OUT_OF_RANGE"}))
		}
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			panic(newJSError(rt, err.Error(), nil))
		}
		return buffer.WrapBytes(rt, b)
	})

	// randomFillSync fills an existing Buffer in place; ws uses it for the mask
	// of every client frame.
	exports.Set("randomFillSync", func(call goja.FunctionCall) goja.Value {
		fillRandom(rt, call)
		return call.Argument(0)
	})
	exports.Set("randomFill", func(call goja.FunctionCall) goja.Value {
		fillRandom(rt, call)
		if cb, ok := goja.AssertFunction(call.Argument(3)); ok {
			_, _ = cb(goja.Undefined(), goja.Null(), call.Argument(0))
		}
		return call.Argument(0)
	})

	exports.Set("randomUUID", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(uuidV4())
	})

	exports.Set("timingSafeEqual", func(call goja.FunctionCall) goja.Value {
		a := argBytes(rt, arg(call, 0))
		b := argBytes(rt, arg(call, 1))
		if len(a) != len(b) {
			panic(newJSError(rt, "Input buffers must have the same byte length", map[string]any{"code": "ERR_CRYPTO_TIMING_SAFE_EQUAL_LENGTH"}))
		}
		return rt.ToValue(hmac.Equal(a, b))
	})

	installKeyObjects(rt, exports)
	installCiphers(rt, exports)
}

// installKeyObjects answers the part of the KeyObject API packages test for
// before handing a secret to HMAC: jsonwebtoken checks `secret instanceof
// KeyObject`, builds one with createSecretKey, and passes it on. Asymmetric
// keys are recognised by their PEM header but not yet usable for signing.
func installKeyObjects(rt *goja.Runtime, exports *goja.Object) {
	const src = `
(function (exports) {
  var store = new WeakMap();

  function KeyObject() {
    throw new TypeError('Illegal constructor');
  }

  function make(type, raw, asymmetricKeyType) {
    var o = Object.create(KeyObject.prototype);
    store.set(o, { type: type, raw: raw, asymmetricKeyType: asymmetricKeyType });
    return o;
  }

  Object.defineProperty(KeyObject.prototype, 'type', {
    get: function () { var e = store.get(this); return e ? e.type : undefined; },
    configurable: true
  });
  Object.defineProperty(KeyObject.prototype, 'asymmetricKeyType', {
    get: function () { var e = store.get(this); return e ? e.asymmetricKeyType : undefined; },
    configurable: true
  });
  Object.defineProperty(KeyObject.prototype, 'symmetricKeySize', {
    get: function () { var e = store.get(this); return e && e.type === 'secret' ? e.raw.length : undefined; },
    configurable: true
  });
  KeyObject.prototype.export = function exportKey(options) {
    var e = store.get(this);
    if (!e) throw new TypeError('Illegal invocation');
    if (options && options.format === 'jwk') {
      if (e.type !== 'secret') throw new Error('Only secret keys can be exported as JWK');
      return { kty: 'oct', k: e.raw.toString('base64url') };
    }
    return Buffer.from(e.raw);
  };
  KeyObject.from = function (key) {
    var e = store.get(key);
    if (!e) throw new TypeError('The "key" argument must be a KeyObject');
    return make(e.type, e.raw, e.asymmetricKeyType);
  };

  exports.KeyObject = KeyObject;
  exports.__rawKeyBytes = function (v) {
    var e = store.get(v);
    return e ? e.raw : undefined;
  };

  function toRaw(key, encoding) {
    if (typeof key === 'string') return Buffer.from(key, encoding || 'utf8');
    if (Buffer.isBuffer(key) || key instanceof Uint8Array) return Buffer.from(key);
    if (key && typeof key === 'object' && key.key !== undefined) return toRaw(key.key, key.encoding);
    return null;
  }

  exports.createSecretKey = function createSecretKey(key, encoding) {
    var raw = toRaw(key, encoding);
    if (raw === null) {
      throw new TypeError('The "key" argument must be of type string or an instance of ArrayBuffer, Buffer, TypedArray, or DataView');
    }
    if (raw.length === 0) {
      throw new TypeError('Zero-length key is not supported');
    }
    return make('secret', raw);
  };

  function pemKey(key, type, asymmetricKeyType) {
    var text = typeof key === 'string' ? key : (key && key.key !== undefined ? key.key : null);
    if (typeof text !== 'string' || text.indexOf('-----BEGIN ' + (type === 'private' ? 'PRIVATE' : 'PUBLIC') + ' KEY-----') < 0) {
      var err = new Error('error:0909006C:PEM routines:get_name:no start line');
      err.code = 'ERR_OSSL_PEM_NO_START_LINE';
      throw err;
    }
    return make(type, Buffer.from(text, 'utf8'), asymmetricKeyType);
  }

  exports.createPrivateKey = function createPrivateKey(key) {
    return pemKey(key, 'private', 'rsa');
  };
  exports.createPublicKey = function createPublicKey(key) {
    if (store.has(key)) {
      var e = store.get(key);
      return make('public', e.raw, e.asymmetricKeyType);
    }
    return pemKey(key, 'public', 'rsa');
  };
})(__nodeCryptoExports);
`
	_ = rt.Set("__nodeCryptoExports", exports)
	_, err := rt.RunString(src)
	_ = rt.Set("__nodeCryptoExports", goja.Undefined())
	if err != nil {
		panic(err)
	}
}

// unwrapKey turns a KeyObject into its bytes and leaves every other value as
// it is, so HMAC accepts a string, a Buffer or a secret KeyObject.
func unwrapKey(rt *goja.Runtime, exports *goja.Object, v goja.Value) goja.Value {
	fn, ok := goja.AssertFunction(exports.Get("__rawKeyBytes"))
	if !ok {
		return v
	}
	out, err := fn(exports, v)
	if err != nil {
		panic(err)
	}
	if goja.IsUndefined(out) || goja.IsNull(out) {
		return v
	}
	return out
}

type hashState struct{ done bool }

func newHash(alg string) hash.Hash {
	switch alg {
	case "sha256", "sha2-256":
		return sha256.New()
	case "sha512", "sha2-512":
		return sha512.New()
	case "sha1", "sha":
		return sha1.New()
	case "md5":
		return md5.New()
	}
	return nil
}

func uuidV4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	const hexdigits = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, v := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hexdigits[v>>4], hexdigits[v&0x0f])
	}
	return string(out)
}

// fillRandom is the shared body of randomFill and randomFillSync. The Buffer is
// filled in place, which is what ws expects for its frame mask.
func fillRandom(rt *goja.Runtime, call goja.FunctionCall) {
	v := call.Argument(0)
	b := buffer.Bytes(rt, v)
	if b == nil {
		panic(newJSError(rt, "The \"buf\" argument must be an instance of Buffer", map[string]any{"code": "ERR_INVALID_ARG_TYPE"}))
	}
	offset := int(call.Argument(1).ToInteger())
	size := len(b) - offset
	if len(call.Arguments) > 2 && !goja.IsUndefined(call.Argument(2)) {
		size = int(call.Argument(2).ToInteger())
	}
	if offset < 0 || size < 0 || offset+size > len(b) {
		panic(newJSError(rt, "The value of \"size\" is out of range.", map[string]any{"code": "ERR_OUT_OF_RANGE"}))
	}
	if _, err := rand.Read(b[offset : offset+size]); err != nil {
		panic(newJSError(rt, err.Error(), nil))
	}
}
