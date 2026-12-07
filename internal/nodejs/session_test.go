package nodejs

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func newTestSession(t *testing.T) *Session {
	t.Helper()
	out := t.TempDir()
	f, err := os.CreateTemp(out, "stdio")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	s, err := NewSession(SessionOptions{Filename: "block.js", Dir: out, Stdout: f, Stderr: f})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// TestSessionSharesStateAcrossBlocks: what the first block puts on globalThis is
// there in the third, and a timer from block one has run before block two.
func TestSessionSharesStateAcrossBlocks(t *testing.T) {
	s := newTestSession(t)
	if _, err := s.RunBlock("a.js", `globalThis.seen = []; globalThis.x = 41; setTimeout(() => seen.push("t1"), 1);`); err != nil {
		t.Fatal(err)
	}
	v, err := s.RunBlock("b.js", `seen.push("b"); globalThis.x = x + 1; return String(x)`)
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "42" {
		t.Fatalf("x = %s, want 42 (state did not travel)", v.String())
	}
	v, err = s.RunBlock("c.js", `return seen.join(",")`)
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "t1,b" {
		t.Fatalf("seen %q, want the timer before the second block", v.String())
	}
}

// TestSessionBlocksHaveTheirOwnScope: the same const name in two blocks must not
// collide, because each block is its own function like a module.
func TestSessionBlocksHaveTheirOwnScope(t *testing.T) {
	s := newTestSession(t)
	if _, err := s.RunBlock("a.js", `const name = "a"; globalThis.a = name;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunBlock("b.js", `const name = "b"; globalThis.b = name;`); err != nil {
		t.Fatalf("second block with the same const: %v", err)
	}
	v, _ := s.RunBlock("c.js", `return a + b`)
	if v.String() != "ab" {
		t.Fatalf("%q", v.String())
	}
}

// TestSessionWaitsForAsync: an async block is complete when RunBlock returns,
// including the part after an await.
func TestSessionWaitsForAsync(t *testing.T) {
	s := newTestSession(t)
	if _, err := s.RunBlock("a.js", `
		return (async () => {
			await new Promise((r) => setTimeout(r, 5));
			globalThis.done = "after await";
		})();
	`); err != nil {
		t.Fatal(err)
	}
	v, err := s.RunBlock("b.js", `return String(globalThis.done)`)
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "after await" {
		t.Fatalf("done %q, the block returned before its promise settled", v.String())
	}
}

// TestSessionReportsRejectedPromise: a failure inside an async block must not
// look like a successful block.
func TestSessionReportsRejectedPromise(t *testing.T) {
	s := newTestSession(t)
	_, err := s.RunBlock("a.js", `
		return (async () => { throw new Error("inner failure"); })();
	`)
	if err == nil {
		t.Fatal("a rejected promise was reported as success")
	}
	if !strings.Contains(err.Error(), "inner failure") {
		t.Fatalf("error %q does not carry the message", err)
	}
}

// TestSessionKeepsRequireAndFetchPath: a block can require and use the host's
// http, which is what a Bruno script does at the end of the day.
func TestSessionKeepsRequireAndFetchPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	s := newTestSession(t)
	port := srv.URL[strings.LastIndex(srv.URL, ":")+1:]
	_, err := s.RunBlock("a.js", `
		const http = require("http");
		globalThis.result = "";
		http.get({ hostname: "127.0.0.1", port: `+port+`, path: "/" }, (res) => {
			globalThis.result = "status " + res.statusCode;
		});
	`)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := s.RunBlock("b.js", `return String(globalThis.result)`)
	if v.String() != "status 200" {
		t.Fatalf("result %q, want the response of the first block", v.String())
	}
}
