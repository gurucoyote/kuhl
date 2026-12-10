package nodejs

import (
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
	Main    any    `json:"main"`
	Exports any    `json:"exports"`
	Type    string `json:"type"`
}

// mainPath is the "main" field when it is a usable path; "" otherwise.
func (p packageJSON) mainPath() string {
	if s, ok := p.Main.(string); ok {
		return s
	}
	return ""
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

// resolveExports applies the "exports" field to a subpath ("." for the package
// itself). Conditions are evaluated for CommonJS: "require" wins over "node",
// "import" is never taken, because nothing here can execute an ES module.
func resolveExports(exp any, sub string) (string, bool) {
	switch v := exp.(type) {
	case string:
		if sub != "." {
			return "", false
		}
		return v, true
	case []any:
		return firstTarget(v)
	case map[string]any:
		subpaths, conditions := splitExportMap(v)
		if subpaths != nil {
			target, ok := matchSubpath(subpaths, sub)
			if !ok {
				return "", false
			}
			return resolveTarget(target)
		}
		return resolveTarget(conditions)
	}
	return "", false
}

// resolveTarget resolves one value found in the exports field, after the
// subpath has already been matched.
func resolveTarget(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case []any:
		return firstTarget(t)
	case map[string]any:
		return pickCondition(t)
	}
	return "", false
}

func firstTarget(list []any) (string, bool) {
	for _, item := range list {
		if target, ok := resolveTarget(item); ok {
			return target, true
		}
	}
	return "", false
}

func splitExportMap(m map[string]any) (subpaths map[string]any, conditions map[string]any) {
	for k := range m {
		if strings.HasPrefix(k, ".") {
			return m, nil
		}
	}
	return nil, m
}

func matchSubpath(m map[string]any, sub string) (any, bool) {
	if v, ok := m[sub]; ok {
		return v, true
	}
	// Patterns such as "./features/*" or "./*.js"; the longest prefix wins,
	// which is Node's rule as far as the common cases reach.
	best := ""
	for k := range m {
		before, after, ok := strings.Cut(k, "*")
		if !ok {
			continue
		}
		prefix, suffix := before, after
		if strings.HasPrefix(sub, prefix) && strings.HasSuffix(sub, suffix) &&
			len(sub) >= len(prefix)+len(suffix) && len(prefix) > len(best) {
			best = k
		}
	}
	if best == "" {
		return nil, false
	}
	before, after, _ := strings.Cut(best, "*")
	prefix, suffix := before, after
	star := sub[len(prefix) : len(sub)-len(suffix)]
	return withStar(m[best], star), true
}

func withStar(target any, star string) any {
	switch v := target.(type) {
	case string:
		return strings.ReplaceAll(v, "*", star)
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = withStar(item, star)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = withStar(item, star)
		}
		return out
	}
	return target
}

// pickCondition picks the branch to load. "import" is not a condition require()
// may take, even though the loader can now run an ES module: Node answers a
// package that only lists "import" with ERR_PACKAGE_PATH_NOT_EXPORTED, and so
// does kuhl. "default" is fine - a "type": "module" file reached that way is
// rewritten to CommonJS before it runs.
var conditionOrder = []string{"require", "node", "default"}

func pickCondition(m map[string]any) (string, bool) {
	for _, name := range conditionOrder {
		v, ok := m[name]
		if !ok {
			continue
		}
		if target, ok := resolveTarget(v); ok {
			return target, true
		}
	}
	return "", false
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

// resolvePackageDir maps a subpath inside one package directory to a file,
// honouring "exports" first and falling back to the file/directory rules.
func resolvePackageDir(root string, sub string) (string, bool) {
	pkg, ok := readPackageJSON(filepath.Join(root, "package.json"))
	if ok && pkg.Exports != nil {
		if target, ok := resolveExports(pkg.Exports, sub); ok && targetInside(root, target) {
			p := filepath.Join(root, target)
			if found, ok := resolveAsFileOrDirectory(p); ok {
				return found, true
			}
		}
		// The package has "exports": whatever it did not name is not reachable,
		// so the file/directory fallback below must not run.
		return "", false
	}
	if sub == "." {
		return resolveAsFileOrDirectory(root)
	}
	return resolveAsFileOrDirectory(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(sub, "./"))))
}
