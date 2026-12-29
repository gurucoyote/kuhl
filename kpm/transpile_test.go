package kpm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTranspileRewritesAsyncGenerator: the reason the command exists. A file with
// an async generator cannot be parsed by goja; after the copy it can.
func TestTranspileRewritesAsyncGenerator(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeIn(t, filepath.Join(src, "lib", "gen.js"), "async function* g(){ yield 1; }\nmodule.exports = g;\n")
	writeIn(t, filepath.Join(src, "notes.txt"), "keep me byte for byte\n")
	writeIn(t, filepath.Join(src, "plain.js"), "module.exports = 1;\n")

	out := filepath.Join(dir, "out")
	code, stdout, stderr := runTrans(t, "transpile", "--src", src, "--out", out)
	if code != 0 {
		t.Fatalf("kpm transpile exited %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "3 files") {
		t.Fatalf("stdout %q does not count the files", stdout)
	}
	copied, err := os.ReadFile(filepath.Join(out, "lib", "gen.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(copied), "async function*") {
		t.Fatalf("the async generator survived: %s", copied)
	}
	if !strings.Contains(string(copied), "yield") {
		t.Fatalf("the generator body is gone: %s", copied)
	}
	note, err := os.ReadFile(filepath.Join(out, "notes.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(note) != "keep me byte for byte\n" {
		t.Fatalf("a non-JS file was changed: %q", note)
	}
	// The source is untouched: that is the store rule.
	orig, err := os.ReadFile(filepath.Join(src, "lib", "gen.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(orig), "async function*") {
		t.Fatal("the source was rewritten: kpm must only read it")
	}
}

// TestTranspileKeepsObjectSpread: a function that playwright sends to the browser
// must not call a helper that stayed behind in the file.
func TestTranspileKeepsObjectSpread(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	writeIn(t, filepath.Join(src, "a.js"), "module.exports = (o) => { const { a, ...r } = o; return { ...r }; };\n")
	out := filepath.Join(dir, "out")
	if code, _, stderr := runTrans(t, "transpile", "--src", src, "--out", out); code != 0 {
		t.Fatalf("kpm transpile exited %d: %s", code, stderr)
	}
	got, err := os.ReadFile(filepath.Join(out, "a.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "__") {
		t.Fatalf("object spread was lowered to a helper: %s", got)
	}
}

// TestTranspileRefusesNonEmptyOut: a half old, half new tree cannot be explained.
func TestTranspileRefusesNonEmptyOut(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	writeIn(t, filepath.Join(src, "a.js"), "1;\n")
	out := filepath.Join(dir, "out")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	writeIn(t, filepath.Join(out, "stale.js"), "old;\n")

	code, _, stderr := runTrans(t, "transpile", "--src", src, "--out", out)
	if code == 0 {
		t.Fatal("kpm transpile wrote into a non-empty directory")
	}
	if !strings.Contains(stderr, "not empty") {
		t.Fatalf("stderr %q does not say why", stderr)
	}
}

// TestTranspileNeedsOut: without an output there is nowhere to copy to, and
// writing into the source would change the store of an installed package.
func TestTranspileNeedsOut(t *testing.T) {
	dir := t.TempDir()
	writeIn(t, filepath.Join(dir, "a.js"), "1;\n")
	code, _, stderr := runTrans(t, "transpile", "--src", dir)
	if code != 2 {
		t.Fatalf("kpm transpile without --out exited %d, want 2", code)
	}
	if !strings.Contains(stderr, "--out") {
		t.Fatalf("stderr %q does not name the missing flag", stderr)
	}
}

// TestTranspileRefusesOutputInsideSource: the walk would find its own output.
func TestTranspileRefusesOutputInsideSource(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	writeIn(t, filepath.Join(src, "a.js"), "1;\n")
	code, _, stderr := runTrans(t, "transpile", "--src", src, "--out", filepath.Join(src, "copy"))
	if code == 0 {
		t.Fatal("kpm transpile accepted an output inside the source")
	}
	if !strings.Contains(stderr, "inside the source") {
		t.Fatalf("stderr %q does not name the reason", stderr)
	}
}

// writeIn puts a file where the test needs it, creating parents.
func writeIn(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runTrans runs one kpm command and returns its exit code and both streams.
func runTrans(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	out, errw := streams(t)
	code := Main(args, out, errw)
	return code, contents(t, out), contents(t, errw)
}
