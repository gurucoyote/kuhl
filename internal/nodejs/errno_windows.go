//go:build windows

package nodejs

import "syscall"

// On Windows the socket errors are WSA codes, and Go's syscall package spells
// ECONNREFUSED and friends as APPLICATION_ERROR offsets instead of those
// numbers. The map in helpers.go therefore misses them, and a refused
// connection read UNKNOWN. These are the numbers the socket layer returns.
func platformErrnoName(e syscall.Errno) (string, bool) {
	switch int(e) {
	case 10061:
		return "ECONNREFUSED", true
	case 10054:
		return "ECONNRESET", true
	case 10060:
		return "ETIMEDOUT", true
	case 10065:
		return "EHOSTUNREACH", true
	case 10051:
		return "ENETUNREACH", true
	case 10048:
		return "EADDRINUSE", true
	case 10053:
		return "ECONNABORTED", true
	}
	return "", false
}
