package nodejs_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPlaywrightLaunchesChromium is the abnahme: a script a user would write,
// run as it is. playwright-core starts Chromium over descriptors 3 and 4, opens
// a page, evaluates in it, reads an element and closes the browser.
//
// Two things it needs from the machine, and it skips with the reason when either
// is missing: the package in the npm cache, and a Chromium binary.
func TestPlaywrightLaunchesChromium(t *testing.T) {
	npm, err := exec.LookPath("npm")
	if err != nil {
		t.Skip("npm is not installed")
	}
	chromium := findChromium()
	if chromium == "" {
		t.Skip("no chromium binary (KUHL_CHROMIUM, chromium, google-chrome, chromium-browser)")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"probe","version":"1.0.0","private":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	install := exec.Command(npm, "install", "--offline", "--no-save", "--no-audit", "--no-fund", "playwright-core@1.49.1")
	install.Dir = dir
	if out, err := install.CombinedOutput(); err != nil {
		t.Skipf("playwright-core@1.49.1 is not in the npm cache (%v): %s", err, strings.TrimSpace(string(out)))
	}

	script := `
var chromium = require("playwright-core").chromium;
chromium.launch({ executablePath: process.env.KUHL_CHROMIUM, args: ["--no-sandbox"] }).then(async function (browser) {
  var page = await browser.newPage();
  await page.goto("data:text/html,<title>knoten</title><h1>Salto</h1>");
  console.log("title:" + (await page.title()));
  console.log("math:" + (await page.evaluate("1+1")));
  console.log("h1:" + (await page.locator("h1").innerText()));
  await browser.close();
  console.log("closed");
}, function (e) {
  console.error("launch failed: " + e.message);
  process.exit(1);
});
`
	r := runEnv(t, dir, []string{
		"NODE_PATH=" + filepath.Join(dir, "node_modules"),
		"KUHL_CHROMIUM=" + chromium,
	}, "--allow-process", chromium, "-e", script)

	if r.code != 0 {
		t.Fatalf("kuhl exited %d, stderr %q", r.code, r.stderr)
	}
	for _, want := range []string{"title:knoten", "math:2", "h1:Salto", "closed"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("missing %q in the output: %q (stderr %q)", want, r.stdout, r.stderr)
		}
	}
}

// findChromium looks for a Chromium the way a user would have one.
func findChromium() string {
	if v := os.Getenv("KUHL_CHROMIUM"); v != "" {
		return v
	}
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// TestBufferIndexOf keeps the cause of the dead browser start: indexOf answered
// -1 for everything, so Playwright never found the end of a message.
func TestBufferIndexOf(t *testing.T) {
	r := run(t, t.TempDir(), "-e", `
var b = Buffer.from("a\0b");
console.log([b.indexOf("\0"), b.indexOf("b"), b.indexOf("a"), b.indexOf("z"), b.includes("b"), b.includes("z")].join(","));
var c = Buffer.from([1, 0, 2]);
console.log([c.indexOf(0), c.indexOf(Buffer.from([2]))].join(","));
`)
	// The values are node's: Buffer.from([1,0,2]).indexOf(0) is 1, not 0.
	want := "1,2,0,-1,true,false\n1,2\n"
	if r.stdout != want {
		t.Fatalf("indexOf: %q, want %q", r.stdout, want)
	}
}

var _ = time.Now
