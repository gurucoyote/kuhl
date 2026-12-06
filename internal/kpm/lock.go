package kpm

// The lock file: what is installed, from where, and with which checksum. It is
// the only thing install reads, so an install without network is possible once
// the store has the tarballs.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// LockName is the file kpm writes and reads.
const LockName = "kuhl.lock"

// Lock is the whole file. Packages maps a name ("left-pad", "@scope/pkg") to
// what is installed for it.
type Lock struct {
	LockfileVersion int                      `json:"lockfileVersion"`
	Packages        map[string]LockedPackage `json:"packages"`
}

// LockedPackage is one entry: the exact version, the tarball it came from, the
// sha512 the registry published for it, and what it needs itself.
type LockedPackage struct {
	Version      string            `json:"version"`
	Resolved     string            `json:"resolved"`
	Integrity    string            `json:"integrity"`
	Dependencies map[string]string `json:"dependencies,omitempty"`
}

// NewLock returns an empty lock at the current format version.
func NewLock() *Lock {
	return &Lock{LockfileVersion: 1, Packages: map[string]LockedPackage{}}
}

// ReadLock loads <dir>/kuhl.lock.
func ReadLock(dir string) (*Lock, error) {
	b, err := os.ReadFile(filepath.Join(dir, LockName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errNoLock
		}
		return nil, err
	}
	var l Lock
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	if l.Packages == nil {
		l.Packages = map[string]LockedPackage{}
	}
	if l.LockfileVersion == 0 {
		return nil, errBadLockVersion
	}
	return &l, nil
}

// WriteLock writes <dir>/kuhl.lock with sorted keys, so two runs of the same
// resolution produce the same bytes and a diff stays readable.
func (l *Lock) WriteLock(dir string) error {
	names := sortedKeys(l.Packages)
	ordered := map[string]LockedPackage{}
	for _, n := range names {
		ordered[n] = l.Packages[n]
	}
	l.Packages = ordered
	l.LockfileVersion = 1
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(filepath.Join(dir, LockName), b, 0o644)
}

// Names returns the package names, sorted.
func (l *Lock) Names() []string { return sortedKeys(l.Packages) }

// Dependencies returns a name's dependency map, never nil, sorted by key.
func (l *Lock) Dependencies(name string) map[string]string {
	deps := l.Packages[name].Dependencies
	if deps == nil {
		return map[string]string{}
	}
	out := map[string]string{}
	keys := make([]string, 0, len(deps))
	for k := range deps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out[k] = deps[k]
	}
	return out
}
