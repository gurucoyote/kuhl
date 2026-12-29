package nodejs

// An ES module loaded through require(): the source is rewritten to CommonJS
// with esbuild (the same library kpm uses) and then runs through the normal
// module path. That is what Node 22+ does natively, so require() of a modern
// package keeps working.
//
// What this is not: a module graph with live bindings. Cycles and top-level
// await are refused with a message instead of being half-supported.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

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

// isESMFile reports whether a file must be treated as an ES module: .mjs
// always, .cjs never, .js when the nearest package.json says "type": "module".
func isESMFile(absPath string) bool {
	switch strings.ToLower(filepath.Ext(absPath)) {
	case ".mjs":
		return true
	case ".cjs":
		return false
	}
	dir := filepath.Dir(absPath)
	for {
		pkg, ok := readPackageJSON(filepath.Join(dir, "package.json"))
		if ok {
			return pkg.Type == "module"
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// nativeSyntax is what goja runs although it is newer than ES2017. Lowered, it
// calls a helper outside the function, and a function handed to a browser
// (page.evaluate) then fails there: "__spreadValues is not defined".
var nativeSyntax = map[string]bool{"object-rest-spread": true}

// transformESM rewrites one ES module to CommonJS.
func transformESM(absPath string, src []byte) esmTransformResult {
	res := api.Transform(string(src), api.TransformOptions{
		Loader:     api.LoaderJS,
		Format:     api.FormatCommonJS,
		Target:     api.ES2017,
		Supported:  nativeSyntax,
		Sourcefile: absPath,
		Sourcemap:  api.SourceMapNone,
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
		Loader:         api.LoaderJS,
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
