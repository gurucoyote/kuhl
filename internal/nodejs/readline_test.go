package nodejs_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestReadlineLinesFromAChild: the interface reads a child's output as lines,
// including a last piece without a line break and a \r\n. The same file under
// real node must print the same line, so the check is a comparison, not just a
// green run.
func TestReadlineLinesFromAChild(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed: the readline test starts a child")
	}

	r := run(t, testdata, "--allow-process", python, "readline_child.js")
	if r.code != 0 {
		t.Fatalf("code %d, stderr %q", r.code, r.stderr)
	}
	want := "lines: eins|zwei|drei|vier"
	if strings.TrimSpace(r.stdout) != want {
		t.Fatalf("stdout %q, want %q", r.stdout, want)
	}

	if _, err := exec.LookPath("node"); err != nil {
		t.Log("node is not installed: the comparison with real node was skipped")
		return
	}
	cmd := exec.Command("node", "readline_child.js")
	cmd.Dir = testdata
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("node failed: %v", err)
	}
	if strings.TrimSpace(string(out)) != want {
		t.Fatalf("node printed %q, kuhl printed %q", string(out), r.stdout)
	}
}

// TestReadlineQuestionRefuses: a terminal question is not one of kuhl's jobs, and
// it says so instead of waiting for an answer that never comes.
func TestReadlineQuestionRefuses(t *testing.T) {
	r := run(t, testdata, "-e", `
var rl = require("readline").createInterface({ input: process.stdin });
try { rl.question("name? ", function () {}); } catch (e) { console.log(e.message); }
`)
	if !strings.Contains(r.stdout, "readline.question is not available") {
		t.Fatalf("no refusal printed: %q", r.stdout)
	}
}
