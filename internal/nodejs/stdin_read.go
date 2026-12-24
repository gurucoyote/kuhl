package nodejs

import (
	"errors"
	"os"
	"sync"
)

// stdinReader owns every Read of one stdin file across the runs that share it
// (an embedding host runs many scripts on one os.Stdin). A Read is started only
// when a run asks for a chunk, so a paused stream holds the pipe back. A Read
// that is still blocked when its run ends is not interrupted - on a blocking
// descriptor (a shell pipe, a file) nothing can interrupt it without changing
// the host's own stdin - its chunk is held for the next run instead. So no run
// loses bytes to another, and at most one goroutine per file waits in Read.
type stdinReader struct {
	f       *os.File
	mu      sync.Mutex
	reading bool        // a Read is in flight
	held    *stdinChunk // read, not yet taken by a run
	sub     *stdinSub   // the run that asked for the next chunk
}

type stdinChunk struct {
	data []byte
	eof  bool
}

// stdinSub is one run's stream on the reader. wake asks the run's loop to take
// the held chunk; closed is set when the run ends.
type stdinSub struct {
	wake   func()
	closed bool
}

var stdinReaders sync.Map // *os.File -> *stdinReader

func stdinReaderFor(f *os.File) *stdinReader {
	r, _ := stdinReaders.LoadOrStore(f, &stdinReader{f: f})
	return r.(*stdinReader)
}

// request: s wants the next chunk. On the loop.
// shortcut: one subscriber per file, the last to ask wins; two runs reading
// the same stdin at the same time would starve one - add a queue if a host
// ever does that.
func (r *stdinReader) request(s *stdinSub) {
	r.mu.Lock()
	r.sub = s
	held := r.held != nil
	if !held && !r.reading {
		r.reading = true
		go r.read()
	}
	r.mu.Unlock()
	if held {
		s.wake() // queued on the loop, not pushed inside _read
	}
}

// take hands the held chunk to s, or nil if s ended or nothing is held. On the
// loop, so a chunk taken is a chunk pushed: none is lost when the run ends.
func (r *stdinReader) take(s *stdinSub) *stdinChunk {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.closed || r.held == nil {
		return nil
	}
	c := r.held
	r.held = nil
	if r.sub == s {
		r.sub = nil
	}
	return c
}

// unsubscribe: the run of s ended. A Read in flight stays; its chunk is held.
func (r *stdinReader) unsubscribe(s *stdinSub) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s.closed = true
	if r.sub == s {
		r.sub = nil
	}
}

func (r *stdinReader) read() {
	buf := make([]byte, 64<<10)
	var n int
	var err error
	for n == 0 && err == nil { // a console event without characters
		n, err = r.f.Read(buf)
	}
	if errors.Is(err, os.ErrClosed) {
		stdinReaders.CompareAndDelete(r.f, r)
	}
	r.mu.Lock()
	r.reading = false
	r.held = &stdinChunk{data: buf[:n], eof: err != nil}
	s := r.sub
	r.mu.Unlock()
	if s != nil {
		s.wake()
	}
}
