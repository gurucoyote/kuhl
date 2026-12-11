//go:build !windows

package nodejs

import (
	"errors"
	"syscall"
)

// platformErrnoName maps errno values whose Go name differs from the number a
// program sees elsewhere. Outside Windows the syscall table already has them.
func platformErrnoName(syscall.Errno) (string, bool) { return "", false }

// dirNotEmpty reports the errno of a directory that still holds entries.
func dirNotEmpty(err error) bool { return errors.Is(err, syscall.ENOTEMPTY) }
