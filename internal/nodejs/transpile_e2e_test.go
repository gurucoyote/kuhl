package nodejs_test

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gurucoyote/kuhl/kpm"
)

// pipePair is one readable and one writable end for kpm's streams: kpm writes to
// *os.File, so a bytes.Buffer cannot stand in.
func pipePair(t *testing.T) (read, write *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r, w
}

// TestTranspiledPackageStillLoads: kpm transpile writes a copy, and the copy is
// still a working package. The point is not that it becomes smaller or faster -
// it is that rewriting JavaScript does not break what loads.
//
// Uses 1.49.1 because that version loads under kuhl without the copy; with the
// copy it must load just as well. The 1.65 path is measured separately in
// docs/async-generators.md: after the rewrite the parser is satisfied, and what
// stops it then is the missing Web API, not the language level.
func TestTranspiledPackageStillLoads(t *testing.T) {
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm is not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"probe","version":"1.0.0","private":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	install := exec.Command(npm, "install", "--offline", "--no-save", "--no-audit", "--no-fund", "playwright-core@1.49.1")
	install.Dir = dir
	if out, err := install.CombinedOutput(); err != nil {
		t.Skipf("playwright-core@1.49.1 is not in the npm cache (%v): %s", err, strings.TrimSpace(string(out)))
	}

	outR, outW := pipePair(t)
	errR, errW := pipePair(t)
	copyTo := filepath.Join(dir, "copy", "playwright-core")
	code := kpm.Main([]string{"transpile", "--src", filepath.Join(dir, "node_modules", "playwright-core"), "--out", copyTo}, outW, errW)
	_ = outW.Close()
	_ = errW.Close()
	stdout, _ := io.ReadAll(outR)
	stderr, _ := io.ReadAll(errR)
	if code != 0 {
		t.Fatalf("kpm transpile exited %d: %s", code, strings.TrimSpace(string(stderr)))
	}
	if !strings.Contains(string(stdout), "files") {
		t.Fatalf("kpm transpile said nothing about its work: %q", stdout)
	}
	if _, err := os.Stat(filepath.Join(copyTo, "package.json")); err != nil {
		t.Fatalf("the copy is not a package: %v", err)
	}

	script := `
var pw = require("./copy/playwright-core");
console.log("launch:" + typeof pw.chromium.launch);
console.log("version:" + require("./copy/playwright-core/package.json").version);
`
	r := runEnv(t, dir, nil, "-e", script)
	if r.code != 0 {
		t.Fatalf("the transpiled copy does not load: code %d, stderr %q", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "launch:function") {
		t.Fatalf("chromium.launch is not a function after the copy: %q", r.stdout)
	}
}
