package sqlite3

import (
	"sync"
	"unsafe"
)

// hookPrinters maps an open database handle to the printer that owns the
// callbacks installed on it (.auth and .trace). The callbacks cannot be
// closures: the generated C API takes plain function pointers, so the state
// travels as the argument SQLite hands back - the handle itself.
var hookPrinters = struct {
	mu sync.RWMutex
	m  map[uintptr]*printer
}{m: map[uintptr]*printer{}}

// hookSet records p as the owner of the callbacks on db.
func hookSet(db uintptr, p *printer) {
	hookPrinters.mu.Lock()
	hookPrinters.m[db] = p
	hookPrinters.mu.Unlock()
}

// hookGet returns the printer that owns db, nil when none is registered.
func hookGet(db uintptr) *printer {
	hookPrinters.mu.RLock()
	p := hookPrinters.m[db]
	hookPrinters.mu.RUnlock()
	return p
}

// hookForget drops the registration for one handle. It runs when the
// connection is closed, so that a recycled address cannot reach a stale
// printer.
func hookForget(db uintptr) {
	hookPrinters.mu.Lock()
	delete(hookPrinters.m, db)
	hookPrinters.mu.Unlock()
}

// funcPointer turns a top-level Go function into the uintptr the generated C
// API takes for a callback. It is the same rule modernc's own driver uses for
// its authorizer and functions: a function value is a pointer to the function,
// and that pointer lives in a read-only section. Closures must not be passed,
// because their value would not be a code pointer.
func funcPointer[T any](f T) uintptr {
	return *(*uintptr)(unsafe.Pointer(&struct{ f T }{f}))
}
