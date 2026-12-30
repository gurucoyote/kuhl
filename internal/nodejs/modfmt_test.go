package nodejs_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestModuleFormatBySyntax: TypeScript loads, and a file that no extension and
// no package.json calls an ES module is recognised by its syntax. "type":
// "commonjs" is a declaration and wins, as in Node.
func TestModuleFormatBySyntax(t *testing.T) {
	res := run(t, filepath.Join(testdata, "modfmt"), "main.ts")
	want := "undeclared .js: 5\n" +
		"cts: 3\n" +
		"plain .js with export in a string: export const a = 1;\n" +
		"declared commonjs: refused\n" +
		"broken: refused\n"
	if res.code != 0 || res.stdout != want {
		t.Fatalf("exit %d, stderr %q, stdout:\n%s", res.code, res.stderr, res.stdout)
	}
}

// TestESMTraceNamesTheSourceLine: the rewrite to CommonJS puts helpers in front
// of the module, the trace still has to name the line in the file.
func TestESMTraceNamesTheSourceLine(t *testing.T) {
	dir := filepath.Join(testdata, "modfmt")
	res := run(t, dir, "-e", "require('./undeclared.js').fail()")
	if want := filepath.Join(dir, "undeclared.js") + ":5:"; !strings.Contains(res.stderr, want) {
		t.Fatalf("trace does not name %s:\n%s", want, res.stderr)
	}
}
