package kpm

// Transpile: a copy of an installed package whose JavaScript is written down to
// a language level the runtime can parse.
//
// Why it exists: goja has no async generators, and one `async function*` makes a
// whole bundled file unparsable - playwright-core 1.65 fails to load for exactly
// that reason (docs/async-generators.md in the kuhl repo has the measurement).
// esbuild rewrites async generators into plain generators for target es2017, and
// goja parses that. So the fix is a copy that the toolchain made, not a text
// substitution nobody can reason about.
//
// Two rules make it safe:
//   - the source tree is only read. node_modules of a kpm install is hard-linked
//     into the store, so writing there changes the store and every other project
//     that uses the same version.
//   - the output directory must not exist or be empty. Mixing a transpiled copy
//     with an old one produces a tree nobody can explain later.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

// runTranspile copies src to out and rewrites the JavaScript on the way.
func runTranspile(o *Options, t transpileFlags, stdout, stderr *os.File) int {
	src := t.Src
	if !filepath.IsAbs(src) {
		src = filepath.Join(o.Dir, src)
	}
	out := t.Out
	if out == "" {
		fmt.Fprintln(stderr, "kpm: transpile needs --out: a copy has to go somewhere, and writing into the source would change the store")
		return 2
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(o.Dir, out)
	}
	si, err := os.Stat(src)
	if err != nil {
		return fail(stderr, fmt.Errorf("source: %w", err))
	}
	if !si.IsDir() {
		return fail(stderr, fmt.Errorf("source %s is not a directory", src))
	}
	// The output must not sit inside the source: the walk would find it on the
	// way back and copy a copy of a copy.
	if rel, err := filepath.Rel(src, out); err == nil && !strings.HasPrefix(rel, "..") {
		return fail(stderr, fmt.Errorf("output %s is inside the source %s", out, src))
	}
	if entries, err := os.ReadDir(out); err == nil && len(entries) > 0 {
		return fail(stderr, fmt.Errorf("output %s is not empty: choose a new directory, so the copy has one explainable state", out))
	}

	target, terr := esTarget(t.Target)
	if terr != nil {
		return fail(stderr, terr)
	}

	// goja runs object spread itself. Lowered, it calls a helper outside the
	// function, which a function handed to a browser (page.evaluate) cannot reach.
	var supported map[string]bool
	if target == api.ES2017 {
		supported = map[string]bool{"object-rest-spread": true}
	}

	files, rewritten := 0, 0
	walkErr := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(out, rel)
		if fi.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if !fi.Mode().IsRegular() {
			// A symlink is copied as a symlink only if it stays inside the copy;
			// anything else would point at a path that may not exist later.
			if fi.Mode()&os.ModeSymlink != 0 {
				target, err := os.Readlink(p)
				if err != nil {
					return err
				}
				if filepath.IsAbs(target) || strings.HasPrefix(target, "..") {
					return fmt.Errorf("%s: a link to %q is not carried into the copy", rel, target)
				}
				return os.Symlink(target, dst)
			}
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files++
		switch strings.ToLower(filepath.Ext(p)) {
		case ".js", ".cjs", ".mjs":
			r := api.Transform(string(data), api.TransformOptions{
				Target:     target,
				Supported:  supported,
				Loader:     api.LoaderJS,
				Sourcefile: rel,
				// Keep the language: this is a copy, not a bundle. A module stays
				// a module, and a CommonJS file keeps its require calls.
				Format: api.FormatDefault,
			})
			if len(r.Errors) > 0 {
				msgs := make([]string, 0, len(r.Errors))
				for _, e := range r.Errors {
					msgs = append(msgs, e.Text)
				}
				return fmt.Errorf("%s: %s", rel, strings.Join(msgs, "; "))
			}
			code := string(r.Code)
			// esbuild turns `async function*(){}` into a plain function, so the
			// prototype probe around it stops meaning anything:
			// getPrototypeOf(getPrototypeOf(fn).prototype) has no prototype on a
			// plain function and reads getPrototypeOf(undefined). In the source
			// that expression yields Object.prototype (the prototype of
			// AsyncGenerator.prototype), and that is what it yields here again.
			code = rewriteAsyncGeneratorPrototypeProbe(code)
			if code != string(data) {
				rewritten++
			}
			data = []byte(code)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
		return nil
	})
	if walkErr != nil {
		return fail(stderr, walkErr)
	}
	fmt.Fprintf(stdout, "transpile: %d files, %d rewritten to %s into %s\n", files, rewritten, targetName(t.Target), out)
	return 0
}

// probePattern finds the prototype probe esbuild leaves around a rewritten async
// generator. It is deliberately narrow: a __asyncGenerator call must be inside,
// so a plain getPrototypeOf chain is never touched.
var probePattern = regexp.MustCompile(`(?s)Object\.getPrototypeOf\(\s*Object\.getPrototypeOf\(\s*(?:/\*[^*]*\*/\s*)?function\s*\(\s*\)\s*\{\s*return\s+__asyncGenerator\([^;]*?\);\s*\}\s*\)\.prototype\s*\)`)

// rewriteAsyncGeneratorPrototypeProbe puts Object.prototype where the broken
// chain stood. The value the original expression computed is Object.prototype:
// getPrototypeOf(AsyncGenerator.prototype). goja has no async generators, so
// nothing can ever inherit from them - the empty answer is the true one, and it
// is a real object the caller can create from.
func rewriteAsyncGeneratorPrototypeProbe(src string) string {
	return probePattern.ReplaceAllString(src, "Object.prototype")
}

// esTarget maps the flag onto esbuild's target. es2017 is the default because
// that is where async generators become plain generators.
func esTarget(name string) (api.Target, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "es2017", "2017":
		return api.ES2017, nil
	case "es2015", "2015":
		return api.ES2015, nil
	case "es2020", "2020":
		return api.ES2020, nil
	case "es2022", "2022":
		return api.ES2022, nil
	case "esnext":
		return api.ESNext, nil
	}
	return api.ES2017, fmt.Errorf("unknown --target %q (es2015, es2017, es2020, es2022, esnext)", name)
}

func targetName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return "es2017"
	}
	return n
}

var _ = io.Copy
