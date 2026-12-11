package nodejs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestReadStreamRangeDoesNotLoadTheFile: createReadStream with start/end read
// the whole file and cut the range out of it, so 100 bytes of a 512 MB file
// cost 512 MB. A sparse file keeps the test cheap on disk.
func TestReadStreamRangeDoesNotLoadTheFile(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "big.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(512 << 20); err != nil {
		t.Fatal(err)
	}
	f.Close()
	r := run(t, dir, "-e", `
var fs = require("fs");
var before = process.memoryUsage().rss, n = 0;
fs.createReadStream("big.bin", { start: 0, end: 99 })
  .on("data", function (c) { n += c.length; })
  .on("end", function () {
    var grew = process.memoryUsage().rss - before;
    console.log("bytes:" + n + " small:" + (grew < (128 << 20)));
  });
`)
	if got := strings.TrimSpace(r.stdout); got != "bytes:100 small:true" {
		t.Fatalf("got %q, stderr %q", got, r.stderr)
	}
}

// TestReadableDrainsManyChunks: the buffer was emptied with Array.shift, which
// is O(n) in goja; 20000 pushed chunks took six seconds to drain (node: 22 ms).
func TestReadableDrainsManyChunks(t *testing.T) {
	start := time.Now()
	r := run(t, t.TempDir(), "-e", `
var Readable = require("stream").Readable;
var r = new Readable({ read: function () {} });
for (var i = 0; i < 20000; i++) r.push("x");
var n = 0;
r.on("data", function (c) { n += c.length; });
r.on("end", function () { console.log("bytes:" + n); });
r.push(null);
`)
	if got := strings.TrimSpace(r.stdout); got != "bytes:20000" {
		t.Fatalf("got %q, stderr %q", got, r.stderr)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("draining 20000 chunks took %v", d)
	}
}
