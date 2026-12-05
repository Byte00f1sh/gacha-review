package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"gacha-bench/internal/bench"
	"gacha-bench/internal/db"
)

type Server struct {
	app    *bench.App
	assets fs.FS
}

func New(app *bench.App, assets fs.FS) *Server {
	return &Server{app: app, assets: assets}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/summary", s.summary)
	mux.HandleFunc("GET /api/scan", s.scanStatus)
	mux.HandleFunc("POST /api/scan", s.scanStart)
	mux.HandleFunc("GET /api/projects", s.listProjects)
	mux.HandleFunc("POST /api/projects", s.createProject)
	mux.HandleFunc("POST /api/projects/open", s.openProject)
	mux.HandleFunc("PATCH /api/projects/{id}", s.renameProject)
	mux.HandleFunc("DELETE /api/projects/{id}", s.deleteProject)
	mux.HandleFunc("POST /api/projects/{id}/activate", s.activateProject)
	mux.HandleFunc("POST /api/projects/{id}/export", s.exportProject)
	mux.HandleFunc("POST /api/projects/{id}/attach-source", s.attachSource)
	mux.HandleFunc("GET /api/sources", s.listSources)
	mux.HandleFunc("POST /api/sources", s.addSource)
	mux.HandleFunc("DELETE /api/sources/{id}", s.deleteSource)
	mux.HandleFunc("GET /api/browse", s.browse)
	mux.HandleFunc("GET /api/images", s.listImages)
	mux.HandleFunc("GET /api/images/{id}", s.getImage)
	mux.HandleFunc("POST /api/images/status", s.setStatus)
	mux.HandleFunc("POST /api/images/clear-missing", s.clearMissing)
	mux.HandleFunc("POST /api/images/{id}/share", s.share)
	mux.HandleFunc("GET /api/shares", s.listShares)
	mux.HandleFunc("DELETE /api/shares/{id}", s.deleteShare)
	mux.HandleFunc("GET /api/shares/{id}/thumb", s.shareThumb)
	mux.HandleFunc("GET /api/raw/{id}", s.raw)
	mux.HandleFunc("GET /api/thumb/{id}", s.thumb)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings/host", s.putHost)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, errBody("没有这个接口"))
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { s.serveAsset(w, r, "index.html") })
	mux.HandleFunc("GET /app.js", func(w http.ResponseWriter, r *http.Request) { s.serveAsset(w, r, "app.js") })
	mux.HandleFunc("GET /styles.css", func(w http.ResponseWriter, r *http.Request) { s.serveAsset(w, r, "styles.css") })
	mux.HandleFunc("GET /favicon.svg", func(w http.ResponseWriter, r *http.Request) { s.serveAsset(w, r, "favicon.svg") })
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) { s.serveAsset(w, r, "favicon.svg") })
	return guard(recoverMW(mux))
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": bench.Version})
}

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.app.Summary()
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) scanStatus(w http.ResponseWriter, r *http.Request) { s.summary(w, r) }

func (s *Server) scanStart(w http.ResponseWriter, r *http.Request) {
	s.app.KickScan()
	s.summary(w, r)
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	list, err := s.app.Projects()
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	if list == nil {
		list = []db.Project{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		Dir  string `json:"dir"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	p, err := s.app.CreateProject(body.Name, body.Dir)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) openProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
		Dir  string `json:"dir"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	p, err := s.app.OpenProject(body.Dir, body.Name)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) renameProject(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	p, err := s.app.RenameProject(id, body.Name)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	if err := s.app.DeleteProject(id); err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) activateProject(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	p, err := s.app.ActivateProject(id)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) exportProject(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	var body struct {
		IDs    []int64 `json:"ids"`
		Status string  `json:"status"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	res, err := s.app.ExportProject(id, body.IDs, body.Status)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) attachSource(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	var body struct {
		SourceID int64 `json:"source_id"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	if err := s.app.AttachSource(id, body.SourceID); err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) listSources(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var (
		list []db.Source
		err  error
	)
	switch {
	case q.Get("unassigned") == "1":
		list, err = s.app.DB.ListUnassignedSources()
	case q.Get("project_id") != "":
		pid, convErr := strconv.ParseInt(q.Get("project_id"), 10, 64)
		if convErr != nil || pid <= 0 {
			s.writeAppErr(w, &bench.UserError{Status: http.StatusBadRequest, Msg: "项目编号不对"})
			return
		}
		list, err = s.app.DB.ListProjectSources(pid)
	default:
		list, err = s.app.DB.ListSources()
	}
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	if list == nil {
		list = []db.Source{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) addSource(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path      string `json:"path"`
		ProjectID int64  `json:"project_id"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	src, err := s.app.AddSource(body.Path, body.ProjectID)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, src)
}

func (s *Server) deleteSource(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	if err := s.app.RemoveSource(id); err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) browse(w http.ResponseWriter, r *http.Request) {
	res, err := bench.Browse(r.URL.Query().Get("path"))
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) listImages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	lq := db.ListQuery{Status: q.Get("status"), Q: q.Get("q"), Sort: q.Get("sort")}
	lq.Limit, _ = strconv.Atoi(q.Get("limit"))
	lq.Offset, _ = strconv.Atoi(q.Get("offset"))
	if sid := q.Get("source_id"); sid != "" {
		lq.SourceID, _ = strconv.ParseInt(sid, 10, 64)
	}
	if pid := q.Get("project_id"); pid != "" {
		lq.ProjectID, _ = strconv.ParseInt(pid, 10, 64)
	}
	items, total, err := s.app.ListImages(lq)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	if items == nil {
		items = []db.Image{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": items})
}

func (s *Server) getImage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	im, err := s.app.DB.GetImage(id)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, im)
}

func (s *Server) setStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs    []int64 `json:"ids"`
		Status string  `json:"status"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	n, err := s.app.SetStatus(body.IDs, body.Status)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": n})
}

func (s *Server) clearMissing(w http.ResponseWriter, r *http.Request) {
	var projectID int64
	if raw := r.URL.Query().Get("project_id"); raw != "" {
		projectID, _ = strconv.ParseInt(raw, 10, 64)
	}
	n, err := s.app.ClearMissing(projectID)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": n})
}

func (s *Server) share(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	sh, err := s.app.Share(r.Context(), id)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}

func (s *Server) listShares(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	items, total, err := s.app.DB.ListShares(offset, limit)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	if items == nil {
		items = []db.Share{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "items": items})
}

func (s *Server) deleteShare(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	if err := s.app.DeleteShare(id); err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) raw(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	f, fi, err := s.app.OpenOriginal(id)
	if err != nil {
		if errors.Is(err, bench.ErrOutside) {
			writeJSON(w, http.StatusForbidden, errBody("这个路径不在来源里，已拒绝读取"))
			return
		}
		writeSVG(w, "原文件不在")
		return
	}
	defer f.Close()
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

func (s *Server) thumb(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeSVG(w, "找不到")
		return
	}
	rel, err := s.app.EnsureThumb(id)
	if err != nil {
		switch {
		case errors.Is(err, db.ErrNotFound):
			writeSVG(w, "找不到")
		case errors.Is(err, bench.ErrMissing):
			writeSVG(w, "原文件不在")
		default:
			writeSVG(w, "无法预览")
		}
		return
	}
	s.serveCache(w, r, rel, "thumb.jpg")
}

func (s *Server) shareThumb(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeSVG(w, "无缩略图")
		return
	}
	s.serveCache(w, r, fmt.Sprintf("share-thumbs/%d.jpg", id), "share-thumb.jpg")
}

func (s *Server) serveCache(w http.ResponseWriter, r *http.Request, rel, name string) {
	f, fi, err := s.app.OpenCache(rel)
	if err != nil {
		writeSVG(w, "无缩略图")
		return
	}
	defer f.Close()
	w.Header().Set("Cache-Control", "private, max-age=31536000")
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	view, err := s.app.Settings()
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) putHost(w http.ResponseWriter, r *http.Request) {
	var cfg bench.HostConfig
	if err := readJSON(w, r, &cfg); err != nil {
		s.writeAppErr(w, err)
		return
	}
	if err := s.app.SaveHost(cfg); err != nil {
		s.writeAppErr(w, err)
		return
	}
	view, err := s.app.Settings()
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) serveAsset(w http.ResponseWriter, r *http.Request, name string) {
	if s.assets == nil {
		http.NotFound(w, r)
		return
	}
	f, err := s.assets.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	var rs io.ReadSeeker
	if seeker, ok := f.(io.ReadSeeker); ok {
		rs = seeker
	} else {
		b, err := io.ReadAll(f)
		if err != nil {
			http.Error(w, "read", http.StatusInternalServerError)
			return
		}
		rs = strings.NewReader(string(b))
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, name, st.ModTime(), rs)
}

func (s *Server) writeAppErr(w http.ResponseWriter, err error) {
	var ue *bench.UserError
	if errors.As(err, &ue) {
		status := ue.Status
		if status == 0 {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, errBody(ue.Msg))
		return
	}
	if errors.Is(err, db.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errBody("找不到"))
		return
	}
	log.Printf("api error: %v", err)
	writeJSON(w, http.StatusInternalServerError, errBody("服务器出错了"))
}

func pathID(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, &bench.UserError{Status: http.StatusBadRequest, Msg: "编号不对"}
	}
	return id, nil
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		return &bench.UserError{Status: http.StatusBadRequest, Msg: "请求格式不对"}
	}
	return nil
}

func errBody(msg string) map[string]string { return map[string]string{"error": msg} }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeSVG(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" width="640" height="640" viewBox="0 0 640 640"><rect width="100%%" height="100%%" fill="#111111"/><text x="320" y="330" fill="#9a9a9a" font-size="28" text-anchor="middle" font-family="sans-serif">%s</text></svg>`, xmlEscape(text))
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "cross-site request blocked", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || !strings.EqualFold(u.Host, r.Host) {
					writeJSON(w, http.StatusForbidden, errBody("拒绝跨站请求"))
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func recoverMW(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("panic: %v", rec)
				writeJSON(w, http.StatusInternalServerError, errBody("服务器出错了"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}
