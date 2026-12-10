package nodejs_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPlaywrightCoreLoads: a bundled library written for Node loads under kuhl,
// and its entry points are functions. playwright-core is the buyer: it requires
// net, tls, zlib, dns, constants, http2, module, async_hooks and readline while
// it loads, and every one of them used to stop the load.
//
// The package is installed into a temp dir and never committed: it is large, it
// has a licence of its own, and its version is exactly what this test is about.
func TestPlaywrightCoreLoads(t *testing.T) {
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm is not installed: playwright-core cannot be fetched")
	}
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"name":"probe","version":"1.0.0","private":true}`)

	install := exec.Command(npm, "install", "--offline", "--no-save", "--no-audit", "--no-fund", "playwright-core@1.49.1")
	install.Dir = dir
	if out, err := install.CombinedOutput(); err != nil {
		t.Skipf("playwright-core@1.49.1 is not in the npm cache (%v): %s", err, strings.TrimSpace(string(out)))
	}

	script := `
var pw = require("playwright-core");
var net = require("net");
console.log("launch:" + typeof pw.chromium.launch);
console.log("version:" + require("playwright-core/package.json").version);
var s = net.connect(1, "127.0.0.1");
s.on("error", function (e) { console.log("net-err:" + (e.code || e.message)); });
console.log("net:" + typeof s.write);
`
	r := runEnv(t, dir, []string{"NODE_PATH=" + filepath.Join(dir, "node_modules")}, "-e", script)
	if r.code != 0 {
		t.Fatalf("kuhl could not load playwright-core: code %d, stderr %q", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "launch:function") {
		t.Fatalf("chromium.launch is not a function: %q", r.stdout)
	}
	// The socket layer is real since the net client: net.connect hands back a
	// socket with write and reports the refused port as an error event.
	if !strings.Contains(r.stdout, "net:function") {
		t.Fatalf("net.connect did not return a writable socket: %q", r.stdout)
	}
}

// TestDynamicImportInARequiredFile: the loader rewrites import() so a bundle with
// one such call still parses, and the call resolves through require() - a file
// that needs a package kuhl does not have rejects with the module error.
func TestDynamicImportInARequiredFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lib.js"), []byte(`
module.exports = function () {
  return import("kerberos");
};
`), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `
var f = require("./lib.js");
f().then(function () { console.log("resolved"); }, function (e) { console.log("refused:" + e.message); });
`
	r := run(t, dir, "-e", script)
	if r.code != 0 {
		t.Fatalf("loading the file failed: code %d, stderr %q", r.code, r.stderr)
	}
	if !strings.Contains(r.stdout, "refused:Cannot find module 'kerberos'") {
		t.Fatalf("the rejection did not carry the module error: %q", r.stdout)
	}
}
