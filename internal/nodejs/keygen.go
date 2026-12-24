package nodejs

// crypto.generateKeyPair(Sync) and crypto.generateKey(Sync).
//
// Node builds these on OpenSSL; what a script sees is a pair of KeyObjects (or
// the bytes/strings it asked for through privateKeyEncoding/publicKeyEncoding)
// and, for generateKey, one secret KeyObject. kuhl generates the keys in Go and
// hands them through the same KeyObject machinery createPrivateKey uses, so a
// generated key and a read key behave the same.
//
// The async forms generate off the loop, the way node uses its thread pool: an
// RSA 4096 takes a while, and a script that serves meanwhile should keep
// serving.
//
// An encrypted private key (cipher + passphrase in privateKeyEncoding) is
// written by pbes2.go: PBES2 with the parameters node uses. node asks for both
// options, takes aes-128/192/256-cbc and des-ede3-cbc, and ignores them for
// pkcs1 and sec1 (measured); kuhl does the same.

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/pem"
	"fmt"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
)

// keySpec is what the options object said about the key to generate.
type keySpec struct {
	kind  string // rsa, ec, ed25519, x25519
	bits  int
	exp   int
	curve elliptic.Curve
}

// keyEncoding is one privateKeyEncoding/publicKeyEncoding object.
type keyEncoding struct {
	typ        string
	format     string
	cipher     string
	passphrase string
	// where names the option in the refusal, as node does: node points at
	// options.privateKeyEncoding.passphrase for a generated key and at
	// options.passphrase for KeyObject.export.
	where string
}

type generatedPair struct{ priv, pub any }

// installKeyExport backs KeyObject.export(options): the type and format the
// caller asks for, and - for a PKCS#8 private key - the cipher and passphrase.
// node insists on options and on type and format inside it, and it does not
// accept every type for every key, so the checks live here where the coded
// errors are built.
func installKeyExport(rt *goja.Runtime, exports *goja.Object) {
	exports.Set("__exportKey", func(call goja.FunctionCall) goja.Value {
		raw := argBytes(rt, arg(call, 0))
		str := func(i int) string {
			v := call.Argument(i)
			if goja.IsUndefined(v) || goja.IsNull(v) {
				return ""
			}
			return v.String()
		}
		typ, format, cipher, passphrase := str(1), str(2), str(3), str(4)
		public := arg(call, 5).ToBoolean()
		if format == "" {
			panic(newJSError(rt, "The property 'options.format' is invalid. Received undefined",
				map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
		}
		if format != "pem" && format != "der" {
			panic(newJSError(rt, "The property 'options.format' is invalid. Received '"+format+"'",
				map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
		}
		if typ == "" {
			panic(newJSError(rt, "The property 'options.type' is invalid. Received undefined",
				map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
		}
		allowed := []string{"pkcs8", "pkcs1", "sec1"}
		if public {
			allowed = []string{"spki", "pkcs1"}
		}
		found := false
		for _, a := range allowed {
			if a == typ {
				found = true
			}
		}
		if !found {
			panic(newJSError(rt, "The property 'options.type' is invalid. Received '"+typ+"'",
				map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
		}
		key := parseKey(rt, raw, nil)
		return encodeKey(rt, key, &keyEncoding{typ: typ, format: format, cipher: cipher, passphrase: passphrase}, public)
	})

	// __secretExport answers a secret KeyObject's export: the bytes for
	// 'buffer', the octet JWK for 'jwk', otherwise node's refusal.
	exports.Set("__secretExport", func(call goja.FunctionCall) goja.Value {
		raw := argBytes(rt, arg(call, 0))
		format := ""
		if v := call.Argument(1); !goja.IsUndefined(v) && !goja.IsNull(v) {
			format = v.String()
		}
		switch format {
		case "buffer":
			return buffer.WrapBytes(rt, raw)
		case "jwk":
			obj := rt.NewObject()
			_ = obj.Set("kty", "oct")
			_ = obj.Set("k", base64.RawURLEncoding.EncodeToString(raw))
			return obj
		}
		panic(newJSError(rt, "The property 'options.format' must be one of: undefined, 'buffer', 'jwk'. Received '"+format+"'",
			map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
	})
}

func installKeyGen(rt *goja.Runtime, exports *goja.Object) {
	exports.Set("generateKeyPairSync", func(call goja.FunctionCall) goja.Value {
		spec, privEnc, pubEnc, _ := pairArgs(rt, call, false)
		pair, err := generatePair(spec)
		if err != nil {
			panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_CRYPTO_OPERATION_FAILED"}))
		}
		return pairValue(rt, exports, pair, privEnc, pubEnc)
	})

	exports.Set("generateKeyPair", func(call goja.FunctionCall) goja.Value {
		spec, privEnc, pubEnc, raw := pairArgs(rt, call, true)
		cb := callbackArg(rt, raw)
		checkEncoding(rt, privEnc, false)
		checkEncoding(rt, pubEnc, true)
		runOffLoop(rt, cb, func() any {
			pair, err := generatePair(spec)
			if err != nil {
				return err
			}
			return pair
		}, func(res any) []goja.Value {
			if err, ok := res.(error); ok {
				return []goja.Value{newJSError(rt, err.Error(), map[string]any{"code": "ERR_CRYPTO_OPERATION_FAILED"})}
			}
			out := pairValue(rt, exports, res.(generatedPair), privEnc, pubEnc)
			// node hands the callback (err, publicKey, privateKey).
			return []goja.Value{goja.Null(), out.Get("publicKey"), out.Get("privateKey")}
		})
		return goja.Undefined()
	})

	exports.Set("generateKeySync", func(call goja.FunctionCall) goja.Value {
		raw := keyBytes(rt, call)
		makeSecret, ok := goja.AssertFunction(exports.Get("__makeSecretKey"))
		if !ok {
			panic(rt.NewTypeError("__makeSecretKey is missing"))
		}
		v, err := makeSecret(exports, buffer.WrapBytes(rt, raw))
		if err != nil {
			panic(err)
		}
		return v
	})

	exports.Set("generateKey", func(call goja.FunctionCall) goja.Value {
		raw := keyBytes(rt, call)
		cb := callbackArg(rt, call.Argument(2))
		makeSecret, ok := goja.AssertFunction(exports.Get("__makeSecretKey"))
		if !ok {
			panic(rt.NewTypeError("__makeSecretKey is missing"))
		}
		nextTick(rt, cb, goja.Null(), mustCall(rt, makeSecret, exports, buffer.WrapBytes(rt, raw)))
		return goja.Undefined()
	})
}

// pairArgs reads (type, options) and answers the key spec plus the requested
// encodings. Everything that can be wrong is wrong here, on the loop, so the
// async form throws for a bad argument as node does instead of failing later in
// a callback.
func pairArgs(rt *goja.Runtime, call goja.FunctionCall, allowCallback bool) (keySpec, *keyEncoding, *keyEncoding, goja.Value) {
	typ := arg(call, 0).String()
	second := call.Argument(1)
	cb := goja.Undefined()
	opts := (*goja.Object)(nil)
	if isFunction(second) && allowCallback {
		// generateKeyPair("ed25519", cb): the options of these types are empty.
		cb = second
		opts = rt.NewObject()
	} else if (typ == "ed25519" || typ == "x25519") && (goja.IsUndefined(second) || goja.IsNull(second)) {
		opts = rt.NewObject()
		if allowCallback {
			cb = call.Argument(2)
		}
	} else {
		opts = optionsArg(rt, second)
		if allowCallback {
			cb = call.Argument(2)
		}
	}
	spec := keySpec{kind: typ, exp: 65537}
	switch typ {
	case "rsa":
		spec.bits = int(numberProp(rt, opts, "modulusLength"))
		if v := opts.Get("publicExponent"); v != nil && !goja.IsUndefined(v) {
			spec.exp = int(v.ToInteger())
			if spec.exp != 65537 {
				// Go's rsa.GenerateKey always uses 65537 and has no hook for
				// another exponent; a hand-written keygen would be worse than
				// saying so.
				panic(newJSError(rt, "publicExponent other than 65537 is not supported in kuhl", map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
			}
		}
	case "ec":
		curve := stringProp(rt, opts, "namedCurve")
		c, ok := curves[curve]
		if !ok {
			panic(newJSError(rt, "Invalid EC curve name: "+curve, map[string]any{"code": "ERR_CRYPTO_INVALID_CURVE"}))
		}
		spec.curve = c
	case "rsa-pss":
		spec.bits = int(numberProp(rt, opts, "modulusLength"))
		if v := opts.Get("publicExponent"); v != nil && !goja.IsUndefined(v) && int(v.ToInteger()) != 65537 {
			panic(newJSError(rt, "publicExponent other than 65537 is not supported in kuhl", map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
		}
	case "ed25519", "x25519":
	default:
		panic(newJSError(rt, "The argument 'type' must be a supported key type. Received '"+typ+"'", map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
	}
	return spec, encodingArg(rt, opts.Get("privateKeyEncoding"), false, typ), encodingArg(rt, opts.Get("publicKeyEncoding"), true, typ), cb
}

func isFunction(v goja.Value) bool {
	_, ok := goja.AssertFunction(v)
	return ok
}

var curves = map[string]elliptic.Curve{
	"prime256v1": elliptic.P256(), "P-256": elliptic.P256(), "secp256r1": elliptic.P256(),
	"secp384r1": elliptic.P384(), "P-384": elliptic.P384(),
	"secp521r1": elliptic.P521(), "P-521": elliptic.P521(),
}

// optionsArg requires an object, like node: generateKeyPairSync("rsa") without
// options is a TypeError there, not a default 2048 key.
func optionsArg(rt *goja.Runtime, v goja.Value) *goja.Object {
	obj, ok := v.(*goja.Object)
	if !ok || goja.IsNull(v) || goja.IsUndefined(v) {
		got := "undefined"
		if goja.IsNull(v) {
			got = "null"
		}
		panic(newTypeErrorCode(rt, "The \"options\" argument must be of type object. Received "+got, "ERR_INVALID_ARG_TYPE"))
	}
	return obj
}

func numberProp(rt *goja.Runtime, obj *goja.Object, name string) int64 {
	v := obj.Get(name)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		panic(newTypeErrorCode(rt, "The \"options."+name+"\" property must be of type number. Received undefined", "ERR_INVALID_ARG_TYPE"))
	}
	return v.ToInteger()
}

func stringProp(rt *goja.Runtime, obj *goja.Object, name string) string {
	v := obj.Get(name)
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		panic(newTypeErrorCode(rt, "The \"options."+name+"\" property must be of type string. Received undefined", "ERR_INVALID_ARG_TYPE"))
	}
	return v.String()
}

// encodingArg: an absent encoding asks for a KeyObject.
func encodingArg(rt *goja.Runtime, v goja.Value, public bool, kind string) *keyEncoding {
	obj, ok := v.(*goja.Object)
	if !ok || goja.IsNull(v) || goja.IsUndefined(v) {
		return nil
	}
	name := "privateKeyEncoding"
	if public {
		name = "publicKeyEncoding"
	}
	e := &keyEncoding{format: "pem", where: "options." + name}
	e.typ = "pkcs8"
	if public {
		e.typ = "spki"
	}
	if t := obj.Get("type"); t != nil && !goja.IsUndefined(t) {
		e.typ = t.String()
	}
	if f := obj.Get("format"); f != nil && !goja.IsUndefined(f) {
		e.format = f.String()
	}
	if c := obj.Get("cipher"); c != nil && !goja.IsUndefined(c) {
		e.cipher = c.String()
	}
	if p := obj.Get("passphrase"); p != nil && !goja.IsUndefined(p) {
		e.passphrase = p.String()
	}
	// node refuses one half without the other, and only these two ciphers are
	// checked when the key is written (encodeKey), as node does.
	compatible := map[string][]string{
		"rsa":     {"pkcs8", "pkcs1", "spki"},
		"rsa-pss": {"pkcs8", "spki"},
		"ec":      {"pkcs8", "sec1", "spki"},
		"ed25519": {"pkcs8", "spki"},
		"x25519":  {"pkcs8", "spki"},
	}
	if !hasEncoding(compatible[kind], e.typ) {
		panic(newJSError(rt, "The selected key encoding "+e.typ+" can only be used for "+ownerOf(e.typ)+" keys.",
			map[string]any{"code": "ERR_CRYPTO_INCOMPATIBLE_KEY_OPTIONS"}))
	}
	return e
}

func hasEncoding(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func ownerOf(encoding string) string {
	switch encoding {
	case "pkcs1":
		return "RSA"
	case "sec1":
		return "EC"
	}
	return "matching"
}

func generatePair(spec keySpec) (generatedPair, error) {
	switch spec.kind {
	case "rsa":
		// Go 1.24+ refuses moduli under 1024 bits ("insecure"); node would make
		// a 512-bit key. The refusal surfaces as ERR_CRYPTO_OPERATION_FAILED.
		k, err := rsa.GenerateKey(rand.Reader, spec.bits)
		if err != nil {
			return generatedPair{}, err
		}
		return generatedPair{k, &k.PublicKey}, nil
	case "ec":
		k, err := ecdsa.GenerateKey(spec.curve, rand.Reader)
		if err != nil {
			return generatedPair{}, err
		}
		return generatedPair{k, &k.PublicKey}, nil
	case "rsa-pss":
		k, err := rsa.GenerateKey(rand.Reader, spec.bits)
		if err != nil {
			return generatedPair{}, err
		}
		return generatedPair{pssPrivate{k}, pssPublic{&k.PublicKey}}, nil
	case "ed25519":
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return generatedPair{}, err
		}
		return generatedPair{priv, pub}, nil
	case "x25519":
		k, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return generatedPair{}, err
		}
		return generatedPair{k, k.PublicKey()}, nil
	}
	return generatedPair{}, fmt.Errorf("unsupported key type %q", spec.kind)
}

// pairValue builds {publicKey, privateKey}: the encoding the caller asked for,
// or KeyObjects through the same path createPrivateKey takes.
func pairValue(rt *goja.Runtime, exports *goja.Object, pair generatedPair, privEnc, pubEnc *keyEncoding) *goja.Object {
	keyFromPem, ok := goja.AssertFunction(exports.Get("__keyFromPem"))
	if !ok {
		panic(rt.NewTypeError("__keyFromPem is missing"))
	}
	out := rt.NewObject()
	wrap := func(key any, enc *keyEncoding, public bool) goja.Value {
		if enc != nil {
			return encodeKey(rt, key, enc, public)
		}
		return mustCall(rt, keyFromPem, exports, rt.ToValue(string(encodePEM(rt, key, public))), rt.ToValue(public))
	}
	_ = out.Set("publicKey", wrap(pair.pub, pubEnc, true))
	_ = out.Set("privateKey", wrap(pair.priv, privEnc, false))
	return out
}

// checkEncoding refuses what node refuses before it touches a key: cipher
// and passphrase protect a PKCS#8 private key; node asks for both and silently
// ignores them for pkcs1/sec1, which stays plain (measured). generateKeyPair
// calls it on the loop before the work goes off it, so a bad option throws
// synchronously as in node instead of panicking inside the callback.
func checkEncoding(rt *goja.Runtime, enc *keyEncoding, public bool) {
	if enc == nil || (enc.cipher == "" && enc.passphrase == "") {
		return
	}
	where := enc.where
	if where == "" {
		where = "options"
	}
	if enc.cipher == "" {
		panic(newJSError(rt, "The property '"+where+".cipher' is invalid. Received undefined",
			map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
	}
	if enc.passphrase == "" {
		panic(newJSError(rt, "The property '"+where+".passphrase' is invalid. Received undefined",
			map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
	}
	if !public && (enc.typ == "pkcs8" || enc.typ == "") {
		if _, ok := pbeCipherByName(enc.cipher); !ok {
			panic(newJSError(rt, "Unknown cipher", map[string]any{"code": "ERR_CRYPTO_UNKNOWN_CIPHER"}))
		}
	}
}

// encodeKey answers the bytes or text the encoding asked for.
func encodeKey(rt *goja.Runtime, key any, enc *keyEncoding, public bool) goja.Value {
	der, err := encodeDER(key, enc.typ, public)
	if err != nil {
		panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_CRYPTO_INCOMPATIBLE_KEY_OPTIONS"}))
	}
	checkEncoding(rt, enc, public)
	encrypted := false
	if enc.cipher != "" || enc.passphrase != "" {
		if !public && (enc.typ == "pkcs8" || enc.typ == "") {
			if der, err = encryptPKCS8(der, enc.cipher, enc.passphrase); err != nil {
				panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_CRYPTO_OPERATION_FAILED"}))
			}
			encrypted = true
		}
	}
	if enc.format == "der" {
		return buffer.WrapBytes(rt, der)
	}
	header := "PRIVATE KEY"
	if encrypted {
		header = "ENCRYPTED PRIVATE KEY"
	}
	if public {
		header = "PUBLIC KEY"
	}
	switch enc.typ {
	case "pkcs1":
		if public {
			header = "RSA PUBLIC KEY"
		} else {
			header = "RSA PRIVATE KEY"
		}
	case "sec1":
		header = "EC PRIVATE KEY"
	}
	return rt.ToValue(string(pem.EncodeToMemory(&pem.Block{Type: header, Bytes: der})))
}

// marshalPSSPKCS8 wraps a PKCS#1 private key in PKCS#8 under id-RSASSA-PSS. The
// parameter sequence is left empty: every field of RSASSA-PSS-params is
// optional and the defaults apply, which is what node writes for a key without
// explicit hash options.
func marshalPSSPKCS8(inner []byte) ([]byte, error) {
	params, err := pssParams()
	if err != nil {
		return nil, err
	}
	return asn1.Marshal(struct {
		Version    int
		Algorithm  pkix.AlgorithmIdentifier
		PrivateKey []byte
	}{0, pkix.AlgorithmIdentifier{Algorithm: oidRSASSAPSS, Parameters: params}, inner})
}

// pssParams writes RSASSA-PSS-params explicitly with the defaults (SHA-1, MGF1
// with SHA-1, salt 20, trailer 1) instead of leaving the sequence empty: an
// empty parameter sequence looks legal - every field has a default - but
// OpenSSL refuses to read it, so node could not open a key kuhl wrote.
func pssParams() (asn1.RawValue, error) {
	sha1 := pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{1, 3, 14, 3, 2, 26}}
	sha1DER, err := asn1.Marshal(sha1)
	if err != nil {
		return asn1.RawValue{}, err
	}
	mgf1 := pkix.AlgorithmIdentifier{
		Algorithm:  asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 8},
		Parameters: asn1.RawValue{FullBytes: sha1DER},
	}
	der, err := asn1.Marshal(struct {
		Hash    pkix.AlgorithmIdentifier `asn1:"explicit,tag:0"`
		MaskGen pkix.AlgorithmIdentifier `asn1:"explicit,tag:1"`
		SaltLen int                      `asn1:"explicit,tag:2"`
		Trailer int                      `asn1:"explicit,tag:3"`
	}{sha1, mgf1, 20, 1})
	if err != nil {
		return asn1.RawValue{}, err
	}
	return asn1.RawValue{FullBytes: der}, nil
}

func marshalPSSSPKI(inner []byte) ([]byte, error) {
	params, err := pssParams()
	if err != nil {
		return nil, err
	}
	return asn1.Marshal(struct {
		Algorithm pkix.AlgorithmIdentifier
		PublicKey asn1.BitString
	}{pkix.AlgorithmIdentifier{Algorithm: oidRSASSAPSS, Parameters: params}, asn1.BitString{Bytes: inner, BitLength: 8 * len(inner)}})
}

func encodePEM(rt *goja.Runtime, key any, public bool) []byte {
	typ := "pkcs8"
	header := "PRIVATE KEY"
	if public {
		typ, header = "spki", "PUBLIC KEY"
	}
	der, err := encodeDER(key, typ, public)
	if err != nil {
		panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_CRYPTO_OPERATION_FAILED"}))
	}
	return pem.EncodeToMemory(&pem.Block{Type: header, Bytes: der})
}

func encodeDER(key any, typ string, public bool) ([]byte, error) {
	// A key generated for PSS is stored under id-RSASSA-PSS, with the ordinary
	// PKCS#1 key inside; node writes it that way and so does this.
	switch k := key.(type) {
	case pssPrivate:
		if typ != "pkcs8" && typ != "" {
			return nil, nodeError("The selected key encoding " + typ + " can only be used for RSA keys.")
		}
		return marshalPSSPKCS8(x509.MarshalPKCS1PrivateKey(k.PrivateKey))
	case pssPublic:
		if typ != "spki" && typ != "" {
			return nil, nodeError("The selected key encoding " + typ + " can only be used for RSA keys.")
		}
		return marshalPSSSPKI(x509.MarshalPKCS1PublicKey(k.PublicKey))
	}
	if public {
		switch typ {
		case "pkcs1":
			k, ok := key.(*rsa.PublicKey)
			if !ok {
				return nil, nodeError("The selected key encoding pkcs1 can only be used for RSA keys.")
			}
			return x509.MarshalPKCS1PublicKey(k), nil
		default:
			return x509.MarshalPKIXPublicKey(key)
		}
	}
	switch typ {
	case "pkcs1":
		k, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, nodeError("The selected key encoding pkcs1 can only be used for RSA keys.")
		}
		return x509.MarshalPKCS1PrivateKey(k), nil
	case "sec1":
		k, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return nil, nodeError("The selected key encoding sec1 can only be used for EC keys.")
		}
		return x509.MarshalECPrivateKey(k)
	default:
		return x509.MarshalPKCS8PrivateKey(key)
	}
}

// keyBytes answers the secret for generateKey(Sync): "hmac" with a length in
// bits, "aes" with 128, 192 or 256.
func keyBytes(rt *goja.Runtime, call goja.FunctionCall) []byte {
	typ := arg(call, 0).String()
	opts := optionsArg(rt, call.Argument(1))
	if typ != "hmac" && typ != "aes" {
		panic(newJSError(rt, "The argument 'type' must be a supported key type. Received '"+typ+"'", map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
	}
	length := int(numberProp(rt, opts, "length"))
	if typ == "aes" && length != 128 && length != 192 && length != 256 {
		panic(newJSError(rt, fmt.Sprintf("The property 'options.length' must be one of: 128, 192, 256. Received %d", length),
			map[string]any{"code": "ERR_INVALID_ARG_VALUE"}))
	}
	if typ == "hmac" && (length < 8 || length > 1<<31-1) {
		panic(newRangeError(rt, fmt.Sprintf("The value of \"options.length\" is out of range. It must be >= 8 && <= 2147483647. Received %d", length), "ERR_OUT_OF_RANGE"))
	}
	raw := make([]byte, length/8)
	if _, err := rand.Read(raw); err != nil {
		panic(newJSError(rt, err.Error(), map[string]any{"code": "ERR_CRYPTO_OPERATION_FAILED"}))
	}
	return raw
}

func callbackArg(rt *goja.Runtime, v goja.Value) goja.Value {
	if _, ok := goja.AssertFunction(v); !ok {
		panic(newTypeErrorCode(rt, "The \"callback\" argument must be of type function.", "ERR_INVALID_ARG_TYPE"))
	}
	return v
}

// runOffLoop does the work in a goroutine and delivers the answer on the loop.
// work returns the result or an error; an error arrives in the callback as the
// first argument.
func runOffLoop(rt *goja.Runtime, cb goja.Value, work func() any, wrap func(any) []goja.Value) {
	fn, _ := goja.AssertFunction(cb)
	host := hostOf(rt)
	if host == nil {
		res := work()
		nextTick(rt, cb, wrap(res)...)
		return
	}
	host.ref(1)
	go func() {
		res := work()
		host.Go(func(*goja.Runtime) {
			host.ref(-1)
			if _, err := fn(goja.Undefined(), wrap(res)...); err != nil {
				panic(err)
			}
		})
	}()
}

func mustCall(rt *goja.Runtime, fn goja.Callable, this goja.Value, args ...goja.Value) goja.Value {
	v, err := fn(this, args...)
	if err != nil {
		panic(err)
	}
	return v
}
