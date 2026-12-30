package nodejs_test

import (
	"path/filepath"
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
