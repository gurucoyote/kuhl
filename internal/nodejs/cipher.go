package nodejs

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"hash"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
)

// Padding constants as Node exports them in crypto.constants.
const (
	rsaPKCS1Padding     = 1
	rsaNoPadding        = 3
	rsaPKCS1OAEPPadding = 4
	rsaPKCS1PSSPadding  = 6
)

// installCiphers adds what an API test needs to talk to a service that
// encrypts its payload: AES-GCM (createCipheriv/createDecipheriv) and RSA
// (publicEncrypt/privateDecrypt) with PEM keys. Other ciphers and modes fail
// with Node's ERR_CRYPTO_UNKNOWN_CIPHER instead of producing other bytes.
func installCiphers(rt *goja.Runtime, exports *goja.Object) {
	constants := rt.NewObject()
	for name, v := range map[string]int{
		"RSA_PKCS1_PADDING":        rsaPKCS1Padding,
		"RSA_NO_PADDING":           rsaNoPadding,
		"RSA_PKCS1_OAEP_PADDING":   rsaPKCS1OAEPPadding,
		"RSA_PKCS1_PSS_PADDING":    rsaPKCS1PSSPadding,
		"RSA_PSS_SALTLEN_DIGEST":   -1,
		"RSA_PSS_SALTLEN_MAX_SIGN": -2,
		"RSA_PSS_SALTLEN_AUTO":     -2,
	} {
		_ = constants.Set(name, v)
	}
	_ = exports.Set("constants", constants)

	exports.Set("createCipheriv", func(call goja.FunctionCall) goja.Value {
		return newGCM(rt, exports, call, false)
	})
	exports.Set("createDecipheriv", func(call goja.FunctionCall) goja.Value {
		return newGCM(rt, exports, call, true)
	})
	exports.Set("publicEncrypt", func(call goja.FunctionCall) goja.Value {
		key, opts := rsaKeyArg(rt, arg(call, 0), false)
		h := oaepHash(rt, arg(call, 0))
		msg := argBytes(rt, arg(call, 1))
		var out []byte
		var err error
		switch opts {
		case rsaPKCS1Padding:
			//lint:ignore SA1019 Node offers PKCS#1 v1.5 and API specs pass it explicitly; refusing would just move the failure into every such script. OAEP stays the default.
			out, err = rsa.EncryptPKCS1v15(rand.Reader, &key.PublicKey, msg)
		case rsaPKCS1OAEPPadding:
			out, err = rsa.EncryptOAEP(h, rand.Reader, &key.PublicKey, msg, nil)
		default:
			panic(newJSError(rt, "padding mode not supported", map[string]any{"code": "ERR_OSSL_RSA_UNKNOWN_PADDING_TYPE"}))
		}
		if err != nil {
			panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_OSSL_RSA_DATA_TOO_LARGE_FOR_KEY_SIZE"}))
		}
		return buffer.WrapBytes(rt, out)
	})
	exports.Set("privateDecrypt", func(call goja.FunctionCall) goja.Value {
		key, opts := rsaKeyArg(rt, arg(call, 0), true)
		h := oaepHash(rt, arg(call, 0))
		msg := argBytes(rt, arg(call, 1))
		var out []byte
		var err error
		switch opts {
		case rsaPKCS1Padding:
			//lint:ignore SA1019 Counterpart of EncryptPKCS1v15 above: a server that pads v1.5 can only be answered with it.
			out, err = rsa.DecryptPKCS1v15(nil, key, msg)
		case rsaPKCS1OAEPPadding:
			out, err = rsa.DecryptOAEP(h, nil, key, msg, nil)
		default:
			panic(newJSError(rt, "padding mode not supported", map[string]any{"code": "ERR_OSSL_RSA_UNKNOWN_PADDING_TYPE"}))
		}
		if err != nil {
			panic(newJSError(rt, "error:02000079:rsa routines::"+err.Error(), map[string]any{"code": "ERR_OSSL_RSA_DECRYPTION_ERROR"}))
		}
		return buffer.WrapBytes(rt, out)
	})
}

// rsaKeyArg reads a PEM key given as string, Buffer or {key, padding}. Node
// accepts a private key for publicEncrypt and uses its public half; the
// reverse is an error. The default padding is OAEP, as in Node.
// A public-only key comes back as a PrivateKey with D nil.
func rsaKeyArg(rt *goja.Runtime, v goja.Value, needPrivate bool) (*rsa.PrivateKey, int) {
	padding := rsaPKCS1OAEPPadding
	keyVal := v
	if o := argObject(rt, v); o != nil && !isBytesLike(rt, v) {
		if p := o.Get("padding"); p != nil && !goja.IsUndefined(p) {
			padding = int(p.ToInteger())
		}
		keyVal = o.Get("key")
	}
	block, _ := pem.Decode(argBytes(rt, keyVal))
	if block == nil {
		panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
	}
	var key *rsa.PrivateKey
	switch block.Type {
	case "RSA PRIVATE KEY":
		key, _ = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "PRIVATE KEY":
		if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
			key, _ = k.(*rsa.PrivateKey)
		}
	case "PUBLIC KEY":
		if k, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
			if pub, ok := k.(*rsa.PublicKey); ok {
				key = &rsa.PrivateKey{PublicKey: *pub}
			}
		}
	case "RSA PUBLIC KEY":
		if pub, err := x509.ParsePKCS1PublicKey(block.Bytes); err == nil {
			key = &rsa.PrivateKey{PublicKey: *pub}
		}
	}
	if key == nil {
		panic(newJSError(rt, "unsupported key: "+block.Type+" (RSA keys in PEM only)", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
	}
	if needPrivate && key.D == nil {
		panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported (a private key is required)", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
	}
	return key, padding
}

func oaepHash(rt *goja.Runtime, v goja.Value) hash.Hash {
	name := "sha1"
	if o := argObject(rt, v); o != nil && !isBytesLike(rt, v) {
		if h := o.Get("oaepHash"); h != nil && !goja.IsUndefined(h) {
			name = h.String()
		}
	}
	h := newHash(name)
	if h == nil {
		panic(newJSError(rt, "Invalid digest: "+name, map[string]any{"code": "ERR_OSSL_EVP_INVALID_DIGEST"}))
	}
	return h
}

// isBytesLike: a string or a Buffer is the key itself, any other object is {key, ...}.
func isBytesLike(rt *goja.Runtime, v goja.Value) bool {
	if _, ok := v.Export().(string); ok {
		return true
	}
	isBuf, ok := goja.AssertFunction(rt.Get("Buffer").ToObject(rt).Get("isBuffer"))
	if !ok {
		return false
	}
	r, err := isBuf(goja.Undefined(), v)
	return err == nil && r.ToBoolean()
}

// newGCM builds a cipher or decipher object for aes-{128,192,256}-gcm. Output
// streams as in Node: update returns the CTR-transformed bytes at once, final
// computes (cipher) or checks (decipher) the tag over everything seen.
func newGCM(rt *goja.Runtime, exports *goja.Object, call goja.FunctionCall, decrypt bool) goja.Value {
	alg := strings.ToLower(arg(call, 0).String())
	sizes := map[string]int{"aes-128-gcm": 16, "aes-192-gcm": 24, "aes-256-gcm": 32}
	size, ok := sizes[alg]
	if !ok {
		panic(newJSError(rt, "Unknown cipher", map[string]any{"code": "ERR_CRYPTO_UNKNOWN_CIPHER"}))
	}
	key := argBytes(rt, unwrapKey(rt, exports, arg(call, 1)))
	if len(key) != size {
		panic(newRangeError(rt, "Invalid key length", "ERR_CRYPTO_INVALID_KEYLEN"))
	}
	iv := argBytes(rt, arg(call, 2))
	if len(iv) != 12 {
		// shortcut: only the 96-bit IV of GCM; other lengths need GHASH for the counter, add when a caller needs it
		panic(newJSError(rt, "Invalid initialization vector (kuhl supports 12-byte GCM IVs)", map[string]any{"code": "ERR_CRYPTO_INVALID_IV"}))
	}
	block, _ := aes.NewCipher(key)
	aead, _ := cipher.NewGCM(block)
	// The payload counter of GCM starts at IV || 00000002 for a 96-bit IV.
	ctr := cipher.NewCTR(block, append(append([]byte{}, iv...), 0, 0, 0, 2))

	// seen is the ciphertext for a decipher and the plaintext for a cipher: what final needs for the tag.
	var aad, seen, tag []byte
	done := false
	finished := func() {
		if done {
			panic(newJSError(rt, "Unsupported state", map[string]any{"code": "ERR_CRYPTO_INVALID_STATE"}))
		}
	}
	out := func(b []byte, enc string) goja.Value {
		if enc == "" || enc == "buffer" {
			return buffer.WrapBytes(rt, b)
		}
		s, ok := encodeString(b, enc)
		if !ok {
			panic(rt.NewTypeError("Unknown encoding: " + enc))
		}
		return rt.ToValue(s)
	}

	o := rt.NewObject()
	_ = o.Set("setAAD", func(call goja.FunctionCall) goja.Value {
		aad = append(aad, argBytes(rt, arg(call, 0))...)
		return o
	})
	_ = o.Set("update", func(call goja.FunctionCall) goja.Value {
		finished()
		in := decodeInput(rt, arg(call, 0), argEncoding(call, 1))
		b := make([]byte, len(in))
		ctr.XORKeyStream(b, in)
		seen = append(seen, in...)
		return out(b, argEncoding(call, 2))
	})
	_ = o.Set("final", func(call goja.FunctionCall) goja.Value {
		finished()
		done = true
		if decrypt {
			// Without setAuthTag aead.Open would take the last 16 ciphertext bytes as the tag.
			if tag == nil {
				panic(newJSError(rt, "Unsupported state or unable to authenticate data", nil))
			}
			if _, err := aead.Open(nil, iv, append(append([]byte{}, seen...), tag...), aad); err != nil {
				panic(newJSError(rt, "Unsupported state or unable to authenticate data", nil))
			}
		} else {
			sealed := aead.Seal(nil, iv, seen, aad)
			tag = sealed[len(sealed)-aead.Overhead():]
		}
		return out(nil, argEncoding(call, 0))
	})
	if decrypt {
		_ = o.Set("setAuthTag", func(call goja.FunctionCall) goja.Value {
			tag = argBytes(rt, arg(call, 0))
			return o
		})
	} else {
		_ = o.Set("getAuthTag", func(call goja.FunctionCall) goja.Value {
			if !done {
				panic(newJSError(rt, "Invalid state for operation getAuthTag", map[string]any{"code": "ERR_CRYPTO_INVALID_STATE"}))
			}
			return buffer.WrapBytes(rt, tag)
		})
	}
	return o
}

// decodeInput turns a string with the given input encoding, or a Buffer, into bytes.
func decodeInput(rt *goja.Runtime, v goja.Value, enc string) []byte {
	s, ok := v.Export().(string)
	if !ok {
		return argBytes(rt, v)
	}
	switch enc {
	case "hex":
		b, err := hex.DecodeString(s)
		if err != nil {
			panic(rt.NewTypeError("invalid hex string"))
		}
		return b
	case "base64":
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			panic(rt.NewTypeError("invalid base64 string"))
		}
		return b
	}
	return []byte(s)
}

func newRangeError(rt *goja.Runtime, text, code string) *goja.Object {
	ctor, ok := goja.AssertFunction(rt.Get("RangeError"))
	if !ok {
		return newJSError(rt, text, map[string]any{"code": code})
	}
	v, err := ctor(goja.Undefined(), rt.ToValue(text))
	if err != nil {
		return newJSError(rt, text, map[string]any{"code": code})
	}
	o := v.ToObject(rt)
	_ = o.Set("code", code)
	return o
}
