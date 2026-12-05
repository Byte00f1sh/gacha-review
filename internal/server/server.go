package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"gacha-bench/internal/bench"
	"gacha-bench/internal/db"
)

type Server struct {
	app          *bench.App
	assets       fs.FS
	loopbackOnly bool
	token        string
}

func New(app *bench.App, assets fs.FS) *Server {
	return &Server{app: app, assets: assets, loopbackOnly: true}
}

// EnableLAN turns on the access token and allows non-loopback Host headers.
// Reads and writes both require the token.
func (s *Server) EnableLAN(token string) {
	s.loopbackOnly = false
	s.token = token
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
	mux.HandleFunc("POST /api/projects/{id}/members", s.addMembers)
	mux.HandleFunc("GET /api/sources", s.listSources)
	mux.HandleFunc("POST /api/sources", s.addSource)
	mux.HandleFunc("DELETE /api/sources/{id}", s.deleteSource)
	mux.HandleFunc("GET /api/browse", s.browse)
	mux.HandleFunc("GET /api/images", s.listImages)
	mux.HandleFunc("GET /api/images/{id}", s.getImage)
	mux.HandleFunc("POST /api/images/status", s.setStatus)
	mux.HandleFunc("POST /api/images/{id}/note", s.setNote)
	mux.HandleFunc("POST /api/images/{id}/reveal", s.reveal)
	mux.HandleFunc("GET /api/rejected/cleanup", s.cleanup)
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
	return s.guard(recoverMW(mux))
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
	lq.MemberStatus = q.Get("member_status")
	lq.Aspect = q.Get("aspect")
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
		IDs       []int64 `json:"ids"`
		Status    string  `json:"status"`
		ProjectID int64   `json:"project_id"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	n, err := s.app.Classify(body.IDs, body.Status, body.ProjectID)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": n})
}

func (s *Server) addMembers(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	n, err := s.app.AddToProject(id, body.IDs)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"added": n})
}

func (s *Server) setNote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	if err := readJSON(w, r, &body); err != nil {
		s.writeAppErr(w, err)
		return
	}
	if err := s.app.SetNote(id, body.Note); err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) reveal(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	if err := s.app.Reveal(id); err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) cleanup(w http.ResponseWriter, r *http.Request) {
	bundle, err := s.app.CleanupScripts()
	if err != nil {
		s.writeAppErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, bundle)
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
	rev := ""
	if im, err := s.app.DB.GetImage(id); err == nil {
		rev = im.Rev
	}
	setMediaCache(w, r, rev)
	http.ServeContent(w, r, fi.Name(), fi.ModTime(), f)
}

func (s *Server) thumb(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeSVG(w, "找不到")
		return
	}
	im, ierr := s.app.DB.GetImage(id)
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
	rev := ""
	if ierr == nil {
		rev = im.Rev
	}
	s.serveCache(w, r, rel, "thumb.jpg", rev)
}

func (s *Server) shareThumb(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeSVG(w, "无缩略图")
		return
	}
	rel, rev, err := s.app.ShareThumb(id)
	if err != nil {
		writeSVG(w, "无缩略图")
		return
	}
	s.serveCache(w, r, rel, "share-thumb.jpg", rev)
}

func (s *Server) serveCache(w http.ResponseWriter, r *http.Request, rel, name, rev string) {
	f, fi, err := s.app.OpenCache(rel)
	if err != nil {
		writeSVG(w, "无缩略图")
		return
	}
	defer f.Close()
	setMediaCache(w, r, rev)
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

func setMediaCache(w http.ResponseWriter, r *http.Request, rev string) {
	if rev != "" && r.URL.Query().Get("v") == rev {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		w.Header().Set("ETag", `"`+rev+`"`)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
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

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		if s.loopbackOnly && !loopbackHost(r.Host) {
			writeJSON(w, http.StatusForbidden, errBody("拒绝这个 Host"))
			return
		}
		if s.token != "" {
			if r.Method == http.MethodGet && tokenMatch(r.URL.Query().Get("k"), s.token) {
				http.SetCookie(w, &http.Cookie{
					Name:     "nextone_access",
					Value:    s.token,
					Path:     "/",
					HttpOnly: true,
					SameSite: http.SameSiteLaxMode,
					MaxAge:   60 * 60 * 24 * 30,
				})
				q := r.URL.Query()
				q.Del("k")
				dest := r.URL.Path
				if dest == "" {
					dest = "/"
				}
				if enc := q.Encode(); enc != "" {
					dest += "?" + enc
				}
				http.Redirect(w, r, dest, http.StatusSeeOther)
				return
			}
			if !requestAuthed(r, s.token) {
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeJSON(w, http.StatusUnauthorized, errBody("需要访问口令"))
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = io.WriteString(w, "<!doctype html><meta charset=\"utf-8\"><title>下一张</title><p>需要访问口令。请使用启动时打印的地址打开。</p>")
				return
			}
		}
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

func loopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func requestAuthed(r *http.Request, token string) bool {
	if c, err := r.Cookie("nextone_access"); err == nil && tokenMatch(c.Value, token) {
		return true
	}
	if c, err := r.Cookie("gacha_access"); err == nil && tokenMatch(c.Value, token) {
		return true
	}
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) > len(prefix) && strings.EqualFold(h[:len(prefix)], prefix) && tokenMatch(strings.TrimSpace(h[len(prefix):]), token) {
		return true
	}
	return false
}

func tokenMatch(got, want string) bool {
	if got == "" || want == "" || len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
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
