package kuhl_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gurucoyote/kuhl"
)

func runCLI(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return runWithName(t, "kuhl", args...)
}

func runWithName(t *testing.T, name string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	in, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	code = kuhl.Command(args, in, outW, errW, name)
	outW.Close()
	errW.Close()
	outB, _ := io.ReadAll(outR)
	errB, _ := io.ReadAll(errR)
	outR.Close()
	errR.Close()
	return string(outB), string(errB), code
}

// node -p runs the code as a script and prints the value of its last
// expression, so a declaration followed by an expression works. Wrapping the
// whole argument in parentheses made every semicolon a syntax error.
func TestPrintEvaluatesStatements(t *testing.T) {
	cases := []struct{ code, want string }{
		{"1+1", "2\n"},
		{"1+1; 2+2", "4\n"},
		{"const a = 2; a * 3", "6\n"},
		{`"text"`, "text\n"},
	}
	for _, c := range cases {
		out, errs, code := runCLI(t, "-p", c.code)
		if code != 0 {
			t.Errorf("-p %q: exit %d, stderr %q", c.code, code, errs)
			continue
		}
		if out != c.want {
			t.Errorf("-p %q: stdout %q, want %q", c.code, out, c.want)
		}
	}
}

// TestRunCommandExitCodes: kuhl run answers with 0 for green, 1 for a failed
// test, 9 for a bad invocation, and it does not touch a file called "run".
func TestRunCommandExitCodes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(filepath.Join(dir, "environments"), 0o755)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	// A collection with one passing request.
	write("bruno.json", `{"version":"1","name":"cli","type":"collection"}`)
	write(filepath.Join("environments", "Local.bru"), "vars {\n  host: "+srv.URL+"\n}\n")
	write("01-ok.bru", `meta {
  name: ok
  type: http
  seq: 1
}

get {
  url: {{host}}/ok
  body: none
  auth: none
}

tests {
  test("200", function () { expect(res.status).to.equal(200); });
}
`)
	if _, stderr, code := runCLI(t, "run", dir, "--env", "Local"); code != 0 {
		t.Fatalf("green run exit %d: %s", code, stderr)
	}

	// The same file with a wrong expectation is red.
	write("02-bad.bru", `meta {
  name: bad
  type: http
  seq: 2
}

get {
  url: {{host}}/bad
  body: none
  auth: none
}

tests {
  test("wrong", function () { expect(res.status).to.equal(404); });
}
`)
	stdout, _, code := runCLI(t, "run", dir, "--env", "Local")
	if code != 1 {
		t.Fatalf("failing run exit %d, want 1", code)
	}
	if !strings.Contains(stdout, "FAIL  wrong") {
		t.Fatalf("the failing test is not named:\n%s", stdout)
	}

	// Bad invocations answer 9 and explain themselves.
	if _, stderr, code := runCLI(t, "run"); code != 9 || !strings.Contains(stderr, "needs a collection directory") {
		t.Fatalf("missing directory: exit %d, %s", code, stderr)
	}
	if _, stderr, code := runCLI(t, "run", dir, "--nope"); code != 9 || !strings.Contains(stderr, "unknown option") {
		t.Fatalf("unknown option: exit %d, %s", code, stderr)
	}
	if stdout, _, code := runCLI(t, "run", "--help"); code != 0 || !strings.Contains(stdout, "kuhl run") {
		t.Fatalf("help: exit %d, %s", code, stdout)
	}
}

// TestRunIsAScriptWhenAFileIsCalledRun: a file named "run" must keep working as
// a script, so the subcommand never takes over a path.
func TestRunIsAScriptWhenAFileIsCalledRun(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "run"), []byte(`console.log("script");`), 0o644); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)
	stdout, _, code := runCLI(t, "run")
	if code != 0 || !strings.Contains(stdout, "script") {
		t.Fatalf("exit %d, stdout %q: a file named run was treated as the subcommand", code, stdout)
	}
}

// The shell rides in this binary under two names: started as "sqlite3" (a
// symlink) and as "kuhl sqlite3". Both have to answer the C shell's command
// line, and the error lines name sqlite3, not the runtime.
func TestSQLite3Shell(t *testing.T) {
	db := filepath.Join(t.TempDir(), "t.db")
	args := []string{db, "create table t(a); insert into t values(7), (8); select a from t;"}
	out, errs, code := runWithName(t, "sqlite3", args...)
	if code != 0 {
		t.Fatalf("symlink name: exit %d, stderr %q", code, errs)
	}
	if out != "7\n8\n" {
		t.Fatalf("symlink name: stdout %q", out)
	}
	out, errs, code = runCLI(t, "sqlite3", db, "select count(*) from t;")
	if code != 0 {
		t.Fatalf("kuhl sqlite3: exit %d, stderr %q", code, errs)
	}
	if out != "2\n" {
		t.Fatalf("kuhl sqlite3: stdout %q", out)
	}
	out, errs, code = runWithName(t, "sqlite3", "-version")
	if code != 0 || errs != "" || !strings.HasPrefix(out, "3.") {
		t.Fatalf("-version: stdout %q, stderr %q, exit %d", out, errs, code)
	}
	_, errs, _ = runWithName(t, "sqlite3", db, ".nonsense")
	if !strings.Contains(errs, "not supported by sqlite3") {
		t.Fatalf("unknown dot command: stderr %q", errs)
	}
}
