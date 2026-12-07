package nodejs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRewritePlaywrightBundle is a measurement, not a test: it runs only when
// KUHL_PLAYWRIGHT_DIR names an installed playwright-core (untransformed), and it
// checks that the rewrite reaches the import() call in its bundle. A scanner that
// loses itself in a template or a regex leaves the rest of the file untouchable,
// and the syntax error stays.
//
// Skipped by default on purpose: a test that depends on a package in somebody's
// /tmp measures this machine, not kuhl.
//
//	KUHL_PLAYWRIGHT_DIR=/tmp/node_modules/playwright-core go test -run TestRewritePlaywrightBundle
func TestRewritePlaywrightBundle(t *testing.T) {
	dir := os.Getenv("KUHL_PLAYWRIGHT_DIR")
	if dir == "" {
		t.Skip("KUHL_PLAYWRIGHT_DIR is not set: the bundle measurement did not run")
	}
	path := filepath.Join(dir, "lib", "utilsBundle.js")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	out := rewriteDynamicImport(string(src))
	if strings.Contains(out, "await import(") {
		i := strings.Index(out, "await import(")
		start := i - 200
		if start < 0 {
			start = 0
		}
		t.Fatalf("the call survived the rewrite, near: %q", out[start:i+40])
	}
	if !strings.Contains(out, "__kuhlImport(\"kerberos\")") {
		t.Fatal("the call was not rewritten at all")
	}
	// The rewrite is idempotent: a second pass finds nothing left. And the length
	// grows by exactly one name per replaced call, which is what rules out a
	// scanner that ate or duplicated text.
	if again := rewriteDynamicImport(out); again != out {
		t.Fatal("the rewrite is not idempotent: a second pass changed the file")
	}
	added := len(out) - len(src)
	if added <= 0 || added%(len(dynamicImportName)-len("import")) != 0 {
		t.Fatalf("the file grew by %d bytes, which is not a whole number of rewrites", added)
	}
	t.Logf("%d calls rewritten, %d bytes added", added/(len(dynamicImportName)-len("import")), added)
}
