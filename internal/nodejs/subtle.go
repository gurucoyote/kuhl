package nodejs

// WebCrypto (crypto.subtle) over Go. lib0, and with it yjs, asks
// node:crypto for `webcrypto` and then uses subtle.importKey, subtle.sign,
// subtle.digest and so on. Covered are the algorithms those packages reach
// for: SHA digests, HMAC, AES-GCM, ECDSA on P-256, RSA-OAEP, PBKDF2, HKDF.
// Every method answers a Promise, as the spec says.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math/big"

	"github.com/dop251/goja"
)

// wcKey is a CryptoKey. The JS object carries the fields the spec promises
// plus this value under a name no script looks at.
type wcKey struct {
	kind    string // "secret", "private" or "public"
	algName string // "AES-GCM", "HMAC", "ECDSA", "PBKDF2", "HKDF", "RSA-OAEP"
	hash    string // hash for HMAC/ECDSA/PBKDF2/HKDF/RSA-OAEP
	curve   string // named curve for ECDSA
	raw     []byte // secret bytes or public point
	ec      *ecdsa.PrivateKey
	rsa     *rsa.PrivateKey
}

const wcKeyField = "__kuhlCryptoKey"

// newWebCrypto builds the object node calls crypto.webcrypto, and the global
// crypto: subtle plus the two random helpers.
func newWebCrypto(rt *goja.Runtime) *goja.Object {
	obj := rt.NewObject()
	obj.Set("subtle", newSubtle(rt))
	obj.Set("getRandomValues", func(call goja.FunctionCall) goja.Value {
		v := arg(call, 0)
		o, ok := v.(*goja.Object)
		if !ok {
			panic(newJSError(rt, "The data argument must be an integer-type TypedArray", map[string]any{"code": "ERR_INVALID_ARG_TYPE"}))
		}
		n := int(o.Get("byteLength").ToInteger())
		buf := argBytes(rt, o.Get("buffer"))
		if n > len(buf) {
			n = len(buf)
		}
		if _, err := rand.Read(buf[:n]); err != nil {
			panic(newJSError(rt, err.Error(), nil))
		}
		return v
	})
	obj.Set("randomUUID", func(call goja.FunctionCall) goja.Value {
		return rt.ToValue(newRandomUUID())
	})
	return obj
}

// newRandomUUID is the v4 UUID node reports from crypto.randomUUID.
func newRandomUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// wcHashFunc maps an algorithm name to the constructor Go hashes want.
func wcHashFunc(name string) func() hash.Hash {
	switch normalizeWC(name) {
	case "sha1":
		return sha1.New
	case "sha256":
		return sha256.New
	case "sha384":
		return sha512.New384
	case "sha512":
		return sha512.New
	}
	return nil
}

// normalizeWC lowercases and strips the separators, so "SHA-256" is "sha256".
func normalizeWC(name string) string {
	out := make([]rune, 0, len(name))
	for _, r := range name {
		switch r {
		case '-', '_', ' ':
			continue
		}
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		out = append(out, r)
	}
	return string(out)
}

func newSubtle(rt *goja.Runtime) *goja.Object {
	subtle := rt.NewObject()

	// async runs fn and answers a Promise, as every subtle method must.
	async := func(fn func(call goja.FunctionCall) (any, error)) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			p, resolve, reject := rt.NewPromise()
			v, err := func() (v any, err error) {
				defer func() {
					if r := recover(); r != nil {
						err = fmt.Errorf("%v", r)
					}
				}()
				return fn(call)
			}()
			if err != nil {
				reject(rt.ToValue(newJSError(rt, err.Error(), map[string]any{"name": "OperationError"})))
			} else {
				resolve(rt.ToValue(v))
			}
			return rt.ToValue(p)
		}
	}

	subtle.Set("digest", async(func(call goja.FunctionCall) (any, error) {
		return wcDigest(rt, wcAlgorithm(rt, arg(call, 0)).hashName(), argBytes(rt, arg(call, 1)))
	}))

	subtle.Set("importKey", async(func(call goja.FunctionCall) (any, error) {
		format := arg(call, 0).String()
		a := wcAlgorithm(rt, arg(call, 2))
		k, err := wcImport(rt, format, arg(call, 1), a, argBytes(rt, arg(call, 1)))
		if err != nil {
			return nil, err
		}
		return wcKeyObject(rt, k, a, arg(call, 3).ToBoolean(), wcUsages(arg(call, 4))), nil
	}))

	subtle.Set("exportKey", async(func(call goja.FunctionCall) (any, error) {
		k, err := wcKeyArg(arg(call, 1))
		if err != nil {
			return nil, err
		}
		return wcExport(rt, arg(call, 0).String(), k)
	}))

	subtle.Set("sign", async(func(call goja.FunctionCall) (any, error) {
		k, err := wcKeyArg(arg(call, 1))
		if err != nil {
			return nil, err
		}
		return wcSign(rt, wcAlgorithm(rt, arg(call, 0)), k, argBytes(rt, arg(call, 2)))
	}))

	subtle.Set("verify", async(func(call goja.FunctionCall) (any, error) {
		k, err := wcKeyArg(arg(call, 1))
		if err != nil {
			return nil, err
		}
		return wcVerify(wcAlgorithm(rt, arg(call, 0)), k, argBytes(rt, arg(call, 2)), argBytes(rt, arg(call, 3)))
	}))

	subtle.Set("encrypt", async(func(call goja.FunctionCall) (any, error) {
		k, err := wcKeyArg(arg(call, 1))
		if err != nil {
			return nil, err
		}
		return wcEncrypt(rt, wcAlgorithm(rt, arg(call, 0)), k, argBytes(rt, arg(call, 2)))
	}))

	subtle.Set("decrypt", async(func(call goja.FunctionCall) (any, error) {
		k, err := wcKeyArg(arg(call, 1))
		if err != nil {
			return nil, err
		}
		return wcDecrypt(rt, wcAlgorithm(rt, arg(call, 0)), k, argBytes(rt, arg(call, 2)))
	}))

	// wrapKey and unwrapKey are exportKey and importKey around one encrypt or
	// decrypt call, which is all they are in the spec.
	subtle.Set("wrapKey", async(func(call goja.FunctionCall) (any, error) {
		k, err := wcKeyArg(arg(call, 1))
		if err != nil {
			return nil, err
		}
		wrapped, err := wcExport(rt, arg(call, 0).String(), k)
		if err != nil {
			return nil, err
		}
		var raw []byte
		switch w := wrapped.(type) {
		case goja.ArrayBuffer:
			raw = w.Bytes()
		default:
			// jwk wraps the JSON text of the key, not a binary blob.
			b, err := json.Marshal(rt.ToValue(wrapped).Export())
			if err != nil {
				return nil, fmt.Errorf("wrapKey: key cannot be wrapped: %v", err)
			}
			raw = b
		}
		wk, err := wcKeyArg(arg(call, 2))
		if err != nil {
			return nil, err
		}
		a := wcAlgorithm(rt, arg(call, 3))
		if a.name == "" && arg(call, 3).Export() != nil {
			if s, ok := arg(call, 3).Export().(string); ok {
				a.name = s
			}
		}
		return wcEncrypt(rt, a, wk, raw)
	}))

	subtle.Set("unwrapKey", async(func(call goja.FunctionCall) (any, error) {
		format := arg(call, 0).String()
		wk, err := wcKeyArg(arg(call, 2))
		if err != nil {
			return nil, err
		}
		a := wcAlgorithm(rt, arg(call, 3))
		if a.name == "" {
			if s, ok := arg(call, 3).Export().(string); ok {
				a.name = s
			}
		}
		plainV, err := wcDecrypt(rt, a, wk, argBytes(rt, arg(call, 1)))
		if err != nil {
			return nil, err
		}
		ab, ok := plainV.(goja.ArrayBuffer)
		if !ok {
			return nil, fmt.Errorf("unwrapKey: unwrapped key is not bytes")
		}
		plain := ab.Bytes()
		data := goja.Value(rt.ToValue(plain))
		if format == "jwk" {
			var m map[string]any
			if err := json.Unmarshal(plain, &m); err != nil {
				return nil, fmt.Errorf("unwrapKey: jwk does not parse: %v", err)
			}
			data = rt.ToValue(m)
		}
		keyAlg := wcAlgorithm(rt, arg(call, 4))
		k, err := wcImport(rt, format, data, keyAlg, plain)
		if err != nil {
			return nil, err
		}
		return wcKeyObject(rt, k, keyAlg, arg(call, 5).ToBoolean(), wcUsages(arg(call, 6))), nil
	}))

	subtle.Set("deriveBits", async(func(call goja.FunctionCall) (any, error) {
		k, err := wcKeyArg(arg(call, 1))
		if err != nil {
			return nil, err
		}
		bits, err := wcDeriveBits(wcAlgorithm(rt, arg(call, 0)), k, int(arg(call, 2).ToInteger()))
		if err != nil {
			return nil, err
		}
		return rt.NewArrayBuffer(bits), nil
	}))

	subtle.Set("deriveKey", async(func(call goja.FunctionCall) (any, error) {
		base, err := wcKeyArg(arg(call, 1))
		if err != nil {
			return nil, err
		}
		// deriveKey has no length argument: the length comes from the
		// algorithm of the key being derived (AES) or the hash (HMAC).
		derived := wcAlgorithm(rt, arg(call, 2))
		bits := derived.length
		if bits == 0 {
			switch derived.name {
			case "HMAC":
				switch normalizeWC(defaultHash(derived.hash)) {
				case "sha1", "sha256":
					bits = 512
				case "sha384":
					bits = 1024
				default:
					bits = 1024
				}
			default:
				bits = 256
			}
		}
		raw, err := wcDeriveBits(wcAlgorithm(rt, arg(call, 0)), base, bits)
		if err != nil {
			return nil, err
		}
		k := &wcKey{kind: "secret", algName: derived.name, hash: derived.hash, raw: raw}
		return wcKeyObject(rt, k, derived, arg(call, 3).ToBoolean(), wcUsages(arg(call, 4))), nil
	}))

	subtle.Set("generateKey", async(func(call goja.FunctionCall) (any, error) {
		a := wcAlgorithm(rt, arg(call, 0))
		extractable := arg(call, 1).ToBoolean()
		usages := wcUsages(arg(call, 2))
		switch a.name {
		case "ECDSA", "ECDH":
			priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			if err != nil {
				return nil, err
			}
			privUse, pubUse := []string{"sign"}, []string{"verify"}
			if a.name == "ECDH" {
				privUse, pubUse = []string{"deriveBits", "deriveKey"}, []string{}
			}
			pair := rt.NewObject()
			pair.Set("privateKey", wcKeyObject(rt, &wcKey{kind: "private", algName: a.name, curve: "P-256", ec: priv}, a, extractable, privUse))
			pair.Set("publicKey", wcKeyObject(rt, &wcKey{kind: "public", algName: a.name, curve: "P-256", ec: priv}, a, true, pubUse))
			return pair, nil
		case "RSA-OAEP":
			bits := a.length
			if bits == 0 {
				bits = 2048
			}
			priv, err := rsa.GenerateKey(rand.Reader, bits)
			if err != nil {
				return nil, err
			}
			pair := rt.NewObject()
			pair.Set("privateKey", wcKeyObject(rt, &wcKey{kind: "private", algName: a.name, rsa: priv}, a, extractable, []string{"decrypt"}))
			pair.Set("publicKey", wcKeyObject(rt, &wcKey{kind: "public", algName: a.name, rsa: priv}, a, true, []string{"encrypt"}))
			return pair, nil
		case "AES-GCM":
			bits := a.length
			if bits == 0 {
				bits = 256
			}
			buf := make([]byte, bits/8)
			if _, err := rand.Read(buf); err != nil {
				return nil, err
			}
			return wcKeyObject(rt, &wcKey{kind: "secret", algName: a.name, raw: buf}, a, extractable, usages), nil
		case "HMAC":
			buf := make([]byte, 32)
			if _, err := rand.Read(buf); err != nil {
				return nil, err
			}
			return wcKeyObject(rt, &wcKey{kind: "secret", algName: a.name, hash: a.hashName(), raw: buf}, a, extractable, usages), nil
		}
		return nil, fmt.Errorf("generateKey: unsupported algorithm %q", a.name)
	}))

	return subtle
}

// wcAlg is the algorithm dictionary as far as the calls need it.
type wcAlg struct {
	name    string
	hash    string
	curve   string
	length  int
	iv      []byte
	salt    []byte
	info    []byte
	iters   int
	tagSize int
	peer    *wcKey // algorithm.public for ECDH
}

// hashName is the hash for digest, which is called with just a string.
func (a wcAlg) hashName() string {
	if a.hash != "" {
		return a.hash
	}
	return a.name
}

func wcAlgorithm(rt *goja.Runtime, v goja.Value) wcAlg {
	a := wcAlg{tagSize: 128}
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return a
	}
	if s, ok := v.Export().(string); ok {
		a.name = s
		return a
	}
	o, ok := v.(*goja.Object)
	if !ok {
		return a
	}
	a.name = propString(o, "name")
	if h := o.Get("hash"); h != nil && !goja.IsUndefined(h) && !goja.IsNull(h) {
		if s, ok := h.Export().(string); ok {
			a.hash = s
		} else if ho, ok := h.(*goja.Object); ok {
			a.hash = propString(ho, "name")
		}
	}
	a.curve = propString(o, "namedCurve")
	if l := o.Get("length"); l != nil && !goja.IsUndefined(l) {
		a.length = int(l.ToInteger())
	}
	if iv := o.Get("iv"); iv != nil && !goja.IsUndefined(iv) {
		a.iv = argBytes(rt, iv)
	}
	if s := o.Get("salt"); s != nil && !goja.IsUndefined(s) {
		a.salt = argBytes(rt, s)
	}
	if i := o.Get("info"); i != nil && !goja.IsUndefined(i) {
		a.info = argBytes(rt, i)
	}
	if it := o.Get("iterations"); it != nil && !goja.IsUndefined(it) {
		a.iters = int(it.ToInteger())
	}
	if t := o.Get("tagLength"); t != nil && !goja.IsUndefined(t) {
		a.tagSize = int(t.ToInteger())
	}
	if p := o.Get("public"); p != nil && !goja.IsUndefined(p) && !goja.IsNull(p) {
		a.peer, _ = wcKeyArg(p)
	}
	return a
}

func wcUsages(v goja.Value) []string {
	var out []string
	if v == nil {
		return out
	}
	o, ok := v.(*goja.Object)
	if !ok {
		return out
	}
	n := int(o.Get("length").ToInteger())
	for i := 0; i < n; i++ {
		out = append(out, o.Get(fmt.Sprint(i)).String())
	}
	return out
}

// wcKeyObject wraps a key in the object the spec describes.
func wcKeyObject(rt *goja.Runtime, k *wcKey, a wcAlg, extractable bool, usages []string) *goja.Object {
	o := rt.NewObject()
	o.Set("type", k.kind)
	alg := rt.NewObject()
	alg.Set("name", k.algName)
	if k.hash != "" {
		h := rt.NewObject()
		h.Set("name", k.hash)
		alg.Set("hash", h)
	}
	if k.curve != "" {
		alg.Set("namedCurve", k.curve)
	}
	o.Set("algorithm", alg)
	o.Set("extractable", extractable)
	o.Set("usages", usages)
	o.DefineDataProperty(wcKeyField, rt.ToValue(k), goja.FLAG_FALSE, goja.FLAG_FALSE, goja.FLAG_FALSE)
	return o
}

func wcKeyArg(v goja.Value) (*wcKey, error) {
	o, ok := v.(*goja.Object)
	if !ok {
		return nil, fmt.Errorf("key is not a CryptoKey")
	}
	k, ok := o.Get(wcKeyField).Export().(*wcKey)
	if !ok {
		return nil, fmt.Errorf("key is not a CryptoKey")
	}
	return k, nil
}

func wcDigest(rt *goja.Runtime, alg string, data []byte) (any, error) {
	hf := wcHashFunc(alg)
	if hf == nil {
		return nil, fmt.Errorf("digest: unsupported algorithm %q", alg)
	}
	d := hf()
	d.Write(data)
	return rt.NewArrayBuffer(d.Sum(nil)), nil
}

func wcImport(rt *goja.Runtime, format string, data goja.Value, a wcAlg, raw []byte) (*wcKey, error) {
	switch a.name {
	case "AES-GCM", "AES-CBC", "HMAC", "PBKDF2", "HKDF":
		b := raw
		if format == "jwk" {
			s := propString(data.ToObject(rt), "k")
			dec, err := base64.RawURLEncoding.DecodeString(s)
			if err != nil {
				return nil, fmt.Errorf("importKey: jwk k is not base64url")
			}
			b = dec
		}
		return &wcKey{kind: "secret", algName: a.name, hash: a.hash, raw: b}, nil
	case "ECDSA", "ECDH":
		switch format {
		case "raw":
			x, y := elliptic.Unmarshal(elliptic.P256(), raw)
			if x == nil {
				return nil, fmt.Errorf("importKey: raw EC point is not a P-256 point")
			}
			return &wcKey{kind: "public", algName: a.name, curve: "P-256", ec: &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}}}, nil
		case "jwk":
			return wcImportJWK(rt, data, a)
		case "pkcs8", "spki":
			k, err := wcParseASN1(format, raw)
			if err != nil {
				return nil, err
			}
			k.algName, k.curve = a.name, "P-256"
			return k, nil
		}
		return nil, fmt.Errorf("importKey: format %q not supported for %s", format, a.name)
	case "RSA-OAEP":
		switch format {
		case "jwk":
			return wcImportJWK(rt, data, a)
		case "pkcs8", "spki":
			k, err := wcParseASN1(format, raw)
			if err != nil {
				return nil, err
			}
			k.algName = a.name
			return k, nil
		}
		return nil, fmt.Errorf("importKey: format %q not supported for RSA-OAEP", format)
	}
	return nil, fmt.Errorf("importKey: unsupported algorithm %q", a.name)
}

func wcImportJWK(rt *goja.Runtime, data goja.Value, a wcAlg) (*wcKey, error) {
	o := data.ToObject(rt)
	b64 := func(name string) ([]byte, error) {
		s := propString(o, name)
		if s == "" {
			return nil, nil
		}
		return base64.RawURLEncoding.DecodeString(s)
	}
	switch propString(o, "kty") {
	case "EC":
		x, err := b64("x")
		if err != nil {
			return nil, err
		}
		y, err := b64("y")
		if err != nil {
			return nil, err
		}
		d, err := b64("d")
		if err != nil {
			return nil, err
		}
		priv := &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}}
		kind := "public"
		if d != nil {
			priv.D = new(big.Int).SetBytes(d)
			kind = "private"
		}
		return &wcKey{kind: kind, algName: a.name, curve: "P-256", ec: priv}, nil
	case "RSA":
		nBytes, err := b64("n")
		if err != nil {
			return nil, err
		}
		eBytes, err := b64("e")
		if err != nil {
			return nil, err
		}
		pub := rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: int(new(big.Int).SetBytes(eBytes).Int64())}
		dBytes, derr := b64("d")
		if derr == nil && dBytes != nil {
			priv := &rsa.PrivateKey{PublicKey: pub, D: new(big.Int).SetBytes(dBytes)}
			if p, _ := b64("p"); p != nil {
				priv.Primes = append(priv.Primes, new(big.Int).SetBytes(p))
			}
			if q, _ := b64("q"); q != nil {
				priv.Primes = append(priv.Primes, new(big.Int).SetBytes(q))
			}
			if len(priv.Primes) == 2 {
				priv.Precompute()
			}
			return &wcKey{kind: "private", algName: a.name, rsa: priv}, nil
		}
		return &wcKey{kind: "public", algName: a.name, rsa: &rsa.PrivateKey{PublicKey: pub}}, nil
	case "oct":
		k, err := b64("k")
		if err != nil {
			return nil, err
		}
		return &wcKey{kind: "secret", algName: a.name, hash: a.hash, raw: k}, nil
	}
	return nil, fmt.Errorf("importKey: unsupported jwk key type %q", propString(o, "kty"))
}

func wcParseASN1(format string, der []byte) (*wcKey, error) {
	if format == "spki" {
		pub, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return nil, err
		}
		switch p := pub.(type) {
		case *ecdsa.PublicKey:
			return &wcKey{kind: "public", ec: &ecdsa.PrivateKey{PublicKey: *p}}, nil
		case *rsa.PublicKey:
			return &wcKey{kind: "public", rsa: &rsa.PrivateKey{PublicKey: *p}}, nil
		}
		return nil, fmt.Errorf("importKey: spki key type not supported")
	}
	priv, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	switch p := priv.(type) {
	case *ecdsa.PrivateKey:
		return &wcKey{kind: "private", ec: p}, nil
	case *rsa.PrivateKey:
		return &wcKey{kind: "private", rsa: p}, nil
	}
	return nil, fmt.Errorf("importKey: pkcs8 key type not supported")
}

func wcExport(rt *goja.Runtime, format string, k *wcKey) (any, error) {
	switch format {
	case "raw":
		if k.ec != nil && k.kind == "public" {
			return rt.NewArrayBuffer(elliptic.Marshal(elliptic.P256(), k.ec.X, k.ec.Y)), nil
		}
		if k.raw == nil {
			return nil, fmt.Errorf("exportKey: key has no raw form")
		}
		return rt.NewArrayBuffer(k.raw), nil
	case "jwk":
		o := rt.NewObject()
		o.Set("ext", true)
		switch {
		case k.ec != nil:
			o.Set("kty", "EC")
			o.Set("crv", "P-256")
			o.Set("x", base64.RawURLEncoding.EncodeToString(k.ec.X.FillBytes(make([]byte, 32))))
			o.Set("y", base64.RawURLEncoding.EncodeToString(k.ec.Y.FillBytes(make([]byte, 32))))
			if k.kind == "private" && k.ec.D != nil {
				o.Set("d", base64.RawURLEncoding.EncodeToString(k.ec.D.FillBytes(make([]byte, 32))))
			}
			return o, nil
		case k.rsa != nil:
			o.Set("kty", "RSA")
			o.Set("n", base64.RawURLEncoding.EncodeToString(k.rsa.N.Bytes()))
			o.Set("e", base64.RawURLEncoding.EncodeToString(big.NewInt(int64(k.rsa.E)).Bytes()))
			if k.kind == "private" && k.rsa.D != nil {
				o.Set("d", base64.RawURLEncoding.EncodeToString(k.rsa.D.Bytes()))
			}
			return o, nil
		default:
			if k.raw != nil {
				o.Set("kty", "oct")
				o.Set("k", base64.RawURLEncoding.EncodeToString(k.raw))
				return o, nil
			}
		}
		return nil, fmt.Errorf("exportKey: jwk not supported for this key")
	case "spki":
		var der []byte
		var err error
		switch {
		case k.ec != nil:
			der, err = x509.MarshalPKIXPublicKey(&k.ec.PublicKey)
		case k.rsa != nil:
			der, err = x509.MarshalPKIXPublicKey(&k.rsa.PublicKey)
		default:
			return nil, fmt.Errorf("exportKey: spki needs an asymmetric key")
		}
		if err != nil {
			return nil, err
		}
		return rt.NewArrayBuffer(der), nil
	case "pkcs8":
		var der []byte
		var err error
		switch {
		case k.ec != nil:
			der, err = x509.MarshalPKCS8PrivateKey(k.ec)
		case k.rsa != nil:
			der, err = x509.MarshalPKCS8PrivateKey(k.rsa)
		default:
			return nil, fmt.Errorf("exportKey: pkcs8 needs a private key")
		}
		if err != nil {
			return nil, err
		}
		return rt.NewArrayBuffer(der), nil
	}
	return nil, fmt.Errorf("exportKey: format %q not supported", format)
}

func wcSign(rt *goja.Runtime, a wcAlg, k *wcKey, data []byte) (any, error) {
	alg := a.hash
	if alg == "" {
		alg = k.hash
	}
	switch k.algName {
	case "HMAC":
		hf := wcHashFunc(alg)
		if hf == nil {
			return nil, fmt.Errorf("sign: unsupported hash %q", alg)
		}
		m := hmac.New(hf, k.raw)
		m.Write(data)
		return rt.NewArrayBuffer(m.Sum(nil)), nil
	case "ECDSA":
		if k.ec == nil || k.ec.D == nil {
			return nil, fmt.Errorf("sign: key is not a private key")
		}
		hf := wcHashFunc(alg)
		if hf == nil {
			return nil, fmt.Errorf("sign: unsupported hash %q", alg)
		}
		d := hf()
		d.Write(data)
		r, s, err := ecdsa.Sign(rand.Reader, k.ec, d.Sum(nil))
		if err != nil {
			return nil, err
		}
		out := make([]byte, 64)
		r.FillBytes(out[:32])
		s.FillBytes(out[32:])
		return rt.NewArrayBuffer(out), nil
	}
	return nil, fmt.Errorf("sign: unsupported key algorithm %q", k.algName)
}

func wcVerify(a wcAlg, k *wcKey, sig, data []byte) (any, error) {
	alg := a.hash
	if alg == "" {
		alg = k.hash
	}
	switch k.algName {
	case "HMAC":
		hf := wcHashFunc(alg)
		if hf == nil {
			return nil, fmt.Errorf("verify: unsupported hash %q", alg)
		}
		m := hmac.New(hf, k.raw)
		m.Write(data)
		return hmac.Equal(m.Sum(nil), sig), nil
	case "ECDSA":
		if k.ec == nil || len(sig) != 64 {
			return false, nil
		}
		hf := wcHashFunc(alg)
		if hf == nil {
			return nil, fmt.Errorf("verify: unsupported hash %q", alg)
		}
		d := hf()
		d.Write(data)
		return ecdsa.Verify(&k.ec.PublicKey, d.Sum(nil), new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])), nil
	}
	return nil, fmt.Errorf("verify: unsupported key algorithm %q", k.algName)
}

func wcEncrypt(rt *goja.Runtime, a wcAlg, k *wcKey, data []byte) (any, error) {
	switch k.algName {
	case "AES-GCM":
		block, err := aes.NewCipher(k.raw)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		if len(a.iv) == 0 {
			return nil, fmt.Errorf("encrypt: iv is missing")
		}
		return rt.NewArrayBuffer(gcm.Seal(nil, a.iv, data, nil)), nil
	case "AES-CBC":
		block, err := aes.NewCipher(k.raw)
		if err != nil {
			return nil, err
		}
		if len(a.iv) != block.BlockSize() {
			return nil, fmt.Errorf("encrypt: AES-CBC needs a 16-byte iv")
		}
		pad := block.BlockSize() - len(data)%block.BlockSize()
		buf := make([]byte, len(data)+pad)
		copy(buf, data)
		for i := len(data); i < len(buf); i++ {
			buf[i] = byte(pad)
		}
		out := make([]byte, len(buf))
		cipher.NewCBCEncrypter(block, a.iv).CryptBlocks(out, buf)
		return rt.NewArrayBuffer(out), nil
	case "RSA-OAEP":
		hf := wcHashFunc(defaultHash(a.hash))
		out, err := rsa.EncryptOAEP(hf(), rand.Reader, &k.rsa.PublicKey, data, nil)
		if err != nil {
			return nil, err
		}
		return rt.NewArrayBuffer(out), nil
	}
	return nil, fmt.Errorf("encrypt: unsupported key algorithm %q", k.algName)
}

func wcDecrypt(rt *goja.Runtime, a wcAlg, k *wcKey, data []byte) (any, error) {
	switch k.algName {
	case "AES-GCM":
		block, err := aes.NewCipher(k.raw)
		if err != nil {
			return nil, err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, err
		}
		out, err := gcm.Open(nil, a.iv, data, nil)
		if err != nil {
			return nil, fmt.Errorf("decrypt: %v", err)
		}
		return rt.NewArrayBuffer(out), nil
	case "AES-CBC":
		block, err := aes.NewCipher(k.raw)
		if err != nil {
			return nil, err
		}
		if len(a.iv) != block.BlockSize() || len(data) == 0 || len(data)%block.BlockSize() != 0 {
			return nil, fmt.Errorf("decrypt: AES-CBC needs a 16-byte iv and whole blocks")
		}
		out := make([]byte, len(data))
		cipher.NewCBCDecrypter(block, a.iv).CryptBlocks(out, data)
		pad := int(out[len(out)-1])
		if pad == 0 || pad > block.BlockSize() || pad > len(out) {
			return nil, fmt.Errorf("decrypt: bad padding")
		}
		for _, b := range out[len(out)-pad:] {
			if int(b) != pad {
				return nil, fmt.Errorf("decrypt: bad padding")
			}
		}
		return rt.NewArrayBuffer(out[:len(out)-pad]), nil
	case "RSA-OAEP":
		hf := wcHashFunc(defaultHash(a.hash))
		out, err := rsa.DecryptOAEP(hf(), nil, k.rsa, data, nil)
		if err != nil {
			return nil, err
		}
		return rt.NewArrayBuffer(out), nil
	}
	return nil, fmt.Errorf("decrypt: unsupported key algorithm %q", k.algName)
}

func defaultHash(name string) string {
	if name == "" {
		return "SHA-256"
	}
	return name
}

func wcDeriveBits(a wcAlg, k *wcKey, bits int) ([]byte, error) {
	if bits <= 0 || bits%8 != 0 {
		return nil, fmt.Errorf("deriveBits: length must be a positive multiple of 8")
	}
	n := bits / 8
	alg := a.hash
	if alg == "" {
		alg = k.hash
	}
	if k.algName == "ECDH" {
		if k.ec == nil || k.ec.D == nil {
			return nil, fmt.Errorf("deriveBits: ECDH needs a private base key")
		}
		if a.peer == nil || a.peer.ec == nil {
			return nil, fmt.Errorf("deriveBits: ECDH needs algorithm.public")
		}
		priv, err := k.ec.ECDH()
		if err != nil {
			return nil, err
		}
		pub, err := a.peer.ec.PublicKey.ECDH()
		if err != nil {
			return nil, err
		}
		secret, err := priv.ECDH(pub)
		if err != nil {
			return nil, err
		}
		// WebCrypto truncates Z to the requested length.
		if n > len(secret) {
			return nil, fmt.Errorf("deriveBits: ECDH secret is only %d bytes", len(secret))
		}
		return secret[:n], nil
	}
	hf := wcHashFunc(alg)
	if hf == nil {
		return nil, fmt.Errorf("deriveBits: unsupported hash %q", alg)
	}
	switch k.algName {
	case "PBKDF2":
		return pbkdf2.Key(hf, string(k.raw), a.salt, a.iters, n)
	case "HKDF":
		return hkdf.Key(hf, k.raw, a.salt, string(a.info), n)
	}
	return nil, fmt.Errorf("deriveBits: unsupported key algorithm %q", k.algName)
}
