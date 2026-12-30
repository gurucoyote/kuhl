package nodejs

// An ES module loaded through require(): the source is rewritten to CommonJS
// with esbuild (the same library kpm uses) and then runs through the normal
// module path. That is what Node 22+ does natively, so require() of a modern
// package keeps working.
//
// A module graph with top-level await cannot run that way; esmgraph.go has the
// asynchronous path for import() and the entry script.

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

// esmError is a rewrite that could not happen, with the code Node would use.
type esmError struct {
	text string
	code string
	rec  *esmRecord // with ERR_REQUIRE_ASYNC_MODULE: the module, for import()
}

func (e *esmError) Error() string { return e.text }

// esmTransformResult is what the loader needs to know about one rewrite.
type esmTransformResult struct {
	code []byte
	err  error
}

// declaredFormat reports whether a file is an ES module by what Node reads
// first: the extension, then "type" in the nearest package.json. known is false
// when neither says so; Node then decides by the syntax, and so do we.
func declaredFormat(absPath string) (esm, known bool) {
	switch strings.ToLower(filepath.Ext(absPath)) {
	case ".mjs", ".mts":
		return true, true
	case ".cjs", ".cts", ".json":
		return false, true
	}
	dir := filepath.Dir(absPath)
	for {
		pkg, ok := readPackageJSON(filepath.Join(dir, "package.json"))
		if ok {
			return pkg.Type == "module", pkg.Type == "module" || pkg.Type == "commonjs"
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false, false
		}
		dir = parent
	}
}

func isTypeScript(absPath string) bool {
	switch strings.ToLower(filepath.Ext(absPath)) {
	case ".ts", ".mts", ".cts":
		return true
	}
	return false
}

// loaderFor is the esbuild loader for a file name.
func loaderFor(absPath string) api.Loader {
	if isTypeScript(absPath) {
		return api.LoaderTS
	}
	return api.LoaderJS
}

// hasESMSyntax asks esbuild's parser whether src uses import or export
// statements, import.meta or top-level await.
func hasESMSyntax(absPath string, src []byte) bool {
	res := api.Build(api.BuildOptions{
		Stdin:    &api.StdinOptions{Contents: string(src), Sourcefile: "module", Loader: loaderFor(absPath)},
		Bundle:   true, // only a bundle reports the format of its inputs
		Format:   api.FormatESModule,
		Metafile: true,
		LogLevel: api.LogLevelSilent,
		Plugins: []api.Plugin{{Name: "external", Setup: func(b api.PluginBuild) {
			b.OnResolve(api.OnResolveOptions{Filter: ".*"}, func(api.OnResolveArgs) (api.OnResolveResult, error) {
				return api.OnResolveResult{External: true}, nil
			})
		}}},
	})
	var meta struct {
		Inputs map[string]struct{ Format string }
	}
	if json.Unmarshal([]byte(res.Metafile), &meta) != nil {
		return false
	}
	return meta.Inputs["module"].Format == "esm"
}

// toCommonJS turns a module source into the CommonJS text goja can run and
// reports whether it was an ES module. A .js file whose format nobody declared
// comes back unchanged: only when goja cannot parse it is undeclaredESM asked,
// so ordinary files never pay for a second parser.
func (m *moduleSystem) toCommonJS(absPath string, src []byte) (code []byte, esm bool, err error) {
	esm, known := declaredFormat(absPath)
	ts := isTypeScript(absPath)
	if ts && !known {
		esm = hasESMSyntax(absPath, src)
	}
	switch {
	case esm:
		code, err := m.linkESM(absPath, src)
		return code, true, err
	case ts:
		code, err := transformCJSFallback(absPath, src)
		if err != nil {
			return nil, false, &esmError{text: err.Error() + " (" + absPath + ")", code: "ERR_INVALID_TYPESCRIPT_SYNTAX"}
		}
		return code, false, nil
	}
	return src, false, nil
}

// undeclaredESM reports whether a file that failed with err is an ES module no
// extension and no package.json declared.
func undeclaredESM(absPath string, src []byte, err error) bool {
	if _, ok := err.(*goja.CompilerSyntaxError); !ok {
		return false
	}
	if _, known := declaredFormat(absPath); known {
		return false
	}
	return hasESMSyntax(absPath, src)
}

// nativeSyntax is what goja runs although it is newer than ES2017. Lowered, it
// calls a helper outside the function, and a function handed to a browser
// (page.evaluate) then fails there: "__spreadValues is not defined".
var nativeSyntax = map[string]bool{"object-rest-spread": true}

// importMetaDefine fills in import.meta, a module-level value node always has;
// esbuild would otherwise replace it with an empty object. url is what packages
// read (new URL('../package.json', import.meta.url)); filename and dirname are
// node's own additions.
func importMetaDefine(absPath string) map[string]string {
	meta, _ := json.Marshal(map[string]string{
		"url":      fileURL(absPath),
		"filename": absPath,
		"dirname":  filepath.Dir(absPath),
	})
	return map[string]string{"import.meta": string(meta)}
}

// transformError is esbuild's first error with the file and line, or nil.
func transformError(absPath string, errs []api.Message) error {
	if len(errs) == 0 {
		return nil
	}
	text := errs[0].Text
	if loc := errs[0].Location; loc != nil {
		text = text + " (" + absPath + ":" + itoaLocal(loc.Line) + ")"
	}
	return &esmError{text: text, code: "ERR_ESM_TRANSFORM"}
}

// transformESM rewrites one ES module to CommonJS.
func transformESM(absPath string, src []byte) esmTransformResult {
	res := api.Transform(string(src), api.TransformOptions{
		Loader:     loaderFor(absPath),
		Format:     api.FormatCommonJS,
		Target:     api.ES2017,
		Supported:  nativeSyntax,
		Define:     importMetaDefine(absPath),
		Sourcefile: absPath,
		// As below: a trace names the lines of the file, not of the rewrite.
		Sourcemap:      api.SourceMapInline,
		SourcesContent: api.SourcesContentExclude,
	})
	if err := transformError(absPath, res.Errors); err != nil {
		if strings.Contains(strings.ToLower(res.Errors[0].Text), "top-level await") {
			err = &esmError{text: asyncESMText, code: "ERR_REQUIRE_ASYNC_MODULE"}
		}
		return esmTransformResult{err: err}
	}
	if len(res.Warnings) > 0 {
		// Warnings are not fatal; they go to stderr so a rewrite is never silent.
		for _, w := range res.Warnings {
			_, _ = os.Stderr.WriteString("kuhl: esm: " + w.Text + "\n")
		}
	}
	return esmTransformResult{code: []byte(fixESMHelpers(fixAsyncGeneratorProbe(string(res.Code))))}
}

// transformCJSFallback downlevels one CommonJS body (not yet wrapped in the
// module function) to ES2017 when goja cannot parse it (async generators). It
// only rewrites the text in memory; no file on disk changes. The inline source
// map (without the source text) maps stack traces back to the file's lines.
func transformCJSFallback(filename string, src []byte) ([]byte, error) {
	res := api.Transform(string(src), api.TransformOptions{
		Loader:         loaderFor(filename),
		Format:         api.FormatDefault,
		Target:         api.ES2017,
		Supported:      nativeSyntax,
		Sourcefile:     filename,
		Sourcemap:      api.SourceMapInline,
		SourcesContent: api.SourcesContentExclude,
	})
	if len(res.Errors) > 0 {
		return nil, errors.New(res.Errors[0].Text)
	}
	return []byte(fixESMHelpers(fixAsyncGeneratorProbe(string(res.Code)))), nil
}

// probePattern matches the prototype probe esbuild leaves around a rewritten
// async generator, the same narrow pattern kpm/transpile.go uses: a
// __asyncGenerator call must be inside, so a plain getPrototypeOf chain is
// never touched. In the original it computes Object.prototype (the prototype
// of AsyncGenerator.prototype); goja has no async generators, so Object.prototype
// is the true answer and a real object callers can create from.
var probePattern = regexp.MustCompile(`(?s)Object\.getPrototypeOf\(\s*Object\.getPrototypeOf\(\s*(?:/\*[^*]*\*/\s*)?function\s*\(\s*\)\s*\{\s*return\s+__asyncGenerator\([^;]*?\);\s*\}\s*\)\.prototype\s*\)`)

// fixAsyncGeneratorProbe replaces that expression and keeps its newline count,
// so the inline source map still names the right lines below it.
func fixAsyncGeneratorProbe(src string) string {
	return probePattern.ReplaceAllStringFunc(src, func(m string) string {
		return "Object.prototype" + strings.Repeat("\n", strings.Count(m, "\n"))
	})
}

// esbuild's __toESM helper wraps default around require()'s result when it
// thinks the importer is CommonJS with node compatibility (the ", 1" it emits
// for static imports). A require(esm) namespace is already an ES module
// namespace, so the marker tells the helper to copy its default export instead.
// CommonJS exports, Babel __esModule included, are unchanged.
const esmInteropNeedle = "isNodeMode || !mod || !mod.__esModule"

func fixESMHelpers(src string) string {
	if !strings.Contains(src, esmInteropNeedle) {
		return src
	}
	return strings.Replace(src, esmInteropNeedle,
		"(isNodeMode && !__kuhlIsESMNamespace(mod)) || !mod || !mod.__esModule", 1)
}

// fileURL is the file:// URL node uses for import.meta.url and pathToFileURL.
func fileURL(absPath string) string {
	p := filepath.ToSlash(absPath)
	if runtime.GOOS == "windows" && strings.HasPrefix(p, "/") == false {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

func itoaLocal(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [12]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
