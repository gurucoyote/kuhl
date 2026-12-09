package nodejs_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestForkChannel: child_process.fork carries messages in both directions over
// descriptor 3, as in Node. Playwright downloads a browser in a forked process
// (it does so because node once exited 0 after an uncaught exception), so
// without a real channel the install cannot run at all.
func TestForkChannel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fork needs descriptor 3, which is refused on Windows by design")
	}
	dir := t.TempDir()
	child := filepath.Join(dir, "child.js")
	parent := filepath.Join(dir, "parent.js")
	if err := osWriteFile(child, `
process.on("message", function (m) {
  process.send({ reply: m.x * 2, echo: m.text });
});
`, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := osWriteFile(parent, `
var cp = require("child_process");
var c = cp.fork("./child.js");
var got = [];
c.on("message", function (m) {
  got.push(m.reply + "/" + m.echo);
  if (got.length === 2) { c.disconnect(); }
});
c.send({ x: 21, text: "eins" });
c.send({ x: 1, text: "zwei" });
setTimeout(function () { console.log(got.sort().join(",")); }, 400);
`, 0o644); err != nil {
		t.Fatal(err)
	}
	// fork starts kuhl itself, so that path has to be allowed like any program.
	bin := nodeBin
	if !filepath.IsAbs(bin) {
		if abs, err := filepath.Abs(bin); err == nil {
			bin = abs
		}
	}
	r := runEnv(t, dir, nil, "--allow-process", bin, "parent.js")
	if r.code != 0 {
		t.Fatalf("kuhl exited %d: %s", r.code, r.stderr)
	}
	if want := "2/zwei,42/eins\n"; r.stdout != want {
		t.Fatalf("channel answers %q, want %q (stderr %q)", r.stdout, want, r.stderr)
	}
}

// TestForkNeedsPermission: a fork starts a program, so the same rule applies.
func TestForkNeedsPermission(t *testing.T) {
	dir := t.TempDir()
	if err := osWriteFile(filepath.Join(dir, "p.js"), `var cp = require("child_process"); cp.fork("./x.js");`, 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, dir, "p.js")
	if r.code == 0 {
		t.Fatal("fork started a program without --allow-process")
	}
	if !strings.Contains(r.stderr, "ERR_CHILD_PROCESS_BLOCKED") {
		t.Fatalf("stderr %q does not name the refusal", r.stderr)
	}
}
