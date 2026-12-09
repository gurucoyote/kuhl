package nodejs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFsCallbackForms: node answers the same fs work in three shapes, and a
// library picks whichever it was written against. playwright's installer calls
// fs.realpath(path, cb); the name was missing entirely and the install stopped
// with "Object has no member 'realpath'".
func TestFsCallbackForms(t *testing.T) {
	// The directory the run starts in, resolved the way realpath resolves it:
	// on macOS the temp directory sits behind a symlink (/var -> /private/var),
	// so a hardcoded "/tmp" expectation is true on Linux and false there.
	dir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := run(t, dir, "-e", `
var fs = require("fs");
var out = [];
out.push(typeof fs.realpath, typeof fs.mkdir, typeof fs.readlink);
fs.realpath(process.cwd(), function (e, p) { out.push("realpath:" + (e === null) + ":" + p); });
fs.realpath("/definitely/not/here", function (e) { out.push("missing:" + (e && e.code)); });
fs.mkdir("kuhl-cb-" + process.pid, { recursive: true }, function (e) { out.push("mkdir:" + (e === null)); });
setTimeout(function () {
  console.log(out.slice(0, 3).join("|") + "|" + out.slice(3).sort().join("|"));
}, 100);
`)
	// Sorted after the three types: the callbacks answer in whatever order the
	// work finishes, as in node, so the order here is not a claim.
	want := "function|function|function|missing:ENOENT|mkdir:true|realpath:true:" + resolved + "\n"
	if r.stdout != want {
		t.Fatalf("fs callback forms\n  got  %q\n  want %q\n  stderr %q", r.stdout, want, r.stderr)
	}
}

// TestFsStatBigInt records what is still wrong: with {bigint: true} a stat must
// carry BigInt values, not Numbers. playwright's installer locks its directory
// with stat and bigint and stops silently before it downloads anything.
func TestFsStatBigInt(t *testing.T) {
	// Fixed: playwright's installer locks its directory with stat and bigint, and
	// with Number there the lock never settled.
	r := run(t, t.TempDir(), "-e", `
require("fs").promises.stat(require("os").tmpdir(), { bigint: true }).then(function (s) {
  console.log(typeof s.size, typeof s.mtimeMs);
}, function (e) { console.log("err:" + e.message); });
`)
	if want := "bigint bigint\n"; r.stdout != want {
		t.Fatalf("stat with bigint gave %q, want %q", r.stdout, want)
	}
}

// TestFsUtimes: the lock that playwright's installer takes touches the mtime of
// its lock directory. Without utimes the lock awaited a callback that could
// never come, and the whole install went quiet with exit 0.
func TestFsUtimes(t *testing.T) {
	dir := t.TempDir()
	file := dir + "/touched"
	if err := osWriteFile(file, "x", 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, dir, "-e", `
var fs = require("fs");
var when = new Date(1600000000000);
fs.utimesSync("touched", when, when);
console.log("mtime:" + Math.round(fs.statSync("touched").mtimeMs));
fs.utimes("touched", when, when, function (e) { console.log("cb:" + (e === null)); });
fs.promises.utimes("touched", when, when).then(function () { console.log("promise:ok"); });
fs.utimes("missing", when, when, function (e) { console.log("missing:" + (e && e.code)); });
`)
	// The three answers arrive on the loop, and their order is not something node
	// promises either; what matters is that each one comes.
	for _, line := range []string{"mtime:1600000000000", "cb:true", "promise:ok", "missing:ENOENT"} {
		if !strings.Contains(r.stdout, line) {
			t.Fatalf("utimes: %q missing in %q (stderr %q)", line, r.stdout, r.stderr)
		}
	}
}

func osWriteFile(path, content string, mode uint32) error {
	return os.WriteFile(path, []byte(content), os.FileMode(mode))
}
