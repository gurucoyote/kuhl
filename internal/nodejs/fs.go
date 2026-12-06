package nodejs

import (
	"os"
	"path/filepath"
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
		p := arg(call, 0).String()
		enc := argOptionString(rt, arg(call, 1), "encoding")
		b, err := os.ReadFile(p)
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
		p := arg(call, 0).String()
		data := argBytes(rt, arg(call, 1))
		mode := os.FileMode(argOptionInt(rt, arg(call, 2), "mode", 0o666))
		if err := os.WriteFile(p, data, mode.Perm()); err != nil {
			throw(rt, err, "open", p)
		}
		return goja.Undefined()
	})

	exports.Set("appendFileSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		data := argBytes(rt, arg(call, 1))
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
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
	})

	exports.Set("existsSync", func(call goja.FunctionCall) goja.Value {
		_, err := os.Stat(arg(call, 0).String())
		return rt.ToValue(err == nil)
	})

	exports.Set("mkdirSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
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
		p := arg(call, 0).String()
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
		p := arg(call, 0).String()
		if err := os.Remove(p); err != nil {
			throw(rt, err, "unlink", p)
		}
		return goja.Undefined()
	})

	exports.Set("rmdirSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		var err error
		if argOptionBool(rt, arg(call, 1), "recursive") {
			err = os.RemoveAll(p)
		} else {
			err = os.Remove(p)
		}
		if err != nil {
			throw(rt, err, "rmdir", p)
		}
		return goja.Undefined()
	})

	exports.Set("renameSync", func(call goja.FunctionCall) goja.Value {
		from, to := arg(call, 0).String(), arg(call, 1).String()
		if err := os.Rename(from, to); err != nil {
			throw(rt, err, "rename", from)
		}
		return goja.Undefined()
	})

	exports.Set("copyFileSync", func(call goja.FunctionCall) goja.Value {
		from, to := arg(call, 0).String(), arg(call, 1).String()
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
		p := arg(call, 0).String()
		withTypes := argOptionBool(rt, arg(call, 1), "withFileTypes")
		entries, err := os.ReadDir(p)
		if err != nil {
			throw(rt, err, "readdir", p)
		}
		out := make([]interface{}, 0, len(entries))
		for _, e := range entries {
			if !withTypes {
				out = append(out, e.Name())
				continue
			}
			out = append(out, dirent(rt, e.Name(), e.IsDir(), e.Type()&os.ModeSymlink != 0))
		}
		return rt.ToValue(out)
	})

	exports.Set("statSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		fi, err := os.Stat(p)
		if err != nil {
			throw(rt, err, "stat", p)
		}
		return stats(rt, fi)
	})

	exports.Set("lstatSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		fi, err := os.Lstat(p)
		if err != nil {
			throw(rt, err, "lstat", p)
		}
		return stats(rt, fi)
	})

	exports.Set("realpathSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		real, err := realPath(p)
		if err != nil {
			throw(rt, err, "realpath", p)
		}
		return rt.ToValue(real)
	})

	exports.Set("readlinkSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		target, err := os.Readlink(p)
		if err != nil {
			throw(rt, err, "readlink", p)
		}
		return rt.ToValue(target)
	})

	exports.Set("symlinkSync", func(call goja.FunctionCall) goja.Value {
		target, link := arg(call, 0).String(), arg(call, 1).String()
		if err := os.Symlink(target, link); err != nil {
			throw(rt, err, "symlink", link)
		}
		return goja.Undefined()
	})

	exports.Set("chmodSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		mode := os.FileMode(arg(call, 1).ToInteger()).Perm()
		if err := os.Chmod(p, mode); err != nil {
			throw(rt, err, "chmod", p)
		}
		return goja.Undefined()
	})

	// accessSync throws, like Node; fs.exists is the non-throwing variant.
	exports.Set("accessSync", func(call goja.FunctionCall) goja.Value {
		p := arg(call, 0).String()
		if _, err := os.Stat(p); err != nil {
			throw(rt, err, "access", p)
		}
		return goja.Undefined()
	})

	constants := rt.NewObject()
	_ = constants.Set("F_OK", 0)
	_ = constants.Set("R_OK", 4)
	_ = constants.Set("W_OK", 2)
	_ = constants.Set("X_OK", 1)
	_ = constants.Set("COPYFILE_EXCL", 1)
	_ = exports.Set("constants", constants)

	definePromises(rt, exports)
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
['readFile','writeFile','appendFile','readdir','stat','lstat','mkdir','rm',
 'unlink','rmdir','rename','copyFile','realpath','readlink','chmod','access'
].forEach(function (name) {
  __p.promises[name] = __wrapPromise(__p[name + 'Sync']);
});
__p.promises.constants = __p.constants;
`)
	if err != nil {
		panic(err)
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

func stats(rt *goja.Runtime, fi os.FileInfo) *goja.Object {
	o := rt.NewObject()
	_ = o.Set("size", fi.Size())
	_ = o.Set("mode", uint32(fi.Mode().Perm()))
	_ = o.Set("mtime", rt.ToValue(fi.ModTime()))
	_ = o.Set("mtimeMs", float64(fi.ModTime().UnixNano())/1e6)
	_ = o.Set("atime", rt.ToValue(time.Now()))
	_ = o.Set("ctime", rt.ToValue(fi.ModTime()))
	_ = o.Set("birthtime", rt.ToValue(fi.ModTime()))
	isDir, isLink := fi.IsDir(), fi.Mode()&os.ModeSymlink != 0
	_ = o.Set("isFile", func() bool { return fi.Mode().IsRegular() })
	_ = o.Set("isDirectory", func() bool { return isDir })
	_ = o.Set("isSymbolicLink", func() bool { return isLink })
	return o
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// realPath resolves symlinks the way Node does. A path that does not exist yet
// is not an error for the caller's purposes, so it comes back absolute and
// cleaned instead of failing.
func realPath(p string) (string, error) {
	abs := absPath(p)
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r, nil
	}
	return filepath.Clean(abs), nil
}
