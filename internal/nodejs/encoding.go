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

// utf16leDecode turns bytes into text. The old code called utf16leEncode in
// this direction, which re-encodes already-encoded text: any character outside
// ASCII came out wrong.
func utf16leDecode(b []byte) string {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return string(utf16.Decode(u))
}

// utf16leEncode turns text into its UTF-16LE bytes (Buffer.from(s, "utf16le")).
func utf16leBytes(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 0, len(u)*2)
	for _, r := range u {
		out = append(out, byte(r), byte(r>>8))
	}
	return out
}
