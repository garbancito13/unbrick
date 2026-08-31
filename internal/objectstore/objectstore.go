// Package objectstore is a small content-addressed blob store used to keep
// the actual bytes of tracked config files, keyed by their sha256 hash.
// Manifests only ever store the hash; the object store is what makes
// `restore` and per-file `diff` possible instead of just hash comparison.
//
// Blobs are gzip-compressed and deduplicated across every snapshot: a file
// that doesn't change between snapshots costs disk space exactly once.
//
// Note: snapshot pruning does not currently garbage-collect objects that no
// remaining snapshot references — deleted snapshots' unique blobs are left
// behind. For the config trees this tool targets that's a modest amount of
// disk, and erring toward "never lose data on a prune" is the safer
// default; a `gc` subcommand to reclaim it is a natural future addition.
package objectstore

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/garbancito13/unbrick/internal/config"
)

// dir returns ~/.unbrick/objects, creating it if necessary.
func dir() (string, error) {
	base, err := config.Dir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(base, "objects")
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", d, err)
	}
	return d, nil
}

// objectPath returns the on-disk path for a given hash, sharded by its
// first two hex chars to keep any one directory from getting huge.
func objectPath(hash string) (string, error) {
	if len(hash) < 2 {
		return "", fmt.Errorf("invalid hash %q", hash)
	}
	base, err := dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, hash[:2], hash), nil
}

// Has reports whether content for hash is already stored.
func Has(hash string) bool {
	p, err := objectPath(hash)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// WriteFile streams srcPath's content into the object store, gzip
// compressed, and returns its sha256 hash. If content with that hash is
// already stored, it's a fast no-op (after still computing the hash by
// reading the file once). Safe to call from multiple goroutines
// concurrently.
func WriteFile(srcPath string) (hash string, err error) {
	src, err := os.Open(srcPath)
	if err != nil {
		return "", err
	}
	defer src.Close()

	base, err := dir()
	if err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(base, "obj-*.tmp")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath) // no-op once successfully renamed

	gz := gzip.NewWriter(tmp)
	h := sha256.New()
	mw := io.MultiWriter(gz, h)

	if _, err := io.Copy(mw, src); err != nil {
		gz.Close()
		tmp.Close()
		return "", err
	}
	if err := gz.Close(); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	hash = hex.EncodeToString(h.Sum(nil))
	finalPath, err := objectPath(hash)
	if err != nil {
		return "", err
	}

	if _, err := os.Stat(finalPath); err == nil {
		// Already stored (same content, likely from another file or an
		// earlier snapshot) — nothing more to do.
		return hash, nil
	}

	if err := os.MkdirAll(filepath.Dir(finalPath), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return "", err
	}
	return hash, nil
}

// Open returns a reader over the original (decompressed) content stored
// under hash.
func Open(hash string) (io.ReadCloser, error) {
	p, err := objectPath(hash)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &gzipReadCloser{gz: gz, f: f}, nil
}

type gzipReadCloser struct {
	gz *gzip.Reader
	f  *os.File
}

func (g *gzipReadCloser) Read(p []byte) (int, error) { return g.gz.Read(p) }
func (g *gzipReadCloser) Close() error {
	gzErr := g.gz.Close()
	fErr := g.f.Close()
	if gzErr != nil {
		return gzErr
	}
	return fErr
}

// ReadAll is a convenience wrapper reading and decompressing the full
// content stored under hash.
func ReadAll(hash string) ([]byte, error) {
	r, err := Open(hash)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}
