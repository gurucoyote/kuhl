//go:build !windows

package nodejs_test

// The test sends a signal to the child's process group and reads the handler's
// answer; Windows has no process groups (see socketpair_windows.go).

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestSignalReachesTheHandler runs a real kuhl process, sends it SIGTERM from
// outside, and reads what the script printed. The signal has to be sent to the
// child process, not to the test process: a session's process.pid is the host's
// pid, so a script that signals itself would signal go test.
func TestSignalReachesTheHandler(t *testing.T) {
	script := `
process.on("SIGTERM", function (s) { console.log("signal:" + s); process.exit(0); });
console.log("ready");
setTimeout(function () {}, 5000);
`
	cmd := exec.Command(nodeBin, "-e", script)
	var mu sync.Mutex
	var out strings.Builder
	cmd.Stdout = &lockedWriter{mu: &mu, b: &out}
	cmd.Stderr = &lockedWriter{mu: &mu, b: &out}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()

	// Wait for "ready" instead of sleeping: the handler is registered by then.
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		ready := strings.Contains(out.String(), "ready")
		mu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			mu.Lock()
			seen := out.String()
			mu.Unlock()
			t.Fatalf("the script never said ready: %q", seen)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			mu.Lock()
			seen := out.String()
			mu.Unlock()
			t.Fatalf("kuhl exited badly after the signal: %v, output %q", err, seen)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("the handler did not end the run: the signal did not arrive")
	}

	mu.Lock()
	seen := out.String()
	mu.Unlock()
	if !strings.Contains(seen, "signal:SIGTERM") {
		t.Fatalf("the handler did not run: %q", seen)
	}
}

// lockedWriter keeps the collector safe while the parent reads it.
type lockedWriter struct {
	mu *sync.Mutex
	b  *strings.Builder
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

var _ = os.Getpid
