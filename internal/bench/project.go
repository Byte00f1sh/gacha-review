package bench

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"gacha-bench/internal/db"
)

const activeProjectKey = "active_project_id"

func (a *App) Projects() ([]db.Project, error) {
	list, err := a.DB.ListProjects()
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].DirMissing = dirMissing(list[i].Dir)
	}
	return list, nil
}

func (a *App) ActiveProject() (db.Project, error) {
	raw, ok, err := a.DB.GetSetting(activeProjectKey)
	if err != nil || !ok {
		return db.Project{}, err
	}
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return db.Project{}, nil
	}
	p, err := a.DB.GetProject(id)
	if errors.Is(err, db.ErrNotFound) {
		_ = a.DB.SetSetting(activeProjectKey, "")
		return db.Project{}, nil
	}
	if err != nil {
		return db.Project{}, err
	}
	p.DirMissing = dirMissing(p.Dir)
	return p, nil
}

func (a *App) ActivateProject(id int64) (db.Project, error) {
	p, err := a.DB.GetProject(id)
	if err != nil {
		return db.Project{}, err
	}
	if err := a.DB.SetSetting(activeProjectKey, strconv.FormatInt(id, 10)); err != nil {
		return db.Project{}, err
	}
	p.DirMissing = dirMissing(p.Dir)
	a.noteChange()
	return p, nil
}

func (a *App) CreateProject(name, dir string) (db.Project, error) {
	name, err := cleanProjectName(name)
	if err != nil {
		return db.Project{}, err
	}
	abs, created, err := prepareProjectDir(dir, true)
	if err != nil {
		return db.Project{}, err
	}
	rollback := created
	defer func() {
		if rollback && created {
			removeEmptyDir(abs)
		}
	}()
	if err := a.assertProjectDirAllowed(abs); err != nil {
		return db.Project{}, err
	}
	key, err := canon(abs)
	if err != nil {
		return db.Project{}, explainPath(abs, err)
	}
	if existing, ok, err := a.DB.FindProjectByDirKey(key); err != nil {
		return db.Project{}, err
	} else if ok {
		return db.Project{}, ue(409, "这个文件夹已经是项目「"+existing.Name+"」。可以用「添加项目」打开它。")
	}
	p, err := a.DB.InsertProject(name, abs, key)
	if db.IsUnique(err) {
		return db.Project{}, ue(409, "这个文件夹已经是一个项目。")
	}
	if err != nil {
		return db.Project{}, err
	}
	rollback = false
	if _, err := a.ActivateProject(p.ID); err != nil {
		return db.Project{}, err
	}
	return a.DB.GetProject(p.ID)
}

func (a *App) OpenProject(dir, name string) (db.Project, error) {
	abs, err := cleanExistingDir(dir)
	if err != nil {
		return db.Project{}, err
	}
	if err := a.assertProjectDirAllowed(abs); err != nil {
		return db.Project{}, err
	}
	key, err := canon(abs)
	if err != nil {
		return db.Project{}, explainPath(abs, err)
	}
	if existing, ok, err := a.DB.FindProjectByDirKey(key); err != nil {
		return db.Project{}, err
	} else if ok {
		return a.ActivateProject(existing.ID)
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = folderBase(abs)
	}
	name, err = cleanProjectName(name)
	if err != nil {
		return db.Project{}, err
	}
	p, err := a.DB.InsertProject(name, abs, key)
	if db.IsUnique(err) {
		if existing, ok, findErr := a.DB.FindProjectByDirKey(key); findErr == nil && ok {
			return a.ActivateProject(existing.ID)
		}
		return db.Project{}, ue(409, "这个文件夹已经是一个项目。")
	}
	if err != nil {
		return db.Project{}, err
	}
	return a.ActivateProject(p.ID)
}

func (a *App) RenameProject(id int64, name string) (db.Project, error) {
	name, err := cleanProjectName(name)
	if err != nil {
		return db.Project{}, err
	}
	p, err := a.DB.RenameProject(id, name)
	if err != nil {
		return db.Project{}, err
	}
	p.DirMissing = dirMissing(p.Dir)
	a.noteChange()
	return p, nil
}

func (a *App) DeleteProject(id int64) error {
	keys, err := a.imageKeysForProject(id)
	if err != nil {
		return err
	}
	if _, err := a.DB.DeleteProject(id); err != nil {
		return err
	}
	for _, k := range keys {
		a.forgetThumb(k.ID, k.Rev)
	}
	active, err := a.ActiveProject()
	if err != nil {
		return err
	}
	if active.ID == id || active.ID == 0 {
		_ = a.DB.SetSetting(activeProjectKey, "")
		list, err := a.DB.ListProjects()
		if err != nil {
			return err
		}
		if len(list) > 0 {
			if _, err := a.ActivateProject(list[0].ID); err != nil {
				return err
			}
		} else {
			a.noteChange()
		}
	} else {
		a.noteChange()
	}
	return nil
}

func (a *App) AttachSource(projectID, sourceID int64) error {
	if _, err := a.DB.GetProject(projectID); err != nil {
		return err
	}
	src, err := a.DB.GetSource(sourceID)
	if err != nil {
		return err
	}
	if err := a.assertSourceAllowed(src.Path); err != nil {
		return err
	}
	if err := a.DB.AttachSource(sourceID, projectID); err != nil {
		if errors.Is(err, db.ErrAssigned) {
			return ue(409, "这个来源已经在别的项目里。")
		}
		return err
	}
	a.noteChange()
	return nil
}

func (a *App) ExportProject(id int64, ids []int64, status string) (ExportResult, error) {
	_ = status
	p, err := a.DB.GetProject(id)
	if err != nil {
		return ExportResult{}, err
	}
	if dirMissing(p.Dir) {
		return ExportResult{}, ue(400, "项目目录不在了，无法导出。")
	}
	if err := a.assertProjectDirAllowed(p.Dir); err != nil {
		return ExportResult{}, err
	}
	ids, err = a.DB.UnexportedSelected(p.ID, ids)
	if err != nil {
		return ExportResult{}, err
	}
	if len(ids) > exportBatchLimit {
		return ExportResult{}, ue(400, "一次最多导出 8000 张。")
	}
	already, err := a.DB.CountExported(p.ID)
	if err != nil {
		return ExportResult{}, err
	}
	out := ExportResult{ProjectID: p.ID, DestDir: p.Dir, SkippedExported: already, Items: []ExportItem{}}
	for _, imageID := range ids {
		item := a.exportOne(p, imageID)
		out.Items = append(out.Items, item)
		switch item.Action {
		case "copied", "renamed", "skipped_same":
			name := item.Detail
			if item.Action != "renamed" {
				name = filepath.Base(item.Dest)
			}
			if err := a.DB.MarkExported(p.ID, imageID, name); err != nil {
				item.Action = "failed"
				item.Detail = "文件已经复制，但导出记录没写上"
				out.Failed++
				out.Items[len(out.Items)-1] = item
				continue
			}
			switch item.Action {
			case "copied":
				out.Copied++
			case "renamed":
				out.Renamed++
			default:
				out.SkippedSame++
			}
		case "skipped_exported":
		default:
			out.Failed++
		}
	}
	return out, nil
}

func (a *App) exportOne(p db.Project, id int64) ExportItem {
	im, err := a.DB.GetImage(id)
	if err != nil {
		return ExportItem{ID: id, Action: "failed", Detail: "找不到这张图"}
	}
	item := ExportItem{ID: im.ID, Filename: im.Filename}
	member, exportedAt, _, err := a.DB.MemberStatus(p.ID, im.ID)
	if err != nil || member != db.MemberSelected {
		item.Action = "failed"
		item.Detail = "不是这个项目的入选"
		return item
	}
	if exportedAt > 0 {
		item.Action = "skipped_exported"
		item.Detail = "已经导出过"
		return item
	}
	if im.Status == db.StatusRejected {
		item.Action = "failed"
		item.Detail = "废片不会导出"
		return item
	}
	resolved, err := a.resolvePath(im)
	if errors.Is(err, ErrMissing) {
		item.Action = "failed"
		item.Detail = "原文件已经不在该路径"
		return item
	}
	if errors.Is(err, ErrOutside) {
		item.Action = "failed"
		item.Detail = "路径不在来源里，已拒绝读取"
		return item
	}
	if err != nil {
		item.Action = "failed"
		item.Detail = "无法读取原文件"
		return item
	}
	if key, err := canon(resolved); err == nil {
		if destKey, err := canon(p.Dir); err == nil && (key == destKey || strictInside(destKey, key)) {
			item.Action = "failed"
			item.Detail = "原文件已经在项目目录里"
			return item
		}
	}
	action, dest, err := placeCopy(resolved, p.Dir, im.Filename)
	if err != nil {
		item.Action = "failed"
		var ueErr *UserError
		if errors.As(err, &ueErr) {
			item.Detail = ueErr.Msg
		} else {
			item.Detail = "复制失败"
		}
		return item
	}
	item.Action = action
	item.Dest = dest
	if action == "renamed" {
		item.Detail = filepath.Base(dest)
	}
	return item
}

func (a *App) assertProjectDirAllowed(dir string) error {
	if a.pathInData(dir) {
		return ue(400, "下一张的数据目录不能当作项目目录。")
	}
	key, err := canon(dir)
	if err != nil {
		key = norm(dir)
	}
	sources, err := a.DB.ListSources()
	if err != nil {
		return err
	}
	for _, s := range sources {
		sk, err := canon(s.Path)
		if err != nil {
			sk = norm(s.Path)
		}
		if sk == key || strictInside(sk, key) {
			return ue(400, "项目目录不能放在来源文件夹里面，否则导出的副本会被当作新图扫进来。")
		}
	}
	return nil
}

func (a *App) assertSourceAllowed(dir string) error {
	if a.pathInData(dir) {
		return ue(400, "下一张的数据目录不能当作来源。")
	}
	key, err := canon(dir)
	if err != nil {
		return ue(400, "找不到这个文件夹")
	}
	projects, err := a.DB.ListProjects()
	if err != nil {
		return err
	}
	for _, p := range projects {
		pk := p.DirKey
		if pk == "" {
			pk, err = canon(p.Dir)
			if err != nil {
				continue
			}
		}
		if key == pk || strictInside(key, pk) {
			return ue(400, "来源不能是项目目录，也不能包含项目目录。导出的副本留在项目目录里，不进入待看。")
		}
	}
	return nil
}

func (a *App) projectKeys() ([]string, error) {
	list, err := a.DB.ListProjects()
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(list))
	for _, p := range list {
		if p.DirKey != "" {
			keys = append(keys, p.DirKey)
			continue
		}
		if key, err := canon(p.Dir); err == nil {
			keys = append(keys, key)
		}
	}
	return keys, nil
}

func (a *App) pathInData(p string) bool {
	if a.inData(p) {
		return true
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	return equalOrInside(a.cache.Root(), norm(abs))
}

func prepareProjectDir(dir string, create bool) (string, bool, error) {
	p := trimPath(dir)
	if p == "" {
		return "", false, ue(400, "路径是空的")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false, ue(400, "路径无法识别")
	}
	abs = filepath.Clean(abs)
	fi, err := os.Stat(abs)
	if err == nil {
		if !fi.IsDir() {
			return "", false, ue(400, "这不是文件夹")
		}
		return abs, false, nil
	}
	if !os.IsNotExist(err) {
		return "", false, explainPath(abs, err)
	}
	if !create {
		return "", false, explainPath(abs, err)
	}
	if err := ensureProjectDir(abs); err != nil {
		return "", false, err
	}
	return abs, true, nil
}

func trimPath(p string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 {
		if (p[0] == '"' && p[len(p)-1] == '"') || (p[0] == '\'' && p[len(p)-1] == '\'') {
			p = strings.TrimSpace(p[1 : len(p)-1])
		}
	}
	return p
}

func cleanProjectName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", ue(400, "项目名称是空的")
	}
	if utf8.RuneCountInString(name) > 80 {
		return "", ue(400, "项目名称太长")
	}
	if strings.ContainsAny(name, "\r\n") {
		return "", ue(400, "项目名称不能换行")
	}
	return name, nil
}

func folderBase(p string) string {
	base := filepath.Base(p)
	if base == "" || base == "." || base == string(os.PathSeparator) {
		return "未命名项目"
	}
	return base
}

func (a *App) imageKeysForProject(id int64) ([]db.ImageKey, error) {
	seen := map[int64]db.ImageKey{}
	keys, err := a.DB.ImageKeys(0, id)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		seen[k.ID] = k
	}
	sources, err := a.DB.ListProjectSources(id)
	if err != nil {
		return nil, err
	}
	for _, s := range sources {
		more, err := a.DB.ImageKeys(s.ID, 0)
		if err != nil {
			return nil, err
		}
		for _, k := range more {
			seen[k.ID] = k
		}
	}
	out := make([]db.ImageKey, 0, len(seen))
	for _, k := range seen {
		out = append(out, k)
	}
	return out, nil
}

func dirMissing(p string) bool {
	fi, err := os.Stat(p)
	return err != nil || !fi.IsDir()
}
