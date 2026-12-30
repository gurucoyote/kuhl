package nodejs

import (
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/buffer"
	"github.com/dop251/goja_nodejs/require"
)

func init() {
	require.RegisterCoreModule("fs", RequireFS)
	require.RegisterCoreModule("fs/promises", RequireFSPromises)
}

// RequireFS installs the synchronous fs API plus fs.promises.
func RequireFS(rt *goja.Runtime, module *goja.Object) {
	exports := module.Get("exports").(*goja.Object)

	exports.Set("readFileSync", func(call goja.FunctionCall) goja.Value {
		enc := argOptionString(rt, arg(call, 1), "encoding")
		// A number is a descriptor: readFileSync(0) reads stdin, as in Node.
		var p string
		var b []byte
		var err error
		if fd, isNum := numberArg(arg(call, 0)); isNum {
			b, err = io.ReadAll(openFD(rt, fd, "read"))
		} else {
			p = fsPath(rt, arg(call, 0), "path")
			b, err = os.ReadFile(p)
		}
		if err != nil {
			throw(rt, err, "open", p)
		}
		if enc != "" {
			s, ok := encodeString(b, enc)
			if !ok {
				panic(rt.NewTypeError("Unknown encoding: " + enc))
			}
			return rt.ToValue(s)
		}
		return buffer.WrapBytes(rt, b)
	})

	exports.Set("writeFileSync", func(call goja.FunctionCall) goja.Value {
		return writeFile(rt, call, "w")
	})

	exports.Set("appendFileSync", func(call goja.FunctionCall) goja.Value {
		return writeFile(rt, call, "a")
	})

	exports.Set("existsSync", func(call goja.FunctionCall) goja.Value {
		p, ok := fsPathArg(rt, arg(call, 0))
		if !ok {
			return rt.ToValue(false) // existsSync never throws
		}
		_, err := os.Stat(p)
		return rt.ToValue(err == nil)
	})

	// mkdtempSync: a temporary directory with the given prefix. Playwright makes
	// its artifacts directory with it before it starts the browser.
	exports.Set("mkdtempSync", func(call goja.FunctionCall) goja.Value {
		prefix := fsPath(rt, arg(call, 0), "prefix")
		if prefix == "" {
			panic(rt.NewTypeError("mkdtempSync: the prefix must be a non-empty string"))
		}
		dir := filepath.Dir(prefix)
		base := filepath.Base(prefix)
		created, err := os.MkdirTemp(dir, base+"*")
		if err != nil {
			throw(rt, err, "mkdtemp", prefix)
		}
		return rt.ToValue(created)
	})
	exports.Set("mkdirSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		opts := arg(call, 1)
		mode := os.FileMode(argOptionInt(rt, opts, "mode", 0o777)).Perm()
		var err error
		if argOptionBool(rt, opts, "recursive") {
			err = os.MkdirAll(p, mode)
		} else {
			err = os.Mkdir(p, mode)
		}
		if err != nil {
			throw(rt, err, "mkdir", p)
		}
		return goja.Undefined()
	})

	exports.Set("rmSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		opts := arg(call, 1)
		recursive := argOptionBool(rt, opts, "recursive")
		force := argOptionBool(rt, opts, "force")
		err := os.Remove(p)
		if err != nil && recursive && isDir(p) {
			err = os.RemoveAll(p)
		}
		if err != nil {
			if force && os.IsNotExist(err) {
				return goja.Undefined()
			}
			throw(rt, err, "rm", p)
		}
		return goja.Undefined()
	})

	exports.Set("unlinkSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		// os.Remove deletes an empty directory too; Node's unlink refuses it.
		// The refusal is the system call's, not ours: Linux answers EISDIR,
		// macOS answers EPERM, and node reports whatever it gets.
		if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
			if uerr := syscall.Unlink(p); uerr != nil {
				throw(rt, uerr, "unlink", p)
			}
		}
		if err := os.Remove(p); err != nil {
			throw(rt, err, "unlink", p)
		}
		return goja.Undefined()
	})

	exports.Set("rmdirSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		var err error
		if argOptionBool(rt, arg(call, 1), "recursive") {
			err = os.RemoveAll(p)
		} else {
			// os.Remove deletes a file as well; Node's rmdir refuses it.
			if fi, statErr := os.Lstat(p); statErr == nil && !fi.IsDir() {
				panic(newJSError(rt, fmt.Sprintf("ENOTDIR: not a directory, rmdir '%s'", p),
					map[string]any{"code": "ENOTDIR", "syscall": "rmdir", "path": p}))
			}
			err = os.Remove(p)
		}
		if err != nil {
			throw(rt, err, "rmdir", p)
		}
		return goja.Undefined()
	})

	exports.Set("renameSync", func(call goja.FunctionCall) goja.Value {
		from, to := fsPath(rt, arg(call, 0), "oldPath"), fsPath(rt, arg(call, 1), "newPath")
		if err := os.Rename(from, to); err != nil {
			throw(rt, err, "rename", from)
		}
		return goja.Undefined()
	})

	exports.Set("copyFileSync", func(call goja.FunctionCall) goja.Value {
		from, to := fsPath(rt, arg(call, 0), "src"), fsPath(rt, arg(call, 1), "dest")
		b, err := os.ReadFile(from)
		if err != nil {
			throw(rt, err, "copyfile", from)
		}
		if err := os.WriteFile(to, b, 0o666); err != nil {
			throw(rt, err, "copyfile", to)
		}
		return goja.Undefined()
	})

	exports.Set("readdirSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		withTypes := argOptionBool(rt, arg(call, 1), "withFileTypes")
		entries, err := os.ReadDir(p)
		if err != nil {
			throw(rt, err, "readdir", p)
		}
		out := make([]any, 0, len(entries))
		for _, e := range entries {
			if !withTypes {
				out = append(out, e.Name())
				continue
			}
			out = append(out, dirent(rt, e.Name(), e.IsDir(), e.Type()&os.ModeSymlink != 0))
		}
		return rt.ToValue(out)
	})

	// fs.glob: the pattern walker lives in glob.go; here it is joined to the
	// callback and Dirent shapes Node answers with.
	exports.Set("globSync", func(call goja.FunctionCall) goja.Value {
		pattern := arg(call, 0).String()
		return globResult(rt, pattern, arg(call, 1))
	})

	exports.Set("glob", func(call goja.FunctionCall) goja.Value {
		pattern := arg(call, 0).String()
		opts := arg(call, 1)
		cb := lastFuncArg(call)
		callbackLater(rt, cb, goja.Undefined(), globResult(rt, pattern, opts))
		return goja.Undefined()
	})

	exports.Set("statSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		fi, err := os.Stat(p)
		if err != nil {
			throw(rt, err, "stat", p)
		}
		return stats(rt, fi, argOptionBool(rt, arg(call, 1), "bigint"))
	})

	exports.Set("lstatSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		fi, err := os.Lstat(p)
		if err != nil {
			throw(rt, err, "lstat", p)
		}
		return stats(rt, fi, argOptionBool(rt, arg(call, 1), "bigint"))
	})

	exports.Set("realpathSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		real, err := realPath(p)
		if err != nil {
			throw(rt, err, "realpath", p)
		}
		return rt.ToValue(real)
	})

	// utimes sets the access and modification time. Playwright's installer takes
	// a directory lock that touches the lock's mtime; without this name the lock
	// awaited a callback that could never come, and the whole install went quiet.
	exports.Set("utimesSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		atime, okA := jsTime(arg(call, 1))
		mtime, okM := jsTime(arg(call, 2))
		if !okA || !okM {
			panic(rt.NewTypeError("The \"atime\" and \"mtime\" arguments must be a Date or a number"))
		}
		if err := os.Chtimes(p, atime, mtime); err != nil {
			throw(rt, err, "utime", p)
		}
		return goja.Undefined()
	})

	exports.Set("readlinkSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		target, err := os.Readlink(p)
		if err != nil {
			throw(rt, err, "readlink", p)
		}
		return rt.ToValue(target)
	})

	exports.Set("symlinkSync", func(call goja.FunctionCall) goja.Value {
		target, link := fsPath(rt, arg(call, 0), "target"), fsPath(rt, arg(call, 1), "path")
		if err := os.Symlink(target, link); err != nil {
			throw(rt, err, "symlink", link)
		}
		return goja.Undefined()
	})

	exports.Set("chmodSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		mode := os.FileMode(arg(call, 1).ToInteger()).Perm()
		if err := os.Chmod(p, mode); err != nil {
			throw(rt, err, "chmod", p)
		}
		return goja.Undefined()
	})

	// accessSync throws, like Node; fs.exists is the non-throwing variant.
	exports.Set("accessSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		if _, err := os.Stat(p); err != nil {
			throw(rt, err, "access", p)
		}
		return goja.Undefined()
	})

	// Asynchronous forms exist for the calls packages make through callback
	// adapters (fast-glob walks with fs.readdir/fs.stat). The work is done
	// synchronously, the callback is delivered on a timer, so the order a
	// script sees matches Node: nothing is called before the current stack
	// unwinds.
	exports.Set("readdir", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		opts := arg(call, 1)
		cb := lastFuncArg(call)
		withTypes := argOptionBool(rt, opts, "withFileTypes")
		entries, err := os.ReadDir(p)
		if err != nil {
			callbackLater(rt, cb, nodeErrObj(rt, err, "scandir", p), goja.Undefined())
			return goja.Undefined()
		}
		out := make([]any, 0, len(entries))
		for _, e := range entries {
			if !withTypes {
				out = append(out, e.Name())
				continue
			}
			out = append(out, dirent(rt, e.Name(), e.IsDir(), e.Type()&os.ModeSymlink != 0))
		}
		callbackLater(rt, cb, goja.Null(), rt.ToValue(out))
		return goja.Undefined()
	})

	// stat, lstat and readFile do their I/O on a goroutine (offLoop), so a big
	// file does not stop the timers; the answer comes back on the loop.
	statCallback := func(name string, statFn func(string) (os.FileInfo, error)) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			p := fsPath(rt, arg(call, 0), "path")
			cb := lastFuncArg(call)
			bigint := argOptionBool(rt, arg(call, 1), "bigint")
			var fi os.FileInfo
			var err error
			offLoop(rt, func() { fi, err = statFn(p) }, func() {
				if err != nil {
					callbackLater(rt, cb, nodeErrObj(rt, err, name, p), goja.Undefined())
					return
				}
				callbackLater(rt, cb, goja.Null(), stats(rt, fi, bigint))
			})
			return goja.Undefined()
		}
	}
	exports.Set("stat", statCallback("stat", os.Stat))
	exports.Set("lstat", statCallback("lstat", os.Lstat))

	exports.Set("readFile", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		enc := argOptionString(rt, arg(call, 1), "encoding")
		cb := lastFuncArg(call)
		var b []byte
		var err error
		offLoop(rt, func() { b, err = os.ReadFile(p) }, func() {
			if err != nil {
				callbackLater(rt, cb, nodeErrObj(rt, err, "open", p), goja.Undefined())
				return
			}
			if enc != "" {
				s, ok := encodeString(b, enc)
				if !ok {
					callbackLater(rt, cb, rt.NewTypeError("Unknown encoding: "+enc), goja.Undefined())
					return
				}
				callbackLater(rt, cb, goja.Null(), rt.ToValue(s))
				return
			}
			callbackLater(rt, cb, goja.Null(), buffer.WrapBytes(rt, b))
		})
		return goja.Undefined()
	})

	// The stream classes live in jsmodules/stream.js; fs only hands the path
	// to them, so there is one implementation of Readable/Writable in the
	// runtime. require() is the global one, set before any script runs.
	exports.Set("createReadStream", streamFactory(rt, "createReadStream"))
	// File descriptors: a writer that keeps one open is the shape a download
	// needs, and writeFileSync per chunk reopens the file every time.
	exports.Set("openSync", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		flags := "r"
		if v := arg(call, 1); presentArg(v) {
			flags = v.String()
		}
		mode := os.FileMode(0o666)
		if v := arg(call, 2); presentArg(v) {
			mode = os.FileMode(v.ToInteger())
		}
		f, err := os.OpenFile(p, openFlags(flags), mode)
		if err != nil {
			throw(rt, err, "open", p)
		}
		fd, err := registerFD(f)
		if err != nil {
			_ = f.Close()
			throw(rt, err, "open", p)
		}
		return rt.ToValue(fd)
	})

	exports.Set("writeSync", func(call goja.FunctionCall) goja.Value {
		fd := int(arg(call, 0).ToInteger())
		data, off, length, pos, err := writeArgs(rt, call)
		if err != nil {
			panic(rt.NewTypeError(err.Error()))
		}
		f := lookupFD(fd)
		if f == nil {
			panic(rt.NewTypeError("EBADF: bad file descriptor " + strconv.Itoa(fd)))
		}
		if off > len(data) || off+length > len(data) {
			panic(rt.NewTypeError("The value of \"offset\" is out of range"))
		}
		// A negative position means "where the descriptor stands", which is what
		// an append or a plain write does; WriteAt(-1) is simply an error.
		var n int
		var werr error
		if pos < 0 {
			n, werr = f.Write(data[off : off+length])
		} else {
			n, werr = f.WriteAt(data[off:off+length], pos)
		}
		if werr != nil {
			throw(rt, werr, "write", f.Name())
		}
		return rt.ToValue(n)
	})

	// open, read and close in their callback shape: yauzl (the zip reader
	// playwright bundles) opens the archive, reads it in pieces and closes it that
	// way, and an extract without them is an extract that never starts.
	exports.Set("open", func(call goja.FunctionCall) goja.Value {
		p := fsPath(rt, arg(call, 0), "path")
		flags := "r"
		if v := arg(call, 1); presentArg(v) {
			flags = v.String()
		}
		mode := os.FileMode(0o666)
		if v := arg(call, 2); presentArg(v) {
			if _, isNum := v.Export().(float64); isNum {
				mode = os.FileMode(v.ToInteger())
			}
		}
		cb := firstCallable(call.Arguments[1:])
		f, err := os.OpenFile(p, openFlags(flags), mode)
		if err != nil {
			callbackError(rt, cb, err)
			return goja.Undefined()
		}
		fd, err := registerFD(f)
		if err != nil {
			_ = f.Close()
			callbackError(rt, cb, err)
			return goja.Undefined()
		}
		callbackLater(rt, cb, goja.Null(), rt.ToValue(fd))
		return goja.Undefined()
	})

	// readSync(fd, buffer, offset, length, position): what createReadStream
	// reads its chunks with, so a range of a big file is not the whole file.
	exports.Set("readSync", func(call goja.FunctionCall) goja.Value {
		fd := int(arg(call, 0).ToInteger())
		f := lookupFD(fd)
		if f == nil {
			panic(rt.NewTypeError("EBADF: bad file descriptor " + strconv.Itoa(fd)))
		}
		raw := bytesOf(rt, arg(call, 1))
		off := int(arg(call, 2).ToInteger())
		length := len(raw) - off
		if v := arg(call, 3); presentArg(v) {
			length = int(v.ToInteger())
		}
		if off < 0 || length < 0 || off+length > len(raw) {
			panic(rt.NewTypeError("The value of \"offset\" is out of range"))
		}
		var n int
		var err error
		if pos, ok := numberArg(arg(call, 4)); ok && pos >= 0 {
			n, err = f.ReadAt(raw[off:off+length], pos)
		} else {
			n, err = f.Read(raw[off : off+length])
		}
		if err != nil && err != io.EOF {
			throw(rt, err, "read", f.Name())
		}
		return rt.ToValue(n)
	})

	exports.Set("read", func(call goja.FunctionCall) goja.Value {
		fd := int(arg(call, 0).ToInteger())
		bufVal := arg(call, 1)
		off := int(arg(call, 2).ToInteger())
		length := int(arg(call, 3).ToInteger())
		pos := int64(-1)
		if n, ok := numberArg(arg(call, 4)); ok {
			pos = n
		}
		cb := firstCallable(call.Arguments[5:])
		f := lookupFD(fd)
		if f == nil {
			callbackError(rt, cb, fmt.Errorf("EBADF: bad file descriptor %d", fd))
			return goja.Undefined()
		}
		raw := bytesOf(rt, bufVal)
		if off < 0 || off+length > len(raw) {
			//lint:ignore ST1005 Node words this error with a capital letter
			callbackError(rt, cb, fmt.Errorf("The value of \"offset\" is out of range"))
			return goja.Undefined()
		}
		slice := raw[off : off+length]
		var n int
		var err error
		if pos < 0 {
			n, err = f.Read(slice)
		} else {
			n, err = f.ReadAt(slice, pos)
		}
		// Copy what came back into the caller's buffer.
		copy(raw[off:off+length], slice)
		if err != nil && err != io.EOF {
			callbackError(rt, cb, err)
			return goja.Undefined()
		}
		callbackLater(rt, cb, goja.Null(), rt.ToValue(n), bufVal)
		return goja.Undefined()
	})

	// fstat answers for an open descriptor, which is how yauzl asks about the
	// archive it just opened.
	exports.Set("fstatSync", func(call goja.FunctionCall) goja.Value {
		fd := int(arg(call, 0).ToInteger())
		f := lookupFD(fd)
		if f == nil {
			panic(rt.NewTypeError("EBADF: bad file descriptor " + strconv.Itoa(fd)))
		}
		fi, err := f.Stat()
		if err != nil {
			throw(rt, err, "fstat", f.Name())
		}
		return stats(rt, fi, argOptionBool(rt, arg(call, 1), "bigint"))
	})

	exports.Set("fstat", func(call goja.FunctionCall) goja.Value {
		fd := int(arg(call, 0).ToInteger())
		opts := arg(call, 1)
		cb := firstCallable(call.Arguments[1:])
		f := lookupFD(fd)
		if f == nil {
			callbackError(rt, cb, fmt.Errorf("EBADF: bad file descriptor %d", fd))
			return goja.Undefined()
		}
		fi, err := f.Stat()
		if err != nil {
			callbackError(rt, cb, err)
			return goja.Undefined()
		}
		callbackLater(rt, cb, goja.Null(), stats(rt, fi, argOptionBool(rt, opts, "bigint")))
		return goja.Undefined()
	})

	exports.Set("close", func(call goja.FunctionCall) goja.Value {
		fd := int(arg(call, 0).ToInteger())
		cb := firstCallable(call.Arguments[1:])
		f := lookupFD(fd)
		if f == nil {
			callbackError(rt, cb, fmt.Errorf("EBADF: bad file descriptor %d", fd))
			return goja.Undefined()
		}
		unregisterFD(fd)
		if err := f.Close(); err != nil {
			callbackError(rt, cb, err)
			return goja.Undefined()
		}
		callbackSoon(rt, cb, goja.Null())
		return goja.Undefined()
	})

	exports.Set("closeSync", func(call goja.FunctionCall) goja.Value {
		fd := int(arg(call, 0).ToInteger())
		f := lookupFD(fd)
		if f == nil {
			panic(rt.NewTypeError("EBADF: bad file descriptor " + strconv.Itoa(fd)))
		}
		unregisterFD(fd)
		if err := f.Close(); err != nil {
			throw(rt, err, "close", f.Name())
		}
		return goja.Undefined()
	})

	exports.Set("fsyncSync", func(call goja.FunctionCall) goja.Value {
		fd := int(arg(call, 0).ToInteger())
		f := lookupFD(fd)
		if f == nil {
			panic(rt.NewTypeError("EBADF: bad file descriptor " + strconv.Itoa(fd)))
		}
		if err := f.Sync(); err != nil {
			throw(rt, err, "fsync", f.Name())
		}
		return goja.Undefined()
	})

	exports.Set("createWriteStream", streamFactory(rt, "createWriteStream"))

	constants := rt.NewObject()
	_ = constants.Set("F_OK", 0)
	_ = constants.Set("R_OK", 4)
	_ = constants.Set("W_OK", 2)
	_ = constants.Set("X_OK", 1)
	_ = constants.Set("COPYFILE_EXCL", 1)
	_ = exports.Set("constants", constants)

	definePromises(rt, exports)
}

// fds maps the numbers scripts get from openSync to the file they name. Node
// hands out small integers; the same here, counted from 10 and reused.
var (
	fdMu    sync.Mutex
	fdTable = map[int]*os.File{}
	fdNext  = 10
)

func registerFD(f *os.File) (int, error) {
	fdMu.Lock()
	defer fdMu.Unlock()
	for {
		fd := fdNext
		fdNext++
		if fdNext > 1<<20 {
			fdNext = 10
		}
		if _, used := fdTable[fd]; used {
			continue
		}
		fdTable[fd] = f
		return fd, nil
	}
}

func lookupFD(fd int) *os.File {
	fdMu.Lock()
	defer fdMu.Unlock()
	return fdTable[fd]
}

func unregisterFD(fd int) {
	fdMu.Lock()
	defer fdMu.Unlock()
	delete(fdTable, fd)
}

// callbackError hands an error to the callback the node way: it is the first
// argument, and nothing follows it.
func callbackError(rt *goja.Runtime, cb goja.Value, err error) {
	if cb == nil || goja.IsUndefined(cb) {
		return
	}
	callbackLater(rt, cb, rt.ToValue(nodeErr(rt, err, "", "")))
}

// firstCallable picks the first function among the arguments, which is where a
// callback sits no matter how many optional arguments came before it.
func firstCallable(args []goja.Value) goja.Value {
	for _, a := range args {
		if _, ok := goja.AssertFunction(a); ok {
			return a
		}
	}
	return goja.Undefined()
}

// numberArg reads a JS number. goja exports whole numbers as int64 and fractional
// ones as float64; checking only one of the two silently ignored the other, which
// is how every read position became "the start of the file".
func numberArg(v goja.Value) (int64, bool) {
	if !presentArg(v) {
		return 0, false
	}
	switch n := v.Export().(type) {
	case int64:
		return n, true
	case float64:
		return int64(n), true
	case int32:
		return int64(n), true
	}
	return 0, false
}

// fsPath reads a path argument: a string, a Buffer or a file: URL object
// (fs.readFileSync(new URL("../package.json", import.meta.url))). Anything else
// throws before the file system is asked: undefined is no file name.
func fsPath(rt *goja.Runtime, v goja.Value, name string) string {
	p, ok := fsPathArg(rt, v)
	if !ok {
		panic(newTypeErrorCode(rt, `The "`+name+`" argument must be of type string or an instance of Buffer or URL. Received `+
			received(v), "ERR_INVALID_ARG_TYPE"))
	}
	if strings.ContainsRune(p, 0) {
		panic(newTypeErrorCode(rt, "The argument '"+name+"' must be a string, Uint8Array, or URL without null bytes. Received "+
			quoteJS(p), "ERR_INVALID_ARG_VALUE"))
	}
	return p
}

func fsPathArg(rt *goja.Runtime, v goja.Value) (string, bool) {
	if s, ok := v.Export().(string); ok {
		return s, true
	}
	obj, ok := v.(*goja.Object)
	if !ok {
		return "", false
	}
	if propString(obj, "protocol") != "" && propString(obj, "href") != "" {
		p, err := filePath(propString(obj, "href"))
		if err != nil {
			panic(moduleNotFound(rt, "", err))
		}
		return p, true
	}
	if ctor, ok := rt.Get("Uint8Array").(*goja.Object); ok && rt.InstanceOf(obj, ctor) {
		if b, ok := bufferSourceBytes(obj); ok {
			return string(b), true
		}
	}
	return "", false
}

// received describes a wrong argument the way node's messages do.
func received(v goja.Value) string {
	if goja.IsUndefined(v) || goja.IsNull(v) {
		return v.String()
	}
	if obj, ok := v.(*goja.Object); ok {
		if _, fn := goja.AssertFunction(obj); fn {
			return "function " + propString(obj, "name")
		}
		if ctor, ok := obj.Get("constructor").(*goja.Object); ok && propString(ctor, "name") != "" {
			return "an instance of " + propString(ctor, "name")
		}
		return "[Object: null prototype] {}"
	}
	text := v.String()
	if jsTypeof(v) == "bigint" {
		text += "n"
	}
	return "type " + jsTypeof(v) + " (" + text + ")"
}

func jsTypeof(v goja.Value) string {
	switch v.Export().(type) {
	case bool:
		return "boolean"
	case string:
		return "string"
	case *big.Int:
		return "bigint"
	}
	return "number"
}

func quoteJS(s string) string {
	return "'" + strings.ReplaceAll(s, "\x00", "\\x00") + "'"
}

// openFD is the file behind a descriptor a script passed for a path.
func openFD(rt *goja.Runtime, fd int64, call string) *os.File {
	// Through os.Stdin and its like, not os.NewFile: that wrapper's finalizer
	// would close the descriptor.
	switch fd {
	case 0:
		return os.Stdin
	case 1:
		return os.Stdout
	case 2:
		return os.Stderr
	}
	f := lookupFD(int(fd))
	if f == nil {
		throw(rt, syscall.EBADF, call, "")
	}
	return f
}

// presentArg says whether an argument was given at all.
func presentArg(v goja.Value) bool {
	return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v)
}

// writeFile is writeFileSync and appendFileSync: the options (or the encoding
// string) choose how a string becomes bytes and how the file is opened.
func writeFile(rt *goja.Runtime, call goja.FunctionCall, flag string) goja.Value {
	opts := arg(call, 2)
	data := argData(rt, arg(call, 1), argOptionString(rt, opts, "encoding"))
	if fd, isNum := numberArg(arg(call, 0)); isNum {
		if _, err := openFD(rt, fd, "write").Write(data); err != nil {
			throw(rt, err, "write", "")
		}
		return goja.Undefined()
	}
	p := fsPath(rt, arg(call, 0), "path")
	if f := argOptionString(rt, opts, "flag"); f != "" {
		flag = f
	}
	mode := os.FileMode(argOptionInt(rt, opts, "mode", 0o666))
	f, err := os.OpenFile(p, openFlags(flag), mode.Perm())
	if err != nil {
		throw(rt, err, "open", p)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		throw(rt, err, "write", p)
	}
	if err := f.Close(); err != nil {
		throw(rt, err, "close", p)
	}
	return goja.Undefined()
}

// openFlags turns node's flag string into the Go flag bits.
func openFlags(flags string) int {
	switch flags {
	case "r":
		return os.O_RDONLY
	case "r+":
		return os.O_RDWR
	case "w":
		return os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	case "w+":
		return os.O_RDWR | os.O_CREATE | os.O_TRUNC
	case "a":
		return os.O_WRONLY | os.O_CREATE | os.O_APPEND
	case "a+":
		return os.O_RDWR | os.O_CREATE | os.O_APPEND
	case "wx", "xw":
		return os.O_WRONLY | os.O_CREATE | os.O_EXCL
	case "ax":
		return os.O_WRONLY | os.O_CREATE | os.O_APPEND | os.O_EXCL
	}
	return os.O_RDONLY
}

// writeArgs reads both shapes node accepts: (fd, buffer, offset, length,
// position) and (fd, string, position, encoding).
func writeArgs(rt *goja.Runtime, call goja.FunctionCall) (data []byte, off, length int, pos int64, err error) {
	value := arg(call, 1)
	pos = -1
	if s, ok := value.Export().(string); ok {
		data = []byte(s)
		if n, ok := numberArg(arg(call, 2)); ok {
			pos = n
		}
		return data, 0, len(data), pos, nil
	}
	data = bytesOf(rt, value)
	if v := arg(call, 2); presentArg(v) {
		off = int(v.ToInteger())
	}
	if v := arg(call, 3); presentArg(v) {
		length = int(v.ToInteger())
	} else {
		length = len(data) - off
	}
	if n, ok := numberArg(arg(call, 4)); ok {
		pos = n
	}
	return data, off, length, pos, nil
}

// RequireFSPromises makes require("fs/promises") answer with fs.promises.
func RequireFSPromises(rt *goja.Runtime, module *goja.Object) {
	fsv := require.Require(rt, "fs")
	fsObj := fsv.ToObject(rt)
	_ = module.Set("exports", fsObj.Get("promises"))
}

// definePromises builds the promise-returning API in JS. The synchronous call
// runs inside a 1 ms timer instead of immediately: Node's fs.promises settles
// in the poll phase, which comes after the timer phase, so a script that races
// a readFile against setTimeout(fn, 0) sees the timer first -- as it does in
// node. The work happens on the loop goroutine, never on the caller's stack.
func definePromises(rt *goja.Runtime, exports *goja.Object) {
	_ = rt.Set("__nodeExports", exports)
	defer func() { _ = rt.Set("__nodeExports", goja.Undefined()) }()
	_, err := rt.RunString(`
var __wrapPromise = function (fn) {
  return function () {
    var args = arguments, self = this;
    return new Promise(function (resolve, reject) {
      setTimeout(function () {
        try { resolve(fn.apply(self, args)); } catch (e) { reject(e); }
      }, 1);
    });
  };
};
var __p = __nodeExports;
__p.promises = {};
['readFile','writeFile','appendFile','readdir','stat','lstat','mkdir','mkdtemp','rm',
 'unlink','rmdir','rename','copyFile','realpath','readlink','chmod','access','utimes'
].forEach(function (name) {
  __p.promises[name] = __wrapPromise(__p[name + 'Sync']);
});
// glob answers an async iterator, as Node's fs.promises.glob does: one promise
// per match, then done. An array would be a different contract.
__p.promises.glob = function (pattern, opts) {
  var first = __p.globSync(pattern, opts);
  var at = 0;
  var iter = {
    next: function () {
      if (at >= first.length) return Promise.resolve({ value: undefined, done: true });
      return Promise.resolve({ value: first[at++], done: false });
    }
  };
  iter[Symbol.asyncIterator] = function () { return this; };
  return iter;
};
__p.promises.constants = __p.constants;
// These three do their I/O off the loop; their promise form is built on the
// callback form so it does too.
['readFile','stat','lstat'].forEach(function (name) {
  var fn = __p[name];
  __p.promises[name] = function (p, opts) {
    return new Promise(function (resolve, reject) {
      fn(p, opts, function (err, value) { if (err) reject(err); else resolve(value); });
    });
  };
});
// Node answers the same work in three shapes: sync, promise and callback. The
// callback form is built on the promise form, so all three give the same answer;
// it exists because libraries call fs.realpath(path, cb) and would otherwise
// find the name missing (playwright's installer does exactly that).
['readFile','writeFile','appendFile','readdir','stat','lstat','mkdir','mkdtemp','rm',
 'unlink','rmdir','rename','copyFile','realpath','readlink','chmod','access','utimes'
].forEach(function (name) {
  if (typeof __p[name] === 'function') return;
  __p[name] = function () {
    var args = Array.prototype.slice.call(arguments);
    var cb = args[args.length - 1];
    if (typeof cb !== 'function') {
      throw new TypeError('The "cb" argument must be of type function');
    }
    args.pop();
    __p.promises[name].apply(__p, args).then(function (value) {
      cb(null, value);
    }, function (err) {
      cb(err);
    });
  };
});
`)
	if err != nil {
		panic(err)
	}
}

// lastFuncArg returns the trailing callback of a call, or undefined.
func lastFuncArg(call goja.FunctionCall) goja.Value {
	for _, v := range slices.Backward(call.Arguments) {
		if _, ok := goja.AssertFunction(v); ok {
			return v
		}
	}
	return goja.Undefined()
}

// callbackLater delivers cb(args...) on a zero timer. nodeErrObj and the
// values are prepared before, so the work never runs inside the callback.
// Deferred fs callbacks, in two tiers.
//
// Node answers a close from the same turn (nextTick) and everything that needs
// the thread pool - read, stat, fstat, open - in the poll phase after it, so a
// close written second still reports before an fstat written first. kuhl used
// setTimeout(0) for both, and since every timer is its own Go timer with the
// same deadline, their order was whatever the runtime timer heap happened to
// give: roughly one run in five printed size before inhalt (kuhl-4sc).
//
// So the two tiers keep their own FIFO, and one drain runs the soon tier to
// empty before taking the next later job. Order inside a tier is call order,
// and a close always beats an fstat that was called before it.
type deferredCallbacks struct {
	soon      []func()
	later     []func()
	scheduled bool
}

var deferred struct {
	sync.Mutex
	m map[*goja.Runtime]*deferredCallbacks
}

// callbackLater defers a callback to the thread pool tier.
func callbackLater(rt *goja.Runtime, cb goja.Value, args ...goja.Value) {
	deferCallback(rt, false, cb, args...)
}

// callbackSoon defers a callback to the close tier, which runs first.
func callbackSoon(rt *goja.Runtime, cb goja.Value, args ...goja.Value) {
	deferCallback(rt, true, cb, args...)
}

func deferCallback(rt *goja.Runtime, soon bool, cb goja.Value, args ...goja.Value) {
	fn, ok := goja.AssertFunction(cb)
	if !ok {
		return
	}
	job := func() {
		if _, err := fn(goja.Undefined(), args...); err != nil {
			panic(err)
		}
	}

	deferred.Lock()
	if deferred.m == nil {
		deferred.m = map[*goja.Runtime]*deferredCallbacks{}
	}
	q := deferred.m[rt]
	if q == nil {
		q = &deferredCallbacks{}
		deferred.m[rt] = q
	}
	if soon {
		q.soon = append(q.soon, job)
	} else {
		q.later = append(q.later, job)
	}
	needTimer := !q.scheduled
	q.scheduled = true
	deferred.Unlock()

	if !needTimer {
		return
	}
	timer, ok := goja.AssertFunction(rt.Get("setTimeout"))
	if !ok {
		drainDeferred(rt)
		return
	}
	drain := func(goja.FunctionCall) goja.Value {
		drainDeferred(rt)
		return goja.Undefined()
	}
	if _, err := timer(goja.Undefined(), rt.ToValue(drain), rt.ToValue(0)); err != nil {
		panic(err)
	}
}

// drainDeferred runs the soon tier to empty before each later job, so a close
// queued during a thread pool callback is answered before the next thread pool
// callback of the same turn.
func drainDeferred(rt *goja.Runtime) {
	for {
		deferred.Lock()
		q := deferred.m[rt]
		var job func()
		switch {
		case q == nil:
		case len(q.soon) > 0:
			job = q.soon[0]
			q.soon = q.soon[1:]
		case len(q.later) > 0:
			job = q.later[0]
			q.later = q.later[1:]
		}
		if job == nil {
			if q != nil {
				q.scheduled = false
			}
			deferred.Unlock()
			return
		}
		deferred.Unlock()
		job()
	}
}

// offLoop runs io on a goroutine and then done on the loop. io touches only Go
// values; done turns them into JS values. Like a dns lookup, the pending call
// keeps the process alive until done has run. done also waits for a 1 ms timer:
// node answers fs work in the poll phase, after the timers already due, and a
// fast read must not overtake a setTimeout(fn, 0) made before it.
func offLoop(rt *goja.Runtime, io, done func()) {
	host := hostOf(rt)
	if host == nil {
		io()
		done()
		return
	}
	keep := host.loop.SetInterval(func(*goja.Runtime) {}, 50*time.Millisecond)
	pending := 2 // the goroutine and the timer; both finish on the loop
	finish := func(*goja.Runtime) {
		pending--
		if pending == 0 {
			host.loop.ClearInterval(keep)
			done()
		}
	}
	host.loop.SetTimeout(finish, time.Millisecond)
	go func() {
		io()
		host.Go(finish)
	}()
}

// nodeErrObj is nodeErr as a value, for the callback form.
func nodeErrObj(rt *goja.Runtime, err error, syscallName, path string) goja.Value {
	return nodeErr(rt, err, syscallName, path)
}

// streamFactory returns a JS function that asks the stream module for name and
// calls it with the caller's arguments. Lazy on purpose: fs is usable before
// stream has ever been loaded.
func streamFactory(rt *goja.Runtime, name string) func(call goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		reqFn, ok := goja.AssertFunction(rt.Get("require"))
		if !ok {
			panic(rt.NewTypeError("require is not available"))
		}
		st, err := reqFn(goja.Undefined(), rt.ToValue("stream"))
		if err != nil {
			panic(err)
		}
		fn, ok := goja.AssertFunction(st.ToObject(rt).Get(name))
		if !ok {
			panic(rt.NewTypeError("stream." + name + " is not a function"))
		}
		out, err := fn(st, call.Arguments...)
		if err != nil {
			panic(err)
		}
		return out
	}
}

func dirent(rt *goja.Runtime, name string, isDir, isLink bool) *goja.Object {
	o := rt.NewObject()
	_ = o.Set("name", name)
	_ = o.Set("isFile", func() bool { return !isDir && !isLink })
	_ = o.Set("isDirectory", func() bool { return isDir })
	_ = o.Set("isSymbolicLink", func() bool { return isLink })
	return o
}

// stats builds the object fs.stat answers with. With bigint the numbers are
// BigInt values, as in node - playwright's installer takes a directory lock that
// reads size and mtimeMs as BigInt, and with Number there the lock never settles.
func stats(rt *goja.Runtime, fi os.FileInfo, bigint bool) *goja.Object {
	o := rt.NewObject()
	setNum(o, "size", bigint, fi.Size())
	setNum(o, "mode", bigint, int64(uint32(fi.Mode().Perm())))
	// These are Date objects in Node: code calls mtime.getTime().
	_ = o.Set("mtime", jsDate(rt, fi.ModTime()))
	setNumFloat(o, "mtimeMs", bigint, float64(fi.ModTime().UnixNano())/1e6)
	_ = o.Set("atime", jsDate(rt, time.Now()))
	_ = o.Set("ctime", jsDate(rt, fi.ModTime()))
	_ = o.Set("birthtime", jsDate(rt, fi.ModTime()))
	setNumFloat(o, "atimeMs", bigint, float64(time.Now().UnixNano())/1e6)
	setNumFloat(o, "ctimeMs", bigint, float64(fi.ModTime().UnixNano())/1e6)
	setNumFloat(o, "birthtimeMs", bigint, float64(fi.ModTime().UnixNano())/1e6)
	statExtras(rt, o, fi, bigint)
	isDir, isLink := fi.IsDir(), fi.Mode()&os.ModeSymlink != 0
	_ = o.Set("isFile", func() bool { return fi.Mode().IsRegular() })
	_ = o.Set("isDirectory", func() bool { return isDir })
	_ = o.Set("isSymbolicLink", func() bool { return isLink })
	return o
}

// setNum writes a whole number as Number, or as BigInt when bigint is asked for.
// jsTime reads a Date or a number of seconds, the two shapes node accepts for a
// timestamp.
func jsTime(v goja.Value) (time.Time, bool) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return time.Time{}, false
	}
	switch x := v.Export().(type) {
	case time.Time:
		return x, true
	case float64:
		sec := int64(x)
		return time.Unix(sec, int64((x-float64(sec))*1e9)), true
	case int64:
		return time.Unix(x, 0), true
	}
	return time.Time{}, false
}

func setNum(o *goja.Object, name string, bigint bool, v int64) {
	if bigint {
		_ = o.Set(name, big.NewInt(v))
		return
	}
	_ = o.Set(name, v)
}

// setNumFloat rounds a millisecond value the way node does and writes it in the
// requested shape.
func setNumFloat(o *goja.Object, name string, bigint bool, v float64) {
	if bigint {
		_ = o.Set(name, big.NewInt(int64(math.Round(v))))
		return
	}
	_ = o.Set(name, v)
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// realPath resolves symlinks the way Node does: a path that does not exist is
// an error (ENOENT), not an absolute string. Silently answering with a cleaned
// path made existsSync()-style checks look true for paths that are not there.
func realPath(p string) (string, error) {
	return filepath.EvalSymlinks(absPath(p))
}

// globResult runs the matcher for both the sync and the callback form. A bad
// option or an unreadable base directory throws like Node does; a pattern that
// matches nothing is an empty array, not an error.
func globResult(rt *goja.Runtime, pattern string, optsVal goja.Value) goja.Value {
	cwd := ""
	withTypes := false
	var excludeVal goja.Value
	if optsVal != nil && !goja.IsUndefined(optsVal) && !goja.IsNull(optsVal) {
		o := optsVal.ToObject(rt)
		if v := o.Get("cwd"); v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			cwd = v.String()
		}
		withTypes = truthy(o.Get("withFileTypes"))
		excludeVal = o.Get("exclude")
	}
	// A Dirent's parentPath is the hit's directory joined onto the cwd option as
	// given (relative stays relative), or the absolute directory of an absolute hit.
	parentBase := cwd
	if cwd == "" {
		cwd = cwdForGlob()
		parentBase = "."
	}
	toDirent := func(h globHit) *goja.Object {
		parent := filepath.Dir(h.path)
		if !filepath.IsAbs(h.path) {
			parent = filepath.Join(parentBase, parent)
		}
		d := dirent(rt, filepath.Base(h.path), h.isDir, h.isLink)
		_ = d.Set("parentPath", parent)
		_ = d.Set("path", parent)
		return d
	}
	var exclude func(globHit) bool
	if fn, ok := goja.AssertFunction(excludeVal); ok {
		// A throwing exclude counts as "keep", as in node 22.
		exclude = func(h globHit) bool {
			arg := rt.ToValue(h.path)
			if withTypes {
				arg = toDirent(h)
			}
			out, err := fn(goja.Undefined(), arg)
			return err == nil && truthy(out)
		}
	} else if excludeVal != nil && !goja.IsUndefined(excludeVal) && !goja.IsNull(excludeVal) {
		// An array of globs: a hit goes when one of them matches it.
		var patterns []string
		if obj, ok := excludeVal.(*goja.Object); !ok || obj.ClassName() != "Array" || rt.ExportTo(excludeVal, &patterns) != nil {
			panic(newTypeErrorCode(rt, `The "options.exclude" property must be of type function or string[]. Received `+excludeVal.String(), "ERR_INVALID_ARG_TYPE"))
		}
		drop := map[string]bool{}
		for _, p := range patterns {
			found, err := globMatch(p, cwd, nil)
			if err != nil {
				panic(rt.NewGoError(err))
			}
			for _, h := range found {
				drop[h.path] = true
			}
		}
		exclude = func(h globHit) bool { return drop[h.path] }
	}
	hits, err := globMatch(pattern, cwd, exclude)
	if err != nil {
		panic(rt.NewGoError(err))
	}
	out := make([]any, 0, len(hits))
	for _, h := range hits {
		if withTypes {
			out = append(out, toDirent(h))
		} else {
			out = append(out, h.path)
		}
	}
	return rt.ToValue(out)
}

func cwdForGlob() string {
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	return dir
}

func truthy(v goja.Value) bool {
	return v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) && v.ToBoolean()
}
