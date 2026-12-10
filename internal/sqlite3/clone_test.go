package sqlite3

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCloneCopiesSchemaAndRows proves .clone writes a database that holds the
// same rows as the source, and that the second call refuses a file that exists.
func TestCloneCopiesSchemaAndRows(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.db")
	dst := filepath.Join(dir, "dst.db")

	script := `CREATE TABLE t(id INTEGER PRIMARY KEY, v TEXT);
CREATE INDEX ti ON t(v);
INSERT INTO t(v) VALUES('x'),('y');
`
	if _, errs, code := run(t, []string{src}, script); code != 0 {
		t.Fatalf("setup: code=%d stderr=%q", code, errs)
	}

	out, errs, code := run(t, []string{src}, ".clone "+dst+"\n")
	if code != 0 || errs != "" {
		t.Fatalf("clone: code=%d stderr=%q", code, errs)
	}
	if out != "t... done\nti... done\n" {
		t.Fatalf("clone out=%q", out)
	}

	copied, errs, code := run(t, []string{dst}, "SELECT v FROM t ORDER BY id;\n")
	if code != 0 || errs != "" {
		t.Fatalf("read copy: code=%d stderr=%q", code, errs)
	}
	if copied != "x\ny\n" {
		t.Fatalf("copied rows=%q", copied)
	}

	// A second .clone must not overwrite, and says so in the reference's words.
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("target missing: %v", err)
	}
	_, errs, code = run(t, []string{src}, ".clone "+dst+"\n")
	if code != 0 || !strings.Contains(errs, "already exists") {
		t.Fatalf("second clone: code=%d stderr=%q", code, errs)
	}
}

// TestCloneUsage names the missing argument.
func TestCloneUsage(t *testing.T) {
	_, errs, code := run(t, []string{":memory:"}, ".clone\n.clone a b\n")
	if code != 1 || strings.Count(errs, "Usage: .clone FILENAME") != 2 {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
}
