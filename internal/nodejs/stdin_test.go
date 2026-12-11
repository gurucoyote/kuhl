package nodejs

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// TestStdinReaderEndsWithTheRun: a run that pauses stdin and ends must not
// leave its reader behind. An embedding host (Bruno, a multicall binary) runs
// many scripts in one process, and each leftover reader would wait forever and
// hold the next bytes of the host's stdin.
//
// The pipe is filled in 32 KiB chunks from a goroutine and the test only asks
// that ONE chunk got through: how much an anonymous pipe buffers is the
// platform's business (Windows buffers far less than Linux), and the test is
// about the reader, not about the buffer. Closing both ends before counting
// goroutines keeps the writer itself out of the count.
func TestStdinReaderEndsWithTheRun(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	before := runtime.NumGoroutine()
	wrote := make(chan struct{}, 1)
	stop := make(chan struct{})
	go func() {
		chunk := make([]byte, 32<<10)
		first := true
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := w.Write(chunk); err != nil {
				return
			}
			if first {
				first = false
				wrote <- struct{}{}
			}
		}
	}()

	code := Run(Options{
		Filename: "[eval]",
		Source:   `process.stdin.once("data", function () { process.stdin.pause(); setTimeout(function () {}, 100); });`,
		Stdin:    r,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Timeout:  10 * time.Second,
	})
	// The run is over. Release the writer and both ends so nothing but the
	// reader's own goroutine can be in the count.
	close(stop)
	w.Close()
	r.Close()
	select {
	case <-wrote:
	case <-time.After(2 * time.Second):
		t.Fatal("no chunk reached the run: the reader never read")
	}
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		buf := make([]byte, 1<<16)
		t.Fatalf("%d goroutines left behind\n%s", n-before, buf[:runtime.Stack(buf, true)])
	}
}
