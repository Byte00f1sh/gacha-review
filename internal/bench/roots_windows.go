//go:build windows

package bench

import "os"

func platformRoots() []DirItem {
	var out []DirItem
	for c := 'A'; c <= 'Z'; c++ {
		p := string(c) + `:\`
		if _, err := os.Stat(p); err == nil {
			out = append(out, DirItem{Name: p, Path: p})
		}
	}
	return out
}
