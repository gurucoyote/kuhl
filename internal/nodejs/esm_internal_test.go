package nodejs

import (
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/dop251/goja"
)

// A Session that loaded an ES module must be collectable once it is closed:
// the loader's record of namespace objects belongs to the session, not to the
// process.
func TestClosedSessionWithESMIsCollected(t *testing.T) {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	wp := func() weak.Pointer[goja.Runtime] {
		s, err := NewSession(SessionOptions{Filename: filepath.Join(dir, "[esm]"), Dir: dir, Timeout: 10 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if _, err := s.RunBlock("esm", `return require("./esm/basic.mjs").named;`); err != nil {
			t.Fatal(err)
		}
		return weak.Make(s.rt)
	}()
	for i := 0; i < 50 && wp.Value() != nil; i++ {
		runtime.GC()
		time.Sleep(5 * time.Millisecond)
	}
	if wp.Value() != nil {
		t.Fatal("the closed session's runtime is still reachable")
	}
}
