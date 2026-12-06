package nodejs_test

// These tests call the package instead of the binary: what an embedding host
// gets from kuhl is one function with its own streams, and that is the part
// which has to hold.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gurucoyote/kuhl"
)

// tempStreams opens three files a run can use as its process streams.
func tempStreams(t *testing.T) (in, out, errFile *os.File, dir string) {
	t.Helper()
	dir = t.TempDir()
	in, err := os.Create(filepath.Join(dir, "in"))
	if err != nil {
		t.Fatal(err)
	}
	out, err = os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	errFile, err = os.Create(filepath.Join(dir, "err"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		in.Close()
		out.Close()
		errFile.Close()
	})
	return in, out, errFile, dir
}

func read(t *testing.T, f *os.File) string {
	t.Helper()
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestRunUsesTheGivenStreams is the embedding contract: console.log goes to
// the stdout file the caller passed, errors to its stderr file, and the
// process streams point there too.
func TestRunUsesTheGivenStreams(t *testing.T) {
	in, out, errFile, _ := tempStreams(t)
	code := kuhl.Run(kuhl.Options{
		Source: `
console.log("auf stdout");
console.error("auf stderr");
process.stdout.write("direkt\n");
console.log("tty", require("tty").isatty(1));
`,
		Filename: "[embed]",
		Argv:     []string{"kuhl"},
		Stdin:    in,
		Stdout:   out,
		Stderr:   errFile,
	})
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, read(t, errFile))
	}
	got := read(t, out)
	want := "auf stdout\ndirekt\ntty false\n"
	if got != want {
		t.Errorf("stdout %q, want %q", got, want)
	}
	if e := read(t, errFile); e != "auf stderr\n" {
		t.Errorf("stderr %q", e)
	}
}

// TestRunReturnsExitCode: process.exit ends the run, not the process, and the
// code comes back to the caller.
func TestRunReturnsExitCode(t *testing.T) {
	in, out, errFile, _ := tempStreams(t)
	code := kuhl.Run(kuhl.Options{
		Source: `console.log("vorher"); process.exit(7);`,
		Argv:   []string{"kuhl"},
		Stdin:  in,
		Stdout: out,
		Stderr: errFile,
	})
	if code != 7 {
		t.Fatalf("code %d, want 7 (stdout %q, stderr %q)", code, read(t, out), read(t, errFile))
	}
}

// TestRunTwiceInOneProcess: two runs back to back in one process see no state
// from each other, which is what a multicall binary does all day.
func TestRunTwiceInOneProcess(t *testing.T) {
	in, out, errFile, _ := tempStreams(t)
	first := kuhl.Run(kuhl.Options{
		Source: `globalThis.leak = "erster"; console.log(require("stream") ? "stream da" : "nein");`,
		Argv:   []string{"kuhl"},
		Stdin:  in, Stdout: out, Stderr: errFile,
	})
	second := kuhl.Run(kuhl.Options{
		Source: `console.log(typeof globalThis.leak);`,
		Argv:   []string{"kuhl"},
		Stdin:  in, Stdout: out, Stderr: errFile,
	})
	if first != 0 || second != 0 {
		t.Fatalf("codes %d %d, stderr %q", first, second, read(t, errFile))
	}
	lines := strings.Split(strings.TrimSpace(read(t, out)), "\n")
	if len(lines) != 2 || lines[0] != "stream da" || lines[1] != "undefined" {
		t.Fatalf("output %q, want [\"stream da\" \"undefined\"]", lines)
	}
}

// TestCommandReadsStdin uses the command line with the caller's stdin file.
func TestCommandReadsStdin(t *testing.T) {
	in, out, errFile, _ := tempStreams(t)
	if _, err := in.WriteString(`console.log("aus stdin", process.argv.slice(2).join(","));`); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	code := kuhl.Command([]string{"-", "a", "b"}, in, out, errFile, "kuhl")
	if code != 0 {
		t.Fatalf("code %d, stderr %q", code, read(t, errFile))
	}
	if got := read(t, out); got != "aus stdin a,b\n" {
		t.Fatalf("stdout %q", got)
	}
}
