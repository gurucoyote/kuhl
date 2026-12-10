//go:build linux || darwin

package nodejs_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestReadFileKeepsTimersRunning: fs.readFile, its promise form and fs.stat did
// their I/O on the loop, so a slow read froze every timer. The FIFO is a read
// that takes as long as the test wants: each writer holds one open for 300 ms.
func TestReadFileKeepsTimersRunning(t *testing.T) {
	dir := t.TempDir()
	// One FIFO per read: a writer that reopens the same FIFO can race the
	// reader's close and hand both writes to the first read.
	for _, name := range []string{"slow1", "slow2"} {
		fifo := filepath.Join(dir, name)
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Skip("no fifo:", err)
		}
		go func() {
			w, err := os.OpenFile(fifo, os.O_WRONLY, 0)
			if err != nil {
				return
			}
			time.Sleep(300 * time.Millisecond)
			_, _ = w.WriteString("hi")
			w.Close()
		}()
	}
	r := run(t, dir, "-e", `
var fs = require("fs");
var ticks = 0;
var iv = setInterval(function () { ticks++; }, 5);
fs.stat("slow1", function (err, st) {
  console.log("stat:" + (err ? err.code : st.isFile()));
});
fs.readFile("slow1", "utf8", function (err, data) {
  console.log("callback:" + data + " ticked:" + (ticks > 5));
  ticks = 0;
  fs.promises.readFile("slow2", "utf8").then(function (data) {
    clearInterval(iv);
    console.log("promise:" + data + " ticked:" + (ticks > 5));
  });
});
`)
	want := "stat:false\ncallback:hi ticked:true\npromise:hi ticked:true\n"
	if r.stdout != want {
		t.Fatalf("got %q, want %q, stderr %q", r.stdout, want, r.stderr)
	}
}
