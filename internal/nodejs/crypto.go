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
// a hash, a random token, a UUID. Ciphers, key objects and X.509 are absent.
func RequireCrypto(rt *goja.Runtime, module *goja.Object) {
	exports := module.Get("exports").(*goja.Object)

	exports.Set("createHash", func(call goja.FunctionCall) goja.Value {
		alg := arg(call, 0).String()
		h := newHash(alg)
		if h == nil {
			panic(newJSError(rt, "Digest method not supported: "+alg, map[string]interface{}{"code": "ERR_OSSL_EVP_UNSUPPORTED"}))
		}
		state := &hashState{}
		o := rt.NewObject()
		_ = o.Set("update", func(call goja.FunctionCall) goja.Value {
			if state.done {
				panic(newJSError(rt, "Digest already called", map[string]interface{}{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
			}
			h.Write(argBytes(rt, arg(call, 0)))
			return o
		})
		_ = o.Set("digest", func(call goja.FunctionCall) goja.Value {
			if state.done {
				panic(newJSError(rt, "Digest already called", map[string]interface{}{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
			}
			state.done = true
			sum := h.Sum(nil)
			enc := arg(call, 0).String()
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
		key := argBytes(rt, arg(call, 1))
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
			panic(newJSError(rt, "Digest method not supported: "+alg, map[string]interface{}{"code": "ERR_OSSL_EVP_UNSUPPORTED"}))
		}
		state := &hashState{}
		o := rt.NewObject()
		_ = o.Set("update", func(call goja.FunctionCall) goja.Value {
			h.Write(argBytes(rt, arg(call, 0)))
			return o
		})
		_ = o.Set("digest", func(call goja.FunctionCall) goja.Value {
			if state.done {
				panic(newJSError(rt, "Digest already called", map[string]interface{}{"code": "ERR_CRYPTO_HASH_FINALIZED"}))
			}
			state.done = true
			sum := h.Sum(nil)
			switch arg(call, 0).String() {
			case "hex":
				return rt.ToValue(hex.EncodeToString(sum))
			case "":
				return buffer.WrapBytes(rt, sum)
			}
			return rt.ToValue(string(sum))
		})
		return o
	})

	exports.Set("randomBytes", func(call goja.FunctionCall) goja.Value {
		n := int(arg(call, 0).ToInteger())
		if n < 0 {
			panic(newJSError(rt, "The value of \"size\" is out of range.", map[string]interface{}{"code": "ERR_OUT_OF_RANGE"}))
		}
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			panic(newJSError(rt, err.Error(), nil))
		}
		return buffer.WrapBytes(rt, b)
	})

	exports.Set("randomUUID", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(uuidV4())
	})

	exports.Set("timingSafeEqual", func(call goja.FunctionCall) goja.Value {
		a := argBytes(rt, arg(call, 0))
		b := argBytes(rt, arg(call, 1))
		if len(a) != len(b) {
			panic(newJSError(rt, "Input buffers must have the same byte length", map[string]interface{}{"code": "ERR_CRYPTO_TIMING_SAFE_EQUAL_LENGTH"}))
		}
		return rt.ToValue(hmac.Equal(a, b))
	})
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
