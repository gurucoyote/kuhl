package nodejs

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// packageJSON is the part of a manifest the loader needs. `exports` replaced
// `main` in most modern packages and also carries subpaths, so a loader that
// only reads `main` cannot find `csv-parse/sync` or `uuid` 11.
type packageJSON struct {
	// Main is any on purpose: some packages ship "main": false to say that
	// they only have subpaths. A string field fails to unmarshal and makes the
	// whole manifest unreadable, which then hides their "exports".
	Main any    `json:"main"`
	Type string `json:"type"`
	Name string `json:"name"`
	// Exports and Imports stay raw: most reads of a manifest only want Type.
	Exports json.RawMessage `json:"exports"`
	Imports json.RawMessage `json:"imports"`
}

func (p packageJSON) hasExports() bool {
	return len(p.Exports) > 0 && string(p.Exports) != "null"
}

func readPackageJSON(p string) (packageJSON, bool) {
	var pkg packageJSON
	b, err := os.ReadFile(p)
	if err != nil {
		return pkg, false
	}
	if json.Unmarshal(b, &pkg) != nil {
		return pkg, false
	}
	return pkg, true
}

// splitSpecifier cuts a bare specifier into package name and subpath, the way
// Node does: "@scope/name/sub" keeps the scope in the name.
func splitSpecifier(id string) (pkg, sub string) {
	parts := strings.Split(id, "/")
	if strings.HasPrefix(id, "@") && len(parts) >= 2 {
		pkg = parts[0] + "/" + parts[1]
		parts = parts[2:]
	} else {
		pkg = parts[0]
		parts = parts[1:]
	}
	if len(parts) == 0 {
		return pkg, "."
	}
	return pkg, "./" + strings.Join(parts, "/")
}

// jsonObject is a JSON object with its keys in file order. The order of the
// conditions in "exports" and "imports" is the package's own order of
// preference, and a Go map forgets it.
type jsonObject []jsonMember

type jsonMember struct {
	key   string
	value any
}

func (o jsonObject) get(key string) (any, bool) {
	for _, m := range o {
		if m.key == key {
			return m.value, true
		}
	}
	return nil, false
}

// orderedJSON decodes a manifest field; objects become jsonObject. The text
// comes out of a json.RawMessage, so it is valid.
func orderedJSON(raw json.RawMessage) any {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var value func() any
	value = func() any {
		tok, _ := dec.Token()
		switch tok {
		case json.Delim('{'):
			obj := jsonObject{}
			for dec.More() {
				key, _ := dec.Token()
				name, _ := key.(string)
				obj = append(obj, jsonMember{name, value()})
			}
			_, _ = dec.Token()
			return obj
		case json.Delim('['):
			list := []any{}
			for dec.More() {
				list = append(list, value())
			}
			_, _ = dec.Token()
			return list
		}
		return tok
	}
	return value()
}

// takesCondition reports whether a condition of "exports" or "imports" applies.
// "node-addons" is left out on purpose: it is how a package offers its native
// build, and node drops the condition itself under --no-addons.
func takesCondition(name string, importMode bool) bool {
	switch name {
	case "node", "module-sync", "default":
		return true
	case "import":
		return importMode
	case "require":
		return !importMode
	}
	return false
}

// resolveTarget is node's PACKAGE_TARGET_RESOLVE: conditions are tried in the
// order the package wrote them, star replaces "*", and null closes a subpath
// (found, but empty). found is false when no condition applies.
func resolveTarget(v any, star string, importMode bool) (target string, found bool) {
	switch t := v.(type) {
	case nil:
		return "", true
	case string:
		return strings.ReplaceAll(t, "*", star), true
	case jsonObject:
		for _, m := range t {
			if takesCondition(m.key, importMode) {
				if target, found := resolveTarget(m.value, star, importMode); found {
					return target, true
				}
			}
		}
	case []any:
		for _, item := range t {
			target, ok := resolveTarget(item, star, importMode)
			// An array lists fallbacks: what is no valid target is skipped.
			if ok && strings.HasPrefix(target, "./") {
				return target, true
			}
			found = found || ok
		}
	}
	return "", found
}

// matchSubpath finds the entry for a subpath or an import name and what its "*"
// stands for. Of several patterns the one with the longest text before the "*"
// wins, then the longest key.
func matchSubpath(m jsonObject, sub string) (value any, star string, ok bool) {
	if v, ok := m.get(sub); ok && !strings.Contains(sub, "*") {
		return v, "", true
	}
	best, base := "", -1
	for _, member := range m {
		prefix, suffix, pattern := strings.Cut(member.key, "*")
		if !pattern || len(sub) < len(member.key) || !strings.HasPrefix(sub, prefix) || !strings.HasSuffix(sub, suffix) {
			continue
		}
		if len(prefix) > base || len(prefix) == base && len(member.key) > len(best) {
			best, base = member.key, len(prefix)
			value, star = member.value, sub[len(prefix):len(sub)-len(suffix)]
		}
	}
	return value, star, base >= 0
}

// resolveExports applies the "exports" field to a subpath ("." for the package
// itself). It reports false for a subpath the package does not offer.
func resolveExports(exp any, sub string, importMode bool) (string, bool) {
	star := ""
	if m, ok := exp.(jsonObject); ok && len(m) > 0 && strings.HasPrefix(m[0].key, ".") {
		if exp, star, ok = matchSubpath(m, sub); !ok {
			return "", false
		}
	} else if sub != "." {
		return "", false
	}
	target, _ := resolveTarget(exp, star, importMode)
	return target, target != ""
}

// targetInside reports whether an "exports" target stays inside the package.
// A target like "../outside.js" is not a file to load: Node refuses it with
// ERR_INVALID_PACKAGE_TARGET, and joining it would leave the package silently.
func targetInside(root, target string) bool {
	if target == "" || filepath.IsAbs(target) || strings.HasPrefix(target, "/") {
		return false
	}
	p := filepath.Join(root, target)
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

// resolveInPackage maps a subpath inside one package directory to a file,
// honouring "exports" first and falling back to the file/directory rules. The
// error is errModuleNotFound when the directory has nothing to say about it.
func resolveInPackage(root, name, sub string, importMode bool) (string, error) {
	if pkg, ok := readPackageJSON(filepath.Join(root, "package.json")); ok && pkg.hasExports() {
		// The package has "exports": whatever it did not name is not reachable,
		// so the file/directory fallback below must not run.
		target, ok := resolveExports(orderedJSON(pkg.Exports), sub, importMode)
		if !ok {
			return "", &notExportedError{pkg: name, sub: sub}
		}
		if !targetInside(root, target) {
			return "", &invalidTargetError{pkg: name, sub: sub, target: target}
		}
		if found, ok := resolveAsFileOrDirectory(filepath.Join(root, target)); ok {
			return found, nil
		}
		return "", errModuleNotFound
	}
	if sub != "." {
		root = filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(sub, "./")))
	}
	if found, ok := resolveAsFileOrDirectory(root); ok {
		return found, nil
	}
	return "", errModuleNotFound
}

// packageScope finds the package dir belongs to: the nearest package.json, not
// looking past node_modules.
func packageScope(dir string) (root string, pkg packageJSON, ok bool) {
	for filepath.Base(dir) != "node_modules" {
		if pkg, ok = readPackageJSON(filepath.Join(dir, "package.json")); ok {
			return dir, pkg, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", pkg, false
}

// mapImport answers a "#name" from the "imports" field of the package baseDir
// is in: a file of that package, or the specifier of another one (which may be
// a core module). Any other id comes back unchanged.
func mapImport(id, baseDir string, importMode bool) (string, error) {
	if !strings.HasPrefix(id, "#") {
		return id, nil
	}
	if id == "#" || strings.HasPrefix(id, "#/") {
		return "", &codedTypeError{"Invalid module \"" + id + "\" is not a valid internal imports specifier name", "ERR_INVALID_MODULE_SPECIFIER"}
	}
	root, pkg, _ := packageScope(baseDir)
	text := "Package import specifier \"" + id + "\" is not defined"
	if root != "" {
		text += " in package " + filepath.Join(root, "package.json")
	}
	undefined := &codedTypeError{text, "ERR_PACKAGE_IMPORT_NOT_DEFINED"}
	imports, _ := orderedJSON(pkg.Imports).(jsonObject)
	if len(imports) == 0 && !importMode {
		return "", errModuleNotFound // require() then looks for it like any name
	}
	value, star, ok := matchSubpath(imports, id)
	if !ok {
		return "", undefined
	}
	target, _ := resolveTarget(value, star, importMode)
	switch {
	case target == "":
		return "", undefined
	case !strings.HasPrefix(target, ".") && !strings.HasPrefix(target, "/") && !strings.Contains(target, ":"):
		return target, nil
	case !strings.HasPrefix(target, "./") || !targetInside(root, target):
		return "", &invalidTargetError{pkg: pkg.Name, sub: id, target: target}
	}
	return filepath.Join(root, target), nil
}
