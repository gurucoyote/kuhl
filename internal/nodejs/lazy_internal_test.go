package nodejs

import (
	"strings"
	"testing"
)

// TestCJSFallbackKeepsObjectSpread: see nativeSyntax.
func TestCJSFallbackKeepsObjectSpread(t *testing.T) {
	out, err := transformCJSFallback("a.cjs", []byte("async function* g() {}\nmodule.exports = (o) => ({ ...o });\n"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "__spread") {
		t.Fatalf("object spread was lowered to a helper: %s", out)
	}
}

// TestCJSFallbackOnlyOnCompileError: the esbuild downlevel is a fallback for
// files goja cannot parse. A normal ES2017 CommonJS file must compile without
// ever reaching esbuild, otherwise every require pays a transform.
func TestCJSFallbackOnlyOnCompileError(t *testing.T) {
	orig := cjsFallbackTransform
	calls := 0
	cjsFallbackTransform = func(filename string, src []byte) ([]byte, error) {
		calls++
		return orig(filename, src)
	}
	defer func() { cjsFallbackTransform = orig }()

	if _, err := compileModule("normal.cjs", "normal.cjs", []byte("module.exports = 1;\n")); err != nil {
		t.Fatalf("normal file failed to compile: %v", err)
	}
	if calls != 0 {
		t.Fatalf("fallback ran %d time(s) for a normal ES2017 file, want 0", calls)
	}

	if _, err := compileModule("lazy.cjs", "lazy.cjs", []byte("async function* g() { yield 1; }\nmodule.exports = g;\n")); err != nil {
		t.Fatalf("async generator file failed to compile: %v", err)
	}
	if calls != 1 {
		t.Fatalf("fallback ran %d time(s) for an unparsable file, want 1", calls)
	}
}
