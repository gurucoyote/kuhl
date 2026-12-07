package nodejs

import (
	"strings"

	"github.com/dop251/goja"
)

// goja's parser has no dynamic import: `await import("x")` is a syntax error, and
// a syntax error in one module makes the whole file unparsable - even when the
// branch that contains it is never taken. playwright-core's bundle has one such
// line (Kerberos proxy authentication), and that alone kept it from loading.
//
// So the loader renames the call to __kuhlImport. Same shape, same argument, and
// it answers a rejected promise that says what is missing. A script that reaches
// that branch learns the truth; every other path runs. Rewriting a language
// construct in the loader is a sharp tool, so the rewrite walks the source and
// only touches the word outside strings, comments and template text.
const dynamicImportName = "__kuhlImport"

// installDynamicImportStub defines the function the rewrite calls.
func installDynamicImportStub(vm *goja.Runtime) {
	_ = vm.Set(dynamicImportName, func(call goja.FunctionCall) goja.Value {
		spec := call.Argument(0).String()
		p, _, reject := vm.NewPromise()
		if err := reject(vm.NewGoError(&dynamicImportError{spec: spec})); err != nil {
			panic(err)
		}
		return vm.ToValue(p)
	})
}

type dynamicImportError struct {
	spec string
}

func (e *dynamicImportError) Error() string {
	return "dynamic import is not available in kuhl (import(" + quoteJS(e.spec) + ")); require() works for the same package"
}

func quoteJS(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

// rewriteDynamicImport turns import( into __kuhlImport( where it is code.
//
// It is a scanner, not a parser. It knows the three ways to write text, the two
// ways to write a comment, and one piece of grammar: inside a template literal a
// ${ ... } holds code again, so the scan steps in and out of it.
func rewriteDynamicImport(src string) string {
	if !strings.Contains(src, "import") {
		return src
	}
	var b strings.Builder
	b.Grow(len(src) + 16)
	n := len(src)
	i := 0

	const (
		code = iota
		inSingle
		inDouble
		inTemplate
	)
	state := code
	// tplExprs holds one entry per open ${ ... }: the brace depth inside it. A
	// stack, not a counter: a template inside an expression opens its own.
	var tplExprs []int

	for i < n {
		c := src[i]

		switch state {
		case inSingle, inDouble:
			quote := byte('\'')
			if state == inDouble {
				quote = '"'
			}
			if c == '\\' && i+1 < n {
				b.WriteString(src[i : i+2])
				i += 2
				continue
			}
			b.WriteByte(c)
			i++
			if c == quote {
				state = code
			}
			continue

		case inTemplate:
			if c == '\\' && i+1 < n {
				b.WriteString(src[i : i+2])
				i += 2
				continue
			}
			if c == '`' {
				b.WriteByte(c)
				i++
				state = code
				continue
			}
			if c == '$' && i+1 < n && src[i+1] == '{' {
				b.WriteString("${")
				i += 2
				state = code
				tplExprs = append(tplExprs, 0)
				continue
			}
			b.WriteByte(c)
			i++
			continue
		}

		// Code.
		if c == '/' && i+1 < n && src[i+1] == '/' {
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				b.WriteString(src[i:])
				return b.String()
			}
			b.WriteString(src[i : i+j+1])
			i += j + 1
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			j := strings.Index(src[i+2:], "*/")
			if j < 0 {
				b.WriteString(src[i:])
				return b.String()
			}
			b.WriteString(src[i : i+2+j+2])
			i += 2 + j + 2
			continue
		}
		switch c {
		case '\'':
			b.WriteByte(c)
			i++
			state = inSingle
			continue
		case '"':
			b.WriteByte(c)
			i++
			state = inDouble
			continue
		case '`':
			b.WriteByte(c)
			i++
			state = inTemplate
			continue
		}

		if c == 'i' && strings.HasPrefix(src[i:], "import") && (i == 0 || !isIdentByte(src[i-1])) {
			after := i + len("import")
			if after >= n || !isIdentByte(src[after]) {
				k := after
				for k < n && (src[k] == ' ' || src[k] == '\t' || src[k] == '\r' || src[k] == '\n') {
					k++
				}
				if k < n && src[k] == '(' {
					b.WriteString(dynamicImportName)
					i = after
					continue
				}
			}
		}

		if c == '{' && len(tplExprs) > 0 {
			tplExprs[len(tplExprs)-1]++
		}
		if c == '}' && len(tplExprs) > 0 {
			top := len(tplExprs) - 1
			if tplExprs[top] == 0 {
				// The ${ ... } ends here: back to the template's text.
				b.WriteByte(c)
				i++
				tplExprs = tplExprs[:top]
				state = inTemplate
				continue
			}
			tplExprs[top]--
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}
