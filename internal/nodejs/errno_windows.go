//go:build windows

package nodejs

import (
	"errors"
	"syscall"
)

// dirNotEmpty: on Windows a non-empty directory answers ERROR_DIR_NOT_EMPTY
// (145), and Go's Errno maps that number to fs.ErrExist, so the POSIX check
// never fires there. Node reports ENOTEMPTY, measured on the Windows runner.
func dirNotEmpty(err error) bool {
	var e syscall.Errno
	return errors.As(err, &e) && int(e) == 145
}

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
