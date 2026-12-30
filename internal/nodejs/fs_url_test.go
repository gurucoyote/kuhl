package nodejs_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFSProbe(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFSAcceptsFileURL(t *testing.T) {
	dir := t.TempDir()
	writeFSProbe(t, dir, "main.js", `
const fs = require("fs");
const { pathToFileURL } = require("url");
const u = pathToFileURL(__filename);
console.log(fs.readFileSync(u, "utf8").includes("readFileSync"));
console.log(fs.existsSync(u));
console.log(fs.statSync(u).isFile());
`)
	r := run(t, dir, "main.js")
	if r.code != 0 || r.stdout != "true\ntrue\ntrue\n" {
		t.Fatalf("code %d stdout %q stderr %q", r.code, r.stdout, r.stderr)
	}
}
