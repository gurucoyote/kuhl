package nodejs_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	kuhlnode "github.com/gurucoyote/kuhl/internal/nodejs"
)

// TestStdinLeftoverDoesNotStealTheNextRun: a run that ends while its reader is
// inside Read must not keep the descriptor. Otherwise the leftover reader wakes
// on the NEXT run's bytes and drops them (its host.Go answers false), and the
// second run waits for input that was already eaten - exactly the failure an
// embedding host shows, where many scripts share one stdin.
//
// The first run resumes stdin and never ends by itself, so the run ends on its
// timeout with a read in flight. The bytes written afterwards belong to the
// second run and have to arrive there.
func TestStdinLeftoverDoesNotStealTheNextRun(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	out1 := filepath.Join(t.TempDir(), "first")
	f1, err := os.Create(out1)
	if err != nil {
		t.Fatal(err)
	}
	defer f1.Close()
	first := kuhlnode.Run(kuhlnode.Options{
		Filename: "[eval]",
		Source:   `process.stdin.resume(); process.stdin.on("data", function () {});`,
		Stdin:    r,
		Stdout:   f1,
		Stderr:   f1,
		Timeout:  400 * time.Millisecond,
	})
	if first == 0 {
		t.Fatal("the first run was supposed to end on its timeout")
	}
	if _, err := w.Write([]byte("second\n")); err != nil {
		t.Fatalf("write for the second run: %v", err)
	}
	out2 := filepath.Join(t.TempDir(), "second")
	f2, err := os.Create(out2)
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	second := kuhlnode.Run(kuhlnode.Options{
		Filename: "[eval]",
		// pause() in the handler: node keeps a flowing stdin open too (measured),
		// so the script has to let go for the run to end.
		Source:  `process.stdin.once("data", function (d) { console.log("second:" + d.toString().trim()); process.stdin.pause(); });`,
		Stdin:   r,
		Stdout:  f2,
		Stderr:  f2,
		Timeout: 5 * time.Second,
	})
	got, _ := os.ReadFile(out2)
	if second != 0 {
		t.Fatalf("second run exit %d: %q", second, got)
	}
	if string(got) != "second:second\n" {
		t.Fatalf("the second run did not get its bytes: %q", got)
	}
}

// runOnStdin runs src with r as its stdin and returns the exit code and what
// the script wrote to stdout and stderr.
func runOnStdin(t *testing.T, r *os.File, src string, timeout time.Duration) (int, string) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	code := kuhlnode.Run(kuhlnode.Options{Filename: "[eval]", Source: src, Stdin: r, Stdout: out, Stderr: out, Timeout: timeout})
	got, _ := os.ReadFile(out.Name())
	return code, string(got)
}

// TestStdinEOFThenNextRun: a run that read its stdin to the end must leave the
// file as it found it. The next run on the same file sees the end again and
// gets its 'end' instead of waiting until its timeout.
func TestStdinEOFThenNextRun(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := w.Write([]byte("a\n")); err != nil {
		t.Fatal(err)
	}
	w.Close()
	src := `var n = 0; process.stdin.on("data", function (d) { n += d.length; });
process.stdin.on("end", function () { console.log("end " + n); });`
	if code, got := runOnStdin(t, r, src, 10*time.Second); code != 0 || got != "end 2\n" {
		t.Fatalf("first run: exit %d, %q", code, got)
	}
	if code, got := runOnStdin(t, r, src, 10*time.Second); code != 0 || got != "end 0\n" {
		t.Fatalf("second run: exit %d, %q", code, got)
	}
}

// TestStdinPausedRunHandsOverTheRest: a run that pauses with a full buffer and
// ends leaves the rest of the pipe to the next run - in order, nothing lost,
// nothing twice. What the first run took is the chunk it saw plus what its
// stream had buffered; its 'exit' handler reports that, and no chunk can reach
// the stream after it.
func TestStdinPausedRunHandsOverTheRest(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	input := make([]byte, 300<<10)
	for i := range input {
		input[i] = byte(i % 251)
	}
	go func() {
		_, _ = w.Write(input)
		w.Close()
	}()
	code, got := runOnStdin(t, r, `var n = 0;
process.stdin.once("data", function (d) { n = d.length; process.stdin.pause(); setTimeout(function () {}, 300); });
process.on("exit", function () { console.log(n + process.stdin.readableLength); });`, 10*time.Second)
	took, err := strconv.Atoi(strings.TrimSpace(got))
	if code != 0 || err != nil || took <= 0 || took >= len(input) {
		t.Fatalf("first run: exit %d, %q", code, got)
	}
	code, got = runOnStdin(t, r, `process.stdin.on("data", function (d) { process.stdout.write(d); });`, 10*time.Second)
	if code != 0 {
		t.Fatalf("second run: exit %d, %d bytes", code, len(got))
	}
	if !bytes.Equal([]byte(got), input[took:]) {
		t.Fatalf("second run got %d bytes, want the %d after the first run's %d", len(got), len(input)-took, took)
	}
}
