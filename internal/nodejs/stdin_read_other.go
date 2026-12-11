//go:build !windows

package nodejs

import (
	"errors"
	"os"
	"time"
)

// readStdin reads one chunk from fd 0 and says whether it was the end (eof) or
// whether the read was cut short because the run ended (stop).
//
// A read deadline is the one way to interrupt a blocking read without touching
// the descriptor: making it non-blocking would change the host's own stdin.
// endStdinRead installs the deadline when the run ends; the deadline error
// comes back here and the file is handed back without one, so a host that
// reads the same file afterwards sees it as it always was.
func readStdin(f *os.File, done <-chan struct{}) (chunk []byte, eof, stop bool) {
	buf := make([]byte, 64<<10)
	n, err := f.Read(buf)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		_ = f.SetReadDeadline(time.Time{})
		return nil, false, true
	}
	return buf[:n], err != nil, false
}

// endStdinRead wakes a reader that is inside Read.
func endStdinRead(f *os.File) bool {
	return f.SetReadDeadline(time.Now()) == nil
}
