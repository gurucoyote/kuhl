//go:build !windows

package nodejs

import "syscall"

// platformErrnoName maps errno values whose Go name differs from the number a
// program sees elsewhere. Outside Windows the syscall table already has them.
func platformErrnoName(syscall.Errno) (string, bool) { return "", false }
