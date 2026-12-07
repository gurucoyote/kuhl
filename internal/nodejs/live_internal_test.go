package nodejs

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dop251/goja"
)

// feedScript waits for a promise while a goroutine feeds it lines. The timer
// ticks during the wait: that is the property under test, a loop that is alive
// while a goroutine delivers into it.
const feedScript = `
var chunks = [];
var ticks = 0;
var timer = setInterval(function () { ticks++; }, 2);
var done = new Promise(function (resolve) {
  startFeed(function (line) { chunks.push(line); }, function (code) { resolve(code); });
});
done.then(function (code) {
  clearInterval(timer);
  report(code, chunks.join("|"), ticks);
});
`

// TestLiveBridgeDeliversWhileWaiting: three lines arrive in order, the exit code
// comes through the promise, and a timer ran while the goroutine was working.
func TestLiveBridgeDeliversWhileWaiting(t *testing.T) {
	s, err := NewSession(SessionOptions{Filename: "[live]", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	var mu sync.Mutex
	var code int
	var gotChunks string
	var ticks int
	var once sync.Once
	finished := make(chan struct{})

	s.SetGlobal("startFeed", func(call goja.FunctionCall) goja.Value {
		onLine, _ := goja.AssertFunction(call.Argument(0))
		onExit, _ := goja.AssertFunction(call.Argument(1))
		go func() {
			for _, line := range []string{"hello", "world", "bye"} {
				time.Sleep(5 * time.Millisecond)
				line := line
				if !s.Go(func(vm *goja.Runtime) {
					_, _ = onLine(goja.Undefined(), vm.ToValue(line))
				}) {
					return
				}
			}
			s.Go(func(vm *goja.Runtime) {
				_, _ = onExit(goja.Undefined(), vm.ToValue(3))
			})
		}()
		return goja.Undefined()
	})
	s.SetGlobal("report", func(call goja.FunctionCall) goja.Value {
		mu.Lock()
		code = int(call.Argument(0).ToInteger())
		gotChunks = call.Argument(1).String()
		ticks = int(call.Argument(2).ToInteger())
		mu.Unlock()
		once.Do(func() { close(finished) })
		return goja.Undefined()
	})

	// A watchdog, because a stuck loop does not end by itself: the session
	// timeout interrupts running code, it does not close a loop that waits for
	// an event nobody delivers. Without this the test would hang, and a hang is
	// not a failure with a message.
	watchdog := time.AfterFunc(2*time.Second, func() {
		select {
		case <-finished:
		default:
			s.Close()
		}
	})
	defer watchdog.Stop()

	if _, err := s.RunBlock("[live]", feedScript); err != nil {
		t.Fatalf("the block did not finish live: %v", err)
	}
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("no report: the feed never arrived while the loop was waiting")
	}

	mu.Lock()
	defer mu.Unlock()
	if gotChunks != "hello|world|bye" {
		t.Fatalf("chunks %q, want the three lines in order", gotChunks)
	}
	if code != 3 {
		t.Fatalf("exit code %d, want 3", code)
	}
	if ticks == 0 {
		t.Fatal("no timer ran while the goroutine was feeding: the loop was not alive")
	}
}

// TestGoRefusesAfterClose: a feed goroutine that outlives the session gets false
// and stops, instead of pushing into a dead runtime.
func TestGoRefusesAfterClose(t *testing.T) {
	s, err := NewSession(SessionOptions{Filename: "[live]"})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if s.Go(func(*goja.Runtime) { t.Error("ran on a closed session") }) {
		t.Fatal("Go accepted work after Close")
	}
}

// TestOnCloseRunsInReverseOrderAndSurvivesPanic: the registry is the only place
// that knows what has to be killed, so it must not stop at a broken entry.
func TestOnCloseRunsInReverseOrderAndSurvivesPanic(t *testing.T) {
	s, err := NewSession(SessionOptions{Filename: "[live]"})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	s.OnClose(func() { order = append(order, "first") })
	s.OnClose(func() { panic("broken cleanup") })
	s.OnClose(func() { order = append(order, "last") })
	s.Close()
	s.Close() // twice is fine and must not repeat the work

	if strings.Join(order, ",") != "last,first" {
		t.Fatalf("order %v, want last,first", order)
	}
}
