package nodejs

// AES Key Wrap (RFC 3394), which Go's standard library does not carry.
// The default IV from the RFC is used, as WebCrypto's AES-KW does.

import (
	"crypto/aes"
	"crypto/subtle"
	"encoding/binary"
	"errors"
)

var aeskwIV = []byte{0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6, 0xA6}

// aesKeyWrap wraps plain (a multiple of 8 bytes, at least 16) with kek.
func aesKeyWrap(kek, plain []byte) ([]byte, error) {
	if len(plain) < 16 || len(plain)%8 != 0 {
		return nil, errors.New("AES-KW: the key to wrap must be a multiple of 8 bytes and at least 16")
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	n := len(plain) / 8
	r := make([][]byte, n)
	for i := range r {
		r[i] = append([]byte(nil), plain[i*8:(i+1)*8]...)
	}
	a := append([]byte(nil), aeskwIV...)
	b := make([]byte, 16)
	for j := 0; j < 6; j++ {
		for i := 0; i < n; i++ {
			copy(b, a)
			copy(b[8:], r[i])
			block.Encrypt(b, b)
			t := uint64(n*j + i + 1)
			var tb [8]byte
			binary.BigEndian.PutUint64(tb[:], t)
			for k := 0; k < 8; k++ {
				a[k] = b[k] ^ tb[k]
			}
			copy(r[i], b[8:])
		}
	}
	out := make([]byte, 0, 8+len(plain))
	out = append(out, a...)
	for _, part := range r {
		out = append(out, part...)
	}
	return out, nil
}

// aesKeyUnwrap reverses aesKeyWrap and checks the integrity value.
func aesKeyUnwrap(kek, wrapped []byte) ([]byte, error) {
	if len(wrapped) < 24 || len(wrapped)%8 != 0 {
		return nil, errors.New("AES-KW: wrapped key has the wrong length")
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	n := len(wrapped)/8 - 1
	a := append([]byte(nil), wrapped[:8]...)
	r := make([][]byte, n)
	for i := range r {
		r[i] = append([]byte(nil), wrapped[8+i*8:8+(i+1)*8]...)
	}
	b := make([]byte, 16)
	for j := 5; j >= 0; j-- {
		for i := n - 1; i >= 0; i-- {
			t := uint64(n*j + i + 1)
			var tb [8]byte
			binary.BigEndian.PutUint64(tb[:], t)
			for k := 0; k < 8; k++ {
				b[k] = a[k] ^ tb[k]
			}
			copy(b[8:], r[i])
			block.Decrypt(b, b)
			copy(a, b[:8])
			copy(r[i], b[8:])
		}
	}
	if subtle.ConstantTimeCompare(a, aeskwIV) != 1 {
		return nil, errors.New("AES-KW: integrity check failed")
	}
	out := make([]byte, 0, n*8)
	for _, part := range r {
		out = append(out, part...)
	}
	return out, nil
}
