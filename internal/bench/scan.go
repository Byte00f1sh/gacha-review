package bench

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"gacha-bench/internal/db"
)

type scanCounters struct {
	seen, added, updated int
	errMsg               string
}

func (a *App) ScanNow(ctx context.Context) {
	a.scanMu.Lock()
	defer a.scanMu.Unlock()
	if ctx.Err() != nil {
		return
	}
	a.runScan(ctx)
}

func (a *App) runScan(ctx context.Context) {
	a.mu.Lock()
	a.st.running = true
	a.st.seen, a.st.added, a.st.updated, a.st.missing = 0, 0, 0, 0
	a.st.err = ""
	a.mu.Unlock()

	c := &scanCounters{}
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("scan panic: %v", rec)
			c.errMsg = "扫描中断"
			a.finishScan(c, 0, 0)
		}
	}()

	sources, err := a.DB.ListSources()
	if err != nil {
		c.errMsg = "读取来源失败"
		a.finishScan(c, 0, 0)
		return
	}
	keys, err := a.projectKeys()
	if err != nil {
		c.errMsg = "读取项目失败"
		a.finishScan(c, 0, 0)
		return
	}
	for _, src := range sources {
		if ctx.Err() != nil {
			a.finishScan(c, 0, 0)
			return
		}
		a.scanSource(ctx, src, c, keys)
	}
	miss, back := 0, 0
	if ctx.Err() == nil {
		miss, back = a.reconcile(ctx)
	}
	a.finishScan(c, miss, back)
	log.Printf("scan done seen=%d added=%d updated=%d missing=%d", c.seen, c.added, c.updated, miss)
}

func (a *App) finishScan(c *scanCounters, miss, back int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.st.running = false
	a.st.last = nowMS()
	a.st.err = c.errMsg
	a.st.seen = c.seen
	a.st.added = c.added
	a.st.updated = c.updated
	a.st.missing = miss
	if c.added+c.updated+miss+back > 0 {
		a.st.gen++
	}
}

func (a *App) setProgress(c *scanCounters) {
	a.mu.Lock()
	a.st.seen = c.seen
	a.st.added = c.added
	a.st.updated = c.updated
	a.mu.Unlock()
}

func (a *App) scanSource(ctx context.Context, src db.Source, c *scanCounters, projectKeys []string) {
	info, err := os.Stat(src.Path)
	if err != nil || !info.IsDir() {
		c.errMsg = "无法读取来源：" + src.Path
		return
	}
	if srcKey, err := canon(src.Path); err == nil && keyHit(projectKeys, srcKey) {
		return
	}
	err = filepath.WalkDir(src.Path, func(path string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != src.Path && (strings.HasPrefix(d.Name(), ".") || skipDirName(d.Name()) || a.inData(path) || isProjectDir(path, projectKeys)) {
				return fs.SkipDir
			}
			return nil
		}
		a.consider(src, path, c)
		return nil
	})
	if err != nil && ctx.Err() == nil {
		c.errMsg = "扫描时有目录没有读完"
	}
}

func skipDirName(name string) bool {
	switch strings.ToLower(name) {
	case "node_modules", "$recycle.bin", "system volume information", "__macosx", ".git":
		return true
	default:
		return false
	}
}

func (a *App) consider(src db.Source, path string, c *scanCounters) {
	name := filepath.Base(path)
	if strings.HasPrefix(name, ".") || !IsImageExt(filepath.Ext(name)) {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return
	}
	abs = filepath.Clean(abs)
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return
	}
	if !StrictlyInside(src.Path, resolved) || a.inData(resolved) {
		return
	}
	fi, err := os.Stat(resolved)
	if err != nil || !fi.Mode().IsRegular() {
		return
	}
	c.seen++
	if c.seen%40 == 0 {
		a.setProgress(c)
	}
	mtime := fi.ModTime().UnixMilli()
	fp, err := fileFingerprint(resolved)
	if err != nil {
		log.Printf("fingerprint %s: %v", abs, err)
		fp = ""
	}
	if _, lost, ok, err := a.DB.FindAlias(abs); err != nil {
		log.Printf("alias lookup %s: %v", abs, err)
		return
	} else if ok {
		if lost {
			if err := a.DB.MarkAliasPath(abs, false); err != nil {
				log.Printf("alias present %s: %v", abs, err)
				return
			}
			c.updated++
		}
		return
	}
	head, ok, err := a.DB.FindByPath(abs)
	if err != nil {
		log.Printf("index lookup %s: %v", abs, err)
		return
	}
	if ok && head.SourceID != src.ID {
		return
	}
	w, h := DecodeSize(resolved)
	prompt := ExtractPrompt(resolved)
	ext := strings.ToLower(filepath.Ext(name))
	if !ok {
		if handled, err := a.reclaimOrFold(src, abs, name, ext, fi.Size(), mtime, w, h, prompt, fp, c); err != nil {
			log.Printf("reclaim %s: %v", abs, err)
			return
		} else if handled {
			return
		}
		id, err := a.DB.InsertImage(db.NewImage{
			SourceID: src.ID,
			Path:     abs,
			Filename: name,
			Ext:      ext,
			Size:     fi.Size(),
			Mtime:    mtime,
			Width:    w,
			Height:   h,
			Prompt:   prompt,
		})
		if err != nil {
			log.Printf("index insert %s: %v", abs, err)
			return
		}
		if fp != "" {
			_ = a.DB.SetFingerprint(id, fp)
		}
		c.added++
		a.enqueueThumb(id)
		return
	}
	if head.Size == fi.Size() && head.Mtime == mtime {
		if fp != "" {
			_ = a.DB.SetFingerprint(head.ID, fp)
		}
		if head.Missing {
			if err := a.DB.MarkPresent(head.ID); err != nil {
				log.Printf("mark present %s: %v", abs, err)
				return
			}
			c.updated++
		}
		return
	}
	if err := a.DB.UpdateImageFile(head.ID, fi.Size(), mtime, w, h, prompt); err != nil {
		log.Printf("index update %s: %v", abs, err)
		return
	}
	if fp != "" {
		_ = a.DB.SetFingerprint(head.ID, fp)
	}
	c.updated++
	a.enqueueThumb(head.ID)
}

func (a *App) reclaimOrFold(src db.Source, abs, name, ext string, size, mtime int64, w, h int, prompt, fp string, c *scanCounters) (bool, error) {
	if fp == "" {
		return false, nil
	}
	live, ok, err := a.DB.FindLiveByFingerprint(fp)
	if err != nil {
		return false, err
	}
	if ok && live.Path != abs {
		if err := a.DB.AddAlias(live.ID, abs); err != nil {
			return false, err
		}
		c.updated++
		return true, nil
	}
	lost, ok, err := a.DB.FindLostByFingerprint(fp)
	if err != nil || !ok || lost.Path == abs {
		return false, err
	}
	prev, err := a.DB.GetImage(lost.ID)
	if err != nil {
		return false, err
	}
	rev := randomRev()
	if err := a.DB.ReclaimImage(lost.ID, src.ID, db.NewImage{
		Path: abs, Filename: name, Ext: ext, Size: size, Mtime: mtime, Width: w, Height: h, Prompt: prompt,
	}, fp, rev); err != nil {
		return false, err
	}
	a.forgetThumb(lost.ID, prev.Rev)
	c.updated++
	a.enqueueThumb(lost.ID)
	return true, nil
}

func isProjectDir(path string, keys []string) bool {
	key, err := canon(path)
	if err != nil {
		return false
	}
	return keyHit(keys, key)
}

func keyHit(keys []string, key string) bool {
	for _, k := range keys {
		if k == key {
			return true
		}
	}
	return false
}

func (a *App) reconcile(ctx context.Context) (int, int) {
	rows, err := a.DB.ListPaths()
	if err != nil {
		log.Printf("reconcile: %v", err)
		return 0, 0
	}
	var miss, back []int64
	for _, r := range rows {
		if ctx.Err() != nil {
			return 0, 0
		}
		_, err := os.Stat(r.Path)
		switch {
		case err == nil && r.Missing:
			back = append(back, r.ID)
		case err != nil && errors.Is(err, os.ErrNotExist) && !r.Missing:
			miss = append(miss, r.ID)
		}
	}
	missN, err := a.DB.SetMissing(miss, true)
	if err != nil {
		log.Printf("mark missing: %v", err)
	}
	backN, err := a.DB.SetMissing(back, false)
	if err != nil {
		log.Printf("mark present: %v", err)
	}
	a.reconcileAliases(ctx)
	return missN, backN
}

func (a *App) reconcileAliases(ctx context.Context) {
	rows, err := a.DB.ListAliasPaths()
	if err != nil {
		log.Printf("alias reconcile: %v", err)
		return
	}
	var miss, back []int64
	for _, r := range rows {
		if ctx.Err() != nil {
			return
		}
		_, err := os.Stat(r.Path)
		switch {
		case err == nil && r.Missing:
			back = append(back, r.ID)
		case err != nil && errors.Is(err, os.ErrNotExist) && !r.Missing:
			miss = append(miss, r.ID)
		}
	}
	_ = a.DB.SetAliasLost(miss, true)
	_ = a.DB.SetAliasLost(back, false)
}
