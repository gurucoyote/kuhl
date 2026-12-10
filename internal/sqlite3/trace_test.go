package sqlite3

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestTraceDefaultPrintsStatements(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".trace stdout\nSELECT 1;\nCREATE TABLE t(a);\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	want := "SELECT 1;\n1\nCREATE TABLE t(a);\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

// The statement on the command line has no semicolon; the trace line adds one,
// as the reference does.
func TestTraceAddsMissingSemicolon(t *testing.T) {
	out, _, code := run(t, []string{"-cmd", ".trace stdout", ":memory:", "SELECT 1"}, "")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if out != "SELECT 1;\n1\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestTraceExpandedReplacesNullParameters(t *testing.T) {
	out, _, code := run(t, []string{":memory:"},
		".trace stdout --expanded\nCREATE TABLE t(a);\nINSERT INTO t VALUES(?1);\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(out, "INSERT INTO t VALUES(NULL);\n") {
		t.Fatalf("out=%q", out)
	}
}

// --row prints the statement once per returned row, and prints nothing for a
// statement that returns none (the engine runs statements of its own there).
func TestTraceRowPerRow(t *testing.T) {
	out, _, code := run(t, []string{":memory:"},
		".trace stdout --row\nCREATE TABLE t(a);\nINSERT INTO t VALUES(1),(2);\nSELECT a FROM t;\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	want := "SELECT a FROM t;\n1\nSELECT a FROM t;\n2\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

func TestTraceProfileFormat(t *testing.T) {
	out, _, code := run(t, []string{":memory:"}, ".trace stdout --profile\nSELECT 1;\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	// The number is a measurement and varies; the shape is what counts.
	re := regexp.MustCompile(`^1\nSELECT 1; -- [0-9]+ ns\n$`)
	if !re.MatchString(out) {
		t.Fatalf("out=%q", out)
	}
}

func TestTraceOff(t *testing.T) {
	out, _, code := run(t, []string{":memory:"}, ".trace stdout\n.trace off\nSELECT 7;\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if out != "7\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestTraceUnknownOption(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".trace stdout --nope\n")
	if code != 1 {
		t.Fatalf("code=%d", code)
	}
	if out != "" || errs != "Unknown option \"--nope\" on \".trace\"\n" {
		t.Fatalf("out=%q stderr=%q", out, errs)
	}
}

// A target that cannot be opened is reported and leaves the trace alone.
func TestTraceMissingFile(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".trace nodir/x\nSELECT 1;\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if errs != "Error: cannot open \"nodir/x\"\n" {
		t.Fatalf("stderr=%q", errs)
	}
	if out != "1\n" {
		t.Fatalf("out=%q", out)
	}
}

// A ".trace" without arguments brings back the default statement mask; the
// target survives.
func TestTraceNoArgumentResetsMask(t *testing.T) {
	out, _, code := run(t, []string{":memory:"}, ".trace stdout --profile\n.trace\nSELECT 6;\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if out != "SELECT 6;\n6\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestTraceFileTarget(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "tr.log")
	out, errs, code := run(t, []string{":memory:"}, ".trace "+file+"\nSELECT 5;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if out != "5\n" {
		t.Fatalf("out=%q", out)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "SELECT 5;\n" {
		t.Fatalf("file=%q", data)
	}
}

// .open starts a new connection; the reference traces nothing there until
// .trace is given again.
func TestTraceStopsAfterOpen(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "other.db")
	out, errs, code := run(t, []string{filepath.Join(dir, "first.db")},
		".trace stdout\n.open "+other+"\nSELECT 1;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if out != "1\n" {
		t.Fatalf("out=%q", out)
	}
}
