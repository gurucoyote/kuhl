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
	Main    string      `json:"main"`
	Exports interface{} `json:"exports"`
	Type    string      `json:"type"`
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
func resolveExports(exp interface{}, sub string) (string, bool) {
	switch v := exp.(type) {
	case string:
		if sub != "." {
			return "", false
		}
		return v, true
	case []interface{}:
		return firstTarget(v)
	case map[string]interface{}:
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
func resolveTarget(v interface{}) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case []interface{}:
		return firstTarget(t)
	case map[string]interface{}:
		return pickCondition(t)
	}
	return "", false
}

func firstTarget(list []interface{}) (string, bool) {
	for _, item := range list {
		if target, ok := resolveTarget(item); ok {
			return target, true
		}
	}
	return "", false
}

func splitExportMap(m map[string]interface{}) (subpaths map[string]interface{}, conditions map[string]interface{}) {
	for k := range m {
		if strings.HasPrefix(k, ".") {
			return m, nil
		}
	}
	return nil, m
}

func matchSubpath(m map[string]interface{}, sub string) (interface{}, bool) {
	if v, ok := m[sub]; ok {
		return v, true
	}
	// Patterns such as "./features/*" or "./*.js"; the longest prefix wins,
	// which is Node's rule as far as the common cases reach.
	best := ""
	for k := range m {
		i := strings.Index(k, "*")
		if i < 0 {
			continue
		}
		prefix, suffix := k[:i], k[i+1:]
		if strings.HasPrefix(sub, prefix) && strings.HasSuffix(sub, suffix) &&
			len(sub) >= len(prefix)+len(suffix) && len(prefix) > len(best) {
			best = k
		}
	}
	if best == "" {
		return nil, false
	}
	i := strings.Index(best, "*")
	prefix, suffix := best[:i], best[i+1:]
	star := sub[len(prefix) : len(sub)-len(suffix)]
	return withStar(m[best], star), true
}

func withStar(target interface{}, star string) interface{} {
	switch v := target.(type) {
	case string:
		return strings.ReplaceAll(v, "*", star)
	case map[string]interface{}:
		out := make(map[string]interface{}, len(v))
		for k, item := range v {
			out[k] = withStar(item, star)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(v))
		for i, item := range v {
			out[i] = withStar(item, star)
		}
		return out
	}
	return target
}

// pickCondition picks the CommonJS branch. "import" is skipped on purpose: a
// chosen ES module would not load here.
var conditionOrder = []string{"require", "node", "default"}

func pickCondition(m map[string]interface{}) (string, bool) {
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

// resolvePackageDir maps a subpath inside one package directory to a file,
// honouring "exports" first and falling back to the file/directory rules.
func resolvePackageDir(root string, sub string) (string, bool) {
	pkg, ok := readPackageJSON(filepath.Join(root, "package.json"))
	if ok && pkg.Exports != nil {
		if target, ok := resolveExports(pkg.Exports, sub); ok {
			p := filepath.Join(root, target)
			if found, ok := resolveAsFileOrDirectory(p); ok {
				return found, true
			}
		}
	}
	if sub == "." {
		return resolveAsFileOrDirectory(root)
	}
	return resolveAsFileOrDirectory(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(sub, "./"))))
}
