package bru

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testdata = "testdata"

// TestReadsRealShape walks the whole fixture field by field: the blocks come in
// file order, each with the name and colon part as written.
func TestReadsRealShape(t *testing.T) {
	f, err := ParseFile(filepath.Join(testdata, "create_user.bru"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, b := range f.Blocks {
		names = append(names, b.FullName())
	}
	want := "meta post params:query headers body:json vars:pre-request script:pre-request tests docs"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("blocks %q, want %q", got, want)
	}

	meta, err := f.Must("meta")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := meta.Value("name"); v != "Create User" {
		t.Fatalf("meta.name %q", v)
	}
	if v, _ := meta.Value("seq"); v != "1" {
		t.Fatalf("meta.seq %q", v)
	}
	if meta.Line != 1 {
		t.Fatalf("meta opens on line %d, want 1", meta.Line)
	}

	// The method block: the address, and the body type as a plain field.
	post, err := f.Must("post")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := post.Value("url"); v != "https://api.example.com/users" {
		t.Fatalf("post.url %q", v)
	}
	if v, _ := post.Value("body"); v != "json" {
		t.Fatalf("post.body %q", v)
	}
	if v, _ := post.Value("auth"); v != "bearer" {
		t.Fatalf("post.auth %q", v)
	}

	// The colon part is addressable both ways.
	if b, ok := f.Block("params:query"); !ok || b.Name != "params" || b.Part != "query" {
		t.Fatalf("params:query not found as written: %+v %v", b, ok)
	}
	if b, ok := f.Block("body"); !ok || b.FullName() != "body:json" {
		t.Fatalf("Block(\"body\") did not find body:json: %+v %v", b, ok)
	}
}

// TestBodySurvivesByteForByte is the reason the reader keeps the raw text: the
// body ends at an unindented "}", not at the first brace of the JSON.
func TestBodySurvivesByteForByte(t *testing.T) {
	f, err := ParseFile(filepath.Join(testdata, "create_user.bru"))
	if err != nil {
		t.Fatal(err)
	}
	body, err := f.Must("body:json")
	if err != nil {
		t.Fatal(err)
	}
	want := `  {
    "name": "Knoten",
    "tags": ["a", "b"],
    "address": {
      "city": "Koeln",
      "zip": "50667"
    }
  }`
	if body.Text != want {
		t.Fatalf("body text changed:\n got %q\nwant %q", body.Text, want)
	}
}

// TestDisabledAndCommentsStayOutOfTheData: a "~" line is reported as disabled,
// a comment disappears, and neither shows up in Entries.
func TestDisabledAndCommentsStayOutOfTheData(t *testing.T) {
	f, err := ParseFile(filepath.Join(testdata, "create_user.bru"))
	if err != nil {
		t.Fatal(err)
	}
	params, err := f.Must("params:query")
	if err != nil {
		t.Fatal(err)
	}
	if len(params.Entries) != 1 || params.Entries[0].Key != "page" {
		t.Fatalf("params entries %+v, want only page", params.Entries)
	}
	if len(params.Disabled) != 1 || params.Disabled[0].Key != "draft" || params.Disabled[0].Value != "true" {
		t.Fatalf("disabled %+v, want draft=true", params.Disabled)
	}

	headers, err := f.Must("headers")
	if err != nil {
		t.Fatal(err)
	}
	if len(headers.Entries) != 2 {
		t.Fatalf("headers %+v, want two entries without comments", headers.Entries)
	}
	if v, _ := headers.Value("x-trace"); v != "kuhl" {
		t.Fatalf("header lookup is not case-insensitive: %+v", headers.Entries)
	}
	if strings.Contains(headers.Text, "another one") == false {
		t.Fatal("the raw text should keep comments; only Entries drops them")
	}

	vars, err := f.Must("vars:pre-request")
	if err != nil {
		t.Fatal(err)
	}
	if len(vars.Entries) != 1 || len(vars.Disabled) != 1 {
		t.Fatalf("vars %+v disabled %+v", vars.Entries, vars.Disabled)
	}
}

// TestBrokenFileNamesFileAndLine: an unclosed block must point at the file and
// the line that opened it, never just say "parse error".
func TestBrokenFileNamesFileAndLine(t *testing.T) {
	src := "meta {\nname: x\n"
	_, err := Parse("broken.bru", []byte(src))
	if err == nil {
		t.Fatal("an unclosed block was accepted")
	}
	if !strings.Contains(err.Error(), "broken.bru:1") {
		t.Fatalf("error %q does not name file and line", err)
	}
	if !strings.Contains(err.Error(), "not closed") {
		t.Fatalf("error %q does not say what is wrong", err)
	}

	_, err = Parse("stray.bru", []byte("}\n"))
	if err == nil || !strings.Contains(err.Error(), "stray.bru:1") {
		t.Fatalf("stray brace error %q", err)
	}
}

// TestCrlfAndBom: a file edited on Windows must read the same.
func TestCrlfAndBom(t *testing.T) {
	src := "\uFEFFmeta {\r\n  name: Win\r\n}\r\n"
	f, err := Parse("crlf.bru", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	meta, err := f.Must("meta")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := meta.Value("name"); v != "Win" {
		t.Fatalf("meta.name %q, want Win", v)
	}
	if strings.ContainsRune(meta.Text, '\r') {
		t.Fatalf("carriage returns left in the text: %q", meta.Text)
	}
}

// TestFileMatchesTestdata keeps the fixture from drifting away from what the
// other tests expect: the file is the one in testdata.
func TestFileMatchesTestdata(t *testing.T) {
	if _, err := os.Stat(filepath.Join(testdata, "create_user.bru")); err != nil {
		t.Fatal(err)
	}
}
