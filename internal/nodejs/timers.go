package nodejs

import (
	"container/heap"
	"math"
	"time"

	"github.com/dop251/goja"
)

// Node's timers, in place of the event loop's own. Those return an object
// without unref/ref/refresh, refuse clearTimeout(undefined), fire timers with
// the same deadline in whatever order their goroutines win, and swallow an
// exception thrown in a callback.
//
// Here a Go timer only wakes the loop; the loop then runs every due timer in
// (deadline, creation) order, as node's timer lists do. An armed ref'd timer
// holds the run open (liveHost.ref); an unref'd one wakes the loop but does
// not hold it.

type timers struct {
	host       *liveHost
	seq        int64
	due        timerHeap
	armed      map[*goja.Object]*nodeTimer
	ids        map[int64]*nodeTimer // for clearTimeout(+timer), as node allows
	immediates []*nodeTimer
}

type nodeTimer struct {
	ts        *timers
	obj       *goja.Object
	id        int64
	fn        goja.Callable
	args      []goja.Value
	delay     time.Duration
	when      time.Time
	idx       int // position in ts.due, -1 when not in it
	repeat    bool
	immediate bool
	ref       bool
	armed     bool
	gt        *time.Timer
}

type timerHeap []*nodeTimer

func (h timerHeap) Len() int { return len(h) }
func (h timerHeap) Less(i, j int) bool {
	if !h[i].when.Equal(h[j].when) {
		return h[i].when.Before(h[j].when)
	}
	return h[i].id < h[j].id
}
func (h timerHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].idx, h[j].idx = i, j
}
func (h *timerHeap) Push(x any) { t := x.(*nodeTimer); t.idx = len(*h); *h = append(*h, t) }
func (h *timerHeap) Pop() any {
	old := *h
	t := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	t.idx = -1
	return t
}

// installTimers replaces the loop's timer globals. Without a live host (a
// runtime that was not set up by Run or a Session) the loop's own stay.
func installTimers(rt *goja.Runtime) {
	st := stateOf(rt)
	if st == nil || st.host == nil {
		return
	}
	ts := &timers{host: st.host, armed: map[*goja.Object]*nodeTimer{}, ids: map[int64]*nodeTimer{}}
	schedule := func(repeat, immediate bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			fn, ok := goja.AssertFunction(call.Argument(0))
			if !ok {
				panic(rt.NewTypeError(`The "callback" argument must be of type function. Received ` + call.Argument(0).String()))
			}
			rest := 2
			if immediate {
				rest = 1
			}
			var args []goja.Value
			if len(call.Arguments) > rest {
				args = append(args, call.Arguments[rest:]...)
			}
			ts.seq++
			t := &nodeTimer{ts: ts, id: ts.seq, fn: fn, args: args, repeat: repeat, immediate: immediate, ref: true, idx: -1}
			if !immediate {
				// Node: anything that is not a number in [1, 2^31-1] is 1 ms.
				ms := call.Argument(1).ToFloat()
				if !(ms >= 1 && ms <= math.MaxInt32) {
					ms = 1
				}
				t.delay = time.Duration(ms * float64(time.Millisecond))
			}
			t.obj = t.object(rt)
			t.arm()
			return t.obj
		}
	}
	clear := func(call goja.FunctionCall) goja.Value {
		switch v := call.Argument(0).(type) {
		case *goja.Object:
			if t := ts.armed[v]; t != nil {
				t.disarm()
			}
		default:
			if goja.IsNumber(v) {
				if t := ts.ids[v.ToInteger()]; t != nil {
					t.disarm()
				}
			}
		}
		return goja.Undefined()
	}
	_ = rt.Set("setTimeout", schedule(false, false))
	_ = rt.Set("setInterval", schedule(true, false))
	_ = rt.Set("setImmediate", schedule(false, true))
	_ = rt.Set("clearTimeout", clear)
	_ = rt.Set("clearInterval", clear)
	_ = rt.Set("clearImmediate", clear)
}

// object is the Timeout/Immediate a script holds.
func (t *nodeTimer) object(rt *goja.Runtime) *goja.Object {
	o := rt.NewObject()
	_ = o.Set("ref", func(goja.FunctionCall) goja.Value { t.setRef(true); return o })
	_ = o.Set("unref", func(goja.FunctionCall) goja.Value { t.setRef(false); return o })
	_ = o.Set("hasRef", func(goja.FunctionCall) goja.Value { return rt.ToValue(t.ref) })
	_ = o.Set("refresh", func(goja.FunctionCall) goja.Value {
		if !t.immediate {
			t.arm()
		}
		return o
	})
	_ = o.Set("close", func(goja.FunctionCall) goja.Value { t.disarm(); return o })
	_ = o.SetSymbol(goja.SymToPrimitive, func(goja.FunctionCall) goja.Value { return rt.ToValue(t.id) })
	return o
}

func (t *nodeTimer) setRef(ref bool) {
	if t.ref == ref {
		return
	}
	t.ref = ref
	if t.armed {
		if ref {
			t.ts.host.ref(1)
		} else {
			t.ts.host.ref(-1)
		}
	}
}

// arm starts the timer, or restarts it from now when it runs already.
func (t *nodeTimer) arm() {
	ts := t.ts
	if !t.armed {
		t.armed = true
		ts.armed[t.obj] = t
		ts.ids[t.id] = t
		if t.ref {
			ts.host.ref(1)
		}
	}
	if t.immediate {
		ts.immediates = append(ts.immediates, t)
		if len(ts.immediates) == 1 {
			ts.host.Go(func(*goja.Runtime) { ts.runImmediates() })
		}
		return
	}
	t.when = time.Now().Add(t.delay)
	if t.idx >= 0 {
		heap.Fix(&ts.due, t.idx)
	} else {
		heap.Push(&ts.due, t)
	}
	if t.gt != nil {
		t.gt.Stop()
	}
	t.gt = time.AfterFunc(t.delay, func() { ts.host.Go(func(*goja.Runtime) { ts.fire() }) })
}

func (t *nodeTimer) disarm() {
	if !t.armed {
		return
	}
	ts := t.ts
	t.armed = false
	delete(ts.armed, t.obj)
	delete(ts.ids, t.id)
	if t.ref {
		ts.host.ref(-1)
	}
	if t.idx >= 0 {
		heap.Remove(&ts.due, t.idx)
	}
	if t.gt != nil {
		t.gt.Stop()
		t.gt = nil
	}
}

func (t *nodeTimer) call() {
	if _, err := t.fn(t.obj, t.args...); err != nil {
		panic(err)
	}
}

// fire runs every timer that is due, earliest deadline first, equal deadlines
// in creation order.
func (ts *timers) fire() {
	now := time.Now()
	for len(ts.due) > 0 && !ts.due[0].when.After(now) {
		t := ts.due[0]
		if t.repeat {
			t.arm() // the next deadline is after now, so this loop ends
		} else {
			t.disarm()
		}
		t.call()
	}
}

// runImmediates runs the immediates queued so far; one queued while they run
// waits for the next turn, as in node.
func (ts *timers) runImmediates() {
	batch := ts.immediates
	ts.immediates = nil
	for _, t := range batch {
		if t.armed {
			t.disarm()
			t.call()
		}
	}
}
