package nodejs_test

import (
	"os"
	"path/filepath"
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
