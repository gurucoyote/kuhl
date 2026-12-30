package nodejs

// An ES module loaded through require(): the source is rewritten to CommonJS
// with esbuild (the same library kpm uses) and then runs through the normal
// module path. That is what Node 22+ does natively, so require() of a modern
// package keeps working.
//
// What this is not: a module graph with live bindings. Cycles and top-level
// await are refused with a message instead of being half-supported.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dop251/goja"
	"github.com/evanw/esbuild/pkg/api"
)

// esmError is a rewrite that could not happen, with the code Node would use.
type esmError struct {
	text string
	code string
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
	case ".cjs", ".cts":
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
func toCommonJS(absPath string, src []byte) (code []byte, esm bool, err error) {
	esm, known := declaredFormat(absPath)
	ts := isTypeScript(absPath)
	if ts && !known {
		esm = hasESMSyntax(absPath, src)
	}
	switch {
	case esm:
		res := transformESM(absPath, src)
		return res.code, true, res.err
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

// transformESM rewrites one ES module to CommonJS.
func transformESM(absPath string, src []byte) esmTransformResult {
	res := api.Transform(string(src), api.TransformOptions{
		Loader:     loaderFor(absPath),
		Format:     api.FormatCommonJS,
		Target:     api.ES2017,
		Supported:  nativeSyntax,
		Sourcefile: absPath,
		// As below: a trace names the lines of the file, not of the rewrite.
		Sourcemap:      api.SourceMapInline,
		SourcesContent: api.SourcesContentExclude,
	})
	if len(res.Errors) > 0 {
		msg := res.Errors[0]
		text := msg.Text
		if msg.Location != nil {
			text = text + " (" + absPath + ":" + itoaLocal(msg.Location.Line) + ")"
		}
		if strings.Contains(strings.ToLower(text), "top-level await") {
			return esmTransformResult{err: &esmError{
				text: "require() cannot be used on an ESM graph with top-level await. Use import() instead.",
				code: "ERR_REQUIRE_ASYNC_MODULE",
			}}
		}
		return esmTransformResult{err: &esmError{text: text, code: "ERR_ESM_TRANSFORM"}}
	}
	if len(res.Warnings) > 0 {
		// Warnings are not fatal; they go to stderr so a rewrite is never silent.
		for _, w := range res.Warnings {
			_, _ = os.Stderr.WriteString("kuhl: esm: " + w.Text + "\n")
		}
	}
	return esmTransformResult{code: res.Code}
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
	return res.Code, nil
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
