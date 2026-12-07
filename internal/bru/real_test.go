package bru

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The files in testdata/real are taken unchanged from Bruno's own test
// collection (usebruno/bruno, packages/bruno-tests/collection, Apache-2.0). They
// are the counterweight to a fixture written to match the parser: if a rule here
// is wrong, one of these files says so.
func TestRealBrunoFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(testdata, "real", "*.bru"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 5 {
		t.Fatalf("only %d real fixtures, expected the downloaded set", len(files))
	}
	for _, path := range files {
		f, err := ParseFile(path)
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(path), err)
		}
		if len(f.Blocks) == 0 {
			t.Fatalf("%s: no blocks", filepath.Base(path))
		}
		// Every block must be closed and have a name; a mis-read brace shows up
		// as an unnamed or empty block.
		for _, b := range f.Blocks {
			if b.Name == "" {
				t.Fatalf("%s:%d: block without a name", filepath.Base(path), b.Line)
			}
		}
	}
}

// TestRealEchoJSON reads a file the way Bruno wrote it: the body is indented and
// the block ends at an unindented brace.
func TestRealEchoJSON(t *testing.T) {
	f, err := ParseFile(filepath.Join(testdata, "real", "echo-json.bru"))
	if err != nil {
		t.Fatal(err)
	}
	post, err := f.Must("post")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := post.Value("url"); v != "{{host}}/api/echo/json" {
		t.Fatalf("post.url %q", v)
	}
	body, err := f.Must("body:json")
	if err != nil {
		t.Fatal(err)
	}
	want := "  {\n    \"hello\": \"bruno\"\n  }"
	if body.Text != want {
		t.Fatalf("body %q, want %q", body.Text, want)
	}

	// auth appears twice with different parts; both must be addressable.
	if _, ok := f.Block("auth:basic"); !ok {
		t.Fatal("auth:basic not found")
	}
	if _, ok := f.Block("auth:bearer"); !ok {
		t.Fatal("auth:bearer not found")
	}
	// An empty value is a value, not a missing entry.
	bearer, _ := f.Block("auth:bearer")
	if v, ok := bearer.Value("token"); !ok || v != "" {
		t.Fatalf("auth:bearer token %q %v, want empty value present", v, ok)
	}

	assert, err := f.Must("assert")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := assert.Value("res.status"); v != "eq 200" {
		t.Fatalf("assert res.status %q", v)
	}

	tests, err := f.Must("tests")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tests.Text, "expect(res.getBody()).to.eql(") {
		t.Fatalf("tests text lost: %q", tests.Text)
	}
}

// TestCollectionLevelFile: collection.bru has no meta and no request block; the
// reader must not insist on either, because the collection level carries
// headers, auth, vars and scripts.
func TestCollectionLevelFile(t *testing.T) {
	f, err := ParseFile(filepath.Join(testdata, "real", "collection.bru"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, b := range f.Blocks {
		names = append(names, b.FullName())
	}
	got := strings.Join(names, " ")
	for _, want := range []string{"headers", "auth:bearer", "vars:pre-request", "tests"} {
		if !strings.Contains(got, want) {
			t.Fatalf("collection.bru blocks %q, missing %q", got, want)
		}
	}
	headers, _ := f.Block("headers")
	if v, ok := headers.Value("collection-header"); !ok || v != "collection-header-value" {
		t.Fatalf("collection header %q %v", v, ok)
	}
}

// TestRealFixtureProvenance keeps the origin visible next to the files.
func TestRealFixtureProvenance(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(testdata, "real", "SOURCE.txt"))
	if err != nil {
		t.Fatalf("testdata/real/SOURCE.txt is missing: %v", err)
	}
	if !strings.Contains(string(b), "usebruno/bruno") {
		t.Fatalf("SOURCE.txt does not name the origin: %q", b)
	}
}
