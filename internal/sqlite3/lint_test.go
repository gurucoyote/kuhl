package sqlite3

import (
	"strings"
	"testing"
)

// TestIntckReportsZeroErrors checks the shape of the answer on a healthy file.
// The number of steps is the engine's and is not compared to the reference's
// (docs/measurements.md).
func TestIntckReportsZeroErrors(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, "CREATE TABLE t(a);\n.intck 100\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if !strings.HasSuffix(strings.TrimSpace(out), "steps, 0 errors") {
		t.Fatalf("out=%q", out)
	}
}

// TestIntckUsage names the missing argument.
func TestIntckUsage(t *testing.T) {
	for _, script := range []string{".intck\n", ".intck 0\n", ".intck bogus\n"} {
		_, errs, code := run(t, []string{":memory:"}, script)
		if code != 1 || !strings.Contains(errs, "Usage: .intck STEPS_PER_UNLOCK") {
			t.Fatalf("%q: code=%d stderr=%q", script, code, errs)
		}
	}
}

// TestLintFkeyIndexesSuggestion covers the one line the reference prints for a
// foreign key that no index starts with, and that an existing index silences it.
func TestLintFkeyIndexesSuggestion(t *testing.T) {
	setup := `CREATE TABLE p(a INT, b INT, PRIMARY KEY(a,b));
CREATE TABLE c(x INT, y INT, FOREIGN KEY(x,y) REFERENCES p(a,b));
CREATE TABLE d(x INT, FOREIGN KEY(x) REFERENCES p(a));
CREATE INDEX d_x ON d(x);
`
	out, errs, code := run(t, []string{":memory:"}, setup+".lint fkey-indexes\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	want := "CREATE INDEX 'c_x_y' ON 'c'('x', 'y'); --> p(a,b)\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}

	// Only an index that starts with the whole key silences it: one on (x) alone
	// does not, and neither does the reference.
	out, _, _ = run(t, []string{":memory:"}, setup+"CREATE INDEX c_x ON c(x);\n.lint fkey-indexes\n")
	if out != want {
		t.Fatalf("index on (x) alone: out=%q", out)
	}
	out, _, _ = run(t, []string{":memory:"}, setup+"CREATE INDEX c_x_y ON c(x, y);\n.lint fkey-indexes\n")
	if out != "" {
		t.Fatalf("after index out=%q", out)
	}
}

// TestLintUsage prints the reference's help text and exits 0.
func TestLintUsage(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".lint\n")
	if code != 0 || out != "" {
		t.Fatalf("code=%d out=%q", code, out)
	}
	for _, want := range []string{"Usage lint sub-command", "fkey-indexes"} {
		if !strings.Contains(errs, want) {
			t.Fatalf("stderr=%q lacks %q", errs, want)
		}
	}
}
