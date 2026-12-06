package nodejs

import (
	"encoding/base64"
	"encoding/hex"
	"unicode/utf16"
)

func base64Encode(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func base64Decode(s string) []byte {
	out, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil
	}
	return out
}

func hexEncode(b []byte) string { return hex.EncodeToString(b) }

func utf16leEncode(b []byte) string {
	u := utf16.Encode([]rune(string(b)))
	out := make([]byte, 0, len(u)*2)
	for _, r := range u {
		out = append(out, byte(r), byte(r>>8))
	}
	return string(out)
}

func utf16leDecode(s string) []byte {
	b := []byte(s)
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return []byte(string(utf16.Decode(u)))
}

// decodeString is the reverse of encodeString, for the cases fs accepts
// strings as input with an encoding.
func decodeString(s, enc string) ([]byte, bool) {
	switch enc {
	case "", "utf8", "utf-8", "ascii", "latin1", "binary":
		return []byte(s), true
	case "base64":
		return base64Decode(s), true
	case "hex":
		out, err := hex.DecodeString(s)
		if err != nil {
			return nil, false
		}
		return out, true
	case "utf16le", "ucs2", "ucs-2":
		return utf16leDecode(s), true
	}
	return nil, false
}
