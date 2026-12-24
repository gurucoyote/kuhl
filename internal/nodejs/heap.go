package nodejs

import (
	"errors"
	"runtime"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// errHeapLimit ends a run while the process heap grew past MaxJSHeapBytes.
var errHeapLimit = errors.New("JavaScript heap limit exceeded")

const heapCheckInterval = 100 * time.Millisecond

// watchHeap starts a watchdog that samples the Go heap every heapCheckInterval
// and interrupts the runtime when the heap grew by more than limit bytes since
// the watch started. A limit of zero or less disables the watch.
//
// The heap it measures is the process's, not the run's: Go cannot attribute a
// heap byte to a goroutine, so live memory another Session or the host
// allocates while this run is going counts against it (TestHeapLimitIsProcessWide).
// It is a ceiling on the process's heap growth, measured from the run's start.
// Garbage does not count: the baseline is taken after a forced collection, and
// a sample over the limit is confirmed after another one before the run stops.
//
// The returned stop function ends the goroutine and waits for it, so the
// caller can safely drop the runtime afterwards.
func watchHeap(vm *goja.Runtime, host *liveHost, limit int64, closeHost func()) (stop func()) {
	if limit <= 0 {
		return func() {}
	}
	// Both ends are measured after a collection, so garbage on either side
	// neither eats into the limit nor counts against it.
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	base := ms.HeapAlloc

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(heapCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				over := func() bool {
					var cur runtime.MemStats
					runtime.ReadMemStats(&cur)
					return cur.HeapAlloc > base && cur.HeapAlloc-base > uint64(limit)
				}
				if over() && func() bool { runtime.GC(); return over() }() {
					host.fail(errHeapLimit)
					vm.Interrupt(errHeapLimit.Error())
					if closeHost != nil {
						closeHost()
					}
					return
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			wg.Wait()
		})
	}
}
