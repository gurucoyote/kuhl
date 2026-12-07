// Package kpm is the small package manager that belongs to kuhl: it turns a
// lock file into node_modules, without npm, without a shell and without running
// any package script.
//
// The split is deliberate. kuhl is a runtime and stays lean; kpm is a build and
// fetch tool, so the TypeScript and ESM conversion (esbuild) lives here and not
// in the runtime. Neither one spawns a process: kpm reads a registry over
// net/http, unpacks with archive/tar and links with os.Link.
package kpm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var errBadLockVersion = errors.New("kuhl.lock has an unsupported format version")

// registryURL is the only host kpm talks to unless the environment names
// another one. A lock file cannot redirect a download somewhere else: the
// resolved URL is checked against this before anything is fetched.
const registryURL = "https://registry.npmjs.org"

// Options is one kpm run.
type Options struct {
	Dir       string // project directory, default "."
	Registry  string // base URL, default registryURL or KUHL_REGISTRY
	Store     string // store directory, default <dir>/.kpm-store
	AllowHost string // host that may appear in a resolved URL; default from Registry
}

func (o *Options) normalize() error {
	if o.Dir == "" {
		o.Dir = "."
	}
	if o.Registry == "" {
		o.Registry = os.Getenv("KUHL_REGISTRY")
	}
	if o.Registry == "" {
		o.Registry = registryURL
	}
	o.Registry = strings.TrimRight(o.Registry, "/")
	if o.Store == "" {
		o.Store = os.Getenv("KPM_STORE")
	}
	if o.Store == "" {
		// One store per user, not per project: that is what makes "each
		// version is on disk once" true across projects. Where the home
		// directory is not writable (an agent sandbox that only mounts the
		// project), fall back to the project itself rather than to copies.
		if cache, err := os.UserCacheDir(); err == nil {
			o.Store = filepath.Join(cache, "kuhl", "kpm-store")
		}
	}
	if o.Store == "" {
		o.Store = filepath.Join(o.Dir, ".kpm-store")
	}
	if !filepath.IsAbs(o.Store) {
		o.Store = filepath.Join(o.Dir, o.Store)
	}
	if o.AllowHost == "" {
		o.AllowHost = hostOf(o.Registry)
	}
	return nil
}

// command line

// Main is the entry point for cmd/kpm/main.go: the arguments after the program
// name, the standard streams and the exit code.
func Main(args []string, stdout, stderr *os.File) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	opts := &Options{}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	case "install", "i":
		fs := newFlags("install", stderr, stdout)
		fs.parse(opts, rest)
		if fs.bad {
			return 2
		}
		if fs.help {
			return 0
		}
		if err := opts.normalize(); err != nil {
			return fail(stderr, err)
		}
		return runInstall(opts, false, stdout, stderr)
	case "ci":
		fs := newFlags("ci", stderr, stdout)
		fs.parse(opts, rest)
		if fs.bad {
			return 2
		}
		if fs.help {
			return 0
		}
		if err := opts.normalize(); err != nil {
			return fail(stderr, err)
		}
		return runInstall(opts, true, stdout, stderr)
	case "add":
		fs := newFlags("add", stderr, stdout)
		specs := fs.parseAdd(opts, rest)
		if fs.bad {
			return 2
		}
		if fs.help {
			return 0
		}
		if len(specs) == 0 {
			fmt.Fprintln(stderr, "kpm: add needs at least one package")
			return 2
		}
		if err := opts.normalize(); err != nil {
			return fail(stderr, err)
		}
		return runAdd(opts, specs, stdout, stderr)
	case "verify":
		fs := newFlags("verify", stderr, stdout)
		fs.parse(opts, rest)
		if fs.bad {
			return 2
		}
		if fs.help {
			return 0
		}
		if err := opts.normalize(); err != nil {
			return fail(stderr, err)
		}
		return runVerify(opts, stdout, stderr)
	case "list", "ls":
		fs := newFlags("list", stderr, stdout)
		fs.parse(opts, rest)
		if fs.bad {
			return 2
		}
		if fs.help {
			return 0
		}
		if err := opts.normalize(); err != nil {
			return fail(stderr, err)
		}
		return runList(opts, stdout, stderr)
	case "build":
		fs := newFlags("build", stderr, stdout)
		b := fs.parseBuild(opts, rest)
		if fs.bad {
			return 2
		}
		if fs.help {
			return 0
		}
		if err := opts.normalize(); err != nil {
			return fail(stderr, err)
		}
		return runBuild(opts, b, stdout, stderr)
	case "bundle":
		fs := newFlags("bundle", stderr, stdout)
		b := fs.parseBundle(opts, rest)
		if fs.bad {
			return 2
		}
		if fs.help {
			return 0
		}
		if err := opts.normalize(); err != nil {
			return fail(stderr, err)
		}
		return runBundle(opts, b, stdout, stderr)
	case "transpile":
		fs := newFlags("transpile", stderr, stdout)
		tf := fs.parseTranspile(opts, rest)
		if fs.bad {
			return 2
		}
		if fs.help {
			return 0
		}
		if err := opts.normalize(); err != nil {
			return fail(stderr, err)
		}
		return runTranspile(opts, tf, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "kpm: unknown command %q\n\n", cmd)
		usage(stderr)
		return 2
	}
}

func usage(w *os.File) {
	fmt.Fprint(w, `Usage: kpm <command> [options]

Commands:
  install          materialise node_modules from kuhl.lock (also: i)
  ci               like install, but the lock file must exist
  add NAME@VERSION install one package and write it to kuhl.lock
  verify           check node_modules against kuhl.lock, offline
  list             print what the lock file pins
  build            turn TypeScript and ES modules into CommonJS
  bundle           one entry file in, one CommonJS file out, runnable under kuhl
  transpile        copy a package and rewrite its JavaScript for a lower
                   language level (async generators for goja, see --target)

Options for install/add/verify/list:
  --dir DIR        project directory (default .)
  -r, --registry   registry base URL (default https://registry.npmjs.org)
  --store DIR      store directory (default <dir>/.kpm-store)

Options for transpile:
  --src DIR        directory to copy (usually node_modules/NAME)
  --out DIR        where the copy goes; must be new or empty, never the source
  --target LEVEL   es2015, es2017 (default), es2020, es2022, esnext

Options for build:
  --src DIR        source directory (default .)
  --out DIR        output directory (default: next to the source)
  --sourcemap      write source maps
  --esm-compat     also convert ES modules inside node_modules to CommonJS
                   (the files that cannot be converted are reported, not
                   silently broken; the store itself is never changed)
`)
}

func fail(w *os.File, err error) int {
	fmt.Fprintf(w, "kpm: %v\n", err)
	return 1
}

// small helpers shared by the commands

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

var errNoLock = errors.New("no kuhl.lock in this directory (run kpm add first)")
