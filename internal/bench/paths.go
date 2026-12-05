package bench

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func norm(p string) string {
	p = filepath.Clean(p)
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func canon(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return norm(resolved), nil
}

func relate(root, target string) (equal, inside bool) {
	root = norm(root)
	target = norm(target)
	if root == target {
		return true, false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false, false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false, false
	}
	return false, true
}

func strictInside(root, target string) bool {
	_, inside := relate(root, target)
	return inside
}

func equalOrInside(root, target string) bool {
	eq, inside := relate(root, target)
	return eq || inside
}

// StrictlyInside reports whether target is a file or folder nested in root.
// Both paths are resolved, so a symlink that leaves root is outside.
func StrictlyInside(root, target string) bool {
	r, err := canon(root)
	if err != nil {
		return false
	}
	t, err := canon(target)
	if err != nil {
		return false
	}
	return strictInside(r, t)
}
