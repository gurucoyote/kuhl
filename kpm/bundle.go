package kpm

// Bundle: a project tree of modules into one file the runtime can execute.
//
// runBuild already bundles, but only to convert one installed ESM package into
// .kpm-cjs. This is the other direction: an entry point in, one CommonJS file
// out, and the proof that the runtime executes it. Node's own builtins stay
// outside - the runtime answers them, it does not carry a second fs.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

// dynamicRequire matches require( whose argument does not start like a string
// literal - that call cannot be resolved while bundling.
var dynamicRequire = regexp.MustCompile(`\brequire\s*\(\s*[^"'\)\s][^)]*\)`)

// findDynamicRequire looks through the files esbuild bundled for a require with
// a computed name and names file, line and the call.
func findDynamicRequire(metafile string) (string, int, string, bool) {
	if metafile == "" {
		return "", 0, "", false
	}
	var meta struct {
		Inputs map[string]struct{} `json:"inputs"`
	}
	if err := json.Unmarshal([]byte(metafile), &meta); err != nil {
		return "", 0, "", false
	}
	files := make([]string, 0, len(meta.Inputs))
	for name := range meta.Inputs {
		files = append(files, name)
	}
	sort.Strings(files)
	for _, name := range files {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".js", ".cjs", ".mjs", ".jsx", ".ts", ".cts", ".mts", ".tsx":
		default:
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if m := dynamicRequire.FindString(line); m != "" {
				return name, i + 1, strings.TrimSpace(m), true
			}
		}
	}
	return "", 0, "", false
}

// bundleWarnBytes is where a bundle stops being ordinary. A 3 MB file that
// nobody meant to build is a mistake that should be seen, not shipped.
const bundleWarnBytes = 1 << 20

func runBundle(o *Options, b bundleFlags, stdout, stderr *os.File) int {
	if b.Entry == "" {
		fmt.Fprintln(stderr, "kpm: bundle needs an entry file: kpm bundle <entry> [--out <file>]")
		return 2
	}
	entry := b.Entry
	if !filepath.IsAbs(entry) {
		entry = filepath.Join(o.Dir, entry)
	}
	if fi, err := os.Stat(entry); err != nil {
		return fail(stderr, fmt.Errorf("entry: %w", err))
	} else if fi.IsDir() {
		return fail(stderr, fmt.Errorf("entry %s is a directory: name the file that starts the program", entry))
	}

	out := b.Out
	if out == "" {
		base := strings.TrimSuffix(filepath.Base(entry), filepath.Ext(entry))
		out = filepath.Join(filepath.Dir(entry), base+".bundle.cjs")
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(o.Dir, out)
	}

	target := api.ES2020
	switch b.Target {
	case "", "es2020":
	case "es2017":
		// goja parses async generators only after esbuild rewrote them; that is
		// the level transpile uses for packages.
		target = api.ES2017
	default:
		fmt.Fprintf(stderr, "kpm: unknown --target %q (es2020, es2017)\n", b.Target)
		return 2
	}

	res := api.Build(api.BuildOptions{
		EntryPoints:       []string{entry},
		Bundle:            true,
		Platform:          api.PlatformNode,
		Format:            api.FormatCommonJS,
		Target:            target,
		Write:             false,
		Metafile:          true,
		LogLevel:          api.LogLevelSilent,
		MinifyWhitespace:  b.Minify,
		MinifyIdentifiers: b.Minify,
		MinifySyntax:      b.Minify,
	})

	if len(res.Errors) > 0 {
		for _, e := range res.Errors {
			fmt.Fprintln(stderr, "kpm: "+describeMessage(e))
		}
		return 1
	}
	// A require() whose name is only known at run time cannot be bundled. esbuild
	// keeps it as a call and warns; here it is an error, because the bundle would
	// fail later and far away from the cause.
	for _, w := range res.Warnings {
		if strings.Contains(w.Text, "will not be bundled") {
			fmt.Fprintln(stderr, "kpm: dynamic require cannot be bundled: "+describeMessage(w))
			return 1
		}
	}
	// esbuild keeps a require() whose name is only known at run time as a call
	// and warns about nothing at PlatformNode, so the bundle would fail later,
	// far from the cause. The sources it bundled are known from the metafile;
	// each one is looked at for such a call.
	if file, line, expr, ok := findDynamicRequire(res.Metafile); ok {
		fmt.Fprintf(stderr, "kpm: dynamic require cannot be bundled: %s:%d: %s\n", file, line, expr)
		return 1
	}
	if len(res.OutputFiles) != 1 {
		return fail(stderr, fmt.Errorf("esbuild produced %d output files, expected one", len(res.OutputFiles)))
	}
	data := res.OutputFiles[0].Contents
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return fail(stderr, fmt.Errorf("writing %s: %w", out, err))
	}

	fmt.Fprintf(stdout, "kpm: %s (%d Bytes)\n", out, len(data))
	if len(data) > bundleWarnBytes {
		fmt.Fprintf(stderr, "kpm: warning: the bundle is %d Bytes, over the %d Byte mark; check what got pulled in\n", len(data), bundleWarnBytes)
	}
	return 0
}

// describeMessage turns an esbuild message into one line a person can act on:
// file, line, then the text.
func describeMessage(m api.Message) string {
	where := ""
	if m.Location != nil {
		where = m.Location.File
		if m.Location.Line > 0 {
			where = fmt.Sprintf("%s:%d", where, m.Location.Line)
		}
		where += ": "
	}
	return where + m.Text
}
