package nodejs_test

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gurucoyote/kuhl/kpm"
)

// TestPlaywright165LaunchesChromium is the full path for a modern Playwright:
// install 1.65, transpile it with kpm (async generators), and the browser start
// works under kuhl. It needs three things from the machine and skips with the
// reason when one is missing: npm with 1.65.2 in the cache, and a Chromium.
//
// This is the counterpart of TestPlaywrightLaunchesChromium, which uses 1.49.1
// because that version loads without the copy. Both must hold: the pinned old
// version is the shortcut, this is the real thing.
func TestPlaywright165LaunchesChromium(t *testing.T) {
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
	install := exec.Command(npm, "install", "--offline", "--no-save", "--no-audit", "--no-fund", "playwright-core@1.65.2")
	install.Dir = dir
	if out, err := install.CombinedOutput(); err != nil {
		t.Skipf("playwright-core@1.65.2 is not in the npm cache (%v): %s", err, strings.TrimSpace(string(out)))
	}

	outR, outW := pipePair(t)
	errR, errW := pipePair(t)
	copyTo := filepath.Join(dir, "copy", "playwright-core")
	code := kpm.Main([]string{"transpile", "--src", filepath.Join(dir, "node_modules", "playwright-core"), "--out", copyTo}, outW, errW)
	_ = outW.Close()
	_ = errW.Close()
	_, _ = io.ReadAll(outR)
	stderr, _ := io.ReadAll(errR)
	if code != 0 {
		t.Fatalf("kpm transpile exited %d: %s", code, strings.TrimSpace(string(stderr)))
	}

	script := `
var chromium = require("./copy/playwright-core").chromium;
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
	r := runEnv(t, dir, []string{"KUHL_CHROMIUM=" + chromium}, "--allow-process", chromium, "-e", script)
	if r.code != 0 {
		t.Fatalf("kuhl exited %d, stderr %q", r.code, r.stderr)
	}
	for _, want := range []string{"title:knoten", "math:2", "h1:Salto", "closed"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("missing %q in the output: %q (stderr %q)", want, r.stdout, r.stderr)
		}
	}
}

func TestTextEncoderEncodeInto(t *testing.T) {
	r := run(t, testdata, "encode_into.js")
	if r.code != 0 {
		t.Fatalf("kuhl exited %d: %s", r.code, r.stderr)
	}
	want := "ascii1 read=1 written=1 bytes=97\n" +
		"ae1 read=0 written=0 bytes=0\n" +
		"ae2 read=1 written=2 bytes=195,164\n" +
		"emoji3 read=0 written=0 bytes=0,0,0\n" +
		"emoji4 read=2 written=4 bytes=240,159,152,128\n" +
		"mix4 read=2 written=3 bytes=97,195,164,0\n" +
		"mix5 read=2 written=3 bytes=97,195,164,0,0\n"
	if r.stdout != want {
		t.Fatalf("encodeInto answers\n  got  %q\n  want %q", r.stdout, want)
	}
}

// TestWebAPIWhatLibrariesUse pins the behaviour of the global types Playwright
// and other libraries construct while they load. Each line is a claim a user
// would make about them.
func TestWebAPIWhatLibrariesUse(t *testing.T) {
	r := run(t, t.TempDir(), "-e", `
var out = [];
var h = new Headers({"Content-Type": "text/plain"});
h.append("X-Thing", "a");
h.append("x-thing", "b");
out.push(h.get("content-type"), h.get("X-THING"), h.has("nope"), String(h.get("nope")));
var blob = new Blob(["ab", "cd"], { type: "TEXT/Plain" });
out.push(blob.size, blob.type);
var c = new AbortController();
var seen = 0;
c.signal.addEventListener("abort", function () { seen++; });
c.abort();
c.abort();
out.push(c.signal.aborted, seen);
var res = new Response(JSON.stringify({ x: 7 }), { status: 201, headers: { "content-type": "application/json" } });
out.push(res.ok, res.status, res.headers.get("content-type"));
res.json().then(function (j) {
  out.push(j.x);
  out.push(URL.canParse("https://example.org/x"), URL.canParse("not a url"));
  var ts = new TransformStream({
    transform: function (chunk, controller) { controller.enqueue(String(chunk).toUpperCase()); },
  });
  var reader = ts.readable.getReader();
  var writer = ts.writable.getWriter();
  writer.write("ab");
  writer.close();
  return reader.read().then(function (first) {
    out.push(first.value);
    return reader.read();
  }).then(function (end) {
    out.push(end.done);
    var enc = new TextEncoder();
    var dec = new TextDecoder("utf-8");
    out.push(enc.encode("ä").length, dec.decode(new Uint8Array([195, 164])));
    console.log(out.join("|"));
  });
}).catch(function (e) {
  console.error(String(e && e.message || e));
  process.exit(1);
});
`)
	if r.code != 0 {
		t.Fatalf("kuhl exited %d: %s", r.code, r.stderr)
	}
	want := "text/plain|a, b|false|null|4|text/plain|true|1|true|201|application/json|7|true|false|AB|true|2|ä"
	if r.stdout != want+"\n" {
		t.Fatalf("Web API answers\n  got  %q\n  want %q", r.stdout, want)
	}
}
