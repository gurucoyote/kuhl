//go:build unix

package nodejs

import (
	"os"
	"syscall"

	"github.com/dop251/goja"
)

// statExtras adds the inode fields node fills from stat(2). A filesystem that
// cannot answer leaves zero, which is what node reports there too.
func statExtras(rt *goja.Runtime, o *goja.Object, fi os.FileInfo, bigint bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	setNum(o, "dev", bigint, int64(st.Dev))
	setNum(o, "ino", bigint, int64(st.Ino))
	setNum(o, "nlink", bigint, int64(st.Nlink))
	setNum(o, "uid", bigint, int64(st.Uid))
	setNum(o, "gid", bigint, int64(st.Gid))
	setNum(o, "rdev", bigint, int64(st.Rdev))
	setNum(o, "blksize", bigint, int64(st.Blksize))
	setNum(o, "blocks", bigint, int64(st.Blocks))
}
