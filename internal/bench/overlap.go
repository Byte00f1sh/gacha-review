package bench

import (
	"log"
	"path/filepath"

	"gacha-bench/internal/db"
)

func (a *App) RepairOverlaps() (int, error) {
	sources, err := a.DB.ListSources()
	if err != nil {
		return 0, err
	}
	keys, err := a.DB.ImageKeys(0, 0)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, k := range keys {
		next, ok := deepestSource(k.Path, sources, 0)
		if !ok || next.ID == k.SourceID {
			continue
		}
		if err := a.DB.ReassignImage(k.ID, next.ID, next.ProjectID); err != nil {
			return n, err
		}
		n++
	}
	if n > 0 {
		log.Printf("reassigned %d images that overlapped more than one source", n)
		a.noteChange()
	}
	return n, nil
}

func deepestSource(path string, sources []db.Source, skip int64) (db.Source, bool) {
	target := norm(filepath.Clean(path))
	var best db.Source
	bestLen := -1
	found := false
	for _, s := range sources {
		if s.ID == 0 || s.ID == skip {
			continue
		}
		root := norm(filepath.Clean(s.Path))
		if !strictInside(root, target) {
			continue
		}
		if len(root) > bestLen {
			best = s
			bestLen = len(root)
			found = true
		}
	}
	return best, found
}

func rejectSourceOverlap(abs, resolved string, sources []db.Source) error {
	for _, s := range sources {
		rel := sourceRelation(abs, s.Path)
		if rel == "" && resolved != "" {
			if sc, err := canon(s.Path); err == nil {
				rel = sourceRelation(resolved, sc)
			}
		}
		switch rel {
		case "same":
			return ue(409, "这个文件夹已经添加过。")
		case "inside":
			return ue(409, "这个文件夹在已有来源里面（"+s.Path+"）。同一张图只能归一个来源。")
		case "contains":
			return ue(409, "这个文件夹包住了已有来源（"+s.Path+"）。同一张图只能归一个来源，请先移除被包住的来源。")
		}
	}
	return nil
}

func sourceRelation(a, b string) string {
	a = norm(filepath.Clean(a))
	b = norm(filepath.Clean(b))
	if a == "" || b == "" {
		return ""
	}
	if a == b {
		return "same"
	}
	if strictInside(b, a) {
		return "inside"
	}
	if strictInside(a, b) {
		return "contains"
	}
	return ""
}
