package nodejs

import (
	"bytes"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"fmt"
	"hash"
	"maps"
	"math/big"
	"slices"
	"strings"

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
		return newDigester(rt, h)
	})

	exports.Set("createHmac", func(call goja.FunctionCall) goja.Value {
		alg := arg(call, 0).String()
		if newHash(alg) == nil {
			panic(invalidDigest(rt, alg))
		}
		key := argBytes(rt, unwrapKey(rt, exports, arg(call, 1)))
		return newDigester(rt, hmac.New(func() hash.Hash { return newHash(alg) }, key))
	})

	exports.Set("getHashes", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(slices.Sorted(maps.Keys(hashes)))
	})

	// pbkdf2Args checks the arguments on the loop and returns the derivation,
	// which touches no JS value and may run on any goroutine.
	pbkdf2Args := func(call goja.FunctionCall) func() []byte {
		alg := arg(call, 4).String()
		if newHash(alg) == nil {
			panic(invalidDigest(rt, alg))
		}
		iter, keyLen := int(arg(call, 2).ToInteger()), int(arg(call, 3).ToInteger())
		if iter < 1 || keyLen < 0 || keyLen > 64<<20 {
			panic(newRangeError(rt, "The value of \"iterations\" or \"keylen\" is out of range.", "ERR_OUT_OF_RANGE"))
		}
		pw, salt := string(argBytes(rt, arg(call, 0))), bytes.Clone(argBytes(rt, arg(call, 1)))
		return func() []byte {
			// Errors only in FIPS mode for short keys; node has no such mode here.
			key, _ := pbkdf2.Key(func() hash.Hash { return newHash(alg) }, pw, salt, iter, keyLen)
			return key
		}
	}
	wrapBuffer := func(b []byte) goja.Value { return buffer.WrapBytes(rt, b) }
	exports.Set("pbkdf2Sync", func(call goja.FunctionCall) goja.Value {
		return wrapBuffer(pbkdf2Args(call)())
	})
	// webcrypto is what lib0 (and with it yjs) imports: SubtleCrypto over Go.
	exports.Set("webcrypto", newWebCrypto(rt))
	exports.Set("pbkdf2", func(call goja.FunctionCall) goja.Value {
		deriveAsync(rt, arg(call, 5), pbkdf2Args(call), wrapBuffer)
		return goja.Undefined()
	})

	// hkdfSync answers an ArrayBuffer, not a Buffer, as in Node.
	hkdfArgs := func(call goja.FunctionCall) func() []byte {
		alg := arg(call, 0).String()
		h := newHash(alg)
		if h == nil {
			panic(invalidDigest(rt, alg))
		}
		keyLen := int(arg(call, 4).ToInteger())
		// RFC 5869's limit, checked here so the error is thrown, not called back.
		if keyLen < 0 || keyLen > 255*h.Size() {
			panic(newRangeError(rt, "Invalid key length", "ERR_CRYPTO_INVALID_KEYLEN"))
		}
		ikm := bytes.Clone(argBytes(rt, unwrapKey(rt, exports, arg(call, 1))))
		salt, info := bytes.Clone(argBytes(rt, arg(call, 2))), string(argBytes(rt, arg(call, 3)))
		return func() []byte {
			key, _ := hkdf.Key(func() hash.Hash { return newHash(alg) }, ikm, salt, info, keyLen)
			return key
		}
	}
	wrapArrayBuffer := func(b []byte) goja.Value { return rt.ToValue(rt.NewArrayBuffer(b)) }
	exports.Set("hkdfSync", func(call goja.FunctionCall) goja.Value {
		return wrapArrayBuffer(hkdfArgs(call)())
	})
	exports.Set("hkdf", func(call goja.FunctionCall) goja.Value {
		deriveAsync(rt, arg(call, 5), hkdfArgs(call), wrapArrayBuffer)
		return goja.Undefined()
	})

	// randomInt([min, ]max[, callback]): uniform in [min, max), as in Node.
	exports.Set("randomInt", func(call goja.FunctionCall) goja.Value {
		args := call.Arguments
		var cb goja.Value
		if n := len(args); n > 0 {
			if _, ok := goja.AssertFunction(args[n-1]); ok {
				cb, args = args[n-1], args[:n-1]
			}
		}
		lo, hi := int64(0), int64(0)
		switch len(args) {
		case 1:
			hi = args[0].ToInteger()
		case 2:
			lo, hi = args[0].ToInteger(), args[1].ToInteger()
		default:
			panic(newJSError(rt, "The \"max\" argument must be a safe integer.", map[string]any{"code": "ERR_INVALID_ARG_TYPE"}))
		}
		if hi <= lo {
			panic(newRangeError(rt, fmt.Sprintf("The value of \"max\" is out of range. It must be greater than the value of \"min\" (%d). Received %d", lo, hi), "ERR_OUT_OF_RANGE"))
		}
		if hi-lo > 1<<48-1 {
			panic(newRangeError(rt, "The value of \"max - min\" is out of range. It must be <= 281474976710655.", "ERR_OUT_OF_RANGE"))
		}
		n, err := rand.Int(rand.Reader, big.NewInt(hi-lo))
		if err != nil {
			panic(newJSError(rt, err.Error(), nil))
		}
		v := rt.ToValue(lo + n.Int64())
		if cb != nil {
			nextTick(rt, cb, goja.Undefined(), v)
			return goja.Undefined()
		}
		return v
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

	installSign(rt, exports)
	installScrypt(rt, exports)
	installKeyObjects(rt, exports)
	installKeyGen(rt, exports)
	installKeyExport(rt, exports)
	installJWK(rt, exports)
	installJWKExport(rt, exports)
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

  function make(type, raw, asymmetricKeyType, asymmetricKeyDetails) {
    var o = Object.create(KeyObject.prototype);
    store.set(o, { type: type, raw: raw, asymmetricKeyType: asymmetricKeyType, asymmetricKeyDetails: asymmetricKeyDetails });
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
  Object.defineProperty(KeyObject.prototype, 'asymmetricKeyDetails', {
    get: function () { var e = store.get(this); return e ? e.asymmetricKeyDetails : undefined; },
    configurable: true
  });
  Object.defineProperty(KeyObject.prototype, 'symmetricKeySize', {
    get: function () { var e = store.get(this); return e && e.type === 'secret' ? e.raw.length : undefined; },
    configurable: true
  });
  KeyObject.prototype.export = function exportKey(options) {
    var e = store.get(this);
    if (!e) throw new TypeError('Illegal invocation');
    if (e.type === 'secret') {
      // node: no options and format 'buffer' both answer the bytes, 'jwk' the
      // octet key, anything else is refused.
      if (options === undefined || options === null) return Buffer.from(e.raw);
      if (typeof options !== 'object') throw new TypeError('The "options" argument must be of type object. Received ' + typeof options);
      if (options.format === undefined || options.format === 'buffer') return Buffer.from(e.raw);
      if (options.format === 'jwk') return { kty: 'oct', k: e.raw.toString('base64url') };
      return exports.__secretExport(e.raw, options.format);
    }
    if (options === undefined || options === null || typeof options !== 'object') {
      throw new TypeError('The "options" argument must be of type object. Received ' + (options === undefined ? 'undefined' : typeof options));
    }
    if (options.format === 'jwk') {
      // Asymmetric keys go back through Go: the KeyObject only keeps the PEM.
      return exports.__jwkFromPEM(e.raw);
    }
    // type, format, cipher and passphrase are checked in Go (keygen.go), where
    // the coded errors are built.
    return exports.__exportKey(e.raw, options.type, options.format, options.cipher, options.passphrase, e.type === 'public');
  };
  KeyObject.from = function (key) {
    var e = store.get(key);
    if (!e) throw new TypeError('The "key" argument must be a KeyObject');
    return make(e.type, e.raw, e.asymmetricKeyType, e.asymmetricKeyDetails);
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

  // The PEM is read in Go (sign.go), so the type and details are the key's own.
  function pemKey(key, wantPublic) {
    var options = key && typeof key === 'object' && !store.has(key) && !Buffer.isBuffer(key) && !(key instanceof Uint8Array);
    if (options && (key.format === 'der' || key.format === 'pem') && key.type !== undefined) {
      // {key: bytes, format: 'der', type: 'pkcs8', passphrase}: the type says
      // how the bytes are read.
      var derInfo = exports.__keyInfoDer(key.key, key.type, wantPublic, key.passphrase);
      return make(derInfo.type, Buffer.from(derInfo.pem), derInfo.asymmetricKeyType, derInfo.details);
    }
    var text = options ? key.key : key;
    if (store.has(text)) text = store.get(text).raw;
    // {key: pem, passphrase} opens an encrypted PEM; node takes a string or a
    // Buffer here and kuhl hands it on as text.
    var pass = options && key.passphrase !== undefined && key.passphrase !== null ? key.passphrase : undefined;
    var info = exports.__keyInfo(text, wantPublic, pass);
    return make(info.type, Buffer.from(info.pem), info.asymmetricKeyType, info.details);
  }

  // A JWK arrives as an object (or {key: object, format: "jwk"}); Go turns it
  // back into a key and the PEM path above builds the KeyObject.
  function pemOf(key, wantPublic) {
    if (key && typeof key === "object" && !store.has(key) && !Buffer.isBuffer(key) &&
        !(key instanceof Uint8Array) && key.kty) {
      return exports.__jwkToPEM(key, wantPublic);
    }
    if (key && typeof key === "object" && key.format === "jwk" && key.key && key.key.kty) {
      return exports.__jwkToPEM(key.key, wantPublic);
    }
    return key;
  }

  exports.createPrivateKey = function createPrivateKey(key) {
    return pemKey(pemOf(key, false), false);
  };
  exports.createPublicKey = function createPublicKey(key) {
    return pemKey(pemOf(key, true), true);
  };

  // The key generators are in Go (keygen.go); they need these two to hand out
  // the same objects createPrivateKey hands out.
  exports.__keyFromPem = pemKey;
  exports.__makeSecretKey = function (raw) { return make('secret', Buffer.from(raw)); };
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

// hashes are the digests createHash, createHmac and pbkdf2 know, by Node's
// lower-case name; newHash folds the case as OpenSSL does.
var hashes = map[string]func() hash.Hash{
	"md5":        md5.New,
	"sha1":       sha1.New,
	"sha":        sha1.New,
	"sha224":     sha256.New224,
	"sha256":     sha256.New,
	"sha2-256":   sha256.New,
	"sha384":     sha512.New384,
	"sha512":     sha512.New,
	"sha2-512":   sha512.New,
	"sha512-224": sha512.New512_224,
	"sha512-256": sha512.New512_256,
}

func newHash(alg string) hash.Hash {
	if f := hashes[strings.ToLower(alg)]; f != nil {
		return f()
	}
	return nil
}

func invalidDigest(rt *goja.Runtime, alg string) *goja.Object {
	return newJSError(rt, "Invalid digest: "+alg, map[string]any{"code": "ERR_CRYPTO_INVALID_DIGEST"})
}

// newDigester is the object createHash and createHmac return: update(data[,
// inputEncoding]) and digest([encoding]). The encodings are Buffer's (see
// js/bootstrap.js), so hex, base64url, latin1 and the rest mean the same in
// both places; an unknown one is utf8 on input and a Buffer on output, as in Node.
func newDigester(rt *goja.Runtime, h hash.Hash) *goja.Object {
	done := false
	o := rt.NewObject()
	_ = o.Set("update", func(call goja.FunctionCall) goja.Value {
		if done {
			panic(newJSError(rt, "Digest already called", map[string]any{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
		}
		data := arg(call, 0)
		if goja.IsString(data) && isEncoding(rt, arg(call, 1)) {
			data = callMethod(rt, rt.Get("Buffer"), "from", data, arg(call, 1))
		}
		h.Write(argBytes(rt, data))
		return o
	})
	_ = o.Set("digest", func(call goja.FunctionCall) goja.Value {
		if done {
			panic(newJSError(rt, "Digest already called", map[string]any{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
		}
		done = true
		sum := buffer.WrapBytes(rt, h.Sum(nil))
		if enc := arg(call, 0); isEncoding(rt, enc) {
			return callMethod(rt, sum, "toString", enc)
		}
		return sum
	})
	return o
}

func isEncoding(rt *goja.Runtime, enc goja.Value) bool {
	return goja.IsString(enc) && callMethod(rt, rt.Get("Buffer"), "isEncoding", enc).ToBoolean()
}

// callMethod calls this[method](args...) and turns a JS exception into a panic.
func callMethod(rt *goja.Runtime, this goja.Value, method string, args ...goja.Value) goja.Value {
	fn, ok := goja.AssertFunction(this.ToObject(rt).Get(method))
	if !ok {
		panic(rt.NewTypeError(method + " is not a function"))
	}
	v, err := fn(this, args...)
	if err != nil {
		panic(err)
	}
	return v
}

// nextTick calls cb(args...) through process.nextTick, the way Node delivers
// the callback of a call that finished synchronously.
func nextTick(rt *goja.Runtime, cb goja.Value, args ...goja.Value) {
	if _, ok := goja.AssertFunction(cb); !ok {
		panic(newJSError(rt, "The \"callback\" argument must be of type function.", map[string]any{"code": "ERR_INVALID_ARG_TYPE"}))
	}
	callMethod(rt, rt.Get("process"), "nextTick", append([]goja.Value{cb}, args...)...)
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

// deriveAsync runs a key derivation off the loop, as node runs it on its
// thread pool, and calls cb(null, wrap(key)) on the loop; a server that checks
// passwords keeps answering meanwhile. The caller already threw for bad
// arguments, so derive cannot fail.
func deriveAsync(rt *goja.Runtime, cb goja.Value, derive func() []byte, wrap func([]byte) goja.Value) {
	fn, ok := goja.AssertFunction(cb)
	if !ok {
		panic(newTypeErrorCode(rt, "The \"callback\" argument must be of type function. Received "+cb.String(), "ERR_INVALID_ARG_TYPE"))
	}
	host := hostOf(rt)
	if host == nil {
		nextTick(rt, cb, goja.Null(), wrap(derive()))
		return
	}
	// The pending result holds the loop open, like node's pending work request.
	host.ref(1)
	go func() {
		key := derive()
		host.Go(func(*goja.Runtime) {
			host.ref(-1)
			if _, err := fn(goja.Undefined(), goja.Null(), wrap(key)); err != nil {
				panic(err)
			}
		})
	}()
}
