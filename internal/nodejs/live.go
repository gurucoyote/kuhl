package nodejs

import (
	"github.com/dop251/goja"
)

// The live bridge carries work from a goroutine into the running event loop.
//
// Everything else in this package is synchronous: a call returns when the host
// answered, and the notification is only a timer. That is enough for files and
// HTTP, but not for a child process: its output arrives while the script waits,
// and Playwright's pipe transport needs those bytes during the run. RunOnLoop is
// the one door into a running loop; this file gives it a place to live and a
// registry, so nothing is left behind when the session ends.
//
// The code in fn runs on the loop goroutine and may touch the runtime. Values
// captured outside stay outside: pass values, never a pointer into the runtime.

// Go runs fn inside the session's event loop. It returns false once the loop is
// no longer running (the block ended or the session closed), which is how a feed
// goroutine learns to stop instead of waiting forever.
func (s *Session) Go(fn func(*goja.Runtime)) bool {
	if s.closed.Load() {
		return false
	}
	return s.loop.RunOnLoop(fn)
}

// OnClose registers a function to run when the session closes: kill a child,
// close a pipe. Registering from a goroutine is safe. The functions run once, in
// reverse registration order, before the loop is torn down; a cleanup that
// panics does not stop the others, because a session that cannot close is worse
// than a noisy close.
func (s *Session) OnClose(fn func()) {
	if fn == nil {
		return
	}
	s.cleanMu.Lock()
	s.cleanups = append(s.cleanups, fn)
	s.cleanMu.Unlock()
}

// runCleanups runs every registered function exactly once.
func (s *Session) runCleanups() {
	s.cleanMu.Lock()
	fns := s.cleanups
	s.cleanups = nil
	s.cleanMu.Unlock()
	for i := len(fns) - 1; i >= 0; i-- {
		func() {
			defer func() { _ = recover() }()
			fns[i]()
		}()
	}
}
