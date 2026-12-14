package nodejs_test

// Tests for the surface that came with the move towards Node 26's line:
// process.getBuiltinModule, util.parseArgs, fs.glob, the global WebSocket and
// node:test. Every script here also runs under real node in TestSameAsRealNode
// or is compared with node's own counters, so a drift is visible from both
// sides.

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func wantLines(t *testing.T, got string, want []string) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), len(want), got)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d:\n got %q\nwant %q", i+1, lines[i], want[i])
		}
	}
}

func TestGetBuiltinModule(t *testing.T) {
	r := run(t, testdata, "process_builtin_module.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	wantLines(t, r.stdout, []string{
		"fs same: true",
		"node: prefix: true",
		"fs/promises: function",
		"path: true",
		"unknown: undefined",
		"relative: undefined",
		"no argument: TypeError",
	})
}

func TestParseArgs(t *testing.T) {
	r := run(t, testdata, "util_parseargs.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	for _, line := range []string{
		`long string => {"values":{"foo":"bar"},"positionals":[]}`,
		`inline value => {"values":{"foo":"bar"},"positionals":[]}`,
		`short attached => {"values":{"foo":"bar"},"positionals":[]}`,
		`bundled booleans => {"values":{"a":true,"b":true},"positionals":[]}`,
		`many => {"values":{"inc":[true,true,true]},"positionals":[]}`,
		`defaults => {"values":{"foo":"baz"},"positionals":[]}`,
		`twice => {"values":{"foo":"b"},"positionals":[]}`,
		`after terminator => {"values":{"foo":true},"positionals":["--bar"]}`,
		`unknown strict => error ERR_PARSE_ARGS_UNKNOWN_OPTION`,
		`unexpected positional => error ERR_PARSE_ARGS_UNEXPECTED_POSITIONAL`,
		`missing value => error ERR_PARSE_ARGS_INVALID_OPTION_VALUE`,
		`boolean with value => error ERR_PARSE_ARGS_INVALID_OPTION_VALUE`,
	} {
		if !strings.Contains(r.stdout, line) {
			t.Errorf("missing line %q in:\n%s", line, r.stdout)
		}
	}
}

func TestGlob(t *testing.T) {
	r := run(t, testdata, "fs_glob.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	// Paths arrive with the platform separator: the comparison script and node
	// agree on that, only this expectation has to speak the same language.
	sep := string(filepath.Separator)
	lines := []string{
		"star: c.js",
		"deep: c.js,sub/deep/e.js",
		"question: a.txt,b.txt",
		"class: a.txt,b.txt",
		"brace: a.txt,b.txt",
		"exclude: .,a.txt,b.txt,c.js",
		"types: d:sub",
		"absolute: 2",
		"promises: a.txt,b.txt,sub/d.txt",
	}
	for i := range lines {
		lines[i] = strings.ReplaceAll(lines[i], "/", sep)
	}
	wantLines(t, r.stdout, lines)
}

func TestWebSocketGlobal(t *testing.T) {
	r := run(t, testdata, "websocket_global.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	wantLines(t, r.stdout, []string{
		"open, readyState 1 url ok true",
		"message: hallo vom server string",
		"message: echo:von der anderen seite string",
		"close: 1000 fertig",
	})
}

// TestNodeTestRunner: the counters of our runner against node's own. The
// reporter's layout differs (node prints the spec reporter), so the numbers are
// what gets compared - exactly the part a CI run reads.
func TestNodeTestRunner(t *testing.T) {
	r := run(t, testdata, "node_test_runner.js")
	if r.code != 1 {
		t.Fatalf("a failing test must end the run with 1, got %d (stderr %q)", r.code, r.stderr)
	}
	for _, line := range []string{
		"# tests 10", "# suites 1", "# pass 7", "# fail 1", "# skipped 1", "# todo 1",
	} {
		if !strings.Contains(r.stdout, line+"\n") {
			t.Errorf("missing %q in:\n%s", line, r.stdout)
		}
	}

	real, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	out, err := exec.Command(real, filepath.Join(testdata, "node_test_runner.js")).CombinedOutput()
	if err == nil {
		t.Fatal("node did not fail the run, although a test fails")
	}
	text := string(out)
	// node prints the spec reporter on a terminal and TAP otherwise, so the
	// same counter arrives as "ℹ tests 10" or "# tests 10".
	for _, pair := range [][2]string{
		{"tests", "10"}, {"pass", "7"}, {"fail", "1"},
	} {
		if !strings.Contains(text, "ℹ "+pair[0]+" "+pair[1]) && !strings.Contains(text, "# "+pair[0]+" "+pair[1]+"\n") {
			t.Errorf("node disagrees on %s:\n%s", pair[0], text)
		}
	}
}
