package kpm

// Tarballs: checksum, then unpack with the limits a hostile package would
// otherwise walk through - no absolute paths, no "..", no links, a cap on the
// number of files and on the total size.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxFiles    = 20000
	maxTotal    = 512 << 20 // 512 MiB unpacked, per package
	maxFileSize = 128 << 20
)

// IntegrityHex turns the registry's "sha512-<base64>" into the hex digest the
// store is keyed by, and returns the raw digest for comparison.
func IntegrityHex(integrity string) (string, []byte, error) {
	if !strings.HasPrefix(integrity, "sha512-") {
		return "", nil, fmt.Errorf("unsupported integrity %q: only sha512 is accepted", integrity)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(integrity, "sha512-"))
	if err != nil {
		return "", nil, fmt.Errorf("bad integrity %q: %w", integrity, err)
	}
	if len(raw) != sha512.Size {
		return "", nil, fmt.Errorf("bad integrity %q: wrong digest length", integrity)
	}
	return hex.EncodeToString(raw), raw, nil
}

// CheckIntegrity compares the published checksum with the bytes, so a tampered
// tarball never reaches the disk.
func CheckIntegrity(data []byte, integrity string) error {
	_, want, err := IntegrityHex(integrity)
	if err != nil {
		return err
	}
	got := sha512.Sum512(data)
	if !bytes.Equal(got[:], want) {
		return fmt.Errorf("checksum mismatch: registry says sha512-%s, download is sha512-%s",
			base64.StdEncoding.EncodeToString(want), base64.StdEncoding.EncodeToString(got[:]))
	}
	return nil
}

// Extract unpacks a package tarball into dir. npm tarballs wrap everything in
// a top-level "package/" directory; that part is stripped.
// escapesPackage reports whether a tar entry name can leave the package
// directory. ".." only counts as a whole segment: foo..bar.js is a legal name,
// and the old substring check refused it.
func escapesPackage(name string) bool {
	if name == "" || strings.HasPrefix(name, "/") || filepath.IsAbs(name) ||
		strings.Contains(name, ":") || strings.Contains(name, "\x00") {
		return true
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func Extract(data []byte, dir string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("tarball is not gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)

	files := 0
	var total int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("reading tarball: %w", err)
		}
		name := strings.TrimPrefix(hdr.Name, "./")
		name = strings.TrimPrefix(name, "package/")
		if name == "" || name == "package" {
			continue
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("tarball entry %q is not a regular file: links are refused", hdr.Name)
		}
		// A tar path uses forward slashes, but archives built on Windows carry
		// backslashes; they are separators there, so they are normalized before
		// the check instead of being treated as part of a file name.
		name = strings.ReplaceAll(name, "\\", "/")
		if escapesPackage(name) {
			return fmt.Errorf("tarball entry %q escapes the package directory", hdr.Name)
		}
		if hdr.Size > maxFileSize {
			return fmt.Errorf("tarball entry %q is larger than %d bytes", hdr.Name, maxFileSize)
		}
		files++
		if files > maxFiles {
			return fmt.Errorf("tarball has more than %d files", maxFiles)
		}
		total += hdr.Size
		if total > maxTotal {
			return fmt.Errorf("tarball unpacks to more than %d bytes", maxTotal)
		}

		dest := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if hdr.Mode&0o111 != 0 {
			mode = 0o755
		}
		f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, io.LimitReader(tr, maxFileSize)); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	return nil
}
