package nodejs

// child_process.fork carries a channel between parent and child: Node gives the
// child a socket on descriptor 3 and speaks newline-delimited JSON over it. That
// is what Playwright uses to download a browser out of process (it does so
// because node once exited 0 after an uncaught exception, see
// oopDownloadBrowserMain), and it is why fork cannot be faked with a plain spawn.
//
// This file builds both halves: the parent side around a socketpair, and the
// child side that process.send() writes to. Handles cannot be sent through the
// channel (Node's advanced serialization), and a message is a JSON value, not an
// object identity - both are limits of the same kind: a channel carries values.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"

	"github.com/dop251/goja"
)

// ipcChannel is one end of the parent/child channel.
type ipcChannel struct {
	mu sync.Mutex
	f  *os.File
	w  *bufio.Writer
}

func newIPCChannel(f *os.File) *ipcChannel {
	return &ipcChannel{f: f, w: bufio.NewWriter(f)}
}

// send writes one message as a JSON line, the shape Node's channel uses.
func (c *ipcChannel) send(value goja.Value) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.f == nil {
		return errors.New("channel is closed")
	}
	b, err := json.Marshal(exportPlain(value))
	if err != nil {
		return err
	}
	if _, err := c.w.Write(b); err != nil {
		return err
	}
	if err := c.w.WriteByte('\n'); err != nil {
		return err
	}
	return c.w.Flush()
}

// readLoop hands every complete line to onMessage as parsed JSON.
func (c *ipcChannel) readLoop(onMessage func(msg any)) {
	r := bufio.NewReader(c.f)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 1 {
			var msg any
			if json.Unmarshal(line[:len(line)-1], &msg) == nil {
				onMessage(msg)
			}
		}
		if err != nil {
			return
		}
	}
}

func (c *ipcChannel) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.f != nil {
		_ = c.f.Close()
		c.f = nil
	}
}

// exportPlain turns a JS value into something encoding/json can write: plain Go
// values, no runtime or object identities.
func exportPlain(v goja.Value) any {
	if v == nil {
		return nil
	}
	return v.Export()
}

// installChildIPC gives a forked child its process.send and "message" events.
// The descriptor comes from NODE_CHANNEL_FD, as in Node.
func installChildIPC(rt *goja.Runtime, p *processState) *ipcChannel {
	fdText := os.Getenv("NODE_CHANNEL_FD")
	if fdText == "" {
		return nil
	}
	fd, err := strconv.Atoi(fdText)
	if err != nil || fd < 3 {
		return nil
	}
	// The descriptor is inherited, so it is wrapped rather than opened.
	f := os.NewFile(uintptr(fd), "ipc")
	if f == nil {
		return nil
	}
	ch := newIPCChannel(f)
	obj := p.obj
	_ = obj.Set("connected", true)
	_ = obj.Set("send", func(call goja.FunctionCall) goja.Value {
		if err := ch.send(call.Argument(0)); err != nil {
			return rt.ToValue(false)
		}
		return rt.ToValue(true)
	})
	_ = obj.Set("disconnect", func(call goja.FunctionCall) goja.Value {
		ch.close()
		_ = obj.Set("connected", false)
		return goja.Undefined()
	})
	state := stateOf(rt)
	go ch.readLoop(func(msg any) {
		if state == nil || state.host == nil {
			return
		}
		state.host.Go(func(rt *goja.Runtime) {
			set := p.signals()
			set.mu.Lock()
			fns := append([]goja.Callable(nil), set.handlers["message"]...)
			set.mu.Unlock()
			for _, fn := range fns {
				_, _ = fn(goja.Undefined(), rt.ToValue(msg))
			}
		})
	})
	return ch
}

// forkChild starts kuhl again with a module, as Node's fork does, and gives the
// child descriptor 3 as the channel. The child is kuhl itself (process.execPath),
// so a forked script sees the same runtime.
func forkChild(rt *goja.Runtime, call goja.FunctionCall) (*childProcess, error) {
	modulePath := call.Argument(0).String()
	args := stringList(call.Argument(1))
	opts := argObject(rt, call.Argument(2))

	execPath := ""
	if pv := rt.Get("process"); pv != nil {
		if po, ok := pv.(*goja.Object); ok {
			execPath = po.Get("execPath").String()
		}
	}
	if execPath == "" {
		e, err := os.Executable()
		if err != nil {
			return nil, err
		}
		execPath = e
	}
	// A fork starts a program too, so it needs the same permission.
	if err := checkAllowed(stateOf(rt), execPath); err != nil {
		return nil, err
	}

	argv := append([]string{modulePath}, args...)
	// The child gets descriptor 3 for the channel; the environment says so, which
	// is how Node tells its child as well.
	child, err := spawnChildFrom(rt, call, execPath, argv, opts, true)
	if err != nil {
		return nil, err
	}
	return child, nil
}

var errIPCNotSupported = fmt.Errorf("child_process.fork needs a socket pair, which kuhl cannot create on this platform (use spawn)")
