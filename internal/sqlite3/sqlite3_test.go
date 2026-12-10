package sqlite3

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, args []string, stdin string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errb bytes.Buffer
	code = Run(args, strings.NewReader(stdin), &out, &errb)
	return out.String(), errb.String(), code
}

func TestSelectFromCommandLine(t *testing.T) {
	out, errs, code := run(t, []string{":memory:", "select 1"}, "")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if out != "1\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestMultipleStatementsAndRows(t *testing.T) {
	out, _, code := run(t, []string{":memory:",
		"create table t(x); insert into t values(1),(2); select x from t order by x"}, "")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if out != "1\n2\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestHeadersSeparatorNullvalue(t *testing.T) {
	out, _, code := run(t, []string{"-header", "-separator", ";", "-nullvalue", "NULL", ":memory:",
		"select 1 as id, null as note"}, "")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	want := "id;note\n1;NULL\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

func TestCSVQuoting(t *testing.T) {
	out, _, code := run(t, []string{"-csv", ":memory:", `select 'a,b', 'q"x', 'plain'`}, "")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	want := "\"a,b\",\"q\"\"x\",plain\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

func TestLineMode(t *testing.T) {
	out, _, code := run(t, []string{"-line", ":memory:", "select 1 as a, 'x' as b"}, "")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	want := "    a = 1\n    b = x\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

func TestBlobAndNull(t *testing.T) {
	out, _, code := run(t, []string{":memory:", `select x'410042', null, ''`}, "")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	want := "A||\n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

func TestStdinBatch(t *testing.T) {
	in := "create table t(x);\ninsert into t values(7);\nselect x from t;\n"
	out, _, code := run(t, []string{":memory:"}, in)
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if out != "7\n" {
		t.Fatalf("out=%q", out)
	}
}

func TestStdinWithoutSemicolonRuns(t *testing.T) {
	out, _, code := run(t, []string{":memory:"}, "select 9\n")
	if code != 0 || out != "9\n" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestParseErrorNamesLine(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, "select 1;\nselect * from nope;\n")
	if code != 1 {
		t.Fatalf("code=%d", code)
	}
	if out != "1\n" {
		t.Fatalf("out=%q", out)
	}
	if !strings.Contains(errs, "Parse error near line 2: no such table: nope") {
		t.Fatalf("stderr=%q", errs)
	}
}

func TestRuntimeErrorUsesSQLErrorCode(t *testing.T) {
	out, errs, code := run(t, []string{":memory:",
		"create table u(a unique); insert into u values(1); insert into u values(1)"}, "")
	if code != 19 {
		t.Fatalf("code=%d stderr=%q out=%q", code, errs, out)
	}
	if !strings.Contains(errs, "Error: stepping, UNIQUE constraint failed: u.a (19)") {
		t.Fatalf("stderr=%q", errs)
	}
}

func TestReadonlyWriteExitsWithEights(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "x.db")
	if _, _, code := run(t, []string{db, "create table t(a)"}, ""); code != 0 {
		t.Fatalf("setup code=%d", code)
	}
	_, errs, code := run(t, []string{"-readonly", db, "create table u(a)"}, "")
	if code != 8 {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
}

func TestMissingDatabaseError(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "no", "x.db")
	_, errs, code := run(t, []string{missing, "select 1"}, "")
	if code != 1 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errs, "unable to open database") {
		t.Fatalf("stderr=%q", errs)
	}
}

func TestUnknownOptionListsFlags(t *testing.T) {
	_, errs, code := run(t, []string{"-nope", ":memory:"}, "")
	if code != 2 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errs, "unknown option: -nope") || !strings.Contains(errs, "-readonly") {
		t.Fatalf("stderr=%q", errs)
	}
}

func TestUnsupportedDotCommand(t *testing.T) {
	_, errs, code := run(t, []string{":memory:"}, ".nonsense\n")
	if code != 2 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errs, ".nonsense: not supported by sqlite3") {
		t.Fatalf("stderr=%q", errs)
	}
}

func TestHelpAndVersion(t *testing.T) {
	out, _, code := run(t, []string{"-help"}, "")
	if code != 0 || !strings.Contains(out, "Usage: sqlite3") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	out, _, code = run(t, []string{"-version"}, "")
	if code != 0 || !strings.HasPrefix(out, "3.") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	out, _, code = run(t, []string{":memory:"}, ".version\n.quit\n")
	if code != 0 || !strings.Contains(out, "3.") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestQuitWithCode(t *testing.T) {
	_, _, code := run(t, []string{":memory:"}, ".exit 3\n")
	if code != 3 {
		t.Fatalf("code=%d", code)
	}
}

func TestBailStopsAfterError(t *testing.T) {
	out, _, code := run(t, []string{"-bail", ":memory:"}, "select * from nope;\nselect 1;\n")
	if code != 1 {
		t.Fatalf("code=%d", code)
	}
	if out != "" {
		t.Fatalf("out=%q", out)
	}
}

func TestCmdRunsBeforeStdin(t *testing.T) {
	out, _, code := run(t, []string{"-cmd", "create table t(x)", "-cmd", "insert into t values(5)", ":memory:"},
		"select x from t;\n")
	if code != 0 || out != "5\n" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestInitFile(t *testing.T) {
	dir := t.TempDir()
	init := filepath.Join(dir, "init.sql")
	if err := os.WriteFile(init, []byte("create table t(x);\ninsert into t values(6);\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, code := run(t, []string{"-init", init, ":memory:"}, "select x from t;\n")
	if code != 0 || out != "6\n" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestModes(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"-header", "-column", ":memory:", "select 1 as id, 'Ada' as name"},
			"id  name\n--  ----\n1   Ada \n"},
		{[]string{"-table", ":memory:", "select 1 as id, 'Ada' as name"},
			"+----+------+\n| id | name |\n+----+------+\n| 1  | Ada  |\n+----+------+\n"},
		{[]string{"-box", ":memory:", "select 1 as id"},
			"┌────┐\n│ id │\n├────┤\n│ 1  │\n└────┘\n"},
		{[]string{"-markdown", ":memory:", "select 1 as id"},
			"| id |\n|----|\n| 1  |\n"},
		{[]string{"-json", ":memory:", `select 1 as id, 'a"b' as t, null as n`},
			`[{"id":1,"t":"a\"b","n":null}]` + "\n"},
		{[]string{"-quote", ":memory:", "select 1, 'a''b', null, x'00'"},
			"1,'a''b',NULL,X'00'\n"},
		{[]string{"-cmd", ".mode insert t", ":memory:", "select 1, 'a''b', x'00'"},
			"INSERT INTO t VALUES(1,'a''b',X'00');\n"},
		{[]string{"-html", ":memory:", "select 'a<b'"},
			"<TR><TD>a&lt;b</TD>\n</TR>\n"},
		{[]string{"-ascii", ":memory:", "select 1, 'x'"},
			"1\x1fx\x1e"},
	}
	for _, c := range cases {
		out, errs, code := run(t, c.args, "")
		if code != 0 || errs != "" {
			t.Fatalf("%v: code=%d stderr=%q", c.args, code, errs)
		}
		if out != c.want {
			t.Fatalf("%v: out=%q want %q", c.args, out, c.want)
		}
	}
}

func TestDotCommands(t *testing.T) {
	out, _, code := run(t, []string{"-cmd", ".mode column", "-cmd", ".width 4 0", "-cmd", ".headers on", ":memory:",
		"select 1 as id, 'x' as name"}, "")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	want := "id    name\n----  ----\n1     x   \n"
	if out != want {
		t.Fatalf("out=%q want %q", out, want)
	}
}

func TestOutputAndOnce(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "out.txt")
	out, _, code := run(t, []string{":memory:"}, ".output "+f+"\nselect 1 as a;\n.output\nselect 2 as b;\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if out != "2\n" {
		t.Fatalf("stdout=%q", out)
	}
	data, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "1\n" {
		t.Fatalf("file=%q", data)
	}
	f2 := filepath.Join(dir, "once.txt")
	out, _, code = run(t, []string{":memory:"}, ".once "+f2+"\nselect 3 as c;\nselect 4 as d;\n")
	if code != 0 || out != "4\n" {
		t.Fatalf("code=%d out=%q", code, out)
	}
	data, _ = os.ReadFile(f2)
	if string(data) != "3\n" {
		t.Fatalf("once file=%q", data)
	}
}

func TestSeparatorAndNullvalue(t *testing.T) {
	out, _, code := run(t, []string{"-cmd", ".separator , ;", "-cmd", ".nullvalue NULL", ":memory:",
		"select 1, null"}, "")
	if code != 0 || out != "1,NULL;" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestEmptyResultPrintsNoTable(t *testing.T) {
	out, _, code := run(t, []string{"-table", ":memory:", "select 1 as a where 0"}, "")
	if code != 0 || out != "" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestUnknownModeIsRejected(t *testing.T) {
	_, errs, code := run(t, []string{":memory:"}, ".mode nope\n")
	if code != 1 || !strings.Contains(errs, "unknown mode") {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
}

func TestTablesSchemaShow(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "d.db")
	if _, _, code := run(t, []string{db, "CREATE TABLE users(id INTEGER PRIMARY KEY, name TEXT); CREATE VIEW v AS SELECT id FROM users;"}, ""); code != 0 {
		t.Fatalf("setup code=%d", code)
	}
	out, errs, code := run(t, []string{db, ".tables"}, "")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if !strings.Contains(out, "users") || !strings.Contains(out, "v") {
		t.Fatalf("tables=%q", out)
	}
	out, _, _ = run(t, []string{db, ".schema"}, "")
	if !strings.Contains(out, "CREATE TABLE users") || !strings.Contains(out, "/* v(id) */;") {
		t.Fatalf("schema=%q", out)
	}
	out, _, _ = run(t, []string{db, ".databases"}, "")
	if !strings.Contains(out, "main: "+db+" r/w") {
		t.Fatalf("databases=%q", out)
	}
	out, _, _ = run(t, []string{db, ".show"}, "")
	// The reference prints the name as given, not its base (measured).
	if !strings.Contains(out, "filename: "+db) || !strings.Contains(out, "colseparator: \"|\"") {
		t.Fatalf("show=%q", out)
	}
}

func TestDumpAndRestore(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "s.db")
	if _, _, code := run(t, []string{src, "CREATE TABLE t(a INTEGER, b TEXT, c BLOB); INSERT INTO t VALUES(1,'x''y',x'00ff'),(2,NULL,'');"}, ""); code != 0 {
		t.Fatalf("setup code=%d", code)
	}
	out, errs, code := run(t, []string{src, ".dump"}, "")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	for _, want := range []string{"BEGIN TRANSACTION;", "INSERT INTO t VALUES(1,'x''y',X'00ff');", "INSERT INTO t VALUES(2,NULL,'');", "COMMIT;"} {
		if !strings.Contains(out, want) {
			t.Fatalf("dump misses %q in %q", want, out)
		}
	}
	dst := filepath.Join(dir, "r.db")
	if _, _, code := run(t, []string{dst}, out); code != 0 {
		t.Fatalf("replay code=%d", code)
	}
	got, _, _ := run(t, []string{dst, "SELECT count(*) FROM t"}, "")
	if got != "2\n" {
		t.Fatalf("count=%q", got)
	}
}

func TestImportCSV(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "in.csv")
	if err := os.WriteFile(csvPath, []byte("id,name\n10,Ada\n11,\"a,b\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, "i.db")
	out, errs, code := run(t, []string{"-cmd", ".mode csv", "-cmd", ".import " + csvPath + " imp", db, "SELECT * FROM imp ORDER BY id"}, "")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if out != "10,Ada\n11,\"a,b\"\n" {
		t.Fatalf("rows=%q", out)
	}
	schema, _, _ := run(t, []string{db, ".schema imp"}, "")
	if !strings.Contains(schema, `CREATE TABLE IF NOT EXISTS "imp"(`) {
		t.Fatalf("schema=%q", schema)
	}
}

func TestBackupRestore(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "b.db")
	if _, _, code := run(t, []string{db, "CREATE TABLE t(a); INSERT INTO t VALUES(1),(2);"}, ""); code != 0 {
		t.Fatalf("setup code=%d", code)
	}
	copyPath := filepath.Join(dir, "c.db")
	if _, errs, code := run(t, []string{"-cmd", ".backup " + copyPath, db, "DELETE FROM t"}, ""); code != 0 {
		t.Fatalf("backup code=%d stderr=%q", code, errs)
	}
	out, _, _ := run(t, []string{copyPath, "SELECT count(*) FROM t"}, "")
	if out != "2\n" {
		t.Fatalf("copy count=%q", out)
	}
	out, errs, code := run(t, []string{"-cmd", ".restore " + copyPath, db, "SELECT count(*) FROM t"}, "")
	if code != 0 || out != "2\n" {
		t.Fatalf("restore code=%d out=%q stderr=%q", code, out, errs)
	}
}

func TestReadScript(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "rd.db")
	script := filepath.Join(dir, "s.sql")
	if err := os.WriteFile(script, []byte(".headers on\n.mode csv\nSELECT 1 AS a;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, code := run(t, []string{db, ".read " + script}, "")
	if code != 0 || out != "a\r\n1\r\n" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestParameterBinding(t *testing.T) {
	out, errs, code := run(t, []string{"-cmd", ".parameter set :name Ada", ":memory:", "SELECT :name"}, "")
	if code != 0 || errs != "" || out != "Ada\n" {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, errs)
	}
	out, _, _ = run(t, []string{"-cmd", ".parameter set :name Ada", ":memory:", ".parameter list"}, "")
	if out != ":name = Ada\n" {
		t.Fatalf("list=%q", out)
	}
}

func TestWidthWrapsColumn(t *testing.T) {
	out, errs, code := run(t, []string{"-header", "-column", "-cmd", ".width 2 6", ":memory:", "SELECT 1 AS id, 'abcdefgh' AS v"}, "")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	want := "id  v     \n--  ------\n1   abcdef\n    gh    \n"
	if out != want {
		t.Fatalf("out=%q want=%q", out, want)
	}
}

// .limit with no arguments lists the limits this engine really has. The
// reference shell is built from 3.50.2 and shows twelve of them, this engine is
// 3.54.1 and has three more; hiding those would answer "unknown limit" for a
// limit that is enforced (docs/measurements.md, acmesh-hggz).
func TestLimitListIsPaddedOneColumn(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".limit\n")
	if code != 0 || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(sqliteLimits) {
		t.Fatalf("%d lines, want %d:\n%s", len(lines), len(sqliteLimits), out)
	}
	for i, line := range lines {
		if len(line) <= limitNameWidth || line[limitNameWidth] != ' ' {
			t.Fatalf("line %d is not padded to %d: %q", i, limitNameWidth, line)
		}
		if got := strings.TrimSpace(line[:limitNameWidth]); got != sqliteLimits[i].name {
			t.Fatalf("line %d names %q, want %q", i, got, sqliteLimits[i].name)
		}
	}
	if !strings.Contains(out, "like_pattern_length 50000\n") {
		t.Fatalf("padded like_pattern_length row missing:\n%s", out)
	}
}

// Reading one limit answers the name in lower case whatever the caller typed,
// and a value is clamped to what the engine accepts: ".limit length 5" answers
// 30, exactly like the reference (golden case 065).
func TestLimitSetAndClamp(t *testing.T) {
	out, _, code := run(t, []string{":memory:"}, ".limit LENGTH 5\n")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.HasSuffix(out, " length 30\n") {
		t.Fatalf("out=%q", out)
	}
	out, _, _ = run(t, []string{":memory:"}, ".limit length abc\n")
	if !strings.HasSuffix(out, " length 30\n") {
		t.Fatalf("garbage value: out=%q", out)
	}
	// -1 asks for the value and changes nothing, like the reference.
	out, _, _ = run(t, []string{":memory:"}, ".limit trigger_depth -3\n")
	if !strings.HasSuffix(out, " trigger_depth 1000\n") {
		t.Fatalf("negative value: out=%q", out)
	}
}

// .timeout is silent, and a value the engine cannot parse counts as zero, which
// is the atoi behaviour of the reference (golden case 070).
func TestTimeoutIsSilent(t *testing.T) {
	out, errs, code := run(t, []string{":memory:"}, ".timeout 5000\n.timeout abc\n.timeout\nSELECT 1;\n")
	if code != 0 || errs != "" || out != "1\n" {
		t.Fatalf("code=%d out=%q stderr=%q", code, out, errs)
	}
}

func TestAtoiCLikeC(t *testing.T) {
	for in, want := range map[string]int{
		"5000": 5000, " 42": 42, "-3": -3, "+7": 7, "abc": 0, "": 0, "12abc": 12, "1 2": 1,
	} {
		if got := atoiC(in); got != want {
			t.Fatalf("atoiC(%q)=%d want %d", in, got, want)
		}
	}
}
