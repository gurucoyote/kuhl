package nodejs

import (
	"bytes"
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
)

// installSign adds createSign/createVerify and the one-shot crypto.sign and
// crypto.verify for RSA (PKCS#1 v1.5 and PSS), ECDSA (DER or IEEE P1363) and
// Ed25519 keys, given as PEM or KeyObject. jsonwebtoken goes through jwa,
// which signs RS256 and ES256 exactly this way.
func installSign(rt *goja.Runtime, exports *goja.Object) {
	// __keyInfo(pem, wantPublic) feeds createPrivateKey/createPublicKey.
	exports.Set("__keyInfo", func(call goja.FunctionCall) goja.Value {
		key := parseKey(rt, argBytes(rt, arg(call, 0)))
		wantPublic := arg(call, 1).ToBoolean()
		pub, isPrivate := publicOf(key)
		if !wantPublic && !isPrivate {
			panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
		}
		info := rt.NewObject()
		raw := arg(call, 0)
		typ := "private"
		if wantPublic {
			typ = "public"
			if isPrivate {
				der, err := x509.MarshalPKIXPublicKey(pub)
				if err != nil {
					panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
				}
				raw = rt.ToValue(string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
			}
		}
		details := rt.NewObject()
		_, pssPriv := key.(pssPrivate)
		_, pssPub := key.(pssPublic)
		isPSS := pssPriv || pssPub
		switch k := pub.(type) {
		case *rsa.PublicKey:
			if isPSS {
				_ = info.Set("asymmetricKeyType", "rsa-pss")
			} else {
				_ = info.Set("asymmetricKeyType", "rsa")
			}
			// publicExponent is a BigInt in node, not a Number: a script that
			// compares it with === needs the type as well.
			_ = details.Set("modulusLength", k.N.BitLen())
			_ = details.Set("publicExponent", rt.ToValue(new(big.Int).SetInt64(int64(k.E))))
		case *ecdsa.PublicKey:
			_ = info.Set("asymmetricKeyType", "ec")
			_ = details.Set("namedCurve", map[string]string{"P-256": "prime256v1", "P-384": "secp384r1", "P-521": "secp521r1"}[k.Curve.Params().Name])
		case ed25519.PublicKey:
			_ = info.Set("asymmetricKeyType", "ed25519")
		case *ecdh.PublicKey:
			// Only X25519 is generated; a P-256 ECDH key would be "ec" in node.
			_ = info.Set("asymmetricKeyType", "x25519")
		}
		_ = info.Set("type", typ)
		_ = info.Set("details", details)
		_ = info.Set("pem", raw)
		return info
	})

	newSigner := func(call goja.FunctionCall, verify bool) goja.Value {
		alg := arg(call, 0).String()
		h := signHash(rt, alg)
		var data bytes.Buffer
		o := rt.NewObject()
		_ = o.Set("update", func(c goja.FunctionCall) goja.Value {
			v := arg(c, 0)
			if goja.IsString(v) && isEncoding(rt, arg(c, 1)) {
				v = callMethod(rt, rt.Get("Buffer"), "from", v, arg(c, 1))
			}
			data.Write(argBytes(rt, v))
			return o
		})
		if verify {
			_ = o.Set("verify", func(c goja.FunctionCall) goja.Value {
				sig := arg(c, 1)
				if goja.IsString(sig) && isEncoding(rt, arg(c, 2)) {
					sig = callMethod(rt, rt.Get("Buffer"), "from", sig, arg(c, 2))
				}
				return rt.ToValue(verifyData(rt, exports, arg(c, 0), h, data.Bytes(), argBytes(rt, sig)))
			})
		} else {
			_ = o.Set("sign", func(c goja.FunctionCall) goja.Value {
				sig := buffer.WrapBytes(rt, signData(rt, exports, arg(c, 0), h, data.Bytes()))
				if enc := arg(c, 1); isEncoding(rt, enc) {
					return callMethod(rt, sig, "toString", enc)
				}
				return sig
			})
		}
		return o
	}
	exports.Set("createSign", func(call goja.FunctionCall) goja.Value { return newSigner(call, false) })
	exports.Set("createVerify", func(call goja.FunctionCall) goja.Value { return newSigner(call, true) })

	// sign(algorithm, data, key[, cb]); a null algorithm means the key's
	// default: none for Ed25519, SHA-256 otherwise.
	oneShotHash := func(v goja.Value) crypto.Hash {
		if goja.IsUndefined(v) || goja.IsNull(v) {
			return crypto.SHA256
		}
		return signHash(rt, v.String())
	}
	exports.Set("sign", func(call goja.FunctionCall) goja.Value {
		sig := buffer.WrapBytes(rt, signData(rt, exports, arg(call, 2), oneShotHash(arg(call, 0)), argBytes(rt, arg(call, 1))))
		if cb := arg(call, 3); !goja.IsUndefined(cb) {
			nextTick(rt, cb, goja.Null(), sig)
			return goja.Undefined()
		}
		return sig
	})
	exports.Set("verify", func(call goja.FunctionCall) goja.Value {
		ok := rt.ToValue(verifyData(rt, exports, arg(call, 2), oneShotHash(arg(call, 0)), argBytes(rt, arg(call, 1)), argBytes(rt, arg(call, 3))))
		if cb := arg(call, 4); !goja.IsUndefined(cb) {
			nextTick(rt, cb, goja.Null(), ok)
			return goja.Undefined()
		}
		return ok
	})
}

// signHash maps Node's digest names to a crypto.Hash. OpenSSL reads
// "RSA-SHA256" as plain SHA-256 whatever the key, and jwa relies on that for
// ES256 too, so the prefix is dropped.
func signHash(rt *goja.Runtime, alg string) crypto.Hash {
	name := strings.ToLower(alg)
	name = strings.TrimPrefix(name, "rsa-")
	name = strings.TrimPrefix(name, "ecdsa-with-")
	h, ok := map[string]crypto.Hash{
		"md5": crypto.MD5, "sha1": crypto.SHA1, "sha224": crypto.SHA224, "sha256": crypto.SHA256,
		"sha384": crypto.SHA384, "sha512": crypto.SHA512,
		"sha3-256": crypto.SHA3_256, "sha3-384": crypto.SHA3_384, "sha3-512": crypto.SHA3_512,
	}[name]
	if !ok || !h.Available() {
		panic(invalidDigest(rt, alg))
	}
	return h
}

// signOptions reads a key argument: PEM string or Buffer, a KeyObject, or
// {key, padding, saltLength, dsaEncoding} around one of those.
type signOptions struct {
	key        any
	pss        bool
	saltLength int
	p1363      bool
}

func signKeyArg(rt *goja.Runtime, exports *goja.Object, v goja.Value) signOptions {
	o := signOptions{saltLength: rsa.PSSSaltLengthAuto}
	keyVal := unwrapKey(rt, exports, v)
	if obj := argObject(rt, v); obj != nil && keyVal == v && !isBytesLike(rt, v) {
		if p := obj.Get("padding"); p != nil && !goja.IsUndefined(p) {
			o.pss = p.ToInteger() == rsaPKCS1PSSPadding
		}
		if s := obj.Get("saltLength"); s != nil && !goja.IsUndefined(s) {
			switch n := int(s.ToInteger()); {
			case n == -1: // RSA_PSS_SALTLEN_DIGEST
				o.saltLength = rsa.PSSSaltLengthEqualsHash
			case n > 0:
				o.saltLength = n
			case n == 0:
				// Node calls 0 RSA_PSS_SALTLEN_AUTO: the largest salt when
				// signing, any salt when verifying. That is exactly Go's
				// PSSSaltLengthAuto, the default here.
				o.saltLength = rsa.PSSSaltLengthAuto
			}
		}
		if d := obj.Get("dsaEncoding"); d != nil && !goja.IsUndefined(d) {
			o.p1363 = d.String() == "ieee-p1363"
		}
		keyVal = unwrapKey(rt, exports, obj.Get("key"))
	}
	o.key = parseKey(rt, argBytes(rt, keyVal))
	return o
}

func signData(rt *goja.Runtime, exports *goja.Object, keyArg goja.Value, h crypto.Hash, data []byte) []byte {
	o := signKeyArg(rt, exports, keyArg)
	var sig []byte
	var err error
	switch k := o.key.(type) {
	case ed25519.PrivateKey:
		return ed25519.Sign(k, data)
	case pssPrivate:
		// node signs with a PSS key under either padding, so this is the same
		// branch as an ordinary RSA key.
		d := digest(h, data)
		if o.pss {
			sig, err = rsa.SignPSS(rand.Reader, k.PrivateKey, h, d, &rsa.PSSOptions{SaltLength: o.saltLength})
		} else {
			sig, err = rsa.SignPKCS1v15(nil, k.PrivateKey, h, d)
		}
	case *rsa.PrivateKey:
		d := digest(h, data)
		if o.pss {
			sig, err = rsa.SignPSS(rand.Reader, k, h, d, &rsa.PSSOptions{SaltLength: o.saltLength})
		} else {
			sig, err = rsa.SignPKCS1v15(nil, k, h, d)
		}
	case *ecdsa.PrivateKey:
		d := digest(h, data)
		if o.p1363 {
			var r, s *big.Int
			if r, s, err = ecdsa.Sign(rand.Reader, k, d); err == nil {
				size := (k.Curve.Params().BitSize + 7) / 8
				sig = append(r.FillBytes(make([]byte, size)), s.FillBytes(make([]byte, size))...)
			}
		} else {
			sig, err = ecdsa.SignASN1(rand.Reader, k, d)
		}
	default:
		panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported (a private key is required)", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
	}
	if err != nil {
		panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
	}
	return sig
}

// verifyData answers false for a signature that does not match, as Node does;
// only an unusable key throws.
func verifyData(rt *goja.Runtime, exports *goja.Object, keyArg goja.Value, h crypto.Hash, data, sig []byte) bool {
	o := signKeyArg(rt, exports, keyArg)
	pub, _ := publicOf(o.key)
	switch k := pub.(type) {
	case ed25519.PublicKey:
		return ed25519.Verify(k, data, sig)
	case *rsa.PublicKey:
		if o.pss {
			return rsa.VerifyPSS(k, h, digest(h, data), sig, &rsa.PSSOptions{SaltLength: o.saltLength}) == nil
		}
		return rsa.VerifyPKCS1v15(k, h, digest(h, data), sig) == nil
	case *ecdsa.PublicKey:
		if o.p1363 {
			size := (k.Curve.Params().BitSize + 7) / 8
			if len(sig) != 2*size {
				return false
			}
			return ecdsa.Verify(k, digest(h, data), new(big.Int).SetBytes(sig[:size]), new(big.Int).SetBytes(sig[size:]))
		}
		return ecdsa.VerifyASN1(k, digest(h, data), sig)
	}
	panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
}

func digest(h crypto.Hash, data []byte) []byte {
	w := h.New()
	w.Write(data)
	return w.Sum(nil)
}

// parseKey reads the first PEM block: a private key (PKCS#1, SEC 1, PKCS#8),
// a public key (PKIX, PKCS#1) or a certificate, whose public key is used.
func parseKey(rt *goja.Runtime, b []byte) any {
	block, _ := pem.Decode(b)
	if block == nil {
		panic(newJSError(rt, "error:0909006C:PEM routines:get_name:no start line", map[string]any{"code": "ERR_OSSL_PEM_NO_START_LINE"}))
	}
	var key any
	var err error
	switch block.Type {
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(block.Bytes)
	case "PRIVATE KEY":
		// A key generated for RSA-PSS (id-RSASSA-PSS) is a PKCS#8 wrapper Go
		// does not know; inside sits an ordinary PKCS#1 RSA key.
		if key, err = x509.ParsePKCS8PrivateKey(block.Bytes); err != nil {
			if k, perr := parsePSSPrivate(block.Bytes); perr == nil {
				key, err = pssPrivate{k}, nil
			}
		}
	case "PUBLIC KEY":
		if key, err = x509.ParsePKIXPublicKey(block.Bytes); err != nil {
			if k, perr := parsePSSPublic(block.Bytes); perr == nil {
				key, err = pssPublic{k}, nil
			}
		}
	case "RSA PUBLIC KEY":
		key, err = x509.ParsePKCS1PublicKey(block.Bytes)
	case "CERTIFICATE":
		var c *x509.Certificate
		if c, err = x509.ParseCertificate(block.Bytes); err == nil {
			key = c.PublicKey
		}
	default:
		err = x509.ErrUnsupportedAlgorithm
	}
	if pub, _ := publicOf(key); err != nil || pub == nil {
		panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported ("+block.Type+"; RSA, EC and Ed25519 keys without passphrase)", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
	}
	return key
}

// pssPrivate and pssPublic are RSA keys that were generated for PSS: same key
// material, different asymmetricKeyType in node, and node refuses PKCS#1 v1.5
// padding with them.
type pssPrivate struct{ *rsa.PrivateKey }
type pssPublic struct{ *rsa.PublicKey }

var oidRSASSAPSS = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 10}

func parsePSSPrivate(der []byte) (*rsa.PrivateKey, error) {
	var pki struct {
		Version   int
		Algorithm struct {
			OID    asn1.ObjectIdentifier
			Params asn1.RawValue `asn1:"optional"`
		}
		PrivateKey []byte
	}
	if _, err := asn1.Unmarshal(der, &pki); err != nil {
		return nil, err
	}
	if !pki.Algorithm.OID.Equal(oidRSASSAPSS) {
		return nil, x509.ErrUnsupportedAlgorithm
	}
	return x509.ParsePKCS1PrivateKey(pki.PrivateKey)
}

func parsePSSPublic(der []byte) (*rsa.PublicKey, error) {
	var spki struct {
		Algorithm struct {
			OID    asn1.ObjectIdentifier
			Params asn1.RawValue `asn1:"optional"`
		}
		PublicKey asn1.BitString
	}
	if _, err := asn1.Unmarshal(der, &spki); err != nil {
		return nil, err
	}
	if !spki.Algorithm.OID.Equal(oidRSASSAPSS) {
		return nil, x509.ErrUnsupportedAlgorithm
	}
	return x509.ParsePKCS1PublicKey(spki.PublicKey.Bytes)
}

// publicOf returns the public half of a parsed key and whether key was private;
// nil for key types kuhl cannot sign with.
func publicOf(key any) (any, bool) {
	switch k := key.(type) {
	case *rsa.PrivateKey:
		return &k.PublicKey, true
	case *ecdsa.PrivateKey:
		return &k.PublicKey, true
	case ed25519.PrivateKey:
		return k.Public(), true
	case *rsa.PublicKey, *ecdsa.PublicKey, ed25519.PublicKey:
		return k, false
	case pssPrivate:
		// The public half is an ordinary RSA key: only the type name differs.
		return &k.PublicKey, true
	case pssPublic:
		return k.PublicKey, false
	case *ecdh.PrivateKey:
		return k.PublicKey(), true
	case *ecdh.PublicKey:
		return k, false
	}
	return nil, false
}
