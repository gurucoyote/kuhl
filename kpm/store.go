package kpm

// The store: every package version once, keyed by its sha512. A project gets
// hard links into the store, so ten projects with the same version share one
// copy of the bytes, and the store files are read-only so a project cannot
// change the copy the others use.
//
// Layout:
//
//	<store>/tarballs/<hex>.tgz      the downloaded archive, for offline installs
//	<store>/files/<hex>/...         unpacked, read-only, one copy per version

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Store is the on-disk cache.
type Store struct{ Dir string }

// NewStore returns a store rooted at dir.
func NewStore(dir string) *Store { return &Store{Dir: dir} }

func (s *Store) tarballPath(hexSum string) string {
	return filepath.Join(s.Dir, "tarballs", hexSum+".tgz")
}

// FilesDir is where one version is unpacked.
func (s *Store) FilesDir(hexSum string) string {
	return filepath.Join(s.Dir, "files", hexSum)
}

// Has reports whether the unpacked version is in the store.
func (s *Store) Has(hexSum string) bool {
	fi, err := os.Stat(s.FilesDir(hexSum))
	return err == nil && fi.IsDir()
}

// SaveTarball writes the archive into the store if it is not there yet.
func (s *Store) SaveTarball(hexSum string, data []byte) error {
	p := s.tarballPath(hexSum)
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// LoadTarball returns the cached archive.
func (s *Store) LoadTarball(hexSum string) ([]byte, error) {
	return os.ReadFile(s.tarballPath(hexSum))
}

// Put unpacks an archive into the store. The unpacking happens in a temporary
// directory next to the target: a half-written version must never look
// complete to the next install.
func (s *Store) Put(hexSum string, data []byte) error {
	if s.Has(hexSum) {
		return nil
	}
	final := s.FilesDir(hexSum)
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(final), ".staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := Extract(data, tmp); err != nil {
		return err
	}
	if err := makeReadOnly(tmp); err != nil {
		return err
	}
	return os.Rename(tmp, final)
}

// Materialize links one stored version into a project directory.
func (s *Store) Materialize(hexSum, dest string) error {
	src := s.FilesDir(hexSum)
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	return filepath.Walk(src, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil || rel == "." {
			return err
		}
		target := filepath.Join(dest, rel)
		if fi.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.Link(p, target); err == nil {
			return nil
		}
		// Different filesystem or a filesystem without hard links: copy, and
		// say nothing - the result is the same, only the sharing is lost.
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// makeReadOnly protects the store copy: a linked file that a project writes to
// would change every other project using the same version.
func makeReadOnly(root string) error {
	return filepath.Walk(root, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.IsDir() {
			// Writable on purpose: removing a read-only file needs write
			// permission on its directory, and a store nobody can clean up is
			// not safer, only permanent.
			return os.Chmod(p, 0o755)
		}
		mode := os.FileMode(0o444)
		if fi.Mode()&0o111 != 0 {
			mode = 0o555
		}
		return os.Chmod(p, mode)
	})
}

// Size reports how many versions the store holds, for the install summary.
func (s *Store) Size() int {
	entries, err := os.ReadDir(filepath.Join(s.Dir, "files"))
	if err != nil {
		return 0
	}
	return len(entries)
}

// String is for error messages.
func (s *Store) String() string { return fmt.Sprintf("store %s", s.Dir) }
