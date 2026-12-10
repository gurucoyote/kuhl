package kpm

// install, add, verify, list: the four commands that talk about the lock file
// and the node_modules tree.

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	nmRoot := filepath.Join(o.Dir, "node_modules")
	sums := map[string]string{} // name -> hex sha512
	var missing []string        // names whose version is not unpacked yet
	queued := map[string]bool{} // hex sums already in missing: one fetch per version
	for _, name := range lock.Names() {
		hexSum, _, err := IntegrityHex(lock.Packages[name].Integrity)
		if err != nil {
			return fail(stderr, fmt.Errorf("%s: %w", name, err))
		}
		// The name was checked in ReadLock; this second check is the one that
		// holds if a caller ever builds a Lock in memory and skips ReadLock.
		dest := filepath.Join(nmRoot, filepath.FromSlash(name))
		if rel, err := filepath.Rel(nmRoot, dest); err != nil || rel == "." || rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return fail(stderr, fmt.Errorf("%s: invalid package path", name))
		}
		sums[name] = hexSum
		if store.Has(hexSum) || queued[hexSum] {
			// Already unpacked in the store (or about to be, by another name):
			// nothing to fetch, nothing to unpack. Leaving this out made a
			// second install report "0 from the store" for every package.
			cached++
			continue
		}
		queued[hexSum] = true
		missing = append(missing, name)
	}

	// Download, verify and unpack in parallel; the first error wins and no new
	// download starts after it. Each version is handled by one worker only.
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		firstErr error
	)
	sem := make(chan struct{}, fetchWorkers)
	for _, name := range missing {
		sem <- struct{}{}
		mu.Lock()
		stop := firstErr != nil
		mu.Unlock()
		if stop {
			<-sem
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			fromNet, err := fetchIntoStore(client, store, o.AllowHost, name, lock.Packages[name], sums[name])
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				if firstErr == nil {
					firstErr = err
				}
			case fromNet:
				downloaded++
			default:
				cached++
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return fail(stderr, firstErr)
	}

	for _, name := range lock.Names() {
		dest := filepath.Join(nmRoot, filepath.FromSlash(name))
		if err := store.Materialize(sums[name], dest); err != nil {
			return fail(stderr, fmt.Errorf("%s: %w", name, err))
		}
	}
	fmt.Fprintf(stdout, "kpm: %d packages (%d downloaded, %d from the store)\n",
		len(lock.Packages), downloaded, cached)
	return 0
}

// fetchIntoStore unpacks one version into the store, from the saved tarball if
// there is one, else from the registry. The integrity is checked before
// anything is unpacked. fromNet says whether it was downloaded.
func fetchIntoStore(client *Client, store *Store, allowHost, name string, pkg LockedPackage, hexSum string) (fromNet bool, err error) {
	data, err := store.LoadTarball(hexSum)
	if err != nil {
		data, err = client.FetchTarball(pkg.Resolved, allowHost)
		if err != nil {
			return false, fmt.Errorf("%s: %w", name, err)
		}
		if err := CheckIntegrity(data, pkg.Integrity); err != nil {
			return false, fmt.Errorf("%s: %w", name, err)
		}
		if err := store.SaveTarball(hexSum, data); err != nil {
			return false, err
		}
		fromNet = true
	} else if err := CheckIntegrity(data, pkg.Integrity); err != nil {
		return false, fmt.Errorf("%s (store copy): %w", name, err)
	}
	if err := store.Put(hexSum, data); err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	return fromNet, nil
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
