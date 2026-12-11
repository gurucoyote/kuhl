package nodejs_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWebCryptoLikeNode: crypto.webcrypto (subtle) has to answer exactly what
// node answers. The script covers digest, HMAC, AES-GCM, PBKDF2, HKDF, ECDSA
// and loads yjs, which asks node:crypto for webcrypto through lib0.
func TestWebCryptoLikeNode(t *testing.T) {
	real, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm not installed")
	}

	dir := t.TempDir()
	install := exec.Command(npm, "install", "--offline", "--no-save",
		"--no-audit", "--no-fund", "yjs@13.6.32")
	install.Dir = dir
	var installErr strings.Builder
	install.Stderr = &installErr
	if err := install.Run(); err != nil {
		t.Skipf("npm install offline failed (%v): %s", err, installErr.String())
	}

	script, err := os.ReadFile(filepath.Join(testdata, "webcrypto.js"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "webcrypto.js"), script, 0o644); err != nil {
		t.Fatal(err)
	}

	ours := run(t, dir, "webcrypto.js")
	if ours.code != 0 {
		t.Fatalf("kuhl exit %d\nstdout %s\nstderr %s", ours.code, ours.stdout, ours.stderr)
	}

	cmd := exec.Command(real, "webcrypto.js")
	cmd.Dir = dir
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		t.Skipf("node refused the script (%v): %s", err, errb.String())
	}
	if out.String() != ours.stdout {
		t.Fatalf("stdout differs\nours: %q\nnode: %q\nours stderr: %s", ours.stdout, out.String(), ours.stderr)
	}
	if !strings.Contains(ours.stdout, "yjs hallo function") {
		t.Fatalf("yjs did not load: %s", ours.stdout)
	}
}
