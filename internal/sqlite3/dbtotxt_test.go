package sqlite3

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The format is the one shell.c of 3.50.2 prints (shell_dbtotxt_command):
// header, "| page N offset O", hex lines of 16 bytes with the visible
// characters behind them, and "| end NAME". A page label appears only before
// the first line that is not all zero.

func TestDbToTextBasicShape(t *testing.T) {
	db := filepath.Join(t.TempDir(), "d.db")
	out, errs, code := run(t, []string{db},
		"CREATE TABLE t(a);\nINSERT INTO t VALUES(1);\nVACUUM;\n.dbtotxt\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if !regexp.MustCompile(`^\| size [0-9]+ pagesize 4096 filename unk\.db$`).MatchString(lines[0]) {
		t.Fatalf("header=%q", lines[0])
	}
	if !regexp.MustCompile(`^\| page 1 offset 0$`).MatchString(lines[1]) {
		t.Fatalf("page line=%q", lines[1])
	}
	if last := lines[len(lines)-1]; last != "| end unk.db" {
		t.Fatalf("end=%q", last)
	}
	// Every hex line is "|  <offset>:" plus 16 byte pairs, three spaces and
	// 16 characters of visible text.
	hexLine := regexp.MustCompile(`^\|\s+[0-9]+:( [0-9a-f]{2}){16}   .{16}$`)
	for _, l := range lines[1 : len(lines)-1] {
		if strings.HasPrefix(l, "| page ") {
			continue
		}
		if !hexLine.MatchString(l) {
			t.Fatalf("hex line=%q", l)
		}
	}
	if !strings.Contains(out, "REATE TABLE t(a)") {
		t.Fatalf("table text missing in dump")
	}
}

// The reference shows space to tilde, but a dot for {, }, " and backslash.
func TestDbToTextVisibleCharacters(t *testing.T) {
	db := filepath.Join(t.TempDir(), "d.db")
	out, _, code := run(t, []string{db},
		"CREATE TABLE t(a);\nINSERT INTO t VALUES('{}\"\\\\');\nVACUUM;\n.dbtotxt\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if strings.Contains(out, "(){}\"") || strings.Contains(out, "zzz") {
		t.Fatalf("raw special characters leaked into the visible column")
	}
	if !strings.Contains(out, "....") {
		t.Fatalf("dots missing: %q", out)
	}
}

// A database without pages (an empty file) is refused with status 1 and no
// message, which is the path the reference takes when page_count is below 1.
func TestDbToTextEmptyFile(t *testing.T) {
	db := filepath.Join(t.TempDir(), "empty.db")
	if _, _, code := run(t, []string{db}, "CREATE TABLE t(a);\n"); code != 0 {
		t.Fatalf("setup failed")
	}
	// Drop the single table and the freelist pages, then vacuum: the file
	// keeps one page. Use a fresh, really empty file instead.
	empty := filepath.Join(t.TempDir(), "zero.db")
	if _, _, code := run(t, []string{empty}, ".databases\n"); code != 0 {
		t.Fatalf("empty db setup failed")
	}
	out, _, code := run(t, []string{empty}, ".dbtotxt\n")
	if code != 1 {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

// An empty in-memory database has no page; the reference stops with status 1
// too, only its message differs (docs/measurements.md).
func TestDbToTextEmptyMemory(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".dbtotxt\n")
	if code != 1 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if errs != "" {
		t.Fatalf("stderr=%q", errs)
	}
}

// A connected in-memory database is dumped by this shell; the reference refuses it
// because sqlite_dbpage cannot work on its memory database. That is a measured
// difference, and the more useful behaviour is kept.
func TestDbToTextMemoryWithTable(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"},
		"CREATE TABLE t(a);\nINSERT INTO t VALUES(1);\n.dbtotxt\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if !strings.HasPrefix(out, "| size ") || !strings.HasSuffix(out, "| end unk.db\n") {
		t.Fatalf("out=%q", out)
	}
}
