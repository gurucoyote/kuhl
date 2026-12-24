package nodejs_test

// Tests for the surface that came with the move towards Node 26's line:
// process.getBuiltinModule, util.parseArgs, fs.glob, the global WebSocket and
// node:test. Every script here also runs under real node in TestSameAsRealNode
// or is compared with node's own TAP output, so a drift is visible from both
// sides.

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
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
		"exclude: .,a.txt,b.txt,c.js,\u00fc1.txt",
		"types: d:sub",
		"prefix: sub/d.txt",
		"prefixdeep: sub/deep/e.js",
		"parent: ../globtest/c.js",
		"normalized: c.js",
		"dotstar: .dot.txt",
		"dotdir: .hid/h.js",
		"dotafterglobstar: ",
		"unicode: \u00fc1.txt",
		"slash: sub",
		"dirsonly: sub",
		"exarray: .,c.js",
		"exdir: .,a.txt,b.txt,c.js,sub,sub/d.txt,\u00fc1.txt",
		"exdirent: c.js",
		"parentpath: sub/deep|true|e.js,|true|c.js",
		"absolute: 3",
		"promises: a.txt,b.txt,sub/d.txt,\u00fc1.txt",
	}
	for i := range lines {
		lines[i] = strings.ReplaceAll(lines[i], "/", sep)
	}
	wantLines(t, r.stdout, lines)
}

// TestStreamModes: objectMode counts chunks, setEncoding decodes across chunk
// borders, a 'readable' listener pulls the stream; also run against node.
func TestStreamModes(t *testing.T) {
	r := run(t, testdata, "stream_modes.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	wantLines(t, r.stdout, []string{
		"objahead 5 str 5 push true",
		"split \"\u20acx|\" 3",
		"late string \"h\u00e9llo\" 0",
		"flowing false",
		"readable abc true",
		"objreadable 1,2,3",
		"iterate p q,s",
	})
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

// tapPoint matches a TAP test point; the indentation is the nesting depth.
var tapPoint = regexp.MustCompile(`^(\s*)(not )?ok \d+ - `)

// tapCounter matches the summary counters node and kuhl print at the end.
var tapCounter = regexp.MustCompile(`^# (tests|suites|pass|fail|cancelled|skipped|todo) (\d+)$`)

// parseTAP keeps what two runs of the same file must agree on: the test points
// (indent, verdict, number, name, directive) and the counters. YAML blocks,
// stack lines and duration_ms are left out.
func parseTAP(out string) (points []string, counters map[string]string) {
	counters = map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, " \r")
		if tapPoint.MatchString(line) {
			points = append(points, line)
		} else if m := tapCounter.FindStringSubmatch(line); m != nil {
			counters[m[1]] = m[2]
		}
	}
	return points, counters
}

// TestNodeTestRunner runs each node:test scenario under kuhl, checks the
// counters and exit code it must produce, and then compares test points,
// counters and exit code with real node (TAP, since stdout is not a terminal).
func TestNodeTestRunner(t *testing.T) {
	type counts struct{ tests, suites, pass, fail, cancelled, skipped, todo int }
	scenarios := []struct {
		file string
		code int
		want counts
	}{
		{"node_test_runner.js", 1, counts{tests: 10, suites: 1, pass: 7, fail: 1, skipped: 1, todo: 1}},
		{"node_test_pending.js", 1, counts{tests: 2, pass: 1, cancelled: 1}},
		{"node_test_toplevel.js", 0, counts{tests: 2, pass: 2}},
		{"node_test_nested.js", 0, counts{tests: 4, suites: 2, pass: 4}},
		{"node_test_subtests.js", 1, counts{tests: 6, pass: 4, fail: 2}},
		{"node_test_todo.js", 0, counts{tests: 6, suites: 1, skipped: 1, todo: 5}},
		{"node_test_before_throws.js", 1, counts{tests: 3, suites: 1, pass: 1, cancelled: 2}},
		{"node_test_context.js", 1, counts{tests: 10, pass: 8, fail: 1, cancelled: 1}},
	}
	real, _ := exec.LookPath("node")
	for _, sc := range scenarios {
		t.Run(sc.file, func(t *testing.T) {
			r := run(t, testdata, sc.file)
			points, got := parseTAP(r.stdout)
			if r.code != sc.code {
				t.Errorf("exit code %d, want %d (stderr %q)", r.code, sc.code, r.stderr)
			}
			w := sc.want
			for name, n := range map[string]int{"tests": w.tests, "suites": w.suites, "pass": w.pass,
				"fail": w.fail, "cancelled": w.cancelled, "skipped": w.skipped, "todo": w.todo} {
				if got[name] != strconv.Itoa(n) {
					t.Errorf("# %s %q, want %d", name, got[name], n)
				}
			}
			if len(points) == 0 {
				t.Errorf("no test points")
			}
			if t.Failed() {
				t.Fatalf("kuhl output:\n%s\nstderr:\n%s", r.stdout, r.stderr)
			}

			if real == "" {
				t.Skip("node not installed: kuhl checked alone, no comparison")
			}
			cmd := exec.Command(real, sc.file)
			cmd.Dir = testdata
			out, err := cmd.Output()
			code := 0
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			} else if err != nil {
				t.Fatalf("running node: %v", err)
			}
			nodePoints, nodeCounters := parseTAP(string(out))
			if code != r.code {
				t.Errorf("exit code: kuhl %d, node %d", r.code, code)
			}
			if !reflect.DeepEqual(got, nodeCounters) {
				t.Errorf("counters: kuhl %v, node %v", got, nodeCounters)
			}
			if !reflect.DeepEqual(points, nodePoints) {
				t.Errorf("test points differ\nkuhl:\n%s\nnode:\n%s",
					strings.Join(points, "\n"), strings.Join(nodePoints, "\n"))
			}
		})
	}
}
