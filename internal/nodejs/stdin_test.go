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
func TestStdinReaderEndsWithTheRun(t *testing.T) {
	if runtime.GOOS == "windows" {
		// The pipe below takes 192 KiB in one Write, which an anonymous pipe
		// on Windows does not buffer: the writer blocks before the run ends
		// and the test aborts at its 2 s mark. The reader fix itself is not
		// implicated, only this way of filling the pipe; see kuhl-tbc.
		t.Skip("an anonymous pipe on Windows buffers far less than the 192 KiB this test writes in one call")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	before := runtime.NumGoroutine()
	// Three chunks of 64 KiB: the first is seen, the second fills the paused
	// stream, the third waits in the pipe, so the reader sits waiting for the
	// stream to ask for more when the run ends.
	written := make(chan struct{})
	go func() { _, _ = w.Write(make([]byte, 192<<10)); close(written) }()

	code := Run(Options{
		Filename: "[eval]",
		Source:   `process.stdin.once("data", function () { process.stdin.pause(); setTimeout(function () {}, 100); });`,
		Stdin:    r,
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Timeout:  10 * time.Second,
	})
	select {
	case <-written:
	case <-time.After(2 * time.Second):
		t.Fatal("the writer never finished: the pipe was not read as expected")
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
