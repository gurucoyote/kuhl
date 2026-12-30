package nodejs_test

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// TestChildStreams: what a script does with a child (pipe, for await, once,
// removeListener, promisify(execFile), input) answers as real node does.
func TestChildStreams(t *testing.T) {
	real, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	script, err := filepath.Abs("testdata/child_streams.js")
	if err != nil {
		t.Fatal(err)
	}
	want, err := exec.Command(real, script).Output()
	if err != nil {
		t.Fatalf("real node: %v", err)
	}
	r := run(t, t.TempDir(), "--allow-process", "*", script)
	if r.code != 0 || r.stdout != string(want) {
		t.Errorf("exit %d\n ours: %q\n node: %q\n stderr %q", r.code, r.stdout, want, r.stderr)
	}
}
