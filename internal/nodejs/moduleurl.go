package nodejs

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/dop251/goja"
)

// An ES module's import takes a URL, not a path: "./a%20b.mjs" is the file
// "a b.mjs", and "./a.mjs?1" and "./a.mjs?2" are two instances of one file.
// This file is the one place that turns URLs into paths and back.

// codedTypeError becomes a TypeError with node's code.
type codedTypeError struct{ text, code string }

func (e *codedTypeError) Error() string { return e.text }

// filePath is url.fileURLToPath: the path is decoded once, a host is a UNC share
// on Windows and an error elsewhere.
func filePath(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return "", &codedTypeError{"Invalid URL", "ERR_INVALID_URL"}
	}
	if u.Scheme != "file" {
		return "", &codedTypeError{"The URL must be of scheme file", "ERR_INVALID_URL_SCHEME"}
	}
	windows := runtime.GOOS == "windows"
	escaped := strings.ToLower(u.EscapedPath())
	if strings.Contains(escaped, "%2f") || windows && strings.Contains(escaped, "%5c") {
		which := "/"
		if windows {
			which = "\\ or /"
		}
		return "", &codedTypeError{"File URL path must not include encoded " + which + " characters", "ERR_INVALID_FILE_URL_PATH"}
	}
	host := u.Host
	if host == "localhost" {
		host = ""
	}
	if !windows {
		if host != "" {
			return "", &codedTypeError{`File URL host must be "localhost" or empty on ` + runtime.GOOS, "ERR_INVALID_FILE_URL_HOST"}
		}
		return u.Path, nil
	}
	if host != "" {
		return `\\` + host + filepath.FromSlash(u.Path), nil
	}
	if len(u.Path) < 3 || u.Path[2] != ':' {
		return "", &codedTypeError{"File URL path must be absolute", "ERR_INVALID_FILE_URL_PATH"}
	}
	return filepath.FromSlash(u.Path[1:]), nil
}

// fileURL is the file: URL of an absolute path, as in import.meta.url and
// url.pathToFileURL.
func fileURL(absPath string) string {
	p, host := absPath, ""
	if runtime.GOOS == "windows" {
		p = filepath.ToSlash(p)
		if unc, ok := strings.CutPrefix(p, "//"); ok {
			host, p, _ = strings.Cut(unc, "/")
		}
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
	}
	return "file://" + host + escapePath(p)
}

// escapePath escapes what node escapes in a path; net/url also escapes "(".
func escapePath(p string) string {
	var b strings.Builder
	for i := range len(p) {
		if c := p[i]; c <= ' ' || c >= 0x7f || strings.IndexByte("\"#%<>?[\\]^`{|}~", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// urlScheme finds the scheme of a specifier; one letter is a Windows drive.
var urlScheme = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]+):`)

// importTarget turns the specifier of an import into what the resolver takes:
// a file URL or a relative reference becomes a path. suffix is the query and
// the fragment, which are part of a module's identity but not of its file name.
func importTarget(spec string) (id, suffix string, err error) {
	id = spec
	scheme := ""
	if match := urlScheme.FindStringSubmatch(spec); match != nil {
		scheme = strings.ToLower(match[1])
	}
	switch {
	case scheme == "file" || scheme == "" && isPathSpecifier(spec):
		if i := strings.IndexAny(spec, "?#"); i >= 0 {
			id, suffix = spec[:i], spec[i:]
		}
		if scheme == "file" {
			if id, err = filePath(id); err != nil && strings.Contains(err.Error(), "encoded") {
				err = &codedTypeError{"Invalid module \"" + spec + "\" must not include encoded \"/\" or \"\\\" characters", "ERR_INVALID_MODULE_SPECIFIER"}
			}
		} else if plain, err := url.PathUnescape(id); err == nil {
			id = plain
		}
	case scheme != "" && scheme != "node":
		err = &esmError{text: "Only URLs with a scheme in: file and node are supported by kuhl's ESM loader. Received protocol '" +
			scheme + ":'", code: "ERR_UNSUPPORTED_ESM_URL_SCHEME"}
	}
	return id, suffix, err
}

// A module's key in the cache is its file name, and for an ES module imported
// with a query also that query, after a byte no path can hold.
const keySeparator = "\x00"

func moduleKey(absPath, suffix string) string {
	if suffix == "" {
		return absPath
	}
	return absPath + keySeparator + suffix
}

func splitKey(key string) (absPath, suffix string) {
	absPath, suffix, _ = strings.Cut(key, keySeparator)
	return absPath, suffix
}

// importMeta builds import.meta for the module with that key: one object per
// module, so what a module stores there stays.
func (m *moduleSystem) importMeta(key string) *goja.Object {
	absPath, suffix := splitKey(key)
	self := fileURL(absPath) + suffix
	dir := filepath.Dir(absPath)
	meta := m.rt.CreateObject(nil)
	_ = meta.Set("dirname", dir)
	_ = meta.Set("filename", absPath)
	_ = meta.Set("main", absPath == m.mainFile)
	_ = meta.Set("resolve", func(call goja.FunctionCall) goja.Value {
		return m.rt.ToValue(m.resolveURL(call.Argument(0).String(), self, dir))
	})
	_ = meta.Set("url", self)
	return meta
}

// resolveURL is import.meta.resolve: the URL an import would load. A relative
// reference is not looked up, as in node.
func (m *moduleSystem) resolveURL(spec, self, dir string) string {
	if urlScheme.MatchString(spec) && !strings.HasPrefix(spec, "node:") || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") {
		u, err := m.rt.New(m.rt.Get("URL"), m.rt.ToValue(spec), m.rt.ToValue(self))
		if err != nil {
			panic(err)
		}
		return u.Get("href").String()
	}
	id, err := mapImport(spec, dir, true)
	if err == nil {
		if name, ok := builtinName(id); ok {
			return "node:" + name
		}
		if id, err = m.resolveMode(id, dir, true); err == nil {
			return fileURL(id)
		}
	}
	panic(importError(m.rt, spec, err))
}

// installFileURLs gives the url module the two conversions.
func installFileURLs(rt *goja.Runtime) {
	_ = rt.Set("__kuhlFileURL", map[string]any{
		"toPath": func(raw string) string {
			p, err := filePath(raw)
			if err != nil {
				panic(moduleNotFound(rt, raw, err))
			}
			return p
		},
		"fromPath": func(p string) string {
			abs := absPath(p)
			// absPath cleans a trailing slash away; for a URL it matters.
			if strings.HasSuffix(filepath.ToSlash(p), "/") && !strings.HasSuffix(filepath.ToSlash(abs), "/") {
				abs += "/"
			}
			return fileURL(abs)
		},
	})
}
