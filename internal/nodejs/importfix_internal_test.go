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
		{`var r = /["]/; import("x")`, `var r = /["]/; __kuhlImport("x")`},
		{`s.replace(/'/g, "") ; import("x")`, `s.replace(/'/g, "") ; __kuhlImport("x")`},
		{"return /[/`]/.test(s) && import(\"x\")", "return /[/`]/.test(s) && __kuhlImport(\"x\")"},
		{`if (a) /\/"/.test(b); import("x")`, `if (a) /\/"/.test(b); __kuhlImport("x")`},
		{`} /"/.test(b); import("x")`, `} /"/.test(b); __kuhlImport("x")`},
		{`(a) / 2; b = "/"; import("x")`, `(a) / 2; b = "/"; __kuhlImport("x")`},
		{`a++ / 2; b = "/"; import("x")`, `a++ / 2; b = "/"; __kuhlImport("x")`},
		{`a.return / 2; b = "/"; import("x")`, `a.return / 2; b = "/"; __kuhlImport("x")`},
		{`a[0] / b / import("x")`, `a[0] / b / __kuhlImport("x")`},
		{`var r = /import("x")/;`, `var r = /import("x")/;`},
		{"`${ a / 2 } \"` + import(\"x\")", "`${ a / 2 } \"` + __kuhlImport(\"x\")"},
		{"var t = `import(\"x\")`;", "var t = `import(\"x\")`;"},
		{"var t = `a ${ import(\"x\") } b`;", "var t = `a ${ __kuhlImport(\"x\") } b`;"},
	}
	for _, c := range cases {
		if got := rewriteDynamicImport(c.in); got != c.want {
			t.Errorf("rewrite(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestDynamicImportResolvesThroughRequire: the rewrite keeps the file parsable,
// and import() answers through require() - a core module resolves, a missing
// package rejects with the module error instead of hanging or pretending.
func TestDynamicImportResolvesThroughRequire(t *testing.T) {
	s, err := NewSession(SessionOptions{Filename: "[dyn]"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := s.RunBlock("[dyn]", `
(async function () {
  try { await import("kerberos"); globalThis.__msg = "loaded"; }
  catch (e) { globalThis.__msg = e.code + " " + e.message; }
  var crypto = await import("node:crypto");
  globalThis.__core = typeof crypto.randomUUID;
})();
`); err != nil {
		t.Fatal(err)
	}
	// The promises settled while the loop ran, so the values are readable now.
	msg := s.Runtime().Get("__msg").String()
	if !contains(msg, "MODULE_NOT_FOUND") || !contains(msg, "kerberos") {
		t.Fatalf("message %q does not carry the module error", msg)
	}
	if core := s.Runtime().Get("__core").String(); core != "function" {
		t.Fatalf("import of a core module gave %q", core)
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
