package nodejs

import (
	"runtime"
	"testing"
)

// TestNodePlatformName: Node calls the Windows platform "win32", and packages
// branch on that string. Checked for every platform so the mapping is covered
// on Linux CI runs too.
func TestNodePlatformName(t *testing.T) {
	cases := map[string]string{
		"windows": "win32",
		"darwin":  "darwin",
		"linux":   "linux",
	}
	for goos, want := range cases {
		if got := nodePlatformFor(goos); got != want {
			t.Errorf("nodePlatformFor(%q) = %q, want %q", goos, got, want)
		}
	}
	if got, want := nodePlatform(), nodePlatformFor(runtime.GOOS); got != want {
		t.Fatalf("nodePlatform() = %q, want %q", got, want)
	}
}
