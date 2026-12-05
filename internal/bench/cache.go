package bench

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Cache writes only inside the app data directory.
// The one other writer is export.go: it creates an empty project folder and
// copies files there when the user exports. It does not move or rewrite originals.
type Cache struct {
	root         string
	rootResolved string
}

func NewCache(dir string) (*Cache, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	abs = filepath.Clean(abs)
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(abs, "thumbs"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(abs, "share-thumbs"), 0o755); err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	return &Cache{root: abs, rootResolved: norm(resolved)}, nil
}

func (c *Cache) Dir() string  { return c.root }
func (c *Cache) Root() string { return c.rootResolved }

func cleanRel(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", errors.New("invalid cache key")
	}
	rel = filepath.Clean(rel)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", errors.New("invalid cache key")
	}
	return rel, nil
}

func (c *Cache) writable(rel string) (string, error) {
	rel, err := cleanRel(rel)
	if err != nil {
		return "", err
	}
	full := filepath.Join(c.root, rel)
	parent, err := filepath.EvalSymlinks(filepath.Dir(full))
	if err != nil {
		return "", err
	}
	resolved := filepath.Join(parent, filepath.Base(full))
	if !strictInside(c.rootResolved, norm(resolved)) {
		return "", fmt.Errorf("refusing to write outside the data directory")
	}
	return resolved, nil
}

func (c *Cache) existing(rel string) (string, error) {
	rel, err := cleanRel(rel)
	if err != nil {
		return "", err
	}
	full := filepath.Join(c.root, rel)
	resolved, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	if !strictInside(c.rootResolved, norm(resolved)) {
		return "", fmt.Errorf("refusing to read outside the data directory")
	}
	return resolved, nil
}

func (c *Cache) Write(rel string, data []byte) error {
	final, err := c.writable(rel)
	if err != nil {
		return err
	}
	tmp, err := c.writable(rel + ".tmp")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if fi, err := os.Lstat(final); err == nil {
		if !fi.Mode().IsRegular() {
			_ = os.Remove(tmp)
			return errors.New("refusing to replace a non-file in the data directory")
		}
		if err := os.Remove(final); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (c *Cache) Remove(rel string) error {
	p, err := c.writable(rel)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return errors.New("refusing to delete a non-file in the data directory")
	}
	return os.Remove(p)
}

func (c *Cache) Open(rel string) (*os.File, error) {
	p, err := c.existing(rel)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

func (c *Cache) Stat(rel string) (os.FileInfo, error) {
	p, err := c.existing(rel)
	if err != nil {
		return nil, err
	}
	return os.Stat(p)
}

func (c *Cache) Read(rel string) ([]byte, error) {
	f, err := c.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, 20<<20))
}
