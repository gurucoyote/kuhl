package nodejs

// PKCS#8 private keys protected by a passphrase: PBES2 (RFC 8018), which is
// what OpenSSL and node write for cipher + passphrase.
//
// Go's crypto/x509 parses and writes only unencrypted PKCS#8, so this file does
// the wrapping itself: ASN.1 from encoding/asn1, the key derivation from
// crypto/pbkdf2 (standard library since Go 1.24) and the block ciphers from
// crypto/aes and crypto/des. No third-party code, so kuhl does not grow its
// module graph for it.
//
// Measured against node 22: node writes PBKDF2 with HMAC-SHA-256, 2048 rounds
// and a 16-byte salt, and takes aes-128/192/256-cbc and des-ede3-cbc. Those are
// written here; the reader additionally takes PBKDF2 with SHA-1 (the RFC
// default when no PRF is named) and SHA-512.
//
// Not here: scrypt as KDF (OpenSSL's "pkcs8 -scrypt", not reachable from
// node's API) and the old PBES1/PKCS#12 schemes. Such a key is refused naming
// its OID instead of reporting a wrong passphrase.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"hash"
)

var (
	oidPBES2      = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2     = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}
	oidScrypt     = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 11591, 4, 11}
	oidHMACSHA1   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 7}
	oidHMACSHA256 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 9}
	oidHMACSHA512 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 11}
	oidE3DESCBC   = asn1.ObjectIdentifier{1, 2, 840, 113549, 3, 7}
)

// nodeError carries a message that is node's own text: a capitalized sentence
// ending in a full stop, the way the API reports it. Errors like that are
// handed to a script unchanged, so they are not rewritten in Go's style.
type nodeError string

func (e nodeError) Error() string { return string(e) }

// errBadPassphrase is what a wrong passphrase looks like: the padding does not
// check out, or the plaintext is no key. node reports ERR_OSSL_BAD_DECRYPT for
// both, so the caller turns this into that code and message.
var errBadPassphrase = errors.New("error:1C800064:Provider routines::bad decrypt")

type encryptedPrivateKeyInfo struct {
	Algorithm     pkix.AlgorithmIdentifier
	EncryptedData []byte
}

type pbes2Params struct {
	KDF    pkix.AlgorithmIdentifier
	Scheme pkix.AlgorithmIdentifier
}

type pbkdf2Params struct {
	Salt      []byte
	Iter      int
	KeyLength int                      `asn1:"optional"`
	PRF       pkix.AlgorithmIdentifier `asn1:"optional"`
}

// pbeCipher is one block cipher of PBES2: its OID, node's name for it, the key
// size and the factory.
type pbeCipher struct {
	oid     asn1.ObjectIdentifier
	name    string
	keySize int
	new     func(key []byte) (cipher.Block, error)
	ivSize  int
}

var pbeCiphers = []pbeCipher{
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 2}, "aes-128-cbc", 16, aes.NewCipher, aes.BlockSize},
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 22}, "aes-192-cbc", 24, aes.NewCipher, aes.BlockSize},
	{asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 42}, "aes-256-cbc", 32, aes.NewCipher, aes.BlockSize},
	{oidE3DESCBC, "des-ede3-cbc", 24, des.NewTripleDESCipher, des.BlockSize},
}

func pbeCipherByOID(oid asn1.ObjectIdentifier) (pbeCipher, bool) {
	for _, c := range pbeCiphers {
		if c.oid.Equal(oid) {
			return c, true
		}
	}
	return pbeCipher{}, false
}

func pbeCipherByName(name string) (pbeCipher, bool) {
	for _, c := range pbeCiphers {
		if c.name == name {
			return c, true
		}
	}
	return pbeCipher{}, false
}

// decryptPKCS8 unwraps an ENCRYPTED PRIVATE KEY and parses the key inside. The
// error for a wrong passphrase is errBadPassphrase; every other error names
// what could not be read, so a scrypt key is not mistaken for a typo.
func decryptPKCS8(der, passphrase []byte) (any, error) {
	var info encryptedPrivateKeyInfo
	if rest, err := asn1.Unmarshal(der, &info); err != nil || len(rest) > 0 {
		return nil, errBadPassphrase
	}
	if !info.Algorithm.Algorithm.Equal(oidPBES2) {
		return nil, fmt.Errorf("unsupported private key encryption %v (only PBES2)", info.Algorithm.Algorithm)
	}
	var params pbes2Params
	if _, err := asn1.Unmarshal(info.Algorithm.Parameters.FullBytes, &params); err != nil {
		return nil, errBadPassphrase
	}
	if params.KDF.Algorithm.Equal(oidScrypt) {
		return nil, errors.New("scrypt-protected private keys are not supported in kuhl (PBES2 with PBKDF2 only)")
	}
	if !params.KDF.Algorithm.Equal(oidPBKDF2) {
		return nil, fmt.Errorf("unsupported key derivation %v (only PBKDF2)", params.KDF.Algorithm)
	}
	var kdf pbkdf2Params
	if _, err := asn1.Unmarshal(params.KDF.Parameters.FullBytes, &kdf); err != nil {
		return nil, errBadPassphrase
	}
	hasher, err := pbePRF(kdf.PRF.Algorithm)
	if err != nil {
		return nil, err
	}
	block, ok := pbeCipherByOID(params.Scheme.Algorithm)
	if !ok {
		return nil, fmt.Errorf("unsupported cipher %v (aes-128/192/256-cbc and des-ede3-cbc)", params.Scheme.Algorithm)
	}
	if len(kdf.Salt) == 0 || kdf.Iter <= 0 {
		return nil, errBadPassphrase
	}
	key, err := pbkdf2.Key(hasher, string(passphrase), kdf.Salt, kdf.Iter, block.keySize)
	if err != nil {
		return nil, err
	}
	var iv []byte
	if _, err := asn1.Unmarshal(params.Scheme.Parameters.FullBytes, &iv); err != nil {
		return nil, errBadPassphrase
	}
	plain, err := pbeDecrypt(block, key, iv, info.EncryptedData)
	if err != nil {
		return nil, err
	}
	key0, err := x509.ParsePKCS8PrivateKey(plain)
	if err != nil {
		// A key that is not PKCS#8 at all - a wrong passphrase that happened to
		// leave valid padding - looks the same from here as from OpenSSL.
		return nil, errBadPassphrase
	}
	return key0, nil
}

func pbePRF(oid asn1.ObjectIdentifier) (func() hash.Hash, error) {
	switch {
	case oid == nil || oid.Equal(oidHMACSHA1):
		// RFC 8018: hmacWithSHA1 is the default and may be left out.
		return sha1.New, nil
	case oid.Equal(oidHMACSHA256):
		return sha256.New, nil
	case oid.Equal(oidHMACSHA512):
		return sha512.New, nil
	}
	return nil, fmt.Errorf("unsupported PBKDF2 PRF %v", oid)
}

func pbeDecrypt(c pbeCipher, key, iv, data []byte) ([]byte, error) {
	if len(iv) != c.ivSize || len(data) == 0 || len(data)%c.ivSize != 0 {
		return nil, errBadPassphrase
	}
	block, err := c.new(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	out, err = pbeUnpad(out, c.ivSize)
	if err != nil {
		return nil, errBadPassphrase
	}
	return out, nil
}

func pbeUnpad(b []byte, size int) ([]byte, error) {
	if len(b) == 0 {
		return nil, errBadPassphrase
	}
	n := int(b[len(b)-1])
	if n == 0 || n > size || n > len(b) {
		return nil, errBadPassphrase
	}
	for _, c := range b[len(b)-n:] {
		if int(c) != n {
			return nil, errBadPassphrase
		}
	}
	return b[:len(b)-n], nil
}

func pbePad(b []byte, size int) []byte {
	n := size - len(b)%size
	out := make([]byte, len(b)+n)
	copy(out, b)
	for i := len(b); i < len(out); i++ {
		out[i] = byte(n)
	}
	return out
}

// encryptPKCS8 wraps a PKCS#8 DER in PBES2 with the parameters node writes for
// the named cipher: PBKDF2-HMAC-SHA-256, 2048 rounds, 16-byte salt, the
// cipher's own IV size.
func encryptPKCS8(der []byte, cipherName, passphrase string) ([]byte, error) {
	c, ok := pbeCipherByName(cipherName)
	if !ok {
		return nil, nodeError("Unknown cipher")
	}
	salt := make([]byte, 16)
	iv := make([]byte, c.ivSize)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	const rounds = 2048
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, rounds, c.keySize)
	if err != nil {
		return nil, err
	}
	block, err := c.new(key)
	if err != nil {
		return nil, err
	}
	body := pbePad(der, c.ivSize)
	sealed := make([]byte, len(body))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(sealed, body)

	kdfDER, err := asn1.Marshal(pbkdf2Params{
		Salt: salt,
		Iter: rounds,
		PRF:  pkix.AlgorithmIdentifier{Algorithm: oidHMACSHA256, Parameters: asn1.NullRawValue},
	})
	if err != nil {
		return nil, err
	}
	ivDER, err := asn1.Marshal(iv)
	if err != nil {
		return nil, err
	}
	paramsDER, err := asn1.Marshal(pbes2Params{
		KDF:    pkix.AlgorithmIdentifier{Algorithm: oidPBKDF2, Parameters: asn1.RawValue{FullBytes: kdfDER}},
		Scheme: pkix.AlgorithmIdentifier{Algorithm: c.oid, Parameters: asn1.RawValue{FullBytes: ivDER}},
	})
	if err != nil {
		return nil, err
	}
	return asn1.Marshal(encryptedPrivateKeyInfo{
		Algorithm:     pkix.AlgorithmIdentifier{Algorithm: oidPBES2, Parameters: asn1.RawValue{FullBytes: paramsDER}},
		EncryptedData: sealed,
	})
}
