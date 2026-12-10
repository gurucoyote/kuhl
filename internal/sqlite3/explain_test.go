package sqlite3

import (
	"strings"
	"testing"
)

// The explain form is measured against 3.50.2: fixed widths
// 4, 13, 4, 4, 4, 13, 2, 13; the header is cut to its width, values are not.

func TestExplainOnDrawsFixedWidths(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".explain on\nSELECT 1 AS a, 2 AS bb;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	want := "a     bb           \n----  -------------\n1     2\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

// A bare EXPLAIN is already drawn in explain form: the shell starts in auto.
func TestExplainAutoIsTheDefault(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, "EXPLAIN SELECT 1;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	lines := strings.Split(out, "\n")
	if len(lines) < 3 {
		t.Fatalf("out=%q", out)
	}
	if lines[0] != "addr  opcode         p1    p2    p3    p4             p5  comment      " {
		t.Fatalf("header=%q", lines[0])
	}
	if lines[1] != "----  -------------  ----  ----  ----  -------------  --  -------------" {
		t.Fatalf("rule=%q", lines[1])
	}
}

func TestExplainAutoDrawsQueryPlanAsTree(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, "EXPLAIN QUERY PLAN SELECT 1;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if out != "QUERY PLAN\n`--SCAN CONSTANT ROW\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestExplainOffReturnsToList(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".explain on\n.explain off\nSELECT 1 AS a;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if out != "1\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestExplainBadValueSwitchesOff(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".explain banana\nSELECT 5;\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if errs != "ERROR: Not a boolean value: \"banana\". Assuming \"no\".\n" {
		t.Fatalf("stderr=%q", errs)
	}
	if out != "5\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestExplainCutsEveryColumnAfterTheEighth(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"},
		".explain on\nSELECT 1 AS c1,2 AS c2,3 AS c3,4 AS c4,5 AS c5,6 AS c6,7 AS c7,8 AS c8,9 AS c9;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 4 {
		t.Fatalf("out=%q", out)
	}
	if lines[0] != "c1    c2             c3    c4    c5    c6             c7  c8           " {
		t.Fatalf("header=%q", lines[0])
	}
	if lines[2] != "1     2              3     4     5     6              7   8" {
		t.Fatalf("row=%q", lines[2])
	}
}

func TestExplainShowLine(t *testing.T) {
	out, _, code := run(t, []string{":memory:"}, ".explain auto\n.show\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(out, "     explain: auto\n") {
		t.Fatalf("out=%q", out)
	}
	out, _, _ = run(t, []string{":memory:"}, ".explain on\n.show\n")
	if !strings.Contains(out, "     explain: on\n") || !strings.Contains(out, "        mode: explain\n") {
		t.Fatalf("out=%q", out)
	}
}

// The reference prints "off" for explain once a mode other than explain is
// active again (measured), even though its own setting is still on.
func TestExplainShowIsOffAfterAnotherMode(t *testing.T) {
	out, _, _ := run(t, []string{":memory:"}, ".explain on\n.mode list\n.show\n")
	if !strings.Contains(out, "     explain: off\n") {
		t.Fatalf("out=%q", out)
	}
}

func TestShowReportsEqp(t *testing.T) {
	out, _, _ := run(t, []string{":memory:"}, ".eqp on\n.show\n")
	if !strings.Contains(out, "         eqp: on\n") {
		t.Fatalf("out=%q", out)
	}
}

func TestSqlKeywords(t *testing.T) {
	cases := []struct {
		sql  string
		n    int
		want string
	}{
		{"select 1", 1, "SELECT"},
		{"  \n\tEXPLAIN select 1", 1, "EXPLAIN"},
		{"/* note */ explain query plan select 1", 3, "EXPLAIN QUERY PLAN"},
		{"-- note\nexplain select 1", 2, "EXPLAIN SELECT"},
		{"/* a /* b */ select", 1, "SELECT"},
		{"", 1, ""},
	}
	for _, c := range cases {
		got := strings.Join(sqlKeywords(c.sql, c.n), " ")
		if got != c.want {
			t.Fatalf("sqlKeywords(%q, %d)=%q want %q", c.sql, c.n, got, c.want)
		}
	}
}
