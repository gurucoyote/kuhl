package nodejs_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestUnhandledRejectionsLikeNode: a promise rejected with nobody listening is
// fatal in node ("Uncaught (in promise) ...", exit 1), and a script that fails
// inside an async function must not look like a success. stdout and the exit
// code are compared against node; the stack text differs by design.
func TestUnhandledRejectionsLikeNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := filepath.Join(testdata, "rejections")

	cases := []string{"unhandled.js", "async-throw.js", "handled.js", "listener.js"}
	for _, name := range cases {
		t.Run(name, func(t *testing.T) {
			script := filepath.Join(dir, name)
			runBin := func(bin string) (string, int) {
				t.Helper()
				cmd := exec.Command(bin, script)
				out, err := cmd.Output()
				code := 0
				if err != nil {
					var exit *exec.ExitError
					if errors.As(err, &exit) {
						code = exit.ExitCode()
					} else {
						t.Fatalf("%s: %v", bin, err)
					}
				}
				return string(out), code
			}
			wantOut, wantCode := runBin(node)
			gotOut, gotCode := runBin(nodeBin)
			if wantOut != gotOut || wantCode != gotCode {
				t.Fatalf("node: %q (exit %d)\nkuhl: %q (exit %d)", wantOut, wantCode, gotOut, gotCode)
			}
		})
	}
}
