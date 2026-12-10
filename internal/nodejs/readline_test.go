package nodejs_test

import (
	"bufio"
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// TestReadlineLinesFromAChild: the interface reads a child's output as lines,
// including a last piece without a line break and a \r\n. The same file under
// real node must print the same line, so the check is a comparison, not just a
// green run.
func TestReadlineLinesFromAChild(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed: the readline test starts a child")
	}
	// The Windows Store alias is found on PATH but runs no Python.
	if out, err := exec.Command(py, "-c", "print(1)").Output(); err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Skipf("python3 at %s does not run Python (Store alias?)", py)
	}

	r := run(t, testdata, "--allow-process", py, "readline_child.js")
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

// TestReadlinePromisesQuestion asks two questions over a pipe. The test answers
// the second one only after the script says the question is in place ("bereit"):
// a pipe that delivers both lines at once lets node drop the second one, since
// readline hands out what it already buffered before the promise exists. Same
// file, same two writes, same output under real node.
func TestReadlinePromisesQuestion(t *testing.T) {
	run := func(bin string) (string, int) {
		t.Helper()
		cmd := exec.Command(bin, "readline_promises.js")
		cmd.Dir = testdata
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatalf("stdin pipe: %v", err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatalf("stdout pipe: %v", err)
		}
		var errBuf bytes.Buffer
		cmd.Stderr = &errBuf
		if err := cmd.Start(); err != nil {
			t.Fatalf("start %s: %v", bin, err)
		}

		var got strings.Builder
		reader := bufio.NewReader(out)
		ready := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				b, err := reader.ReadByte()
				if err != nil {
					return
				}
				got.WriteByte(b)
				if strings.HasSuffix(got.String(), "bereit\n") {
					select {
					case <-ready:
					default:
						close(ready)
					}
				}
			}
		}()

		_, _ = in.Write([]byte("hallo\n"))
		<-ready
		_, _ = in.Write([]byte("zwei\n"))
		_ = in.Close()
		err = cmd.Wait()
		<-done
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("wait %s: %v", bin, err)
		}
		if errBuf.Len() > 0 {
			t.Logf("%s stderr: %s", bin, errBuf.String())
		}
		return got.String(), code
	}

	want := "eins? antwort1=hallo\nzwei? bereit\nantwort2=zwei\n"
	got, code := run(nodeBin)
	if code != 0 {
		t.Fatalf("kuhl exit %d, output %q", code, got)
	}
	if got != want {
		t.Fatalf("kuhl printed %q, want %q", got, want)
	}

	real, err := exec.LookPath("node")
	if err != nil {
		t.Log("node is not installed: the comparison with real node was skipped")
		return
	}
	nodeOut, nodeCode := run(real)
	if nodeCode != 0 || nodeOut != got {
		t.Fatalf("node printed %q (exit %d), kuhl %q", nodeOut, nodeCode, got)
	}
}
