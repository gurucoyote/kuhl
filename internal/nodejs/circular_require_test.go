package nodejs_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runInKuhl runs a script file with the kuhl binary, in the given directory,
// and returns stdout+stderr.
func runInKuhl(t *testing.T, dir, script string) (string, error) {
	t.Helper()
	cmd := exec.Command(nodeBin, script)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestCircularRequire: two modules that require each other must see each
// other's partial exports, like Node, and must not recurse until the stack
// gives out.
func TestCircularRequire(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a.js":    "exports.name = 'a';\nexports.b = require('./b');\nconsole.log('a done');\n",
		"b.js":    "exports.name = 'b';\nvar a = require('./a');\nexports.sawA = a.name;\nconsole.log('b saw', a.name);\n",
		"main.js": "var a = require('./a');\nconsole.log('result', a.name, a.b.name, a.b.sawA);\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got, err := runInKuhl(t, dir, "main.js")
	if err != nil {
		t.Fatalf("run: %v\n%s", err, got)
	}
	want := "b saw a\na done\nresult a b a\n"
	if got != want {
		t.Fatalf("output %q, want %q", got, want)
	}
	if strings.Contains(got, "stack overflow") {
		t.Fatalf("the loader recursed: %q", got)
	}
}

// TestEmbeddedModuleRepeatRequire: an embedded module and its promise flavour
// ask for each other's name; loading both, then again, must settle on the same
// objects and must not overflow.
func TestEmbeddedModuleRepeatRequire(t *testing.T) {
	dir := t.TempDir()
	script := `
var dns = require('dns');
var promises = require('dns/promises');
var again = require('dns');
console.log(typeof dns.lookup, typeof promises.resolve4, dns === again, dns.promises === promises);
`
	path := filepath.Join(dir, "main.js")
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := runInKuhl(t, dir, "main.js")
	if err != nil {
		t.Fatalf("run: %v\n%s", err, got)
	}
	want := "function function true true\n"
	if got != want {
		t.Fatalf("output %q, want %q", got, want)
	}
}
