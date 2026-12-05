package bench

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gacha-bench/internal/db"
	"golang.org/x/sync/singleflight"
)

const Version = "0.2.0"

var (
	ErrMissing = errors.New("missing file")
	ErrOutside = errors.New("outside source")
)

type Summary struct {
	Version           string         `json:"version"`
	Counts            map[string]int `json:"counts"`
	ProjectCounts     map[string]int `json:"project_counts"`
	Missing           int            `json:"missing"`
	Shares            int            `json:"shares"`
	Sources           int            `json:"sources"`
	Projects          int            `json:"projects"`
	UnassignedSources int            `json:"unassigned_sources"`
	ActiveProject     *db.Project    `json:"active_project"`
	Scanning          bool           `json:"scanning"`
	IndexGen          int64          `json:"index_gen"`
	ScanError         string         `json:"scan_error"`
	ScanSeen          int            `json:"scan_seen"`
	LastScanAt        int64          `json:"last_scan_at"`
}

type scanState struct {
	running              bool
	seen, added, updated int
	missing              int
	err                  string
	gen                  int64
	last                 int64
}

type App struct {
	DB         *db.DB
	DataDir    string
	cache      *Cache
	httpClient *http.Client
	s3Client   *http.Client
	mu         sync.Mutex
	scanMu     sync.Mutex
	st         scanState
	kick       chan struct{}
	jobs       chan int64
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	sf         singleflight.Group
}

func Open(dataDir string) (*App, error) {
	c, err := NewCache(dataDir)
	if err != nil {
		return nil, err
	}
	d, err := db.Open(indexPath(c.Dir()))
	if err != nil {
		return nil, err
	}
	s3Client := &http.Client{
		Timeout: 180 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	app := &App{
		DB:         d,
		DataDir:    c.Dir(),
		cache:      c,
		httpClient: &http.Client{Timeout: 180 * time.Second},
		s3Client:   s3Client,
		kick:       make(chan struct{}, 1),
		jobs:       make(chan int64, 128),
	}
	if _, err := app.RepairOverlaps(); err != nil {
		_ = d.Close()
		return nil, err
	}
	return app, nil
}

func indexPath(dir string) string {
	next := filepath.Join(dir, "nextone.db")
	old := filepath.Join(dir, "gacha.db")
	if st, err := os.Stat(old); err == nil && !st.IsDir() {
		if _, err := os.Stat(next); os.IsNotExist(err) {
			return old
		}
	}
	return next
}

func (a *App) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		a.loop(ctx)
	}()
	for i := 0; i < 2; i++ {
		a.wg.Add(1)
		go func() {
			defer a.wg.Done()
			a.worker(ctx)
		}()
	}
}

func (a *App) Close() error {
	if a.cancel != nil {
		a.cancel()
	}
	a.wg.Wait()
	return a.DB.Close()
}

func (a *App) loop(ctx context.Context) {
	a.ScanNow(ctx)
	timer := time.NewTimer(45 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.kick:
			drainTimer(timer)
			timer.Reset(45 * time.Second)
			a.ScanNow(ctx)
		case <-timer.C:
			timer.Reset(45 * time.Second)
			a.ScanNow(ctx)
		}
	}
}

func drainTimer(t *time.Timer) {
	if !t.Stop() {
		select {
		case <-t.C:
		default:
		}
	}
}

func (a *App) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-a.jobs:
			if _, err := a.EnsureThumb(id); err != nil && !errors.Is(err, errSkipThumb) && !errors.Is(err, ErrMissing) {
				log.Printf("thumb %d: %v", id, err)
			}
		}
	}
}

func (a *App) KickScan() {
	select {
	case a.kick <- struct{}{}:
	default:
	}
}

func (a *App) noteChange() {
	a.mu.Lock()
	a.st.gen++
	a.mu.Unlock()
}

func (a *App) Summary() (Summary, error) {
	active, err := a.ActiveProject()
	if err != nil {
		return Summary{}, err
	}
	var activePtr *db.Project
	if active.ID != 0 {
		cp := active
		activePtr = &cp
	}
	counts, missing, err := a.DB.Counts(0)
	if err != nil {
		return Summary{}, err
	}
	projectCounts, err := a.DB.MemberCounts(active.ID)
	if err != nil {
		return Summary{}, err
	}
	shares, err := a.DB.CountShares()
	if err != nil {
		return Summary{}, err
	}
	sources, err := a.DB.ListSources()
	if err != nil {
		return Summary{}, err
	}
	projects, err := a.DB.ListProjects()
	if err != nil {
		return Summary{}, err
	}
	sourceCount := 0
	unassigned := 0
	for _, s := range sources {
		if s.ProjectID == 0 {
			unassigned++
			continue
		}
		if active.ID != 0 && s.ProjectID == active.ID {
			sourceCount++
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return Summary{
		Version:           Version,
		Counts:            counts,
		ProjectCounts:     projectCounts,
		Missing:           missing,
		Shares:            shares,
		Sources:           sourceCount,
		Projects:          len(projects),
		UnassignedSources: unassigned,
		ActiveProject:     activePtr,
		Scanning:          a.st.running,
		IndexGen:          a.st.gen,
		ScanError:         a.st.err,
		ScanSeen:          a.st.seen,
		LastScanAt:        a.st.last,
	}, nil
}

func (a *App) AddSource(p string, projectID int64) (db.Source, error) {
	if projectID == 0 {
		active, err := a.ActiveProject()
		if err != nil {
			return db.Source{}, err
		}
		projectID = active.ID
	}
	if projectID == 0 {
		return db.Source{}, ue(400, "先新建或添加一个项目，再把来源文件夹放进项目。")
	}
	if _, err := a.DB.GetProject(projectID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return db.Source{}, ue(400, "项目不存在")
		}
		return db.Source{}, err
	}
	abs, err := cleanExistingDir(p)
	if err != nil {
		return db.Source{}, err
	}
	if err := a.assertSourceAllowed(abs); err != nil {
		return db.Source{}, err
	}
	absCanon, err := canon(abs)
	if err != nil {
		return db.Source{}, explainPath(abs, err)
	}
	sources, err := a.DB.ListSources()
	if err != nil {
		return db.Source{}, err
	}
	if err := rejectSourceOverlap(abs, absCanon, sources); err != nil {
		return db.Source{}, err
	}
	src, err := a.DB.AddSource(abs, projectID)
	if db.IsUnique(err) {
		return db.Source{}, ue(409, "这个文件夹已经添加过。")
	}
	if err != nil {
		return db.Source{}, err
	}
	a.KickScan()
	return src, nil
}

func (a *App) RemoveSource(id int64) error {
	sources, err := a.DB.ListSources()
	if err != nil {
		return err
	}
	keys, err := a.DB.ImageKeys(id, 0)
	if err != nil {
		return err
	}
	var gone []db.ImageKey
	for _, k := range keys {
		next, ok := deepestSource(k.Path, sources, id)
		if !ok {
			gone = append(gone, k)
			continue
		}
		if err := a.DB.ReassignImage(k.ID, next.ID, next.ProjectID); err != nil {
			return err
		}
	}
	if _, err := a.DB.DeleteSource(id); err != nil {
		return err
	}
	for _, k := range gone {
		a.forgetThumb(k.ID, k.Rev)
	}
	a.noteChange()
	return nil
}

func (a *App) ClearMissing(projectID int64) (int, error) {
	// 失联只标记，不删索引、分类、项目关系或分享。
	_ = projectID
	return 0, nil
}

func (a *App) ListImages(q db.ListQuery) ([]db.Image, int, error) {
	if q.Status != "" && !db.ValidStatus(q.Status) {
		return nil, 0, ue(400, "不认识的分类")
	}
	if q.MemberStatus != "" && !db.ValidMemberStatus(q.MemberStatus) {
		return nil, 0, ue(400, "不认识的分类")
	}
	if len([]rune(q.Q)) > 200 {
		q.Q = string([]rune(q.Q)[:200])
	}
	return a.DB.ListImages(q)
}

func (a *App) Classify(ids []int64, status string, projectID int64) (int, error) {
	if projectID > 0 {
		if !db.ValidMemberStatus(status) {
			return 0, ue(400, "不认识的分类")
		}
		if len(ids) == 0 {
			return 0, ue(400, "没有选中图片")
		}
		if len(ids) > 500 {
			return 0, ue(400, "一次最多处理 500 张")
		}
		for _, id := range ids {
			im, err := a.DB.GetImage(id)
			if err != nil {
				return 0, err
			}
			if im.Status == db.StatusRejected {
				return 0, ue(400, "废片已经全局排除，不能再标成这个项目的入选或落选。")
			}
		}
		n, err := a.DB.SetMemberStatus(projectID, ids, status)
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, db.ErrNotFound
		}
		return n, nil
	}
	return a.SetStatus(ids, status)
}

func (a *App) AddToProject(projectID int64, ids []int64) (int, error) {
	if _, err := a.DB.GetProject(projectID); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, ue(400, "没有选中图片")
	}
	if len(ids) > 500 {
		return 0, ue(400, "一次最多加入 500 张")
	}
	var keep []int64
	seen := map[int64]struct{}{}
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		im, err := a.DB.GetImage(id)
		if err != nil {
			return 0, err
		}
		if im.Status == db.StatusRejected {
			continue
		}
		keep = append(keep, id)
	}
	if len(keep) == 0 {
		return 0, ue(400, "没有可以加入的图。废片不会进入项目。")
	}
	return a.DB.AddMembers(projectID, keep)
}

func (a *App) SetNote(id int64, note string) error {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 4000 {
		return ue(400, "备注太长")
	}
	return a.DB.SetNote(id, note)
}

func (a *App) SetStatus(ids []int64, status string) (int, error) {
	if !db.ValidStatus(status) {
		return 0, ue(400, "不认识的分类")
	}
	if len(ids) == 0 {
		return 0, ue(400, "没有选中图片")
	}
	if len(ids) > 500 {
		return 0, ue(400, "一次最多处理 500 张")
	}
	n, err := a.DB.SetStatus(ids, status)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, db.ErrNotFound
	}
	return n, nil
}

func (a *App) Share(ctx context.Context, id int64) (db.Share, error) {
	img, err := a.DB.GetImage(id)
	if err != nil {
		return db.Share{}, err
	}
	resolved, err := a.resolvePath(img)
	if errors.Is(err, ErrMissing) {
		return db.Share{}, ue(400, "原文件已经不在该路径，没法上传。")
	}
	if errors.Is(err, ErrOutside) {
		return db.Share{}, ue(400, "路径不在来源里，已拒绝读取。")
	}
	if err != nil {
		return db.Share{}, err
	}
	cfg, err := a.hostConfig()
	if err != nil {
		return db.Share{}, err
	}
	if err := cfg.ready(); err != nil {
		return db.Share{}, err
	}
	url, err := uploadFile(ctx, a.httpClient, a.s3Client, cfg, resolved, img.Filename)
	if err != nil {
		var ueErr *UserError
		if errors.As(err, &ueErr) {
			return db.Share{}, err
		}
		return db.Share{}, ue(502, err.Error())
	}
	sh, err := a.DB.AddShare(db.Share{
		ImageID:      img.ID,
		URL:          url,
		Filename:     img.Filename,
		OriginalPath: img.Path,
		Width:        img.Width,
		Height:       img.Height,
		HostName:     cfg.displayName(),
		CreatedAt:    nowMS(),
	})
	if err != nil {
		return db.Share{}, ue(500, "图片已经传到图床，但本地记录失败。链接："+url)
	}
	if rel, err := a.EnsureThumb(img.ID); err == nil {
		if b, err := a.cache.Read(rel); err == nil {
			_ = a.cache.Write(shareThumbRel(sh.ID, sh.Rev), b)
		}
	}
	return sh, nil
}

func (a *App) ShareThumb(id int64) (string, string, error) {
	sh, err := a.DB.GetShare(id)
	if err != nil {
		return "", "", err
	}
	return shareThumbRel(sh.ID, sh.Rev), sh.Rev, nil
}

func (a *App) LANToken() (string, error) {
	v, ok, err := a.DB.GetSetting("lan_token")
	if err != nil {
		return "", err
	}
	if ok && len(v) >= 32 {
		return v, nil
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(buf)
	if err := a.DB.SetSetting("lan_token", tok); err != nil {
		return "", err
	}
	return tok, nil
}

func (a *App) DeleteShare(id int64) error {
	sh, err := a.DB.GetShare(id)
	if err != nil {
		return err
	}
	if err := a.DB.DeleteShare(id); err != nil {
		return err
	}
	_ = a.cache.Remove(shareThumbRel(sh.ID, sh.Rev))
	_ = a.cache.Remove(shareThumbRel(sh.ID, ""))
	return nil
}

func (a *App) OpenOriginal(id int64) (*os.File, os.FileInfo, error) {
	img, err := a.DB.GetImage(id)
	if err != nil {
		return nil, nil, err
	}
	resolved, err := a.resolvePath(img)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(resolved)
	if err != nil {
		return nil, nil, ErrMissing
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

func (a *App) OpenCache(rel string) (*os.File, os.FileInfo, error) {
	f, err := a.cache.Open(rel)
	if err != nil {
		return nil, nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, fi, nil
}

func (a *App) resolvePath(img db.Image) (string, error) {
	if img.Missing {
		return "", ErrMissing
	}
	src, err := a.DB.GetSource(img.SourceID)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(img.Path)
	if err != nil {
		return "", ErrMissing
	}
	if !StrictlyInside(src.Path, resolved) || a.inData(resolved) {
		return "", ErrOutside
	}
	fi, err := os.Stat(resolved)
	if err != nil || !fi.Mode().IsRegular() {
		return "", ErrMissing
	}
	return resolved, nil
}

func (a *App) inData(p string) bool {
	c, err := canon(p)
	if err != nil {
		return false
	}
	return equalOrInside(a.cache.Root(), c)
}

func cleanExistingDir(p string) (string, error) {
	p = strings.TrimSpace(p)
	if len(p) >= 2 {
		if (p[0] == '"' && p[len(p)-1] == '"') || (p[0] == '\'' && p[len(p)-1] == '\'') {
			p = strings.TrimSpace(p[1 : len(p)-1])
		}
	}
	if p == "" {
		return "", ue(400, "路径是空的")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", ue(400, "路径无法识别")
	}
	abs = filepath.Clean(abs)
	fi, err := os.Stat(abs)
	if err != nil {
		return "", explainPath(abs, err)
	}
	if !fi.IsDir() {
		return "", ue(400, "这不是文件夹")
	}
	return abs, nil
}

func nowMS() int64 { return time.Now().UnixMilli() }
