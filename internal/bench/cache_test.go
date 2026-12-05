package bench

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCacheStaysInsideDataDir(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "data")
	c, err := NewCache(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write("thumbs/1.jpg", []byte("jpeg")); err != nil {
		t.Fatal(err)
	}
	b, err := c.Read("thumbs/1.jpg")
	if err != nil || string(b) != "jpeg" {
		t.Fatalf("read %q %v", b, err)
	}
	if err := c.Write("../escaped.txt", []byte("no")); err == nil {
		t.Fatal("escaped relative write")
	}
	if _, err := os.Stat(filepath.Join(root, "escaped.txt")); !os.IsNotExist(err) {
		t.Fatal("file appeared outside data dir")
	}

	outside := filepath.Join(root, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(data, "share-thumbs")
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := c.Write("share-thumbs/1.jpg", []byte("no")); err == nil {
		t.Fatal("wrote through symlink")
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("outside dir has %d entries", len(entries))
	}
}
