package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"gacha-bench/internal/bench"
	"gacha-bench/internal/db"
)

func TestOverlapDeleteKeepsClassification(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "sub")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(child, "keep.png")
	writePNG(t, imgPath, color.NRGBA{R: 200, A: 255}, "stay")
	before := snapshot(t, parent)

	ts, app := startApp(t)
	proj := t.TempDir()
	pid := createProject(t, ts.URL, "重叠", proj)
	postOK(t, ts.URL+"/api/sources", `{"path":`+jsonString(parent)+`,"project_id":`+itoa(pid)+`}`)
	status := postJSONStatus(t, ts.URL+"/api/sources", `{"path":`+jsonString(child)+`,"project_id":`+itoa(pid)+`}`)
	if status != 409 {
		t.Fatalf("nested source status %d", status)
	}
	if _, err := app.DB.AddSource(child, pid); err != nil {
		t.Fatal(err)
	}
	app.ScanNow(context.Background())
	list := getJSON(t, ts.URL+"/api/images?project_id="+itoa(pid)+"&status=unreviewed")
	items := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("indexed %#v", list)
	}
	id := int64(items[0].(map[string]any)["id"].(float64))
	postOK(t, ts.URL+"/api/images/status", `{"ids":[`+itoa(id)+`],"status":"archived"}`)
	if _, err := app.DB.AddShare(db.Share{
		ImageID: id, URL: "https://img.example/keep.png", Filename: "keep.png", OriginalPath: imgPath, CreatedAt: time.Now().UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	sources := getJSONList(t, ts.URL+"/api/sources")
	var parentID int64
	for _, raw := range sources {
		if raw["path"] == parent {
			parentID = int64(raw["id"].(float64))
		}
	}
	if parentID == 0 {
		t.Fatalf("sources %#v", sources)
	}
	del, err := httpDelete(ts.URL + "/api/sources/" + itoa(parentID))
	if err != nil || del != 200 {
		t.Fatalf("delete %d %v", del, err)
	}
	got, err := app.DB.GetImage(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "archived" {
		t.Fatalf("status %s", got.Status)
	}
	if got.SourceID == parentID {
		t.Fatal("image still owned by the deleted parent")
	}
	shares, _, err := app.DB.ListShares(0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(shares) != 1 || shares[0].ImageID != id {
		t.Fatalf("share lost %#v", shares)
	}
	if snap := snapshot(t, parent); !sameSnap(before, snap) {
		t.Fatal("source files changed")
	}
}

func TestRepairOverlapsOnOpen(t *testing.T) {
	dir := t.TempDir()
	app, err := bench.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	child := filepath.Join(parent, "inner")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(child, "a.png")
	writePNG(t, img, color.NRGBA{G: 180, A: 255}, "")
	info, err := os.Stat(img)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := app.DB.AddSource(parent, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB.AddSource(child, 0); err != nil {
		t.Fatal(err)
	}
	id, err := app.DB.InsertImage(db.NewImage{
		SourceID: ps.ID, Path: img, Filename: "a.png", Ext: ".png", Size: info.Size(), Mtime: info.ModTime().UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.DB.SetStatus([]int64{id}, db.StatusArchived); err != nil {
		t.Fatal(err)
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	app, err = bench.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	got, err := app.DB.GetImage(id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != db.StatusArchived {
		t.Fatalf("status %s", got.Status)
	}
	if got.SourceID == ps.ID {
		t.Fatal("image stayed on the outer source")
	}
}

func TestReusedImageIDDoesNotServeOldMedia(t *testing.T) {
	src := t.TempDir()
	aPath := filepath.Join(src, "a.png")
	bPath := filepath.Join(src, "b.png")
	writePNG(t, aPath, color.NRGBA{R: 220, A: 255}, "A")
	mt := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(aPath, mt, mt); err != nil {
		t.Fatal(err)
	}
	ts, app := startApp(t)
	proj := t.TempDir()
	pid := createProject(t, ts.URL, "缓存", proj)
	postOK(t, ts.URL+"/api/sources", `{"path":`+jsonString(src)+`,"project_id":`+itoa(pid)+`}`)
	app.ScanNow(context.Background())
	list := getJSON(t, ts.URL+"/api/images?project_id="+itoa(pid))
	items := list["items"].([]any)
	var oldID int64
	var oldRev string
	var sourceID int64
	for _, raw := range items {
		it := raw.(map[string]any)
		if it["filename"] == "a.png" {
			oldID = int64(it["id"].(float64))
			oldRev = it["rev"].(string)
			sourceID = int64(it["source_id"].(float64))
		}
	}
	if oldID == 0 || oldRev == "" {
		t.Fatalf("image %#v", list)
	}
	rawRes := getBody(t, ts.URL+"/api/raw/"+itoa(oldID)+"?v="+oldRev)
	if rawRes.cache == "" || !strings.Contains(rawRes.cache, "immutable") {
		t.Fatalf("raw cache %q", rawRes.cache)
	}
	if !bytes.Equal(rawRes.body, mustRead(t, aPath)) {
		t.Fatal("raw is not file A")
	}
	_ = getBody(t, ts.URL+"/api/thumb/"+itoa(oldID)+"?v="+oldRev)
	sentinel := []byte("OLDTHUMB-SENTINEL")
	if err := os.WriteFile(filepath.Join(app.DataDir, "thumbs", itoa(oldID)+".jpg"), sentinel, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.DataDir, "thumbs", itoa(oldID)+"-"+oldRev+".jpg"), sentinel, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.DB.DeleteIDs([]int64{oldID}); err != nil {
		t.Fatal(err)
	}
	writePNG(t, bPath, color.NRGBA{B: 220, A: 255}, "B")
	if err := os.Chtimes(bPath, mt, mt); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(bPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.DB.InsertImageAt(oldID, db.NewImage{
		SourceID: sourceID, ProjectID: pid, Path: bPath, Filename: "b.png", Ext: ".png",
		Size: info.Size(), Mtime: info.ModTime().UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	detail := getJSON(t, ts.URL+"/api/images/"+itoa(oldID))
	newRev, _ := detail["rev"].(string)
	if newRev == "" || newRev == oldRev {
		t.Fatalf("rev old %s new %s", oldRev, newRev)
	}
	again := getBody(t, ts.URL+"/api/raw/"+itoa(oldID)+"?v="+newRev)
	if !bytes.Equal(again.body, mustRead(t, bPath)) {
		t.Fatal("reused id served the previous original")
	}
	if !strings.Contains(again.cache, "immutable") {
		t.Fatalf("new raw cache %q", again.cache)
	}
	stale := getBody(t, ts.URL+"/api/raw/"+itoa(oldID)+"?v="+oldRev)
	if strings.Contains(stale.cache, "immutable") || !strings.Contains(stale.cache, "no-store") {
		t.Fatalf("stale raw cache %q", stale.cache)
	}
	if !bytes.Equal(stale.body, mustRead(t, bPath)) {
		t.Fatal("stale raw URL still has file A")
	}
	thumb := getBody(t, ts.URL+"/api/thumb/"+itoa(oldID)+"?v="+newRev)
	if bytes.Equal(thumb.body, sentinel) || len(thumb.body) < 3 || thumb.body[0] != 0xff || thumb.body[1] != 0xd8 {
		t.Fatalf("thumb reused or failed %q", thumb.body)
	}
	if !strings.Contains(thumb.cache, "immutable") {
		t.Fatalf("thumb cache %q", thumb.cache)
	}

	oldShare := "aaaaaaaaaaaaaaaa"
	newShare := "bbbbbbbbbbbbbbbb"
	shareID := int64(77)
	if err := app.DB.InsertShareAt(shareID, db.Share{URL: "https://img.example/old", Filename: "old.png", OriginalPath: aPath, Rev: oldShare}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.DataDir, "share-thumbs", "77.jpg"), []byte("OLDSHARE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.DataDir, "share-thumbs", "77-"+oldShare+".jpg"), []byte("OLDSHARE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.DB.DeleteShare(shareID); err != nil {
		t.Fatal(err)
	}
	if err := app.DB.InsertShareAt(shareID, db.Share{URL: "https://img.example/new", Filename: "new.png", OriginalPath: bPath, Rev: newShare}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.DataDir, "share-thumbs", "77.jpg"), []byte("OLDSHARE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.DataDir, "share-thumbs", "77-"+newShare+".jpg"), []byte("NEWSHARE"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotShare := getBody(t, ts.URL+"/api/shares/77/thumb?v="+newShare)
	if string(gotShare.body) != "NEWSHARE" {
		t.Fatalf("share thumb %q cache %q", gotShare.body, gotShare.cache)
	}
	if !strings.Contains(gotShare.cache, "immutable") {
		t.Fatalf("share cache %q", gotShare.cache)
	}
}

func TestLoopbackRejectsForeignHost(t *testing.T) {
	ts, _ := startApp(t)
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d", res.StatusCode)
	}
}

func TestLANRequiresToken(t *testing.T) {
	app, err := bench.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Close() })
	s := New(app, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<!doctype html><title>ok</title>")}})
	token := "0123456789abcdef0123456789abcdef"
	s.EnableLAN(token)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	res, err := http.Get(ts.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("open status %d", res.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/health", nil)
	req.Host = "evil.example:9"
	req.AddCookie(&http.Cookie{Name: "gacha_access", Value: token})
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("token status %d", res.StatusCode)
	}
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err = client.Get(ts.URL + "/?k=" + token)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("bootstrap %d", res.StatusCode)
	}
	if !strings.Contains(res.Header.Get("Set-Cookie"), "gacha_access=") {
		t.Fatalf("cookie %q", res.Header.Get("Set-Cookie"))
	}
}

type httpBody struct {
	body  []byte
	cache string
}

func getBody(t *testing.T, url string) httpBody {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("GET %s %d %s", url, res.StatusCode, b)
	}
	return httpBody{body: b, cache: res.Header.Get("Cache-Control")}
}

func getJSONList(t *testing.T, url string) []map[string]any {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out []map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
