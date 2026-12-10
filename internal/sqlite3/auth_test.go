package sqlite3

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"modernc.org/libc"
	sqlite "modernc.org/sqlite/lib"
)

func TestAuthPrintsDecisionsOnStdout(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".auth ON\nSELECT 1;\n.auth OFF\nSELECT 2;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	want := "authorizer: SELECT NULL NULL NULL NULL\n1\n2\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

func TestAuthUsage(t *testing.T) {
	for _, args := range []string{".auth\n", ".auth on extra\n"} {
		out, errs, code := run(t, []string{":memory:"}, args)
		if code != 1 {
			t.Fatalf("%q: code=%d", args, code)
		}
		if out != "" || errs != "Usage: .auth ON|OFF\n" {
			t.Fatalf("%q: out=%q stderr=%q", args, out, errs)
		}
	}
}

func TestAuthBadValue(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".auth banana\nSELECT 1;\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if errs != "ERROR: Not a boolean value: \"banana\". Assuming \"no\".\n" {
		t.Fatalf("stderr=%q", errs)
	}
	if out != "1\n" {
		t.Fatalf("out=%q", out)
	}
}

// .open starts a new connection, and the reference's new connection has no
// authorizer: the lines stop until .auth is given again.
func TestAuthStopsAfterOpen(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.db")
	other := filepath.Join(dir, "other.db")
	out, errs, code := run(t, []string{first}, ".auth ON\n.open "+other+"\nSELECT 1;\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if out != "1\n" {
		t.Fatalf("out=%q", out)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("other.db not created: %v", err)
	}
}

// The line format is the reference's: the action name, then four arguments,
// NULL for an absent one and C-quoted strings otherwise.
func TestAuthLineFormat(t *testing.T) {
	var buf bytes.Buffer
	p := &printer{w: bufio.NewWriter(&buf)}
	table, _ := libc.CString(`we"ird`)
	column, _ := libc.CString("a\nb")
	p.authLine(sqlite.SQLITE_READ, table, column, 0, 0)
	p.authLine(sqlite.SQLITE_SELECT, 0, 0, 0, 0)
	p.w.Flush()
	want := "authorizer: READ \"we\\\"ird\" \"a\\nb\" NULL NULL\n" +
		"authorizer: SELECT NULL NULL NULL NULL\n"
	if buf.String() != want {
		t.Fatalf("got %q want %q", buf.String(), want)
	}
}

// A callback without a registered printer must fail closed.
func TestAuthTrampolineFailsClosed(t *testing.T) {
	if rc := authTrampoline(nil, 0, int32(sqlite.SQLITE_SELECT), 0, 0, 0, 0); rc != int32(sqlite.SQLITE_DENY) {
		t.Fatalf("rc=%d want DENY", rc)
	}
}

func TestAuthActionNames(t *testing.T) {
	if len(authActionNames) != 33 {
		t.Fatalf("len=%d", len(authActionNames))
	}
	if authActionNames[0] != "CREATE_INDEX" || authActionNames[32] != "RECURSIVE" {
		t.Fatalf("first=%q last=%q", authActionNames[0], authActionNames[32])
	}
	// The middle entries are taken from the constants rather than typed.
	if authActionNames[sqlite.SQLITE_READ-1] != "READ" || authActionNames[sqlite.SQLITE_TRANSACTION-1] != "TRANSACTION" {
		t.Fatalf("READ or TRANSACTION misplaced")
	}
	if got := strings.Join(authActionNames[23:25], ","); got != "ATTACH,DETACH" {
		t.Fatalf("attach/detach at %q", got)
	}
}
