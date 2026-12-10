package nodejs

import "testing"

// TestEmbeddedModuleCompiledOnce: an embedded module is compiled once per
// process and shared, yet every session still gets its own module instance.
func TestEmbeddedModuleCompiledOnce(t *testing.T) {
	for i := range 2 {
		s, err := NewSession(SessionOptions{Filename: "[cache]"})
		if err != nil {
			t.Fatal(err)
		}
		v, err := s.RunBlock("[cache]", `const chai = require('chai');
chai.expect(1).to.equal(1);
const before = typeof chai.marker;
chai.marker = 1;
return before;`)
		s.Close()
		if err != nil {
			t.Fatalf("session %d: %v", i, err)
		}
		if got := v.String(); got != "undefined" {
			t.Fatalf("session %d saw chai.marker as %s: module state leaked between sessions", i, got)
		}
	}
	if _, ok := embeddedPrograms.Load("node:internal/chai"); !ok {
		t.Fatal("chai was not cached")
	}
	// A cached key is never compiled again, so even a broken source compiles.
	if _, err := compileModule("node:internal/chai", "internal/chai.js", []byte("(")); err != nil {
		t.Fatalf("chai was compiled again: %v", err)
	}
}
