//go:build !windows

package bench

func platformRoots() []DirItem {
	return []DirItem{{Name: "/", Path: "/"}}
}
