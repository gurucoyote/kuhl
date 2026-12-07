package kpm

// install, add, verify, list: the four commands that talk about the lock file
// and the node_modules tree.

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// runInstall materialises node_modules. frozen (kpm ci) refuses to resolve
// anything: the lock file is the whole truth.
func runInstall(o *Options, frozen bool, stdout, stderr *os.File) int {
	lock, err := ReadLock(o.Dir)
	if err != nil {
		if err != errNoLock || frozen {
			return fail(stderr, err)
		}
		// No lock yet: resolve package.json once, then install it. This is the
		// only place kpm writes a lock without being asked to add something.
		lock, err = resolvePackageJSON(o, stdout, stderr)
		if err != nil {
			return fail(stderr, err)
		}
		if err := lock.WriteLock(o.Dir); err != nil {
			return fail(stderr, err)
		}
		fmt.Fprintf(stdout, "kpm: wrote %s from package.json\n", LockName)
	}
	return installLock(o, lock, stdout, stderr)
}

// installLock fetches what is missing and links it into place.
func installLock(o *Options, lock *Lock, stdout, stderr *os.File) int {
	client := NewClient(o.Registry)
	store := NewStore(o.Store)
	downloaded, cached := 0, 0
	for _, name := range lock.Names() {
		pkg := lock.Packages[name]
		hexSum, _, err := IntegrityHex(pkg.Integrity)
		if err != nil {
			return fail(stderr, fmt.Errorf("%s: %w", name, err))
		}
		if store.Has(hexSum) {
			// Already unpacked in the store: nothing to fetch, nothing to
			// unpack. Leaving this out made a second install report
			// "0 from the store" for every package.
			cached++
		} else {
			data, err := store.LoadTarball(hexSum)
			if err != nil {
				data, err = client.FetchTarball(pkg.Resolved, o.AllowHost)
				if err != nil {
					return fail(stderr, fmt.Errorf("%s: %w", name, err))
				}
				if err := CheckIntegrity(data, pkg.Integrity); err != nil {
					return fail(stderr, fmt.Errorf("%s: %w", name, err))
				}
				if err := store.SaveTarball(hexSum, data); err != nil {
					return fail(stderr, err)
				}
				downloaded++
			} else {
				if err := CheckIntegrity(data, pkg.Integrity); err != nil {
					return fail(stderr, fmt.Errorf("%s (store copy): %w", name, err))
				}
				cached++
			}
			if err := store.Put(hexSum, data); err != nil {
				return fail(stderr, fmt.Errorf("%s: %w", name, err))
			}
		}
		// The name was checked in ReadLock; this second check is the one that
		// holds if a caller ever builds a Lock in memory and skips ReadLock.
		nmRoot := filepath.Join(o.Dir, "node_modules")
		dest := filepath.Join(nmRoot, filepath.FromSlash(name))
		if rel, err := filepath.Rel(nmRoot, dest); err != nil || rel == "." || rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return fail(stderr, fmt.Errorf("%s: invalid package path", name))
		}
		if err := store.Materialize(hexSum, dest); err != nil {
			return fail(stderr, fmt.Errorf("%s: %w", name, err))
		}
	}
	fmt.Fprintf(stdout, "kpm: %d packages (%d downloaded, %d from the store)\n",
		len(lock.Packages), downloaded, cached)
	return 0
}

// runAdd resolves the given specs into the lock file, then installs.
func runAdd(o *Options, specs []string, stdout, stderr *os.File) int {
	lock, err := ReadLock(o.Dir)
	if err == nil {
		_ = lock // the lock is rewritten from scratch below; only its absence matters
	} else if err != errNoLock {
		return fail(stderr, err)
	}
	client := NewClient(o.Registry)

	// Resolve the whole graph again, with the new specs on top: a mixed lock
	// that half-knows its dependencies is worse than one rewritten from
	// scratch, and the result stays deterministic.
	deps := map[string]string{}
	if existing, err := readPackageJSONDeps(o.Dir); err == nil {
		maps.Copy(deps, existing)
	}
	for _, spec := range specs {
		name, rng := splitSpec(spec)
		deps[name] = rng
	}
	resolved, err := resolveGraph(client, deps)
	if err != nil {
		return fail(stderr, err)
	}
	if err := resolved.WriteLock(o.Dir); err != nil {
		return fail(stderr, err)
	}
	fmt.Fprintf(stdout, "kpm: %s has %d packages\n", LockName, len(resolved.Packages))
	return installLock(o, resolved, stdout, stderr)
}

// resolvePackageJSON resolves what package.json asks for.
func resolvePackageJSON(o *Options, stdout, stderr *os.File) (*Lock, error) {
	deps, err := readPackageJSONDeps(o.Dir)
	if err != nil {
		return nil, err
	}
	if len(deps) == 0 {
		return nil, fmt.Errorf("package.json has no dependencies and there is no %s", LockName)
	}
	client := NewClient(o.Registry)
	return resolveGraph(client, deps)
}

// runVerify checks the tree against the lock without the network.
func runVerify(o *Options, stdout, stderr *os.File) int {
	lock, err := ReadLock(o.Dir)
	if err != nil {
		return fail(stderr, err)
	}
	store := NewStore(o.Store)
	bad := 0
	for _, name := range lock.Names() {
		pkg := lock.Packages[name]
		dir := filepath.Join(o.Dir, "node_modules", filepath.FromSlash(name))
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			fmt.Fprintf(stderr, "kpm: %s is in the lock but not in node_modules\n", name)
			bad++
			continue
		}
		version, err := installedVersion(dir)
		if err != nil {
			fmt.Fprintf(stderr, "kpm: %s: %v\n", name, err)
			bad++
			continue
		}
		if version != pkg.Version {
			fmt.Fprintf(stderr, "kpm: %s is %s on disk but %s in the lock\n", name, version, pkg.Version)
			bad++
			continue
		}
		hexSum, _, err := IntegrityHex(pkg.Integrity)
		if err != nil {
			fmt.Fprintf(stderr, "kpm: %s: %v\n", name, err)
			bad++
			continue
		}
		if !store.Has(hexSum) {
			fmt.Fprintf(stderr, "kpm: %s is installed but not in the store; reinstall to get the shared copy\n", name)
			bad++
		}
	}
	if bad > 0 {
		fmt.Fprintf(stderr, "kpm: verify found %d problems\n", bad)
		return 1
	}
	fmt.Fprintf(stdout, "kpm: %d packages match %s\n", len(lock.Packages), LockName)
	return 0
}

// runList prints what the lock pins.
func runList(o *Options, stdout, stderr *os.File) int {
	lock, err := ReadLock(o.Dir)
	if err != nil {
		return fail(stderr, err)
	}
	for _, name := range lock.Names() {
		pkg := lock.Packages[name]
		fmt.Fprintf(stdout, "%s@%s\n", name, pkg.Version)
	}
	return 0
}

// splitSpec reads "name", "name@1.2.3" or "@scope/name@^1" into a name and a
// range.
func splitSpec(spec string) (string, string) {
	if strings.HasPrefix(spec, "@") {
		if i := strings.Index(spec[1:], "@"); i >= 0 {
			return spec[:i+1], spec[i+2:]
		}
		return spec, "latest"
	}
	if before, after, ok := strings.Cut(spec, "@"); ok {
		return before, after
	}
	return spec, "latest"
}

// installedVersion reads node_modules/<name>/package.json.
func installedVersion(dir string) (string, error) {
	pkg, ok := readPackageJSON(filepath.Join(dir, "package.json"))
	if !ok {
		return "", fmt.Errorf("no readable package.json in %s", dir)
	}
	return pkg.Version, nil
}
