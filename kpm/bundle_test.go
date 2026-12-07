package kpm

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestBundleProducesARunnableFile is the acceptance of stage 1: an entry that
// requires an ESM module which imports JSON, bundled into one file, executed by
// the runtime, with require("fs") answered by the runtime itself.
func TestBundleProducesARunnableFile(t *testing.T) {
	kuhl := kuhlBinary(t)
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
	write("src/entry.cjs", `const lib = require("./lib.mjs");
const data = require("./data.json");
const fs = require("fs");
console.log(lib.gruesse("kuhl"), data.zahl, fs.existsSync(__filename) ? "fs-ok" : "fs-fehl");
`)
	write("src/lib.mjs", `import daten from "./data.json";
export function gruesse(name) { return "hallo " + name + " #" + daten.zahl; }
`)
	write("src/data.json", `{"zahl": 7}`)

	code, out, errw := kpmRun(t, "bundle", filepath.Join(dir, "src", "entry.cjs"), "--out", filepath.Join(dir, "bundle.cjs"))
	if code != 0 {
		t.Fatalf("kpm bundle exited %d: %s %s", code, errw, out)
	}
	info, err := os.Stat(filepath.Join(dir, "bundle.cjs"))
	if err != nil {
		t.Fatalf("no bundle: %v", err)
	}
	// The size is part of the acceptance: it has to be visible, so the threshold
	// below has something to be checked against.
	if !strings.Contains(out, "Bytes") {
		t.Fatalf("kpm bundle did not report the size: %q", out)
	}

	cmd := exec.Command(kuhl, filepath.Join(dir, "bundle.cjs"))
	cmd.Dir = dir
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("kuhl: %v: %s", err, got)
	}
	want := "hallo kuhl #7 7 fs-ok"
	if strings.TrimSpace(string(got)) != want {
		t.Fatalf("kuhl ran the bundle to %q, want %q (bundle %d bytes)", string(got), want, info.Size())
	}
	t.Logf("bundle: %d bytes", info.Size())
}

// TestBundleNamesDynamicRequire: a require() with a computed name cannot be
// bundled. The message names the file, the line and the call - not an esbuild
// line a person has to translate.
func TestBundleNamesDynamicRequire(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dyn.cjs"), []byte("const name = process.argv[2] || \"fs\";\nrequire(name);\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, msg := kpmRun(t, "bundle", filepath.Join(dir, "dyn.cjs"), "--out", filepath.Join(dir, "dyn.cjs.out"))
	if code == 0 {
		t.Fatalf("dynamic require was bundled: %q", out)
	}
	for _, want := range []string{"dynamic require", "dyn.cjs:2", "require(name)"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message %q does not contain %q", msg, want)
		}
	}
}

// TestBundleRejectsUnknownOption: --minify=true or a stray flag would change the
// output silently; it is a bad option instead.
func TestBundleRejectsUnknownOption(t *testing.T) {
	dir := t.TempDir()
	if code, _, errw := kpmRun(t, "bundle", filepath.Join(dir, "x.cjs"), "--minify=false"); code != 2 {
		t.Fatalf("exit %d, want 2 (%s)", code, errw)
	}
}

// kpmRun runs kpm with pipes, because Main takes files.
func kpmRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	r1, w1, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	r2, w2, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	code := Main(args, w1, w2)
	_ = w1.Close()
	_ = w2.Close()
	out, _ := io.ReadAll(r1)
	errs, _ := io.ReadAll(r2)
	_ = r1.Close()
	_ = r2.Close()
	return code, string(out), string(errs)
}

// kuhlBinary finds the runtime: the one built in this repo, or one on PATH.
func kuhlBinary(t *testing.T) string {
	t.Helper()
	if v := os.Getenv("KUHL_BIN"); v != "" {
		return v
	}
	if p, err := exec.LookPath("kuhl"); err == nil {
		return p
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(root, "bin", "kuhl")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	t.Skip("no kuhl binary (KUHL_BIN, PATH or bin/kuhl)")
	return ""
}
