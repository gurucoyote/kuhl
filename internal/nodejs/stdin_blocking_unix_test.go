//go:build unix

package nodejs_test

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// blockingPipe is a pipe whose read end is a blocking descriptor, as a shell
// gives a program its stdin: Go's poller does not take it, so a Read on it can
// be neither interrupted nor given a deadline. os.Pipe is not like that.
func blockingPipe(t *testing.T) (r, w *os.File) {
	t.Helper()
	var p [2]int
	if err := syscall.Pipe(p[:]); err != nil {
		t.Fatal(err)
	}
	r, w = os.NewFile(uintptr(p[0]), "stdin"), os.NewFile(uintptr(p[1]), "writer")
	// Writer first: the read that is still in flight returns EOF and ends.
	t.Cleanup(func() { w.Close(); r.Close() })
	return r, w
}

// TestStdinBlockingLeftoverDoesNotStealTheNextRun: the first run ends while its
// read is blocked; the bytes written afterwards belong to the second run.
func TestStdinBlockingLeftoverDoesNotStealTheNextRun(t *testing.T) {
	r, w := blockingPipe(t)
	if code, _ := runOnStdin(t, r, `process.stdin.resume();`, 400*time.Millisecond); code == 0 {
		t.Fatal("the first run was supposed to end on its timeout")
	}
	if _, err := w.Write([]byte("second\n")); err != nil {
		t.Fatal(err)
	}
	code, got := runOnStdin(t, r, `process.stdin.once("data", function (d) { console.log("second:" + d.toString().trim()); process.stdin.pause(); });`, 10*time.Second)
	if code != 0 || got != "second:second\n" {
		t.Fatalf("second run: exit %d, %q", code, got)
	}
}

// TestStdinNoReaderPerRun: runs that end with a read in flight share one
// reader; they do not leave one goroutine each.
func TestStdinNoReaderPerRun(t *testing.T) {
	r, _ := blockingPipe(t)
	before := runtime.NumGoroutine()
	for range 5 {
		runOnStdin(t, r, `process.stdin.resume();`, 200*time.Millisecond)
	}
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before+1 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+1 {
		buf := make([]byte, 1<<16)
		t.Fatalf("%d goroutines more than before, want at most the one reader\n%s", n-before, buf[:runtime.Stack(buf, true)])
	}
}
