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
