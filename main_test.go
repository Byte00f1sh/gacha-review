package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPickDataDir(t *testing.T) {
	if got := pickDataDir("/flag", "/next", "/old"); got != "/flag" {
		t.Fatalf("flag %s", got)
	}
	if got := pickDataDir("", "/next", "/old"); got != "/next" {
		t.Fatalf("next env %s", got)
	}
	if got := pickDataDir("", "", "/old"); got != "/old" {
		t.Fatalf("old env %s", got)
	}
}

func TestDefaultDataDirKeepsOldIndex(t *testing.T) {
	base := t.TempDir()
	old := filepath.Join(base, "gacha-bench")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "gacha.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := defaultDataDir(base); got != old {
		t.Fatalf("got %s want old %s", got, old)
	}
	next := filepath.Join(base, "nextone")
	if err := os.MkdirAll(next, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(next, "nextone.db"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := defaultDataDir(base); got != next {
		t.Fatalf("got %s want next %s", got, next)
	}
}
