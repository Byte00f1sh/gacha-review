package bench

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStrictlyInside(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sub, "a.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !StrictlyInside(root, file) {
		t.Fatal("child should be inside")
	}
	if StrictlyInside(root, root) {
		t.Fatal("root is not strictly inside itself")
	}
	other := t.TempDir()
	if StrictlyInside(root, other) {
		t.Fatal("sibling temp dir")
	}
	evil := root + "-evil"
	if err := os.Mkdir(evil, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(evil) })
	evilFile := filepath.Join(evil, "a.txt")
	if err := os.WriteFile(evilFile, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if StrictlyInside(root, evilFile) {
		t.Fatal("prefix lookalike should be outside")
	}
	outFile := filepath.Join(other, "secret.txt")
	if err := os.WriteFile(outFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(outFile, link); err != nil {
		t.Fatal(err)
	}
	if StrictlyInside(root, link) {
		t.Fatal("symlink should not count as inside")
	}
}
