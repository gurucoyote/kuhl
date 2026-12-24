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
	// __keyInfo(pem, wantPublic, passphrase) feeds createPrivateKey and
	// createPublicKey; the passphrase opens an ENCRYPTED PRIVATE KEY.
	exports.Set("__keyInfo", func(call goja.FunctionCall) goja.Value {
		raw := argBytes(rt, arg(call, 0))
		key := parseKey(rt, raw, passphraseArg(call, 2))
		val := arg(call, 0)
		if bytes.Contains(raw, []byte("ENCRYPTED PRIVATE KEY")) {
			// The KeyObject keeps the key itself, not the sealed envelope: every
			// later use (sign, verify, export) would have to know the passphrase
			// again otherwise.
			val = rt.ToValue(string(encodePEM(rt, key, false)))
		}
		return buildKeyInfo(rt, key, arg(call, 1).ToBoolean(), val)
	})

	// __keyInfoDer answers the same for {key: der, format: "der", type}: a
	// private key exported as DER stays a buffer unless someone says how to
	// read it, and the type says that.
	exports.Set("__keyInfoDer", func(call goja.FunctionCall) goja.Value {
		der := argBytes(rt, arg(call, 0))
		key := parseKeyDER(rt, der, arg(call, 1).String(), passphraseArg(call, 3))
		return buildKeyInfo(rt, key, arg(call, 2).ToBoolean(), rt.ToValue(string(encodePEM(rt, key, false))))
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

	// sign(algorithm, data, key[, cb]); a null algorithm (0 here) means the
	// key's default: none for Ed25519, SHA-256 otherwise (see keyHash).
	oneShotHash := func(v goja.Value) crypto.Hash {
		if goja.IsUndefined(v) || goja.IsNull(v) {
			return 0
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
	padding    int64 // 0 when the caller named none
	saltLength int
	passphrase []byte
	p1363      bool
}

func signKeyArg(rt *goja.Runtime, exports *goja.Object, v goja.Value) signOptions {
	o := signOptions{saltLength: rsa.PSSSaltLengthAuto}
	keyVal := unwrapKey(rt, exports, v)
	if obj := argObject(rt, v); obj != nil && keyVal == v && !isBytesLike(rt, v) {
		if p := obj.Get("padding"); p != nil && !goja.IsUndefined(p) {
			o.padding = p.ToInteger()
			o.pss = o.padding == rsaPKCS1PSSPadding
		}
		if s := obj.Get("saltLength"); s != nil && !goja.IsUndefined(s) {
			switch n := int(s.ToInteger()); {
			case n == -1: // RSA_PSS_SALTLEN_DIGEST
				o.saltLength = rsa.PSSSaltLengthEqualsHash
			case n > 0:
				o.saltLength = n
			case n == 0:
				// A salt of zero bytes in node (AUTO is -2). Go's
				// PSSSaltLengthAuto is also 0 but means the largest salt, so
				// signData refuses it; verifying stays Auto, which accepts a
				// zero-length salt too.
				o.saltLength = pssSaltZero
			}
		}
		if d := obj.Get("dsaEncoding"); d != nil && !goja.IsUndefined(d) {
			switch d.String() {
			case "ieee-p1363":
				o.p1363 = true
			case "der":
			default:
				panic(newTypeErrorCode(rt, "The property 'options.dsaEncoding' is invalid. Received '"+d.String()+"'", "ERR_INVALID_ARG_VALUE"))
			}
		}
		keyVal = unwrapKey(rt, exports, obj.Get("key"))
		if pass := obj.Get("passphrase"); pass != nil && !goja.IsUndefined(pass) && !goja.IsNull(pass) {
			o.passphrase = []byte(pass.String())
		}
	}
	o.key = parseKey(rt, argBytes(rt, keyVal), o.passphrase)
	switch o.key.(type) {
	case pssPrivate, pssPublic:
		// An rsa-pss key signs PSS without being told and refuses PKCS#1 v1.5.
		if o.padding != 0 && o.padding != rsaPKCS1PSSPadding {
			panic(newJSError(rt, "error:1C8000A5:Provider routines::illegal or unsupported padding mode", map[string]any{"code": "ERR_OSSL_ILLEGAL_OR_UNSUPPORTED_PADDING_MODE"}))
		}
		o.pss = true
	}
	return o
}

// pssSaltZero marks node's saltLength 0; Go has no way to sign with it.
const pssSaltZero = -100

func (o signOptions) pssOptions(signing bool, rt *goja.Runtime) *rsa.PSSOptions {
	if o.saltLength != pssSaltZero {
		return &rsa.PSSOptions{SaltLength: o.saltLength}
	}
	if signing {
		// shortcut: Go's crypto/rsa cannot sign PSS with an empty salt; upgrade if a script needs it.
		panic(newJSError(rt, "saltLength 0 (an empty PSS salt) is not supported by kuhl", map[string]any{"code": "ERR_CRYPTO_OPERATION_FAILED"}))
	}
	return &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthAuto}
}

func signData(rt *goja.Runtime, exports *goja.Object, keyArg goja.Value, h crypto.Hash, data []byte) []byte {
	o := signKeyArg(rt, exports, keyArg)
	h = keyHash(o.key, h)
	var sig []byte
	var err error
	switch k := o.key.(type) {
	case ed25519.PrivateKey:
		if h != 0 {
			panic(ed25519Digest(rt))
		}
		return ed25519.Sign(k, data)
	case pssPrivate:
		// signKeyArg has set o.pss: a PSS key signs PSS only.
		sig, err = rsa.SignPSS(rand.Reader, k.PrivateKey, h, digest(h, data), o.pssOptions(true, rt))
	case *rsa.PrivateKey:
		d := digest(h, data)
		if o.pss {
			sig, err = rsa.SignPSS(rand.Reader, k, h, d, o.pssOptions(true, rt))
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
	h = keyHash(pub, h)
	switch k := pub.(type) {
	case ed25519.PublicKey:
		if h != 0 {
			panic(ed25519Digest(rt))
		}
		return ed25519.Verify(k, data, sig)
	case *rsa.PublicKey:
		if o.pss {
			return rsa.VerifyPSS(k, h, digest(h, data), sig, o.pssOptions(false, rt)) == nil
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

// keyHash resolves the null algorithm: Ed25519 keeps none, every other key
// gets SHA-256.
func keyHash(key any, h crypto.Hash) crypto.Hash {
	switch key.(type) {
	case ed25519.PrivateKey, ed25519.PublicKey:
		return h
	}
	if h == 0 {
		return crypto.SHA256
	}
	return h
}

// ed25519Digest is node's answer when a digest is named for an Ed25519 key:
// Ed25519 hashes internally and takes none.
func ed25519Digest(rt *goja.Runtime) *goja.Object {
	return newJSError(rt, "error:1C8000AE:Provider routines::invalid digest", map[string]any{"code": "ERR_OSSL_INVALID_DIGEST"})
}

func digest(h crypto.Hash, data []byte) []byte {
	w := h.New()
	w.Write(data)
	return w.Sum(nil)
}

// passphraseArg reads an optional passphrase argument.
func passphraseArg(call goja.FunctionCall, i int) []byte {
	v := call.Argument(i)
	if goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	return []byte(v.String())
}

// buildKeyInfo turns a parsed key into the {type, pem, asymmetricKeyType,
// details} object the KeyObject machinery reads. rawPEM is what a KeyObject
// keeps; for a public view of a private key it is rebuilt as PUBLIC KEY.
func buildKeyInfo(rt *goja.Runtime, key any, wantPublic bool, rawPEM goja.Value) *goja.Object {
	pub, isPrivate := publicOf(key)
	if !wantPublic && !isPrivate {
		panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
	}
	info := rt.NewObject()
	raw := rawPEM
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
}

// encDer tells an encrypted PKCS#8 DER from a plain one: both are a SEQUENCE,
// only the encryption one begins with PBES2.
func encDer(der []byte) bool {
	var info encryptedPrivateKeyInfo
	if _, err := asn1.Unmarshal(der, &info); err != nil {
		return false
	}
	return info.Algorithm.Algorithm.Equal(oidPBES2) || info.Algorithm.Algorithm.Equal(oidScrypt)
}

// parseKeyDER reads DER bytes whose kind the caller named.
func parseKeyDER(rt *goja.Runtime, der []byte, typ string, passphrase []byte) any {
	var key any
	var err error
	switch typ {
	case "pkcs8":
		if len(passphrase) > 0 {
			key, err = decryptPKCS8(der, passphrase)
		} else if encDer(der) {
			panic(newJSError(rt, "error:07880109:common libcrypto routines::interrupted or cancelled",
				map[string]any{"code": "ERR_OSSL_CRYPTO_INTERRUPTED_OR_CANCELLED"}))
		} else {
			key, err = x509.ParsePKCS8PrivateKey(der)
		}
	case "sec1":
		key, err = x509.ParseECPrivateKey(der)
	case "pkcs1":
		if key, err = x509.ParsePKCS1PrivateKey(der); err != nil {
			key, err = x509.ParsePKCS1PublicKey(der)
		}
	case "spki":
		key, err = x509.ParsePKIXPublicKey(der)
	default:
		err = nodeError("The property 'options.type' is invalid. Received '" + typ + "'")
	}
	if err == errBadPassphrase {
		panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_OSSL_BAD_DECRYPT"}))
	}
	if err != nil {
		panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
	}
	return key
}

// parseKey reads the first PEM block: a private key (PKCS#1, SEC 1, PKCS#8),
// a public key (PKIX, PKCS#1) or a certificate, whose public key is used.
func parseKey(rt *goja.Runtime, b []byte, passphrase []byte) any {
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
	case "ENCRYPTED PRIVATE KEY":
		if len(passphrase) == 0 {
			// OpenSSL reports a cancelled prompt here, and node passes that on.
			panic(newJSError(rt, "error:07880109:common libcrypto routines::interrupted or cancelled",
				map[string]any{"code": "ERR_OSSL_CRYPTO_INTERRUPTED_OR_CANCELLED"}))
		}
		key, err = decryptPKCS8(block.Bytes, passphrase)
		if err == errBadPassphrase {
			panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_OSSL_BAD_DECRYPT"}))
		}
		if err != nil {
			panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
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
		panic(newJSError(rt, "error:1E08010C:DECODER routines::unsupported ("+block.Type+")", map[string]any{"code": "ERR_OSSL_UNSUPPORTED"}))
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
