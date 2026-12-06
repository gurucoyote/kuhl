package nodejs

import (
	"encoding/base64"
	"encoding/hex"
	"unicode/utf16"
)

func base64Encode(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func hexEncode(b []byte) string { return hex.EncodeToString(b) }

func utf16leEncode(b []byte) string {
	u := utf16.Encode([]rune(string(b)))
	out := make([]byte, 0, len(u)*2)
	for _, r := range u {
		out = append(out, byte(r), byte(r>>8))
	}
	return string(out)
}
