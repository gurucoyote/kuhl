package nodejs

import (
	"errors"
	"runtime"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// errHeapLimit ends a run whose JavaScript heap grew past MaxJSHeapBytes.
var errHeapLimit = errors.New("JavaScript heap limit exceeded")

const heapCheckInterval = 100 * time.Millisecond

// watchHeap starts a watchdog that samples the Go heap every heapCheckInterval
// milliseconds and interrupts the runtime when the heap grew by more than limit
// bytes since the watch started. A limit of zero or less disables the watch.
// The returned stop function ends the goroutine and waits for it, so the
// caller can safely drop the runtime afterwards.
func watchHeap(vm *goja.Runtime, host *liveHost, limit int64, closeHost func()) (stop func()) {
	if limit <= 0 {
		return func() {}
	}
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
				var cur runtime.MemStats
				runtime.ReadMemStats(&cur)
				if cur.HeapAlloc > base && cur.HeapAlloc-base > uint64(limit) {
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
