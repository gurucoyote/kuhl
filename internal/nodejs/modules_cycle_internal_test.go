package nodejs

import (
	"testing"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
)

// TestCoreModuleAnswersPartialExports: a module that is still running must be
// handed back as it stands, not started a second time - that is the cycle case
// and the reason dns.js could overflow the stack with a plain require of
// dns/promises.
func TestCoreModuleAnswersPartialExports(t *testing.T) {
	rt := goja.New()
	core := require.NewRegistry().Enable(rt)
	ms := newModuleSystem(rt, core)

	partial := rt.NewObject()
	_ = partial.Set("partialMarker", true)
	mod := rt.NewObject()
	_ = mod.Set("exports", partial)
	ms.cache["node:internal/dns"] = mod

	v, ok := ms.coreModule("dns")
	if !ok {
		t.Fatal("coreModule did not answer an in-flight module")
	}
	obj := v.ToObject(rt)
	if got, _ := obj.Get("partialMarker").Export().(bool); !got {
		t.Fatalf("got %v, want the partial exports", obj.Get("partialMarker"))
	}
}
