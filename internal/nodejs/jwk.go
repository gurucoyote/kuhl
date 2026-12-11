package nodejs

// Keys given as JWK: crypto.createPrivateKey({key: {...}, format: "jwk"}) and
// crypto.createPublicKey(...). Node reads the JSON itself; here the members are
// turned back into a Go key and handed out as PEM, so the KeyObject is built by
// the same code that builds one from a PEM file.
//
// Covered: RSA (n, e, and d, p, q, dp, dq, qi for the private half), EC on
// P-256/P-384/P-521 and OKP/Ed25519. What a browser WebCrypto exports is
// exactly that shape, so a key can travel from subtle.exportKey to createSign.

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"math/big"

	"github.com/dop251/goja"
)

// installJWK adds __jwkToPEM(jwk, wantPublic): the PEM text of a JWK object.
// Nothing about the KeyObject itself is decided here.
func installJWK(rt *goja.Runtime, exports *goja.Object) {
	exports.Set("__jwkToPEM", func(call goja.FunctionCall) goja.Value {
		obj, ok := call.Argument(0).(*goja.Object)
		if !ok {
			panic(newTypeErrorCode(rt, "The \"key\" argument must be a JWK object", "ERR_INVALID_ARG_TYPE"))
		}
		wantPublic := arg(call, 1).ToBoolean()
		der, header, err := jwkToDER(obj, wantPublic)
		if err != nil {
			panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_CRYPTO_INVALID_JWK"}))
		}
		return rt.ToValue(string(pem.EncodeToMemory(&pem.Block{Type: header, Bytes: der})))
	})
}

func jwkToDER(obj *goja.Object, wantPublic bool) ([]byte, string, error) {
	member := func(name string) []byte {
		v := obj.Get(name)
		if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
			return nil
		}
		raw, err := base64.RawURLEncoding.DecodeString(v.String())
		if err != nil {
			return nil
		}
		return raw
	}
	str := func(name string) string {
		v := obj.Get(name)
		if v == nil || goja.IsUndefined(v) {
			return ""
		}
		return v.String()
	}
	has := func(name string) bool {
		v := obj.Get(name)
		return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v)
	}

	switch kty := str("kty"); kty {
	case "RSA":
		n, e := member("n"), member("e")
		if n == nil || e == nil {
			return nil, "", errJWK("RSA needs n and e")
		}
		pub := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if wantPublic || !has("d") {
			der, err := x509.MarshalPKIXPublicKey(pub)
			return der, "PUBLIC KEY", err
		}
		priv := &rsa.PrivateKey{
			PublicKey: *pub,
			D:         new(big.Int).SetBytes(member("d")),
		}
		for _, name := range []string{"p", "q"} {
			if v := member(name); v != nil {
				priv.Primes = append(priv.Primes, new(big.Int).SetBytes(v))
			}
		}
		if len(priv.Primes) != 2 {
			return nil, "", errJWK("RSA private keys need p and q")
		}
		priv.Precompute()
		der, err := x509.MarshalPKCS8PrivateKey(priv)
		return der, "PRIVATE KEY", err
	case "EC":
		curve, ok := curves[str("crv")]
		if !ok {
			return nil, "", errJWK("unknown curve " + str("crv"))
		}
		x, y := member("x"), member("y")
		if x == nil || y == nil {
			return nil, "", errJWK("EC needs x and y")
		}
		// The uncompressed point, as JWK splits it over x and y. ecdsa parses
		// coordinates itself; touching X and Y directly is deprecated.
		point := append([]byte{4}, append(x, y...)...)
		pub, err := ecdsa.ParseUncompressedPublicKey(curve, point)
		if err != nil {
			return nil, "", errJWK(err.Error())
		}
		if wantPublic || !has("d") {
			der, err := x509.MarshalPKIXPublicKey(pub)
			return der, "PUBLIC KEY", err
		}
		priv, err := ecdsa.ParseRawPrivateKey(curve, member("d"))
		if err != nil {
			return nil, "", errJWK(err.Error())
		}
		der, err := x509.MarshalPKCS8PrivateKey(priv)
		return der, "PRIVATE KEY", err
	case "OKP":
		if !equalFold(str("crv"), "Ed25519") {
			return nil, "", errJWK("unknown curve " + str("crv"))
		}
		if wantPublic || !has("d") {
			x := member("x")
			if len(x) != ed25519.PublicKeySize {
				return nil, "", errJWK("Ed25519 x must be 32 bytes")
			}
			der, err := x509.MarshalPKIXPublicKey(ed25519.PublicKey(x))
			return der, "PUBLIC KEY", err
		}
		d := member("d")
		if len(d) != ed25519.SeedSize {
			return nil, "", errJWK("Ed25519 d must be 32 bytes")
		}
		der, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(d))
		return der, "PRIVATE KEY", err
	}
	return nil, "", errJWK("unsupported kty " + str("kty"))
}

// __jwkFromPEM(pem) answers the JWK members of a key, the way node's
// KeyObject.export({format: "jwk"}) does: RSA with n, e and - for a private key
// - d, p, q, dp, dq, qi; EC with crv, x, y and d; Ed25519 with crv, x and d (the
// seed). Base64url without padding, like WebCrypto.
func installJWKExport(rt *goja.Runtime, exports *goja.Object) {
	exports.Set("__jwkFromPEM", func(call goja.FunctionCall) goja.Value {
		key := parseKey(rt, argBytes(rt, arg(call, 0)), nil)
		obj := rt.NewObject()
		enc := base64.RawURLEncoding.EncodeToString
		setBig := func(name string, n *big.Int) { _ = obj.Set(name, enc(n.Bytes())) }
		switch k := key.(type) {
		case *rsa.PrivateKey:
			_ = obj.Set("kty", "RSA")
			setBig("n", k.N)
			setBig("e", bigIntOf(int64(k.E)))
			setBig("d", k.D)
			setBig("p", k.Primes[0])
			setBig("q", k.Primes[1])
			setBig("dp", new(big.Int).Mod(k.D, new(big.Int).Sub(k.Primes[0], bigIntOf(1))))
			setBig("dq", new(big.Int).Mod(k.D, new(big.Int).Sub(k.Primes[1], bigIntOf(1))))
			setBig("qi", new(big.Int).ModInverse(k.Primes[1], k.Primes[0]))
		case *rsa.PublicKey:
			_ = obj.Set("kty", "RSA")
			setBig("n", k.N)
			setBig("e", bigIntOf(int64(k.E)))
		case *ecdsa.PrivateKey:
			_ = obj.Set("kty", "EC")
			_ = obj.Set("crv", jwkCurveName(k.Curve))
			setECPoint(enc, obj, &k.PublicKey)
			// d is the scalar, left-padded to the curve size like node; Bytes()
			// is the modern way to read it (D is deprecated since Go 1.26).
			if raw, err := k.Bytes(); err == nil {
				size := (k.Curve.Params().BitSize + 7) / 8
				out := make([]byte, size)
				copy(out[size-len(raw):], raw)
				_ = obj.Set("d", enc(out))
			}
		case *ecdsa.PublicKey:
			_ = obj.Set("kty", "EC")
			_ = obj.Set("crv", jwkCurveName(k.Curve))
			setECPoint(enc, obj, k)
		case ed25519.PrivateKey:
			_ = obj.Set("kty", "OKP")
			_ = obj.Set("crv", "Ed25519")
			_ = obj.Set("x", enc(k.Public().(ed25519.PublicKey)))
			_ = obj.Set("d", enc(k.Seed()))
		case ed25519.PublicKey:
			_ = obj.Set("kty", "OKP")
			_ = obj.Set("crv", "Ed25519")
			_ = obj.Set("x", enc(k))
		default:
			panic(newJSError(rt, "Unsupported JWK Key Type.", map[string]any{"code": "ERR_CRYPTO_JWK_UNSUPPORTED_KEY_TYPE"}))
		}
		return obj
	})
}

func bigIntOf(v int64) *big.Int { return big.NewInt(v) }

// setECPoint writes x and y from the uncompressed encoding ecdsa hands out.
func setECPoint(enc func([]byte) string, obj *goja.Object, pub *ecdsa.PublicKey) {
	point, err := pub.Bytes() // 0x04 || x || y
	if err != nil || len(point) < 3 {
		return
	}
	half := (len(point) - 1) / 2
	_ = obj.Set("x", enc(point[1:1+half]))
	_ = obj.Set("y", enc(point[1+half:]))
}

// jwkCurveName is the name a JWK uses, not the one Go uses.
func jwkCurveName(c elliptic.Curve) string {
	switch c.Params().Name {
	case "P-256":
		return "P-256"
	case "P-384":
		return "P-384"
	case "P-521":
		return "P-521"
	}
	return c.Params().Name
}

type jwkError string

func (e jwkError) Error() string { return "JWK: " + string(e) }

func errJWK(msg string) error { return jwkError(msg) }

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}
