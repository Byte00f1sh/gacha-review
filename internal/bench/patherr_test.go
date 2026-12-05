package bench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathErrorKinds(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	_, err := cleanExistingDir(missing)
	if err == nil || !strings.Contains(err.Error(), "找不到这个文件夹") {
		t.Fatalf("missing: %v", err)
	}

	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = cleanExistingDir(file)
	if err == nil || !strings.Contains(err.Error(), "不是文件夹") {
		t.Fatalf("file: %v", err)
	}

	dir := t.TempDir()
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink("loop", loop); err != nil {
		t.Skip("symlink: " + err.Error())
	}
	_, err = cleanExistingDir(loop)
	if err == nil || !strings.Contains(err.Error(), "快捷方式无法解析") {
		t.Fatalf("symlink loop: %v", err)
	}
}

func TestBrowseFallsBackWhenStartIsUnreadable(t *testing.T) {
	res, err := browseAt(filepath.Join(t.TempDir(), "missing-home"), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Roots) == 0 {
		t.Fatal("expected volume roots when the start path cannot be opened")
	}
	if res.Path != "" {
		fi, err := os.Stat(res.Path)
		if err != nil || !fi.IsDir() {
			t.Fatalf("fallback path %s: %v", res.Path, err)
		}
	}
}
