package nodejs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/eventloop"
)

// child_process, narrow on purpose.
//
// kuhl keeps scripts away from processes because a script with a process is a
// script with a shell. This module exists for one buyer: Playwright starts a
// browser and talks to it over pipes. So there is no shell, and every program has
// to be named on the command line. Without an allow list the module loads and
// every start is refused, so a script that only requires it still loads.
//
// The child's output arrives while the script waits, which is why this needs the
// live host: every event is delivered with host.Go.

// installChildProcess is the bridge under jsmodules/child_process.js.
func installChildProcess(rt *goja.Runtime) {
	start := func(launch func(*goja.Runtime, goja.FunctionCall) (*childProcess, error)) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			child, err := launch(rt, call)
			if e, ok := err.(*startError); ok {
				panic(e.object(rt, call))
			}
			if err != nil {
				panic(rt.NewGoError(err))
			}
			return child.object(rt)
		}
	}
	_ = rt.Set("__kuhlChildProcess", map[string]any{
		"spawn": start(spawnChild),
		"fork":  start(forkChild),
		"spawnSync": func(call goja.FunctionCall) goja.Value {
			out, err := spawnChildSync(rt, call)
			if err != nil {
				panic(rt.NewGoError(err))
			}
			return out
		},
	})
}

// startError is a program that was allowed but could not be started.
type startError struct {
	call    string // spawn or spawnSync
	command string
	cause   error
}

func (e *startError) Error() string { return e.cause.Error() }

// object is the error of node's 'error' event: "spawn name ENOENT".
func (e *startError) object(rt *goja.Runtime, call goja.FunctionCall) *goja.Object {
	cause := e.cause
	if errors.Is(cause, exec.ErrNotFound) {
		cause = os.ErrNotExist
	}
	obj := rt.ToValue(nodeErr(rt, cause, e.call+" "+e.command, e.command)).ToObject(rt)
	_ = obj.Set("message", e.call+" "+e.command+" "+propString(obj, "code"))
	_ = obj.Set("spawnargs", stringList(call.Argument(1)))
	return obj
}

// blockedError names the switch, because the person reading it is usually
// looking at a Playwright failure and needs the one thing to do.
func blockedError(name string) error {
	return fmt.Errorf(`starting "%s" is not allowed: kuhl starts only programs named with --allow-process (ERR_CHILD_PROCESS_BLOCKED)`, name)
}

// checkAllowed decides whether a program may start and returns the absolute
// path that was checked; the caller must start exactly that file. A permission
// is matched on the name as written, the resolved path and, for a bare name
// found through PATH, the base name, so "chromium", "/usr/bin/chromium" and a
// symlink are one permission. "*" allows everything; a permission ending in "/"
// covers a directory. dir is the child's cwd: a relative path is resolved
// against it, as the start itself would. Starting kuhl itself must not widen
// the permissions, so its arguments may not carry --allow-process.
func checkAllowed(st *runtimeState, command, dir string, args []string) (string, error) {
	if st == nil || len(st.allow) == 0 {
		return "", blockedError(command)
	}
	bare := !strings.ContainsAny(command, `/\`)
	resolved := command
	if bare {
		if p, err := exec.LookPath(command); err == nil {
			resolved = p
		}
	} else if dir != "" && !filepath.IsAbs(command) {
		resolved = filepath.Join(dir, command)
	}
	if abs, err := filepath.Abs(resolved); err == nil {
		resolved = abs
	}
	if isSelf(st, resolved) {
		for _, a := range args {
			if strings.HasPrefix(a, "--allow-process") {
				return "", fmt.Errorf(`starting kuhl with --allow-process is not allowed: a child gets no more permissions than its parent (ERR_CHILD_PROCESS_BLOCKED)`)
			}
		}
	}
	if batchFile(goruntime.GOOS, resolved) {
		return "", fmt.Errorf(`spawn %s EINVAL: a .bat or .cmd file runs through cmd.exe, which re-reads its arguments as a command line; kuhl refuses it as node does without shell (CVE-2024-27980)`, command)
	}
	base := filepath.Base(resolved)
	same := samePath(goruntime.GOOS)
	for _, want := range st.allow {
		switch {
		case want == "*":
			return resolved, nil
		case same(want, command) || same(want, resolved) || (bare && same(want, base)):
			return resolved, nil
		case strings.HasSuffix(want, string(filepath.Separator)) && len(resolved) >= len(want) && same(resolved[:len(want)], want):
			return resolved, nil
		}
	}
	return "", blockedError(command)
}

// samePath compares paths the way the file system does: Windows ignores case,
// so "C:\\Windows\\System32" from the command line and "system32" from PATH
// are one directory.
func samePath(goos string) func(a, b string) bool {
	if goos == "windows" {
		return strings.EqualFold
	}
	return func(a, b string) bool { return a == b }
}

// batchFile reports whether Windows would hand path to cmd.exe. An argument
// such as `x" & whoami & "` then escapes the quoting and runs a command.
func batchFile(goos, path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return goos == "windows" && (ext == ".bat" || ext == ".cmd")
}

// isSelf reports whether path is this binary, symlinks followed.
func isSelf(st *runtimeState, path string) bool {
	self := st.execPath
	if self == "" {
		self, _ = os.Executable()
	}
	a, err1 := filepath.EvalSymlinks(path)
	b, err2 := filepath.EvalSymlinks(self)
	return err1 == nil && err2 == nil && a == b
}

// loaderVars are environment variables that make any program load foreign
// code; a script may not hand them to a child it was allowed to start.
func loaderVar(key string) bool {
	k := strings.ToUpper(key)
	return strings.HasPrefix(k, "LD_") || strings.HasPrefix(k, "DYLD_")
}

// optDir reads options.cwd.
func optDir(opts *goja.Object) string {
	if opts == nil {
		return ""
	}
	if v := opts.Get("cwd"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		return v.String()
	}
	return ""
}

// childEvents is the event list of one bridge object. Listeners are only ever
// called on the loop goroutine.
type childEvents struct {
	mu        sync.Mutex
	listeners map[string][]goja.Callable
}

func (e *childEvents) add(name string, fn goja.Callable) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.listeners == nil {
		e.listeners = map[string][]goja.Callable{}
	}
	e.listeners[name] = append(e.listeners[name], fn)
}

func (e *childEvents) get(name string) []goja.Callable {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.listeners[name])
}

// listen is the on() of a bridge object.
func (e *childEvents) listen(call goja.FunctionCall) goja.Value {
	if fn, ok := goja.AssertFunction(call.Argument(1)); ok {
		e.add(call.Argument(0).String(), fn)
	}
	return goja.Undefined()
}

// emitEvent calls the listeners for one event on the loop goroutine.
func emitEvent(rt *goja.Runtime, e *childEvents, name string, args ...any) {
	for _, fn := range e.get(name) {
		vals := make([]goja.Value, len(args))
		for i, a := range args {
			vals[i] = rt.ToValue(a)
		}
		if _, err := fn(goja.Undefined(), vals...); err != nil {
			panic(err)
		}
	}
}

// childStream is one pipe of a child: a readable end that delivers data and
// close, a writable end that takes bytes. Playwright needs exactly that plus
// pause and resume.
type childStream struct {
	name     string
	readable bool
	writable bool

	file *os.File
	host *liveHost

	events *childEvents

	mu     sync.Mutex
	paused bool
	done   bool
	// exited is set when the child is gone: from then on a pipe that stays
	// silent for exitGrace is over, even if a helper still holds it open.
	exited bool
	buf    [][]byte
	// wake lets a paused readLoop go on; credit caps the chunks on their way
	// to the loop. Both are made on first use, under mu.
	wake   chan struct{}
	credit chan struct{}
}

// attach puts the JS surface of a stream on an object; pipeStream in
// child_process.js makes the stream a script sees out of it.
func (st *childStream) attach(rt *goja.Runtime) *goja.Object {
	obj := rt.NewObject()
	_ = obj.Set("readable", st.readable)
	_ = obj.Set("writable", st.writable)
	_ = obj.Set("on", st.events.listen)
	_ = obj.Set("pause", func(goja.FunctionCall) goja.Value {
		st.mu.Lock()
		st.paused = true
		st.mu.Unlock()
		return obj
	})
	_ = obj.Set("resume", func(goja.FunctionCall) goja.Value {
		st.mu.Lock()
		st.paused = false
		pending := st.buf
		st.buf = nil
		wake := st.wakeLocked()
		st.mu.Unlock()
		for _, chunk := range pending {
			st.deliverData(chunk)
		}
		select {
		case wake <- struct{}{}:
		default:
		}
		return obj
	})
	// write answers false when the child does not read any more.
	_ = obj.Set("write", func(call goja.FunctionCall) goja.Value {
		data := bytesOf(rt, call.Argument(0))
		st.mu.Lock()
		file := st.file
		st.mu.Unlock()
		if file == nil {
			return rt.ToValue(false)
		}
		_, err := file.Write(data)
		return rt.ToValue(err == nil)
	})
	end := func(goja.FunctionCall) goja.Value {
		st.mu.Lock()
		file := st.file
		st.file = nil
		st.mu.Unlock()
		if file != nil {
			file.Close()
		}
		return obj
	}
	_ = obj.Set("end", end)
	return obj
}

// jsBuffer turns Go bytes into what Node gives a data listener: a Buffer, not an
// array of numbers. Scripts call toString() on it, and an array would answer
// "104,97,108,108,111".
func jsBuffer(rt *goja.Runtime, data []byte) goja.Value {
	ctor := rt.Get("Buffer")
	if obj, ok := ctor.(*goja.Object); ok {
		if from := obj.Get("from"); from != nil {
			if fn, ok := goja.AssertFunction(from); ok {
				if v, err := fn(ctor, rt.ToValue(data)); err == nil {
					return v
				}
			}
		}
	}
	return rt.ToValue(data)
}

// bytesOf turns a JS value into bytes: a Buffer, a string, or anything with a
// toString.
func bytesOf(rt *goja.Runtime, v goja.Value) []byte {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	if exp := v.Export(); exp != nil {
		if b, ok := exp.([]byte); ok {
			return b
		}
	}
	return []byte(v.String())
}

const exitGrace = 200 * time.Millisecond

// childExited bounds the wait for the end of an output pipe. A browser leaves
// helpers behind that inherited it; node would wait for them.
func (st *childStream) childExited() {
	st.mu.Lock()
	st.exited = true
	file := st.file
	st.mu.Unlock()
	if file != nil && file.SetReadDeadline(time.Now().Add(exitGrace)) != nil {
		// No deadlines on this pipe (Windows): closing it ends the read.
		time.AfterFunc(exitGrace, func() { file.Close() })
	}
}

// readLoop copies the pipe into data events until the child closes it.
func (st *childStream) readLoop(r io.Reader) {
	buf := make([]byte, 64*1024)
	for {
		// A paused stream stops reading: the child then blocks on a full pipe
		// instead of this process buffering everything it writes.
		st.mu.Lock()
		paused, exited, wake := st.paused, st.exited, st.wakeLocked()
		if st.credit == nil {
			st.credit = make(chan struct{}, 4)
		}
		credit := st.credit
		st.mu.Unlock()
		if paused {
			<-wake
			continue
		}
		if exited {
			_ = st.file.SetReadDeadline(time.Now().Add(exitGrace))
		}
		n, err := r.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			credit <- struct{}{}
			st.deliverData(chunk)
		}
		if err != nil {
			break
		}
	}
	st.deliverClose()
}

func (st *childStream) wakeLocked() chan struct{} {
	if st.wake == nil {
		st.wake = make(chan struct{}, 1)
	}
	return st.wake
}

func (st *childStream) deliverData(chunk []byte) {
	st.mu.Lock()
	if st.done {
		st.mu.Unlock()
		return
	}
	if st.paused {
		st.buf = append(st.buf, chunk)
		st.mu.Unlock()
		return
	}
	credit := st.credit
	st.mu.Unlock()
	st.host.Go(func(rt *goja.Runtime) {
		if credit != nil {
			<-credit
		}
		emitEvent(rt, st.events, "data", jsBuffer(rt, chunk))
	})
}

func (st *childStream) deliverClose() {
	st.mu.Lock()
	if st.done {
		st.mu.Unlock()
		return
	}
	st.done = true
	st.mu.Unlock()
	st.host.Go(func(rt *goja.Runtime) { emitEvent(rt, st.events, "close") })
}

// childProcess is one started child. kill is safe from any goroutine.
type childProcess struct {
	cmd    *exec.Cmd
	pid    int
	events *childEvents
	host   *liveHost

	stdin  *childStream
	stdout *childStream
	stderr *childStream
	extra  []*childStream
	// ipc is the fork channel: messages instead of bytes.
	ipc *ipcChannel

	// keep is the interval that holds the loop open until the child is gone and
	// its output delivered. child.unref() clears it, child.ref() puts it back,
	// as in node.
	keep     *eventloop.Interval
	released bool
}

// stdioMode reads the stdio option of one descriptor: "pipe", "ignore",
// "inherit", "overlapped", a number for an inherited descriptor, or nil.
func stdioMode(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return "pipe"
	}
	if s, ok := v.Export().(string); ok {
		return s
	}
	return "pipe"
}

// stringList reads a JS array of strings.
func stringList(v goja.Value) []string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return nil
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return nil
	}
	n := int(obj.Get("length").ToInteger())
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, obj.Get(fmt.Sprint(i)).String())
	}
	return out
}

// argsAndOptions reads what follows the command. The argument list may be left
// out: spawn(command, options) is node's short form.
func argsAndOptions(rt *goja.Runtime, call goja.FunctionCall) ([]string, *goja.Object) {
	if obj, ok := call.Argument(1).(*goja.Object); ok && obj.ClassName() != "Array" {
		return nil, argObject(rt, obj)
	}
	return stringList(call.Argument(1)), argObject(rt, call.Argument(2))
}

// refuseShell comes before the permission check: a script that asked for a shell
// must learn that, not that the program is not allowed.
func refuseShell(opts *goja.Object, name string) error {
	if opts != nil {
		if shell := opts.Get("shell"); shell != nil && shell.ToBoolean() {
			return fmt.Errorf("child_process.%s: shell is not available in kuhl (pass the program and its arguments)", name)
		}
	}
	return nil
}

// envList turns an env object into what exec.Command wants.
func envList(rt *goja.Runtime, v goja.Value) []string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return os.Environ()
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return os.Environ()
	}
	out := make([]string, 0, 32)
	for _, k := range obj.Keys() {
		if loaderVar(k) {
			continue
		}
		out = append(out, k+"="+obj.Get(k).String())
	}
	return out
}

// spawnChild starts a program and returns the JS child object.
func spawnChild(rt *goja.Runtime, call goja.FunctionCall) (*childProcess, error) {
	args, opts := argsAndOptions(rt, call)
	return spawnChildFrom(rt, call, call.Argument(0).String(), args, opts, false)
}

// spawnChildFrom is spawn with the command already read. fork uses it: the
// program is process.execPath, the arguments begin with the module, and the
// first extra descriptor carries the channel instead of a byte stream.
func spawnChildFrom(rt *goja.Runtime, call goja.FunctionCall, command string, args []string, opts *goja.Object, forked bool) (*childProcess, error) {
	if err := refuseShell(opts, "spawn"); err != nil {
		return nil, err
	}
	state := stateOf(rt)
	path, err := checkAllowed(state, command, optDir(opts), args)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(path, args...)
	cmd.Args[0] = command
	// A multicall host decides from argv[0] which command it runs. Starting
	// this binary again by its file name would lose the command name, so the
	// child gets the name the host knows us by (empty in the standalone case).
	if state.selfName != "" && command == state.execPath {
		cmd.Args[0] = state.selfName
	}
	if opts != nil {
		if v := opts.Get("cwd"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			cmd.Dir = v.String()
		}
		cmd.Env = envList(rt, opts.Get("env"))
		if v := opts.Get("detached"); v != nil && v.ToBoolean() {
			setProcessGroup(cmd)
		}
	}

	child := &childProcess{
		cmd:    cmd,
		events: &childEvents{},
		host:   state.host,
	}
	// The child's ends of the pipes have to go after Start, or no EOF ever
	// arrives; when the start fails, ours go too. The pipes are not exec's own
	// (StdoutPipe): Wait closes those, and what was not read by then is lost.
	var closeAfterStart, ours []*os.File
	started := false
	defer func() {
		for _, f := range closeAfterStart {
			f.Close()
		}
		if !started {
			for _, f := range ours {
				f.Close()
			}
		}
	}()

	// stdio: default is pipe for all three, like Node.
	stdio := []goja.Value{}
	if opts != nil {
		if v := opts.Get("stdio"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			if obj, ok := v.(*goja.Object); ok && obj.Get("length") != nil {
				for i := 0; i < int(obj.Get("length").ToInteger()); i++ {
					stdio = append(stdio, obj.Get(fmt.Sprint(i)))
				}
			} else {
				stdio = append(stdio, v)
			}
		}
	}
	mode := func(i int) string {
		if i < len(stdio) {
			return stdioMode(stdio[i])
		}
		// fork always gets a channel on descriptor 3, as in node.
		if forked && i == 3 {
			return "ipc"
		}
		return "pipe"
	}

	// "inherit" hands the real descriptor to the child, as node does: a script
	// that asks for it wants the output where its own output goes.
	if mode(0) == "inherit" {
		cmd.Stdin = os.Stdin
	}
	if mode(1) == "inherit" {
		cmd.Stdout = os.Stdout
	}
	if mode(2) == "inherit" {
		cmd.Stderr = os.Stderr
	}

	if mode(0) == "pipe" {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		closeAfterStart, ours = append(closeAfterStart, r), append(ours, w)
		cmd.Stdin = r
		child.stdin = &childStream{name: "stdin", writable: true, host: state.host, events: &childEvents{}, file: w}
	}
	output := func(name string) (*childStream, *os.File, error) {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, nil, err
		}
		closeAfterStart, ours = append(closeAfterStart, w), append(ours, r)
		return &childStream{name: name, readable: true, host: state.host, events: &childEvents{}, file: r}, w, nil
	}
	if mode(1) == "pipe" {
		st, w, err := output("stdout")
		if err != nil {
			return nil, err
		}
		child.stdout, cmd.Stdout = st, w
	}
	if mode(2) == "pipe" {
		st, w, err := output("stderr")
		if err != nil {
			return nil, err
		}
		child.stderr, cmd.Stderr = st, w
	}

	// Descriptors 3 and up are Playwright's CDP channel.
	extraCount := 0
	for i := 3; i < len(stdio) || (forked && i == 3); i++ {
		if m := mode(i); m == "pipe" || m == "ipc" {
			extraCount++
		}
	}
	var ipcFile *os.File
	var extraFiles []*os.File
	if extraCount > 0 {
		pairs, err := socketPairs(extraCount, forked)
		if err != nil {
			return nil, err
		}
		for i, pair := range pairs {
			// Descriptor 4 is the direction Playwright reads from, and the
			// only one that matters to its pipe transport: a socketpair only
			// reports EOF when every descriptor of the child's whole tree is
			// gone, a pipe reports it when the write end is closed.
			if i == 1 && !(forked && i == 0) {
				pipe, err := readPipe()
				if err != nil {
					return nil, err
				}
				pair.parent.Close()
				pair.child.Close()
				pair = pipe
			}
			extraFiles = append(extraFiles, pair.child)
			if pair.closable {
				closeAfterStart = append(closeAfterStart, pair.child)
			}
			st := &childStream{
				name:     fmt.Sprintf("stdio[%d]", 3+i),
				readable: true, writable: !pair.closable,
				host: state.host, events: &childEvents{}, file: pair.parent,
			}
			child.extra = append(child.extra, st)
			// The channel is not a byte stream: its lines are messages.
			if forked && i == 0 {
				ipcFile = pair.parent
				continue
			}
			go st.readLoop(pair.parent)
		}
	}

	// The child learns the descriptor number from the environment, as in node.
	if forked {
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		cmd.Env = append(cmd.Env, "NODE_CHANNEL_FD=3", "NODE_CHANNEL_SERIALIZATION_MODE=json")
	}

	if err := startChild(cmd, extraFiles); err != nil {
		return nil, &startError{"spawn", command, err}
	}
	started = true
	for _, st := range []*childStream{child.stdout, child.stderr} {
		if st != nil {
			go st.readLoop(st.file)
		}
	}
	child.pid = cmd.Process.Pid
	if ipcFile != nil {
		child.ipc = newIPCChannel(ipcFile)
		ipc := child.ipc
		go ipc.readLoop(func(msg any) {
			if state.host == nil {
				return
			}
			state.host.Go(func(rt *goja.Runtime) {
				emitEvent(rt, child.events, "message", rt.ToValue(msg), nil)
			})
		})
	}

	// Node keeps its event loop open while a child runs; goja ends it as soon as
	// no timer is left, which would drop the child's output. One idle interval
	// is the handle that holds the loop open until the child is gone; unref()
	// clears it so a background service (esbuild) lets the script exit.
	child.setKeep(true)

	// No child outlives the run: killing it here is what keeps a lost browser
	// from filling the machine after a script fails.
	if state.host != nil {
		state.host.OnClose(func() { child.killNow() })
	}

	go func() {
		err := cmd.Wait()
		code := 0
		sig := ""
		if cmd.ProcessState != nil {
			if name, killed := signalOf(cmd.ProcessState); killed {
				sig = name
				code = 0
			} else {
				code = cmd.ProcessState.ExitCode()
			}
		} else if err != nil {
			code = -1
		}
		// The helper processes of a browser can outlive the direct child while
		// still holding descriptor 4, so the stream would never end on its own.
		for _, st := range child.extra {
			st.deliverClose()
		}
		for _, st := range []*childStream{child.stdout, child.stderr} {
			if st != nil {
				st.childExited()
			}
		}
		state.host.Go(func(rt *goja.Runtime) {
			emitEvent(rt, child.events, "exit", code, nilIfEmpty(sig))
		})
	}()

	return child, nil
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// setKeep turns the child's hold on the event loop on or off; on the loop
// goroutine only.
func (c *childProcess) setKeep(on bool) {
	if c.host == nil {
		return
	}
	if on && c.keep == nil && !c.released {
		c.keep = c.host.loop.SetInterval(func(*goja.Runtime) {}, 250*time.Millisecond)
	} else if !on && c.keep != nil {
		c.host.loop.ClearInterval(c.keep)
		c.keep = nil
	}
}

// killNow kills the child and, when it was started detached, its whole group.
func (c *childProcess) killNow() {
	if c.cmd.Process == nil {
		return
	}
	if inOwnGroup(c.cmd) {
		_ = killGroup(c.pid)
		return
	}
	_ = c.cmd.Process.Kill()
}

// object is the bridge child: child_process.js builds a ChildProcess on it.
func (c *childProcess) object(rt *goja.Runtime) *goja.Object {
	obj := rt.NewObject()
	_ = obj.Set("on", c.events.listen)
	_ = obj.Set("ref", func() { c.setKeep(true) })
	_ = obj.Set("unref", func() { c.setKeep(false) })
	// release comes with 'close': the child is gone and its output delivered.
	// Ending the hold at the exit would drop events that are still queued.
	_ = obj.Set("release", func() {
		c.released = true
		c.setKeep(false)
	})
	_ = obj.Set("pid", c.pid)
	if c.ipc != nil {
		// The channel of a fork: messages in both directions, not bytes.
		_ = obj.Set("send", func(call goja.FunctionCall) goja.Value {
			return rt.ToValue(c.ipc.send(call.Argument(0)) == nil)
		})
		_ = obj.Set("disconnect", c.ipc.close)
	}
	var stdio []any
	for _, st := range append([]*childStream{c.stdin, c.stdout, c.stderr}, c.extra...) {
		if st == nil || c.ipc != nil && st == c.extra[0] {
			stdio = append(stdio, nil)
			continue
		}
		stdio = append(stdio, st.attach(rt))
	}
	_ = obj.Set("stdio", rt.NewArray(stdio...))
	_ = obj.Set("kill", func(sig string) bool {
		if inOwnGroup(c.cmd) {
			return signalGroup(c.pid, sig) == nil
		}
		return signalProcess(c.cmd.Process, sig) == nil
	})
	return obj
}

// syncOutput is a Buffer, or a string when an encoding was asked for.
func syncOutput(rt *goja.Runtime, b []byte, encoding string) goja.Value {
	if encoding == "buffer" {
		return jsBuffer(rt, b)
	}
	if s, ok := encodeString(b, encoding); ok {
		return rt.ToValue(s)
	}
	return rt.ToValue(string(b))
}

// spawnChildSync runs a program to the end and returns what Node returns.
func spawnChildSync(rt *goja.Runtime, call goja.FunctionCall) (goja.Value, error) {
	command := call.Argument(0).String()
	args, opts := argsAndOptions(rt, call)
	if err := refuseShell(opts, "spawnSync"); err != nil {
		return nil, err
	}
	state := stateOf(rt)
	path, err := checkAllowed(state, command, optDir(opts), args)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(path, args...)
	cmd.Args[0] = command
	// Same rule as spawnChildFrom: the child must learn the command name the
	// multicall host knows, not the file name on disk.
	if state.selfName != "" && command == state.execPath {
		cmd.Args[0] = state.selfName
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if opts != nil {
		if v := opts.Get("input"); v != nil {
			cmd.Stdin = bytes.NewReader(bytesOf(rt, v))
		}
		if v := opts.Get("stdio"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			modes := []string{stdioMode(v), stdioMode(v), stdioMode(v)}
			if list, ok := v.(*goja.Object); ok {
				for i := range modes {
					modes[i] = stdioMode(list.Get(fmt.Sprint(i)))
				}
			}
			if modes[0] == "inherit" && cmd.Stdin == nil {
				cmd.Stdin = os.Stdin
			}
			if modes[1] == "inherit" {
				cmd.Stdout = os.Stdout
			}
			if modes[2] == "inherit" {
				cmd.Stderr = os.Stderr
			}
		}
	}
	// Node's default for both sync forms is a Buffer; a string only on request.
	encoding := "buffer"
	if opts != nil {
		if v := opts.Get("cwd"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			cmd.Dir = v.String()
		}
		cmd.Env = envList(rt, opts.Get("env"))
		if v := opts.Get("encoding"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			encoding = v.String()
		}
	}
	start := time.Now()
	err = cmd.Run()
	status := 0
	if cmd.ProcessState != nil {
		status = cmd.ProcessState.ExitCode()
	}
	if err != nil && status == 0 {
		status = -1
	}

	out := rt.NewObject()
	_ = out.Set("status", status)
	_ = out.Set("signal", nil)
	if cmd.ProcessState != nil {
		if name, killed := signalOf(cmd.ProcessState); killed {
			_ = out.Set("signal", name)
			_ = out.Set("status", nil)
		}
	}
	_ = out.Set("error", nil)
	if cmd.Process != nil {
		_ = out.Set("pid", cmd.Process.Pid)
	} else {
		// The program never started: node answers pid 0, no status and the reason.
		_ = out.Set("pid", 0)
		_ = out.Set("status", nil)
		_ = out.Set("error", (&startError{"spawnSync", command, err}).object(rt, call))
	}
	so, se := syncOutput(rt, stdout.Bytes(), encoding), syncOutput(rt, stderr.Bytes(), encoding)
	_ = out.Set("stdout", so)
	_ = out.Set("stderr", se)
	_ = out.Set("output", rt.NewArray(goja.Null(), so, se))
	_ = out.Set("elapsed", time.Since(start).Milliseconds())
	return out, nil
}
