package nodejs_test

// The cross test: an encrypted PKCS#8 key written by kuhl must open in real
// node, and one written by node must open in kuhl. Comparing each runtime with
// itself would not prove that the bytes are OpenSSL's.

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEncryptedPEMCrossRuntime(t *testing.T) {
	real, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no real node on PATH; the cross-check needs both sides")
	}
	dir := t.TempDir()
	script := filepath.Join(testdata, "crypto_pem_file.js")
	run := func(bin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, append([]string{script}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v\n%s", filepath.Base(bin), args, err, out)
		}
		return string(out)
	}

	ours := filepath.Join(dir, "from-kuhl.pem")
	if out := run(nodeBin, "write", ours); !strings.Contains(out, "ENCRYPTED PRIVATE KEY") {
		t.Fatalf("kuhl wrote no encrypted key: %q", out)
	}
	nodeReads := run(real, "read", ours)

	theirs := filepath.Join(dir, "from-node.pem")
	if out := run(real, "write", theirs); !strings.Contains(out, "ENCRYPTED PRIVATE KEY") {
		t.Fatalf("node wrote no encrypted key: %q", out)
	}
	kuhlReads := run(nodeBin, "read", theirs)

	const want = "read rsa 2048 true"
	if strings.TrimSpace(nodeReads) != want {
		t.Fatalf("node read of kuhl's key: %q, want %q", nodeReads, want)
	}
	if strings.TrimSpace(kuhlReads) != want {
		t.Fatalf("kuhl read of node's key: %q, want %q", kuhlReads, want)
	}
}
