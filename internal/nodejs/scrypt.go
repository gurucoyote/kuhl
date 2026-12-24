package nodejs

import (
	"bytes"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/binary"
	"math/bits"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
)

// installScrypt adds scrypt and scryptSync. scrypt is not in Go's standard
// library and golang.org/x/crypto stays out of the module graph, so RFC 7914
// is written out here over the standard PBKDF2.
func installScrypt(rt *goja.Runtime, exports *goja.Object) {
	// scryptSync(password, salt, keylen[, options])
	// scryptArgs checks on the loop and returns the derivation for any goroutine.
	scryptArgs := func(call goja.FunctionCall) func() []byte {
		keyLen := arg(call, 2).ToInteger()
		if keyLen < 0 || keyLen > 1<<31-1 {
			panic(newRangeError(rt, "The value of \"keylen\" is out of range. It must be >= 0 && <= 2147483647. Received "+arg(call, 2).String(), "ERR_OUT_OF_RANGE"))
		}
		n, r, p, maxmem := int64(16384), int64(8), int64(1), int64(32<<20)
		if o := argObject(rt, arg(call, 3)); o != nil {
			pick := func(dst *int64, a, b string) {
				va, vb := o.Get(a), o.Get(b)
				has := func(v goja.Value) bool { return v != nil && !goja.IsUndefined(v) }
				if has(va) && has(vb) {
					panic(newJSError(rt, "Invalid scrypt parameter", map[string]any{"code": "ERR_CRYPTO_SCRYPT_INVALID_PARAMETER"}))
				}
				if has(va) {
					*dst = va.ToInteger()
				} else if has(vb) {
					*dst = vb.ToInteger()
				}
			}
			pick(&n, "N", "cost")
			pick(&r, "r", "blockSize")
			pick(&p, "p", "parallelization")
			if v := o.Get("maxmem"); v != nil && !goja.IsUndefined(v) {
				maxmem = v.ToInteger()
			}
		}
		if n < 2 || n&(n-1) != 0 || r < 1 || p < 1 || r*p >= 1<<30 {
			panic(newRangeError(rt, "Invalid scrypt params", "ERR_CRYPTO_INVALID_SCRYPT_PARAMS"))
		}
		// OpenSSL's own budget: B plus V, against maxmem; and RFC 7914's
		// N < 2^(128*r/8), which only bites for small r.
		if (16*r < 63 && n >= int64(1)<<(16*r)) || n > (maxmem/128)/r || 128*r*p+128*r*(n+2) > maxmem {
			panic(newRangeError(rt, "Invalid scrypt params: error:030000AC:digital envelope routines::memory limit exceeded", "ERR_CRYPTO_INVALID_SCRYPT_PARAMS"))
		}
		pw := bytes.Clone(argBytes(rt, unwrapKey(rt, exports, arg(call, 0))))
		salt := bytes.Clone(argBytes(rt, arg(call, 1)))
		return func() []byte { return scryptKey(pw, salt, int(n), int(r), int(p), int(keyLen)) }
	}
	wrap := func(b []byte) goja.Value { return buffer.WrapBytes(rt, b) }
	exports.Set("scryptSync", func(call goja.FunctionCall) goja.Value {
		return wrap(scryptArgs(call)())
	})
	// scrypt(password, salt, keylen[, options], callback)
	exports.Set("scrypt", func(call goja.FunctionCall) goja.Value {
		cb := arg(call, 3)
		if _, ok := goja.AssertFunction(cb); ok {
			call.Arguments = call.Arguments[:3]
		} else {
			cb = arg(call, 4)
		}
		// node checks the callback before the parameters here (pbkdf2 and hkdf
		// the other way round).
		if _, ok := goja.AssertFunction(cb); !ok {
			panic(newTypeErrorCode(rt, "The \"callback\" argument must be of type function. Received "+cb.String(), "ERR_INVALID_ARG_TYPE"))
		}
		deriveAsync(rt, cb, scryptArgs(call), wrap)
		return goja.Undefined()
	})
}

// scryptKey is RFC 7914: PBKDF2-HMAC-SHA256 spreads the password over p
// blocks, ROMix makes each one memory-hard, PBKDF2 folds them into the key.
func scryptKey(password, salt []byte, n, r, p, keyLen int) []byte {
	b, _ := pbkdf2.Key(sha256.New, string(password), salt, 1, p*128*r)
	x := make([]uint32, 32*r)
	y := make([]uint32, 32*r)
	v := make([]uint32, 32*r*n)
	for i := 0; i < p; i++ {
		block := b[i*128*r : (i+1)*128*r]
		for j := range x {
			x[j] = binary.LittleEndian.Uint32(block[4*j:])
		}
		for k := 0; k < n; k++ {
			copy(v[k*32*r:], x)
			blockMix(x, y, r)
		}
		for k := 0; k < n; k++ {
			j := int(x[(2*r-1)*16]) & (n - 1)
			for w, vv := range v[j*32*r : (j+1)*32*r] {
				x[w] ^= vv
			}
			blockMix(x, y, r)
		}
		for j, w := range x {
			binary.LittleEndian.PutUint32(block[4*j:], w)
		}
	}
	key, _ := pbkdf2.Key(sha256.New, string(password), b, 1, keyLen)
	return key
}

// blockMix runs Salsa20/8 over the 2r 64-byte blocks of b, chained, and
// stores the even outputs first, then the odd ones; y is scratch space.
func blockMix(b, y []uint32, r int) {
	var t [16]uint32
	copy(t[:], b[(2*r-1)*16:])
	for i := 0; i < 2*r; i++ {
		for k := range t {
			t[k] ^= b[i*16+k]
		}
		salsa8(&t)
		copy(y[i*16:], t[:])
	}
	for i := 0; i < r; i++ {
		copy(b[i*16:], y[2*i*16:(2*i+1)*16])
		copy(b[(r+i)*16:], y[(2*i+1)*16:(2*i+2)*16])
	}
}

func salsa8(b *[16]uint32) {
	x := *b
	for i := 0; i < 8; i += 2 {
		qr := func(a, bb, c, d int) {
			x[bb] ^= bits.RotateLeft32(x[a]+x[d], 7)
			x[c] ^= bits.RotateLeft32(x[bb]+x[a], 9)
			x[d] ^= bits.RotateLeft32(x[c]+x[bb], 13)
			x[a] ^= bits.RotateLeft32(x[d]+x[c], 18)
		}
		// columns
		qr(0, 4, 8, 12)
		qr(5, 9, 13, 1)
		qr(10, 14, 2, 6)
		qr(15, 3, 7, 11)
		// rows
		qr(0, 1, 2, 3)
		qr(5, 6, 7, 4)
		qr(10, 11, 8, 9)
		qr(15, 12, 13, 14)
	}
	for i := range b {
		b[i] += x[i]
	}
}
