package kpm

// Build: TypeScript and ES modules become CommonJS, because the runtime only
// speaks CommonJS. esbuild does the work; it lives here and not in kuhl, which
// is why the runtime stays at 15,7 MB and this binary pays the ~6 MB.
//
// Limits worth knowing: types are erased, not checked (a type error is not
// reported), no .d.ts is written, and a file that needs top-level await cannot
// become CommonJS at all - that one is reported instead of being broken.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

// runBuild walks the source tree and writes CommonJS next to it (or into --out).
func runBuild(o *Options, b buildFlags, stdout, stderr *os.File) int {
	src := b.Src
	if !filepath.IsAbs(src) {
		src = filepath.Join(o.Dir, src)
	}
	built, skipped, failed := 0, 0, 0
	err := filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() {
			base := fi.Name()
			if base == "node_modules" || base == ".kpm-store" || base == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		switch ext {
		case ".ts", ".tsx", ".mts", ".cts":
		case ".mjs":
		default:
			return nil
		}
		target, ok := buildTarget(o, b, src, p)
		if !ok {
			skipped++
			return nil
		}
		if err := transformFile(p, target, ext, b.Sourcemap); err != nil {
			fmt.Fprintf(stderr, "kpm: %s: %v\n", relTo(src, p), err)
			failed++
			return nil
		}
		built++
		return nil
	})
	if err != nil {
		return fail(stderr, err)
	}

	if b.ESMCompat {
		converted, unconvertible, err := esmCompat(o, stdout, stderr)
		if err != nil {
			return fail(stderr, err)
		}
		fmt.Fprintf(stdout, "kpm: esm-compat converted %d packages, %d cannot be converted\n",
			converted, len(unconvertible))
		for _, name := range unconvertible {
			fmt.Fprintf(stdout, "  needs a CommonJS build or real Node: %s\n", name)
		}
	}
	fmt.Fprintf(stdout, "kpm: built %d files, skipped %d, failed %d\n", built, skipped, failed)
	if failed > 0 {
		return 1
	}
	return 0
}

// buildTarget maps a source file to its output file.
func buildTarget(o *Options, b buildFlags, src, p string) (string, bool) {
	if b.Out == "" {
		base := strings.TrimSuffix(p, filepath.Ext(p)) + ".js"
		if strings.HasSuffix(strings.ToLower(p), ".mjs") {
			base = strings.TrimSuffix(p, filepath.Ext(p)) + ".cjs"
		}
		return base, true
	}
	out := b.Out
	if !filepath.IsAbs(out) {
		out = filepath.Join(o.Dir, out)
	}
	rel, err := filepath.Rel(src, p)
	if err != nil {
		return "", false
	}
	rel = strings.TrimSuffix(rel, filepath.Ext(rel)) + ".js"
	if strings.HasSuffix(strings.ToLower(p), ".mjs") {
		rel = strings.TrimSuffix(rel, ".js") + ".cjs"
	}
	return filepath.Join(out, rel), true
}

// transformFile converts one file and writes the result.
func transformFile(path, target, ext string, sourcemap bool) error {
	src, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	loader := api.LoaderTS
	switch strings.ToLower(ext) {
	case ".tsx":
		loader = api.LoaderTSX
	case ".js", ".mjs":
		loader = api.LoaderJS
	}
	opts := api.TransformOptions{
		Loader:     loader,
		Format:     api.FormatCommonJS,
		Target:     api.ES2020,
		Sourcefile: filepath.Base(path),
	}
	if sourcemap {
		opts.Sourcemap = api.SourceMapExternal
	}
	res := api.Transform(string(src), opts)
	if len(res.Errors) > 0 {
		var msgs []string
		for _, e := range res.Errors {
			msgs = append(msgs, e.Text)
		}
		return fmt.Errorf("%s", strings.Join(msgs, "; "))
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(target, res.Code, 0o644); err != nil {
		return err
	}
	if sourcemap && len(res.Map) > 0 {
		if err := os.WriteFile(target+".map", res.Map, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// esmCompat rewrites packages that only ship ES modules into a CommonJS entry.
// The store is never touched: the rewrite happens in the project's
// node_modules copy, and package.json gets a "require" condition pointing at
// the converted file. A package whose code cannot become CommonJS (top-level
// await) is reported and left alone.
func esmCompat(o *Options, stdout, stderr *os.File) (int, []string, error) {
	nm := filepath.Join(o.Dir, "node_modules")
	entries, err := os.ReadDir(nm)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil, nil
		}
		return 0, nil, err
	}
	converted := 0
	var unconvertible []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		dirs := []string{filepath.Join(nm, name)}
		if strings.HasPrefix(name, "@") {
			scoped, err := os.ReadDir(dirs[0])
			if err != nil {
				continue
			}
			dirs = nil
			for _, s := range scoped {
				if s.IsDir() {
					dirs = append(dirs, filepath.Join(nm, name, s.Name()))
				}
			}
			for _, d := range dirs {
				ok, err := convertPackage(d)
				if err != nil {
					unconvertible = append(unconvertible, filepath.Base(d)+": "+err.Error())
				} else if ok {
					converted++
				}
			}
			continue
		}
		ok, err := convertPackage(dirs[0])
		if err != nil {
			unconvertible = append(unconvertible, name+": "+err.Error())
		} else if ok {
			converted++
		}
	}
	return converted, unconvertible, nil
}

// convertPackage adds a CommonJS entry to one package if it has none.
func convertPackage(dir string) (bool, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false, err
	}
	dir = absDir
	pj, ok := readPackageJSON(filepath.Join(dir, "package.json"))
	if !ok || pj.Type != "module" || hasRequireCondition(pj.Exports) {
		return false, nil
	}
	// The files in node_modules are hard links into the store. Writing into
	// them - or creating a directory next to them - would change the shared
	// copy of every project using this version, and root ignores the read-only
	// bit. Break the links first, so only this project gets the conversion.
	if err := unshare(dir); err != nil {
		return false, err
	}
	entry := pj.Main
	if entry == "" {
		entry = "index.js"
	}
	src := filepath.Join(dir, entry)
	if _, err := os.Stat(src); err != nil {
		// The entry may live only in exports; pick the import target.
		if t, ok := importTarget(pj.Exports); ok {
			src = filepath.Join(dir, t)
		}
	}
	// Only the presence matters here; transformFile reads the file itself.
	if _, err := os.Stat(src); err != nil {
		return false, fmt.Errorf("no entry file: %w", err)
	}
	rel := filepath.Join(".kpm-cjs", strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))+".cjs")
	out := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return false, err
	}
	// Bundle, do not transform file by file: a package's own modules refer to
	// each other with relative paths and with "#" subpath imports, and only a
	// bundle follows those to one CommonJS file.
	res := api.Build(api.BuildOptions{
		EntryPoints:    []string{src},
		AbsWorkingDir:  dir,
		Outfile:        out,
		Bundle:         true,
		Platform:       api.PlatformNode,
		Format:         api.FormatCommonJS,
		Target:         api.ES2020,
		Write:          true,
		LogLevel:       api.LogLevelSilent,
		AllowOverwrite: true,
	})
	if len(res.Errors) > 0 {
		return false, fmt.Errorf("%s", res.Errors[0].Text)
	}
	// A bundled ESM package keeps its default export as exports.default. A
	// CommonJS consumer expects the value itself, so the entry file handed to
	// require() unwraps it and carries the named exports along.
	wrapper := filepath.Join(filepath.Dir(out), "entry.cjs")
	body := "const m = require(\"./" + filepath.Base(out) + "\");\n" +
		"let v = m && m.__esModule ? m.default : m;\n" +
		"if (v === undefined) v = m;\n" +
		"if (m && typeof m === \"object\" && (typeof v === \"object\" || typeof v === \"function\")) {\n" +
		"  for (const k of Object.keys(m)) if (k !== \"default\" && v[k] === undefined) v[k] = m[k];\n" +
		"}\n" +
		"module.exports = v;\n"
	if err := os.WriteFile(wrapper, []byte(body), 0o644); err != nil {
		return false, err
	}
	rel = filepath.Join(filepath.Dir(rel), "entry.cjs")
	if err := addRequireCondition(filepath.Join(dir, "package.json"), rel); err != nil {
		return false, err
	}
	return true, nil
}

// addRequireCondition rewrites the project's copy of package.json so require()
// finds the converted file. The registry's bytes are untouched - this is the
// node_modules copy only, and the store keeps the original.
func addRequireCondition(path, rel string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	posix := filepath.ToSlash("./" + rel)
	switch exp := raw["exports"].(type) {
	case nil:
		raw["main"] = posix
	case string:
		raw["exports"] = map[string]any{"require": posix, "import": exp}
	case map[string]any:
		if _, ok := exp["."]; ok {
			sub, _ := exp["."].(map[string]any)
			if sub == nil {
				sub = map[string]any{}
				exp["."] = sub
			}
			sub["require"] = posix
		} else {
			exp["require"] = posix
		}
	default:
		raw["main"] = posix
	}
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

// unshare replaces every hard-linked file below dir with a private copy, so a
// write in the project cannot reach the store.
func unshare(dir string) error {
	return filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		// nlink is not portable through os.FileInfo; a copy-and-rename is.
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		tmp := p + ".kpm-unshare"
		if err := os.WriteFile(tmp, data, fi.Mode().Perm()|0o200); err != nil {
			return err
		}
		return os.Rename(tmp, p)
	})
}

// importTarget finds the "import" target inside an exports value.
func importTarget(exp any) (string, bool) {
	switch v := exp.(type) {
	case map[string]any:
		if t, ok := v["import"].(string); ok {
			return t, true
		}
		for _, val := range v {
			if t, ok := importTarget(val); ok {
				return t, true
			}
		}
	case string:
		return v, true
	}
	return "", false
}

func relTo(base, p string) string {
	if r, err := filepath.Rel(base, p); err == nil {
		return r
	}
	return p
}
