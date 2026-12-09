package nodejs

import (
	"fmt"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// TestProcessKillGroup: a negative pid kills the child and everything it started.
// A browser and its renderer processes are exactly that shape, and a kill that
// only reaches the child leaves them behind.
func TestProcessKillGroup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups are not supported on Windows")
	}
	py := python(t)
	s, err := NewSession(SessionOptions{Filename: "[kill]", AllowProcesses: []string{py}, Timeout: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	pids := make(chan []int, 1)
	var mu sync.Mutex
	var got []int
	_ = s.SetGlobal("remember", func(call goja.FunctionCall) goja.Value {
		mu.Lock()
		got = append(got, int(call.Argument(0).ToInteger()))
		mu.Unlock()
		return goja.Undefined()
	})
	_ = s.SetGlobal("finish", func(call goja.FunctionCall) goja.Value {
		mu.Lock()
		out := append([]int{}, got...)
		mu.Unlock()
		select {
		case pids <- out:
		default:
		}
		return goja.Undefined()
	})

	// python starts a grandchild and prints its pid, then sleeps: the group has
	// two members, and both have to be gone after the kill.
	if _, err := s.RunBlock("[kill]", fmt.Sprintf(`
var cp = require("child_process");
var p = cp.spawn(%q, ["-c", "import subprocess,time,sys;p=subprocess.Popen(['sleep','300']);print(p.pid,flush=True);time.sleep(300)"], {stdio: ["ignore", "pipe", "pipe"], detached: true});
var buf = "";
p.stdout.on("data", function (d) {
  buf += d.toString();
  var i = buf.indexOf("\n");
  if (i < 0) return;
  var grandchild = parseInt(buf.slice(0, i), 10);
  if (grandchild > 0) {
    remember(p.pid);
    remember(grandchild);
    process.kill(-p.pid, "SIGKILL");
    setTimeout(function () { p.kill("SIGKILL"); finish(); }, 100);
  }
});
p.on("close", function () {});
`, py)); err != nil {
		t.Fatalf("block failed: %v", err)
	}

	var list []int
	select {
	case list = <-pids:
	case <-time.After(10 * time.Second):
		t.Fatal("the script never reported the pids")
	}
	if len(list) != 2 {
		t.Fatalf("got %d pids, want child and grandchild: %v", len(list), list)
	}
	deadline := time.Now().Add(3 * time.Second)
	for _, pid := range list {
		pid := pid
		for processAlive(pid) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if processAlive(pid) {
			t.Fatalf("process %d survived kill(-pid)", pid)
		}
	}
	_ = strconv.Itoa
}
