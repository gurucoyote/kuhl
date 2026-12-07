package brurun

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBearerAuthReachesTheServer: the mode sits in the request block, the token
// in an auth:bearer block beside it, and the token may be a variable. All three
// were broken: the reader answers Block("auth") for "auth:bearer" too, with an
// empty mode, so the run ended without any Authorization header and said nothing.
func TestBearerAuthReachesTheServer(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Authorization")
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("bruno.json", `{"version":"1","name":"auth","type":"collection"}`)
	write("environments/Local.bru", "vars {\n  host: "+srv.URL+"\n  token: knoten-42\n}\n")
	write("01-auth.bru", `meta {
  name: auth
  type: http
  seq: 1
}

post {
  url: {{host}}/auth
  body: json
  auth: bearer
}

auth:bearer {
  token: {{token}}
}

body:json {
  {"a": 1}
}
`)

	var out, errOut bytes.Buffer
	if _, err := Run(Options{Dir: dir, Env: "Local", Out: &out, ErrOut: &errOut}); err != nil {
		t.Fatalf("run: %v (%s)", err, errOut.String())
	}
	if seen != "Bearer knoten-42" {
		t.Fatalf("Authorization = %q, want %q", seen, "Bearer knoten-42")
	}
}

// TestAuthModeWithoutBlockIsAnError: a mode that names a block the file does not
// have must not pass silently - that is how the missing header went unnoticed.
func TestAuthModeWithoutBlockIsAnError(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	write("bruno.json", `{"version":"1","name":"auth","type":"collection"}`)
	write("environments/Local.bru", "vars {\n  host: "+srv.URL+"\n}\n")
	write("01-auth.bru", `meta {
  name: auth
  type: http
  seq: 1
}

get {
  url: {{host}}/x
  auth: bearer
}
`)

	var out, errOut bytes.Buffer
	_, err := Run(Options{Dir: dir, Env: "Local", Out: &out, ErrOut: &errOut})
	text := out.String() + errOut.String()
	if err == nil && !strings.Contains(text, "no auth:bearer block") {
		t.Fatalf("want a message about the missing auth:bearer block, got err=%v out=%q", err, text)
	}
	if !strings.Contains(text, "no auth:bearer block") {
		t.Fatalf("message: %q", text)
	}
}
