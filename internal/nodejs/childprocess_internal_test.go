package nodejs

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// jsString quotes a value for the script text below. It is not cosmetic: a
// windows path carries backslashes, and "C:\hostedtoolcache\python\3.13.1"
// holds \3, which a JS parser reads as an octal escape - the script then dies
// with a SyntaxError before the child is ever started.
func jsString(s string) string { return strconv.Quote(s) }

// The children in these tests are python3 -c: a real program with real
// arguments, no shell involved. What the tests are after is the channel, not the
// program; python is the shortest way to write a line, wait, and write again
// without putting a shell between kuhl and the child.
func python(t *testing.T) string {
	t.Helper()
	path, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed: the child process tests need a small program to start")
	}
	// On Windows python3 is often the Microsoft Store alias: found on PATH, but
	// it only prints a hint and runs nothing (exit 9009 through cmd).
	if out, err := exec.Command(path, "-c", "print(1)").Output(); err != nil || strings.TrimSpace(string(out)) != "1" {
		t.Skipf("python3 at %s does not run Python (Store alias?): the child process tests need a real one", path)
	}
	return path
}

// result collects what a script reports, so assertions stay in Go.
type result struct {
	mu     sync.Mutex
	done   chan struct{}
	once   sync.Once
	values map[string]string
}

func newResult() *result {
	return &result{done: make(chan struct{}), values: map[string]string{}}
}

func (r *result) set(key, value string) {
	r.mu.Lock()
	r.values[key] = value
	r.mu.Unlock()
}

func (r *result) finish() { r.once.Do(func() { close(r.done) }) }

func (r *result) get(key string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.values[key]
}

// runChildScript runs one script with python allowed and returns its report.
func runChildScript(t *testing.T, py, script string) *result {
	t.Helper()
	// The limits are generous on purpose: under `go test ./...` the other
	// packages compile at the same time, and a helper that gets no CPU for a
	// moment then reported "never arrived" for a healthy child (seen once,
	// 09.12.2026, test green when run alone).
	s, err := NewSession(SessionOptions{Filename: "[child]", AllowProcesses: []string{py}, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	res := newResult()
	_ = s.SetGlobal("report", func(call goja.FunctionCall) goja.Value {
		for i := 0; i+1 < len(call.Arguments); i += 2 {
			res.set(call.Argument(i).String(), call.Argument(i+1).String())
		}
		res.finish()
		return goja.Undefined()
	})

	// A stuck loop does not end by itself, and a hang is not a failure with a
	// message. The watchdog closes the session so the test can say what it saw.
	watchdog := time.AfterFunc(25*time.Second, s.Close)
	defer watchdog.Stop()

	if _, err := s.RunBlock("[child]", script); err != nil {
		t.Fatalf("block failed: %v", err)
	}
	select {
	case <-res.done:
	case <-time.After(20 * time.Second):
		t.Fatal("the script never reported: the child's events did not arrive")
	}
	return res
}

// TestChildOutputIsLive: two writes with a pause between them arrive as two
// data events, and a timer ran in between. That is the property Playwright's
// pipe transport needs; a single buffered chunk at the end would fail it.
func TestChildOutputIsLive(t *testing.T) {
	py := python(t)
	res := runChildScript(t, py, `
var cp = require("child_process");
var chunks = [];
var ticks = 0;
var iv = setInterval(function () { ticks++; }, 1);
var p = cp.spawn(`+jsString(py)+`, ["-c", "import sys,time;sys.stdout.write('one\\n');sys.stdout.flush();time.sleep(0.08);sys.stdout.write('two\\n');sys.stdout.flush()"], {stdio: ["ignore", "pipe", "pipe"]});
p.stdout.on("data", function (d) { chunks.push(d.toString().trim()); });
p.on("close", function (code) { clearInterval(iv); report("chunks", chunks.join("|"), "ticks", String(ticks), "code", String(code)); });
`)
	if got := res.get("chunks"); got != "one|two" {
		t.Fatalf("chunks %q, want one|two (two separate events)", got)
	}
	if res.get("ticks") == "0" {
		t.Fatal("no timer ran while the child was working")
	}
	if res.get("code") != "0" {
		t.Fatalf("close code %q", res.get("code"))
	}
}

// TestChildExitCode: a child that exits 3 is reported as close(3) and exitCode
// 3, and killed stays false - a normal end is not a kill.
func TestChildExitCode(t *testing.T) {
	py := python(t)
	res := runChildScript(t, py, `
var cp = require("child_process");
var p = cp.spawn(`+jsString(py)+`, ["-c", "import sys;sys.exit(3)"], {stdio: ["ignore", "pipe", "pipe"]});
p.on("close", function (code, signal) {
  report("code", String(code), "signal", String(signal), "exitCode", String(p.exitCode), "killed", String(p.killed));
});
`)
	if res.get("code") != "3" {
		t.Fatalf("close code %q, want 3", res.get("code"))
	}
	if res.get("signal") != "null" {
		t.Fatalf("signal %q, want null", res.get("signal"))
	}
	if res.get("exitCode") != "3" {
		t.Fatalf("exitCode %q", res.get("exitCode"))
	}
	if res.get("killed") != "false" {
		t.Fatalf("killed %q, a normal exit is not a kill", res.get("killed"))
	}
}

// TestChildKill: kill() ends the child, the close event still comes, and killed
// turns true.
func TestChildKill(t *testing.T) {
	py := python(t)
	res := runChildScript(t, py, `
var cp = require("child_process");
var p = cp.spawn(`+jsString(py)+`, ["-c", "import time;time.sleep(5)"], {stdio: ["ignore", "pipe", "pipe"]});
setTimeout(function () { p.kill("SIGKILL"); }, 50);
p.on("close", function (code, signal) { report("signal", String(signal), "killed", String(p.killed), "code", String(code)); });
`)
	if runtime.GOOS == "windows" {
		// Windows has no signals: node reports signal null there too, and the
		// child is proved gone by a code on close. Demanding a signal here
		// would test the platform, not kuhl.
		if res.get("signal") != "null" {
			t.Fatalf("signal %q on Windows, node reports null", res.get("signal"))
		}
		if res.get("code") == "null" {
			t.Fatalf("close carried code %q: the child was not reported as ended", res.get("code"))
		}
	} else if res.get("signal") == "null" || res.get("signal") == "" {
		t.Fatalf("no signal reported for a killed child: %q", res.get("signal"))
	}
	if res.get("killed") != "true" {
		t.Fatalf("killed %q after kill()", res.get("killed"))
	}
}

// TestChildStdio3: the extra descriptor Playwright uses for CDP is readable from
// the parent side. This is the one property that matters for chromium.launch.
func TestChildStdio3(t *testing.T) {
	py := python(t)
	res := runChildScript(t, py, `
var cp = require("child_process");
var got = "";
var p = cp.spawn(`+jsString(py)+`, ["-c", "import os;os.write(3,b'knoten\\n')"], {stdio: ["ignore", "pipe", "pipe", "pipe"]});
p.stdio[3].on("data", function (d) { got += d.toString(); });
p.on("close", function () { report("fd3", got.trim()); });
`)
	if res.get("fd3") != "knoten" {
		t.Fatalf("descriptor 3 delivered %q, want knoten", res.get("fd3"))
	}
}

// TestChildRefusedWithoutPermission: the module loads, the start is refused, and
// the message names the switch. A script that only requires child_process still
// runs its first line.
func TestChildRefusedWithoutPermission(t *testing.T) {
	py := python(t)
	s, err := NewSession(SessionOptions{Filename: "[child]", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var msg string
	_ = s.SetGlobal("report", func(call goja.FunctionCall) goja.Value {
		msg = call.Argument(0).String()
		return goja.Undefined()
	})
	if _, err := s.RunBlock("[child]", `
var cp = require("child_process");
try { cp.spawn(`+jsString(py)+`, ["-c", "1"]); } catch (e) { report(e.message); }
`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "ERR_CHILD_PROCESS_BLOCKED") || !strings.Contains(msg, "--allow-process") {
		t.Fatalf("refusal message %q does not name the switch", msg)
	}
	if !strings.Contains(msg, py) {
		t.Fatalf("refusal message %q does not name the program", msg)
	}
}

// TestChildShellIsRefused: shell: true is the one option that would bring a
// shell back in, so it is a refusal with a reason.
func TestChildShellIsRefused(t *testing.T) {
	py := python(t)
	s, err := NewSession(SessionOptions{Filename: "[child]", AllowProcesses: []string{py}, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var msg string
	_ = s.SetGlobal("report", func(call goja.FunctionCall) goja.Value {
		msg = call.Argument(0).String()
		return goja.Undefined()
	})
	if _, err := s.RunBlock("[child]", `
var cp = require("child_process");
try { cp.spawn("echo", ["hi"], {shell: true}); } catch (e) { report(e.message); }
`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "shell is not available") {
		t.Fatalf("shell: true was not refused with a reason: %q", msg)
	}
}

// TestChildSpawnSync: the synchronous form returns status and output, which is
// what Playwright's Windows branch needs.
func TestChildSpawnSync(t *testing.T) {
	py := python(t)
	res := runChildScript(t, py, `
var cp = require("child_process");
var r = cp.spawnSync(`+jsString(py)+`, ["-c", "print('sync')"]);
report("status", String(r.status), "stdout", r.stdout.toString().trim());
`)
	if res.get("status") != "0" {
		t.Fatalf("status %q", res.get("status"))
	}
	if res.get("stdout") != "sync" {
		t.Fatalf("stdout %q", res.get("stdout"))
	}
}

// TestChildWithoutArgumentList: spawn(command, options) is node's short form.
// Playwright ends its browser with spawnSync("taskkill ...", {shell: true}), and
// the options read as an argument list took the whole run down.
func TestChildWithoutArgumentList(t *testing.T) {
	py := python(t)
	s, err := NewSession(SessionOptions{Filename: "[child]", AllowProcesses: []string{"*"}, Timeout: 30 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res := newResult()
	_ = s.SetGlobal("report", func(call goja.FunctionCall) goja.Value {
		res.set(call.Argument(0).String(), call.Argument(1).String())
		return goja.Undefined()
	})
	if _, err := s.RunBlock("[child]", `
var cp = require("child_process");
try { cp.spawnSync("taskkill /pid 1", {shell: true}); } catch (e) { report("shell", e.message); }
var gone = cp.spawnSync("kuhl-no-such-program", {});
report("gone", gone.pid + " " + gone.status + " " + (gone.error !== null));
var p = cp.spawn(`+jsString(py)+`, {stdio: ["pipe", "ignore", "ignore"]});
report("spawn", typeof p.pid);
p.kill();
`); err != nil {
		t.Fatal(err)
	}
	if got := res.get("shell"); !strings.Contains(got, "shell is not available") {
		t.Errorf("shell: %q", got)
	}
	if got := res.get("gone"); got != "0 null true" {
		t.Errorf("missing program: %q, want 0 null true", got)
	}
	if got := res.get("spawn"); got != "number" {
		t.Errorf("spawn(command, options): pid is %q", got)
	}
}

// TestChildOutlivesNothing: after the session closes, a child that was still
// running is gone. The check looks at the process itself, not at kill(pid, 0):
// a zombie answers that with yes and would hide the leak.
func TestChildOutlivesNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups and detached children are not available on Windows")
	}
	py := python(t)
	s, err := NewSession(SessionOptions{Filename: "[child]", AllowProcesses: []string{py}, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan int, 1)
	_ = s.SetGlobal("remember", func(call goja.FunctionCall) goja.Value {
		select {
		case got <- int(call.Argument(0).ToInteger()):
		default:
		}
		return goja.Undefined()
	})
	// The block waits for its child, like a script would: closing the session
	// from outside is what must end the child. So the block runs in its own
	// goroutine and the test closes underneath it.
	blockDone := make(chan struct{})
	go func() {
		defer close(blockDone)
		_, _ = s.RunBlock("[child]", `
var cp = require("child_process");
var p = cp.spawn(`+jsString(py)+`, ["-c", "import time;time.sleep(30)"], {stdio: ["ignore", "pipe", "pipe"], detached: true});
remember(p.pid);
p.on("close", function () {});
`)
	}()
	var pid int
	select {
	case pid = <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("no pid reached the host")
	}
	s.Close()
	select {
	case <-blockDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the block did not return after Close")
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("child %d is still alive after the session closed", pid)
}

// TestChildExecFileCallback: execFile with a callback hands back the output, and
// a failing command comes back as an error instead of silence. A callback that
// is accepted and never called would leave a script waiting.
func TestChildExecFileCallback(t *testing.T) {
	py := python(t)
	res := runChildScript(t, py, `
var cp = require("child_process");
cp.execFile(`+jsString(py)+`, ["-c", "print('ef')"], function (err, stdout, stderr) {
  report("okErr", String(err), "okStdout", String(stdout).trim());
});
cp.execFile(`+jsString(py)+`, ["-c", "import sys;sys.stderr.write('boom');sys.exit(2)"], function (err, stdout, stderr) {
  report("failErr", String(err && err.code), "failStderr", String(stderr).trim());
});
`)
	if res.get("okErr") != "null" {
		t.Fatalf("successful execFile reported err=%q", res.get("okErr"))
	}
	if res.get("okStdout") != "ef" {
		t.Fatalf("stdout %q, want ef", res.get("okStdout"))
	}
	if res.get("failErr") != "2" {
		t.Fatalf("failing execFile reported code %q, want 2", res.get("failErr"))
	}
	if res.get("failStderr") != "boom" {
		t.Fatalf("stderr %q, want boom", res.get("failStderr"))
	}
}

// TestStdioCloseWhenHelperOutlivesTheChild: the stream on descriptor 4 closes
// when the direct child exits, even while a helper that child started still
// holds the write end. WebKit's launcher does exactly this: bash runs
// MiniBrowser, MiniBrowser runs WPEWebProcess and WPENetworkProcess, and all of
// them inherit descriptor 4. Playwright's pipe transport waits for that close
// before browser.close() settles, so without it close() never resolves and the
// script ends silently with code 0 (kuhl-390).
//
// The timing is part of the property: a close that only arrives when the helper
// has exited too would pass a weaker test and still deadlock a real browser.
func TestStdioCloseWhenHelperOutlivesTheChild(t *testing.T) {
	py := python(t)
	started := time.Now()
	res := runChildScript(t, py, `
var cp = require("child_process");
var p = cp.spawn(`+jsString(py)+`, ["-c", "import subprocess,sys,os;subprocess.Popen([sys.executable,'-c','import time;time.sleep(4)'], close_fds=False);os.write(4,b'x');sys.exit(0)"], {stdio: ["ignore", "ignore", "pipe", "pipe", "pipe"]});
var got = "";
p.stdio[4].on("data", function (d) { got = got + d.toString(); });
p.stdio[4].on("close", function () { report("data", got, "closed", "yes"); });
`)
	elapsed := time.Since(started)
	if got := res.get("data"); got != "x" {
		t.Fatalf("data on stdio[4] %q, want x", got)
	}
	if res.get("closed") != "yes" {
		t.Fatal("stdio[4] never closed while a helper still held the descriptor")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("close arrived after %s: it waited for the helper, not for the child", elapsed.Round(time.Millisecond))
	}
}

// TestChildCloseWithoutOutput: twenty children in a row, each one silent and
// gone at once. A child that writes nothing gives the loop nothing to wait for,
// and when the idle interval that holds the loop open was cleared before the
// exit and close events were delivered, the loop ended first and the event was
// lost - the test then stalls instead of failing politely (seen on base
// 29fa58b, one run in eight).
func TestChildCloseWithoutOutput(t *testing.T) {
	py := python(t)
	res := runChildScript(t, py, `
var cp = require("child_process");
var n = 0;
var want = 20;
function one() {
  if (n === want) { report("closed", String(n)); return; }
  var p = cp.spawn(`+jsString(py)+`, ["-c", "import sys;sys.exit(0)"], {stdio: ["ignore", "pipe", "pipe"]});
  p.on("close", function () { n++; one(); });
}
one();
`)
	if got := res.get("closed"); got != "20" {
		t.Fatalf("closed %q after twenty silent children, want 20", got)
	}
}
