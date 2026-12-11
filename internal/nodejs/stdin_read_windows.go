//go:build windows

package nodejs

import (
	"os"
	"syscall"
	"time"
	"unsafe"
)

// readStdin reads one chunk from fd 0 and says whether it was the end (eof) or
// whether the read was cut short because the run ended (stop).
//
// Windows files take no read deadline ("file type does not support deadline"),
// so the reader asks the handle every 20 ms whether bytes are there and reads
// only then: the handle itself stays untouched, and a read never blocks past
// the end of its run. PeekNamedPipe reports the bytes in a pipe without taking
// them; a console reports its pending input events the same way. A pipe handle
// is NOT usable for this - WaitForSingleObject calls an anonymous pipe ready
// even when it is empty (measured), which would block exactly as before.
func readStdin(f *os.File, done <-chan struct{}) (chunk []byte, eof, stop bool) {
	for {
		ready, err := stdinHasInput(f)
		if err != nil {
			return nil, true, false
		}
		if ready {
			buf := make([]byte, 64<<10)
			n, rerr := f.Read(buf)
			if n == 0 && rerr == nil {
				// A console event without characters (key up, resize).
				continue
			}
			return buf[:n], rerr != nil, false
		}
		select {
		case <-done:
			return nil, false, true
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// endStdinRead has nothing to do on Windows: the reader asks `done` between two
// polls, so closing it is the wake.
func endStdinRead(f *os.File) bool { return true }

var (
	kernel32                          = syscall.NewLazyDLL("kernel32.dll")
	procGetFileType                   = kernel32.NewProc("GetFileType")
	procPeekNamedPipe                 = kernel32.NewProc("PeekNamedPipe")
	procGetNumberOfConsoleInputEvents = kernel32.NewProc("GetNumberOfConsoleInputEvents")
)

const errorBrokenPipe = syscall.Errno(109)

func stdinHasInput(f *os.File) (bool, error) {
	rc, err := f.SyscallConn()
	if err != nil {
		return false, err
	}
	var ready bool
	var oerr error
	if err := rc.Control(func(fd uintptr) {
		h := uintptr(fd)
		kind, _, _ := procGetFileType.Call(h)
		switch kind {
		case syscall.FILE_TYPE_PIPE:
			var avail uint32
			ok, _, e := procPeekNamedPipe.Call(h, 0, 0, 0, uintptr(unsafe.Pointer(&avail)), 0)
			if ok == 0 {
				if e == errorBrokenPipe {
					// Nobody can write any more: the read will see EOF.
					ready = true
					return
				}
				oerr = e
				return
			}
			ready = avail > 0
		case syscall.FILE_TYPE_CHAR:
			var n uint32
			ok, _, e := procGetNumberOfConsoleInputEvents.Call(h, uintptr(unsafe.Pointer(&n)))
			if ok == 0 {
				oerr = e
				return
			}
			ready = n > 0
		default:
			// A file: a read returns at once.
			ready = true
		}
	}); err != nil {
		return false, err
	}
	return ready, oerr
}
