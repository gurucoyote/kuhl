//go:build windows

package nodejs

import (
	"os"
	"syscall"

	"github.com/dop251/goja"
)

// statExtras adds the fields node fills from the file information. Windows has
// no uid/gid and no block count; the numbers it does have are the ones node
// reports there as well.
func statExtras(rt *goja.Runtime, o *goja.Object, fi os.FileInfo, bigint bool) {
	st, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return
	}
	setNum(o, "dev", bigint, int64(st.FileAttributes))
	setNum(o, "ino", bigint, 0)
	setNum(o, "nlink", bigint, 1)
	setNum(o, "uid", bigint, 0)
	setNum(o, "gid", bigint, 0)
	setNum(o, "rdev", bigint, 0)
	setNum(o, "blksize", bigint, 4096)
}
