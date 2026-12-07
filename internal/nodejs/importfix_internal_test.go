package nodejs

import "testing"

// TestRewriteDynamicImport: the loader rewrites the call, and nothing else. The
// cases are the ones a bundle throws at it: a plain call, one inside a string, a
// comment, and a longer identifier that merely contains the word.
func TestRewriteDynamicImport(t *testing.T) {
	cases := []struct{ in, want string }{
		{`await import("kerberos")`, `await __kuhlImport("kerberos")`},
		{`import ( "x" )`, `__kuhlImport ( "x" )`},
		{`var s = "import('x')";`, `var s = "import('x')";`},
		{`var s = 'call import("x") now';`, `var s = 'call import("x") now';`},
		{`// import("x")`, `// import("x")`},
		{`/* import("x") */`, `/* import("x") */`},
		{`myimport("x")`, `myimport("x")`},
		{`import.meta.url`, `import.meta.url`},
		{"var t = `import(\"x\")`;", "var t = `import(\"x\")`;"},
		{"var t = `a ${ import(\"x\") } b`;", "var t = `a ${ __kuhlImport(\"x\") } b`;"},
	}
	for _, c := range cases {
		if got := rewriteDynamicImport(c.in); got != c.want {
			t.Errorf("rewrite(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestDynamicImportFailsWhenUsed: the rewrite keeps the file parsable, and the
// call itself says what is missing instead of pretending.
func TestDynamicImportFailsWhenUsed(t *testing.T) {
	s, err := NewSession(SessionOptions{Filename: "[dyn]"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := s.RunBlock("[dyn]", `
(async function () {
  try { await import("kerberos"); globalThis.__msg = "loaded"; }
  catch (e) { globalThis.__msg = e.message; }
})();
`); err != nil {
		t.Fatal(err)
	}
	// The promise settled while the loop ran, so the message is readable now.
	msg := s.Runtime().Get("__msg").String()
	if !contains(msg, "dynamic import is not available in kuhl") {
		t.Fatalf("message %q does not name the limit", msg)
	}
	if !contains(msg, `import("kerberos")`) {
		t.Fatalf("message %q does not name the package", msg)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
