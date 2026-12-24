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
		"number: TypeError ERR_INVALID_ARG_TYPE",
		"test bare: undefined",
		"node:sqlite: function",
		"sqlite bare: undefined",
		"kuhl's own: undefined,undefined,undefined,undefined,undefined,undefined",
		"require sqlite: MODULE_NOT_FOUND",
		"require node:chai: ERR_UNKNOWN_BUILTIN_MODULE",
	})
}

// node:test answers with the prefix (loading it here would end the shared
// script above with an empty test report, so it is asked on its own).
func TestGetBuiltinModuleNodeTest(t *testing.T) {
	r := run(t, testdata, "-e", `console.log("same=" + (process.getBuiltinModule("node:test") === require("node:test")))`)
	if r.code != 0 || !strings.HasPrefix(r.stdout, "same=true\n") {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestParseArgs(t *testing.T) {
	r := run(t, testdata, "util_parseargs.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	// node 22.20's answers; TestSameAsRealNode compares the same script live.
	wantLines(t, r.stdout, []string{
		`long boolean => {"values":{"foo":true},"positionals":[]} nullproto true`,
		`long string => {"values":{"foo":"bar"},"positionals":[]} nullproto true`,
		`inline value => {"values":{"foo":"bar"},"positionals":[]} nullproto true`,
		`short value => {"values":{"foo":"bar"},"positionals":[]} nullproto true`,
		`short attached => {"values":{"foo":"bar"},"positionals":[]} nullproto true`,
		`bundled booleans => {"values":{"a":true,"b":true},"positionals":[]} nullproto true`,
		`many => {"values":{"inc":[true,true,true]},"positionals":[]} nullproto true`,
		`defaults => {"values":{"foo":"baz"},"positionals":[]} nullproto true`,
		`positionals => {"values":{},"positionals":["a","b"]} nullproto true`,
		`after terminator => {"values":{"foo":true},"positionals":["--bar"]} nullproto true`,
		`unknown strict => error TypeError ERR_PARSE_ARGS_UNKNOWN_OPTION "Unknown option '--nope'"`,
		`unknown loose => {"values":{"nope":true},"positionals":["x"]} nullproto true`,
		`unexpected positional => error TypeError ERR_PARSE_ARGS_UNEXPECTED_POSITIONAL "Unexpected argument 'x'. This command does not take positional arguments"`,
		`missing value => error TypeError ERR_PARSE_ARGS_INVALID_OPTION_VALUE "Option '--foo <value>' argument missing"`,
		`boolean with value => error TypeError ERR_PARSE_ARGS_INVALID_OPTION_VALUE "Option '--foo' does not take an argument"`,
		`twice => {"values":{"foo":"b"},"positionals":[]} nullproto true`,
		`tokens => {"values":{"foo":"v"},"positionals":["pos"],"tokens":[{"kind":"option","name":"foo","rawName":"-f","index":0,"value":"v","inlineValue":false},{"kind":"positional","index":2,"value":"pos"}]} nullproto true`,
		`negative number => error TypeError ERR_PARSE_ARGS_UNKNOWN_OPTION "Unknown option '-5'. To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- \"-5\""`,
		`dash alone => {"values":{},"positionals":["-"]} nullproto true`,
		`tokens after terminator => {"values":{"foo":true},"positionals":["a","b"],"tokens":[{"kind":"option","name":"foo","rawName":"--foo","index":0},{"kind":"option-terminator","index":1},{"kind":"positional","index":2,"value":"a"},{"kind":"positional","index":3,"value":"b"}]} nullproto true`,
		`tokens inline => {"values":{"foo":"bar","b":true},"positionals":[],"tokens":[{"kind":"option","name":"foo","rawName":"--foo","index":0,"value":"bar","inlineValue":true},{"kind":"option","name":"b","rawName":"--b","index":1}]} nullproto true`,
		`tokens short group => {"values":{"a":true,"f":"y"},"positionals":[],"tokens":[{"kind":"option","name":"a","rawName":"-a","index":0},{"kind":"option","name":"f","rawName":"-f","index":0,"value":"x","inlineValue":true},{"kind":"option","name":"f","rawName":"-f","index":1,"value":"y","inlineValue":false}]} nullproto true`,
		`order parsed then defaults => {"values":{"a":true,"d":"dv","m":["x"]},"positionals":[]} nullproto true`,
		`multiple default replaced => {"values":{"m":["y","z"]},"positionals":[]} nullproto true`,
		`loose value with dash => {"values":{"foo":"-5"},"positionals":[]} nullproto true`,
		`loose string at end => {"values":{"foo":true},"positionals":[]} nullproto true`,
		`loose short group => {"values":{"x":true,"y":true},"positionals":[]} nullproto true`,
		`strict ambiguous value => error TypeError ERR_PARSE_ARGS_INVALID_OPTION_VALUE "Option '--foo' argument is ambiguous.\nDid you forget to specify the option argument for '--foo'?\nTo specify an option argument starting with a dash use '--foo=-XYZ'."`,
		`strict inline dash value => {"values":{"foo":"-5"},"positionals":[]} nullproto true`,
		`strict dash as value => {"values":{"foo":"-"},"positionals":[]} nullproto true`,
		`negative => {"values":{"color":false},"positionals":[]} nullproto true`,
		`negative then positive => {"values":{"color":true},"positionals":[],"tokens":[{"kind":"option","name":"color","rawName":"--no-color","index":0},{"kind":"option","name":"color","rawName":"--color","index":1}]} nullproto true`,
		`negative off => error TypeError ERR_PARSE_ARGS_UNKNOWN_OPTION "Unknown option '--no-color'"`,
		`negative of string => error TypeError ERR_PARSE_ARGS_UNKNOWN_OPTION "Unknown option '--no-name'"`,
		`loose no positionals => error TypeError ERR_PARSE_ARGS_UNEXPECTED_POSITIONAL "Unexpected argument 'x'. This command does not take positional arguments"`,
		`proto option => {"values":{"constructor":true},"positionals":[]} nullproto true`,
		`duplicate short => {"values":{"a":true},"positionals":[]} nullproto true`,
		`bad default type => error TypeError ERR_INVALID_ARG_TYPE`,
		`bad boolean default => error TypeError ERR_INVALID_ARG_TYPE`,
		`missing type => error TypeError ERR_INVALID_ARG_TYPE`,
		`unknown type => error TypeError ERR_INVALID_ARG_TYPE`,
		`multiple scalar default => error TypeError ERR_INVALID_ARG_TYPE`,
		`short too long => error TypeError ERR_INVALID_ARG_VALUE`,
		`multiple not boolean => error TypeError ERR_INVALID_ARG_TYPE`,
		`args not array => error TypeError ERR_INVALID_ARG_TYPE`,
		`strict not boolean => error TypeError ERR_INVALID_ARG_TYPE`,
		`option not object => error TypeError ERR_INVALID_ARG_TYPE`,
	})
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
		"dotafterglobstar: .dot.txt",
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

// TestWebSocketProtocol: the client against a strict server (mask, control
// frames, fragments, 64-bit length, closing handshake, argument checks,
// protocol violations). TestSameAsRealNode holds the same lines against node.
func TestWebSocketProtocol(t *testing.T) {
	r := run(t, testdata, "websocket_protocol.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	wantLines(t, r.stdout, []string{
		`url ftp: SyntaxError`,
		`url fragment: SyntaxError`,
		`url invalid: SyntaxError`,
		`ctrl: binaryType blob bufferedAmount 0`,
		`ctrl: text fragment`,
		`ctrl: binary [object ArrayBuffer] 70000 111`,
		`ctrl: close 4000 "bye" wasClean true readyState 3`,
		`ctrl: server saw pongs p1,p2 binary 70000 bytes, fin true, last 111`,
		`close-default: send before open: InvalidStateError`,
		`close-default: after close: readyState 2`,
		`close-default: close 1005 "" wasClean true readyState 3`,
		`close-default: server saw close frames [0]`,
		`close-validate: close(1001): InvalidAccessError`,
		`close-validate: close(5000): InvalidAccessError`,
		`close-validate: long reason: SyntaxError`,
		`close-validate: ok close: no error`,
		`close-validate: send while closing: no error bufferedAmount 0`,
		`close-validate: close 3000 "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" wasClean true readyState 3`,
		`close-validate: server saw ["3000/123"] texts []`,
		`connecting: url true`,
		`connecting: readyState after close 2`,
		`connecting: opened false readyState not open`,
		`blob: message one`,
		`blob: binary is Blob true size 3`,
		`blob: close 1000 "" wasClean true readyState 3`,
		`blob: blob text bin`,
		`proto: protocol b`,
		`proto: close 1005 "" wasClean true readyState 3`,
		`proto-bad: error event, readyState 3`,
		`proto-bad: protocol "" open false`,
		`bad-ctrl-len: error event, readyState 1`,
		`bad-ctrl-len: close 1006 "" wasClean false readyState 3`,
		`bad-ctrl-fin: error event, readyState 1`,
		`bad-ctrl-fin: close 1006 "" wasClean false readyState 3`,
		`bad-rsv: error event, readyState 1`,
		`bad-rsv: close 1006 "" wasClean false readyState 3`,
		`bad-opcode: error event, readyState 1`,
		`bad-opcode: close 1006 "" wasClean false readyState 3`,
		`bad-utf8: error event, readyState 1`,
		`bad-utf8: close 1006 "" wasClean false readyState 3`,
		`bad-interleave: error event, readyState 1`,
		`bad-interleave: close 1006 "" wasClean false readyState 3`,
		`bad-cont: error event, readyState 1`,
		`bad-cont: close 1006 "" wasClean false readyState 3`,
	})
}

// TestWebSocketSpec: the cases where kuhl follows the WHATWG spec and node 22
// does not, so they cannot be compared with node.
func TestWebSocketSpec(t *testing.T) {
	r := run(t, testdata, "websocket_spec.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	wantLines(t, r.stdout, []string{
		"connecting: error, readyState 3",
		"connecting: close 1006 wasClean false readyState 3",
		"proto: error, readyState 3",
		"proto: close 1006 wasClean false readyState 3",
		"huge: open",
		"huge: error, readyState 1",
		"huge: close 1006 wasClean false readyState 3",
	})
}

// TestWebSocketHandlerThrows: a throwing handler ends the run with 1 as in
// node, after the other listener and the rest of the chunk were delivered.
func TestWebSocketHandlerThrows(t *testing.T) {
	r := run(t, testdata, "websocket_throw.js")
	if r.code != 1 {
		t.Fatalf("code %d, want 1 (stderr %q)", r.code, r.stderr)
	}
	wantLines(t, r.stdout, []string{"handler one", "listener one", "handler two", "listener two"})
	if !strings.Contains(r.stderr, "boom in handler") {
		t.Errorf("stderr %q lacks the handler's error", r.stderr)
	}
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
