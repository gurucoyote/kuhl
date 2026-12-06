package kpm

// Resolution: from the ranges in package.json (or from add's specs) to one
// exact version per package, with the whole graph flattened. Two ranges that
// cannot agree end the run with a message; kpm does not install two copies of a
// package and hope.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// pkgJSON is the part of package.json kpm reads.
type pkgJSON struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	Type         string            `json:"type"`
	Main         string            `json:"main"`
	Exports      interface{}       `json:"exports"`
	Dependencies map[string]string `json:"dependencies"`
}

func readPackageJSON(path string) (pkgJSON, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return pkgJSON{}, false
	}
	var p pkgJSON
	if err := json.Unmarshal(b, &p); err != nil {
		return pkgJSON{}, false
	}
	return p, true
}

// readPackageJSONDeps returns the dependencies map of <dir>/package.json.
func readPackageJSONDeps(dir string) (map[string]string, error) {
	p, ok := readPackageJSON(filepath.Join(dir, "package.json"))
	if !ok {
		return nil, fmt.Errorf("no readable package.json in %s", dir)
	}
	if p.Dependencies == nil {
		return map[string]string{}, nil
	}
	return p.Dependencies, nil
}

type request struct {
	name string
	spec string
	from string
}

// hasRequireCondition walks an exports value for a "require" key: the only
// condition that makes a package reachable from require().
func hasRequireCondition(exp interface{}) bool {
	switch v := exp.(type) {
	case map[string]interface{}:
		for key, val := range v {
			if key == "require" || hasRequireCondition(val) {
				return true
			}
		}
	case []interface{}:
		for _, val := range v {
			if hasRequireCondition(val) {
				return true
			}
		}
	}
	return false
}

// resolveGraph walks the dependency graph breadth first and returns a lock file
// with one exact version per package.
func resolveGraph(c *Client, roots map[string]string) (*Lock, error) {
	lock := NewLock()
	chosen := map[string]string{}     // name -> exact version
	specsOf := map[string][]request{} // name -> who asked for what (conflict message)
	var queue []request
	for _, name := range sortedKeys(roots) {
		queue = append(queue, request{name: name, spec: roots[name], from: "package.json"})
	}
	cache := map[string]*Packument{}

	for len(queue) > 0 {
		r := queue[0]
		queue = queue[1:]
		specsOf[r.name] = append(specsOf[r.name], r)

		if v, done := chosen[r.name]; done {
			if MatchSpec(v, r.spec) {
				continue
			}
			var asked []string
			for _, s := range specsOf[r.name] {
				asked = append(asked, s.spec+" ("+s.from+")")
			}
			return nil, fmt.Errorf("no single version of %q fits %v: %s is already pinned",
				r.name, asked, v)
		}

		p, ok := cache[r.name]
		if !ok {
			var err error
			p, err = c.Packument(r.name)
			if err != nil {
				return nil, fmt.Errorf("%s (wanted by %s): %w", r.name, r.from, err)
			}
			cache[r.name] = p
		}
		m, err := p.PickVersion(r.spec)
		if err != nil {
			return nil, fmt.Errorf("%s (wanted by %s): %w", r.name, r.from, err)
		}
		if m.Dist.Integrity == "" {
			if m.Dist.Shasum == "" {
				return nil, fmt.Errorf("%s@%s has no integrity in the registry", r.name, m.Version)
			}
			return nil, fmt.Errorf("%s@%s has only a sha1 checksum; kpm refuses sha1", r.name, m.Version)
		}
		chosen[r.name] = m.Version
		lock.Packages[r.name] = LockedPackage{
			Version:      m.Version,
			Resolved:     m.Dist.Tarball,
			Integrity:    m.Dist.Integrity,
			Dependencies: m.Deps,
		}
		for _, dep := range sortedKeys(m.Deps) {
			queue = append(queue, request{name: dep, spec: m.Deps[dep], from: r.name + "@" + m.Version})
		}
	}
	return lock, nil
}
