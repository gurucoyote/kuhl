package nodejs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gurucoyote/kuhl/internal/nodejs"
)

// Top-level await without a node to compare with: the probe project of
// docs/design/async-esm.md. TestSameAsRealNode runs testdata/tla besides.
func TestTopLevelAwaitProbe(t *testing.T) {
	dir, err := filepath.Abs("../../examples/async-esm")
	if err != nil {
		t.Fatal(err)
	}
	for script, expected := range map[string]string{"main.mjs": "expected-main.txt", "require-esm.cjs": "expected-require.txt"} {
		want, err := os.ReadFile(filepath.Join(dir, expected))
		if err != nil {
			t.Fatal(err)
		}
		r := run(t, dir, script)
		if r.code != 0 || r.stdout != strings.ReplaceAll(string(want), "\r\n", "\n") {
			t.Errorf("%s: code %d stdout %q stderr %q", script, r.code, r.stdout, r.stderr)
		}
	}
}

// The two rewrites must not move the lines a trace names, and a module that
// never settles ends with node's code 13 instead of looking like a success.
func TestTopLevelAwaitFailures(t *testing.T) {
	dir := filepath.Join(testdata, "tla")
	r := run(t, dir, "reject.js")
	if want := filepath.Join(dir, "reject.js") + ":4:"; r.code != 1 || !strings.Contains(r.stderr, want) {
		t.Errorf("reject: code %d, trace does not name %s:\n%s", r.code, want, r.stderr)
	}
	r = run(t, dir, "deadlock.mjs")
	if r.code != 13 || r.stdout != "before\n" || !strings.Contains(r.stderr, "unsettled top-level await") {
		t.Errorf("deadlock: code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestTopLevelAwaitTypeScript(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "main.mts", "enum E { A = 4 }\nimport type { Z } from './nowhere';\n"+
		"const v: number = await Promise.resolve(E.A);\nconsole.log(v);\nexport type Q = Z;\n")
	if r := run(t, dir, "main.mts"); r.code != 0 || r.stdout != "4\n" {
		t.Fatalf("code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}

// A block that returns import() is done when the module is, and a failed
// module fails the block. A repaired file is read again.
func TestSessionWaitsForTopLevelAwait(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "ok.mjs", "await new Promise((r) => setTimeout(r, 5));\nglobalThis.done = 'yes';\n")
	writeFile(t, dir, "bad.mjs", "import './later.mjs';\nawait 0;\nglobalThis.done = 'repaired';\n")
	s, err := nodejs.NewSession(nodejs.SessionOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.RunBlock("[ok]", "return import('./ok.mjs')"); err != nil {
		t.Fatal(err)
	}
	if got := s.Runtime().Get("done").String(); got != "yes" {
		t.Fatalf("done = %q", got)
	}
	if _, err := s.RunBlock("[bad]", "return import('./bad.mjs')"); err == nil {
		t.Fatal("the missing import did not fail the block")
	}
	writeFile(t, dir, "later.mjs", "")
	if _, err := s.RunBlock("[again]", "return import('./bad.mjs')"); err != nil {
		t.Fatal(err)
	}
	if got := s.Runtime().Get("done").String(); got != "repaired" {
		t.Fatalf("done = %q", got)
	}
}
