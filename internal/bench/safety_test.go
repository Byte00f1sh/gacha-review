package bench

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNoUserFileMutations(t *testing.T) {
	root := moduleRoot(t)
	mutating := map[string]bool{
		"Remove": true, "RemoveAll": true, "Rename": true, "Create": true,
		"WriteFile": true, "OpenFile": true, "Truncate": true, "Mkdir": true,
		"MkdirAll": true, "MkdirTemp": true, "CreateTemp": true, "Chmod": true,
		"Chtimes": true, "Chown": true, "Lchown": true, "Link": true, "Symlink": true,
	}
	var bad []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		slash := filepath.ToSlash(path)
		if strings.Contains(slash, "/vendor/") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if id.Name == "ioutil" {
				bad = append(bad, slash+" ioutil")
			}
			// cache.go writes the app data directory. export.go creates a project
			// folder and copies into it on explicit export; it must not gain
			// RemoveAll or Rename, which could move or wipe a source tree.
			if id.Name == "os" && mutating[sel.Sel.Name] {
				switch {
				case strings.HasSuffix(slash, "internal/bench/cache.go"):
				case strings.HasSuffix(slash, "internal/bench/export.go") && exportWriteOK(sel.Sel.Name):
				default:
					bad = append(bad, slash+": os."+sel.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(bad) > 0 {
		t.Fatalf("file mutations must stay inside cache.go:\n%s", strings.Join(bad, "\n"))
	}
}

func exportWriteOK(name string) bool {
	switch name {
	case "Mkdir", "OpenFile", "Remove":
		return true
	default:
		return false
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
