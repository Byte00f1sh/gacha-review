package bench

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

type DirItem struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type BrowseResult struct {
	Path      string    `json:"path"`
	Parent    string    `json:"parent"`
	Dirs      []DirItem `json:"dirs"`
	Roots     []DirItem `json:"roots"`
	Truncated bool      `json:"truncated"`
	Notice    string    `json:"notice,omitempty"`
}

func Browse(path string) (BrowseResult, error) {
	path = strings.TrimSpace(path)
	return browseAt(path, path == "")
}

func browseAt(path string, implicit bool) (BrowseResult, error) {
	if path == "" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			path = home
		} else {
			path = string(os.PathSeparator)
		}
	}
	res, err := readDir(path)
	if err == nil {
		return res, nil
	}
	if !implicit {
		return BrowseResult{}, explainPath(path, err)
	}
	log.Printf("browse %s: %v", path, err)
	for _, root := range listRoots() {
		if norm(filepath.Clean(root.Path)) == norm(filepath.Clean(path)) {
			continue
		}
		if alt, err2 := readDir(root.Path); err2 == nil {
			return alt, nil
		}
	}
	return BrowseResult{Roots: listRoots(), Notice: pathMessage(path, err)}, nil
}

func readDir(path string) (BrowseResult, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return BrowseResult{}, err
	}
	abs = filepath.Clean(abs)
	fi, err := os.Stat(abs)
	if err != nil {
		return BrowseResult{}, err
	}
	if !fi.IsDir() {
		return BrowseResult{}, errNotDir
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return BrowseResult{}, err
	}
	dirs := []DirItem{}
	truncated := false
	for _, e := range entries {
		name := e.Name()
		full := filepath.Join(abs, name)
		isDir := e.IsDir()
		if !isDir && e.Type()&os.ModeSymlink != 0 {
			st, err := os.Stat(full)
			isDir = err == nil && st.IsDir()
		}
		if !isDir {
			continue
		}
		if len(dirs) >= 400 {
			truncated = true
			break
		}
		dirs = append(dirs, DirItem{Name: name, Path: full})
	}
	sort.Slice(dirs, func(i, j int) bool {
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})
	parent := ""
	if !isVolumeRoot(abs) {
		parent = filepath.Dir(abs)
	}
	return BrowseResult{Path: abs, Parent: parent, Dirs: dirs, Roots: listRoots(), Truncated: truncated}, nil
}

func listRoots() []DirItem {
	var out []DirItem
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		out = append(out, DirItem{Name: "主目录", Path: h})
	}
	out = append(out, platformRoots()...)
	return out
}

func isVolumeRoot(p string) bool {
	p = filepath.Clean(p)
	if p == string(os.PathSeparator) {
		return true
	}
	if runtime.GOOS == "windows" && len(p) == 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	return false
}
