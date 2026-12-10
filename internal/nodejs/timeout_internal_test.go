package nodejs

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestRunTimeoutStopsInfiniteLoop: a script with an endless loop must not hold
// the host. Without the timeout this test never returns.
func TestRunTimeoutStopsInfiniteLoop(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start := time.Now()
	code := Run(Options{
		Source:   "while (true) {}",
		Filename: "[eval]",
		Stdout:   f,
		Stderr:   f,
		Timeout:  300 * time.Millisecond,
	})
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the run took %v; the timeout did not stop the loop", took)
	}
	if code == 0 {
		t.Fatalf("a stopped run must not report success")
	}
}

// TestRunTimeoutStopsWaitingRun: a run that does not compute but waits (a long
// timer, a listening server) must end at the timeout too, not when the wait is
// over.
func TestRunTimeoutStopsWaitingRun(t *testing.T) {
	for name, src := range map[string]string{
		"timer":  "setTimeout(() => {}, 60000)",
		"server": "require('http').createServer(() => {}).listen(0)",
	} {
		t.Run(name, func(t *testing.T) {
			f, err := os.Create(filepath.Join(t.TempDir(), "out"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			start := time.Now()
			code := Run(Options{Source: src, Filename: "[eval]", Stdout: f, Stderr: f, Timeout: 300 * time.Millisecond})
			if took := time.Since(start); took > 3*time.Second {
				t.Fatalf("the run took %v; the timeout did not end the wait", took)
			}
			if code == 0 {
				t.Fatalf("a stopped run must not report success")
			}
		})
	}
}

// TestSessionTimeoutStopsWaitingBlock: the same for a session block.
func TestSessionTimeoutStopsWaitingBlock(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := NewSession(SessionOptions{Stdout: f, Stderr: f, Timeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := time.Now()
	_, err = s.RunBlock("[block]", "setTimeout(() => {}, 60000)")
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the block took %v; the timeout did not end the wait", took)
	}
	if err == nil {
		t.Fatalf("a stopped block must return an error")
	}
}
